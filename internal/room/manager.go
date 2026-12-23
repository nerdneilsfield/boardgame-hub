// Package room coordinates match actors and their WebSocket clients.
package room

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/nerdneilsfield/boardgame-hub/internal/bot"
	"github.com/nerdneilsfield/boardgame-hub/internal/clock"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
	"github.com/nerdneilsfield/boardgame-hub/internal/protocol"
	"github.com/nerdneilsfield/boardgame-hub/internal/store"
)

const (
	waiting  = "waiting"
	playing  = "playing"
	finished = "finished"
	aborted  = "aborted"

	human     = "human"
	botSeat   = "bot"
	player    = "player"
	spectator = "spectator"
)

var (
	// ErrUnknownGame is returned when a room's game is unavailable.
	ErrUnknownGame = errors.New("unknown game")
	// ErrInvalidConfig is returned when a room's configuration is invalid.
	ErrInvalidConfig = errors.New("config and timeControl must be JSON objects or null")
	// ErrRoomNotFound is returned when a room is no longer available.
	ErrRoomNotFound = errors.New("room not found")
	// ErrForbidden is returned when someone other than the host tries to close a room.
	ErrForbidden = errors.New("only the host can close the room")
)

// Manager owns the room index and the lifetime of room actors.
type Manager struct {
	ctx       context.Context
	cancel    context.CancelFunc
	store     *store.Store
	registry  *engine.Registry
	scheduler *bot.Scheduler
	bots      *bot.Registry
	logger    *zap.Logger
	mu        sync.RWMutex
	rooms     map[string]*room
	wg        sync.WaitGroup
}

// NewManager starts the room reaper. RestoreActive must run before serving traffic.
func NewManager(ctx context.Context, db *store.Store, registry *engine.Registry, logger *zap.Logger, scheduler *bot.Scheduler, bots *bot.Registry) *Manager {
	ctx, cancel := context.WithCancel(ctx)
	m := &Manager{
		ctx: ctx, cancel: cancel, store: db, registry: registry, logger: logger,
		rooms: make(map[string]*room), scheduler: scheduler, bots: bots,
	}
	m.wg.Go(m.reap)
	return m
}

// Close stops the manager and waits for its actors to stop.
func (m *Manager) Close() {
	m.mu.Lock()
	m.cancel()
	m.mu.Unlock()
	m.wg.Wait()
}

// Create starts a waiting room with the host assigned to its first seat.
func (m *Manager) Create(host store.User, req protocol.CreateRoomRequest) (protocol.RoomSummary, error) {
	rules := m.registry.Lookup(req.GameID)
	if rules == nil {
		return protocol.RoomSummary{}, ErrUnknownGame
	}
	for _, data := range []json.RawMessage{req.Config, req.TimeControl} {
		var object map[string]json.RawMessage
		if len(data) > 0 && json.Unmarshal(data, &object) != nil {
			return protocol.RoomSummary{}, ErrInvalidConfig
		}
	}
	r := m.newRoom("R-"+rand.Text(), rules, time.Now().UnixMilli())
	r.control = roomControl{HostID: host.ID, TimeControl: req.TimeControl}
	r.config = req.Config
	for i := range r.seats {
		r.seats[i] = protocol.Seat{Index: i, SeatID: engine.SeatID(fmt.Sprintf("s%d", i)), Type: human}
	}
	r.seats[0].UserID, r.seats[0].Nickname = host.ID, host.Nickname
	summary := r.summary()
	return summary, m.add(r)
}

func (m *Manager) newRoom(id string, rules engine.GameEngine, createdAt int64) *room {
	return &room{
		id: id, rules: rules, createdAt: createdAt, db: m.store, logger: m.logger,
		status: waiting, seats: make([]protocol.Seat, rules.MaxPlayers()),
		conns: make(map[engine.SeatID]*ClientConn), spectators: make(map[string]*ClientConn),
		scheduler: m.scheduler, bots: m.bots, botCancels: make(map[engine.SeatID]context.CancelFunc),
		hintCancels: make(map[engine.SeatID]context.CancelFunc),
		seenAction:  make(map[string]int64), commands: make(chan roomCommand, 128), done: make(chan struct{}),
	}
}

func (m *Manager) add(r *room) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.ctx.Err(); err != nil {
		return err
	}
	if _, exists := m.rooms[r.id]; exists {
		return fmt.Errorf("room %s already exists", r.id)
	}
	m.rooms[r.id] = r
	m.wg.Go(func() {
		r.run(m.ctx)
		m.mu.Lock()
		delete(m.rooms, r.id)
		close(r.done)
		m.mu.Unlock()
	})
	return nil
}

// CloseRoom closes the host's room and waits for its removal from the index.
func (m *Manager) CloseRoom(ctx context.Context, id, userID string) error {
	r := m.lookup(id)
	if r == nil {
		return ErrRoomNotFound
	}
	reply := make(chan error, 1)
	if !r.submit(ctx, roomCommand{kind: "close", userID: userID, errCh: reply}) {
		if err := ctx.Err(); err != nil {
			return err
		}
		return ErrRoomNotFound
	}
	var err error
	select {
	case err = <-reply:
	case <-ctx.Done():
		return ctx.Err()
	case <-r.done:
		// A successful close sends its reply before the room leaves the index.
		select {
		case err = <-reply:
		default:
			return ErrRoomNotFound
		}
	}
	if err != nil {
		return err
	}
	select {
	case <-r.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (m *Manager) lookup(id string) *room {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.rooms[id]
}

func (m *Manager) roomList() []*room {
	m.mu.RLock()
	defer m.mu.RUnlock()
	rooms := make([]*room, 0, len(m.rooms))
	for _, r := range m.rooms {
		rooms = append(rooms, r)
	}
	return rooms
}

// Get returns a current room summary.
func (m *Manager) Get(ctx context.Context, id string) (protocol.RoomSummary, bool) {
	if r := m.lookup(id); r != nil {
		return r.getSummary(ctx)
	}
	return protocol.RoomSummary{}, false
}

// List returns current room summaries, newest first.
func (m *Manager) List(ctx context.Context) []protocol.RoomSummary {
	rooms := make([]protocol.RoomSummary, 0)
	for _, r := range m.roomList() {
		if summary, ok := r.getSummary(ctx); ok {
			rooms = append(rooms, summary)
		}
	}
	slices.SortFunc(rooms, func(a, b protocol.RoomSummary) int {
		if a.CreatedAt != b.CreatedAt {
			if a.CreatedAt > b.CreatedAt {
				return -1
			}
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})
	return rooms
}

func (m *Manager) reap() {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-m.ctx.Done():
			return
		case now := <-ticker.C:
			for _, r := range m.roomList() {
				r.submit(m.ctx, roomCommand{kind: "expire", expireBefore: now.Add(-30 * time.Minute)})
			}
		}
	}
}

// RestoreActive reloads committed playing matches before the server accepts clients.
func (m *Manager) RestoreActive(ctx context.Context) error {
	matches, err := m.store.LoadActiveMatches(ctx)
	if err != nil {
		return err
	}
	for _, match := range matches {
		if err = m.restore(match); err != nil {
			return fmt.Errorf("restore match %s: %w", match.Match.ID, err)
		}
	}
	return nil
}

func (m *Manager) restore(data store.ActiveMatchData) error {
	rec := data.Match
	var control roomControl
	if err := json.Unmarshal(rec.ControlJSON, &control); err != nil {
		return err
	}
	rules := m.registry.Lookup(rec.GameID)
	if rules == nil {
		return ErrUnknownGame
	}
	roomID := control.RoomID
	if roomID == "" {
		roomID = rec.ID
	}
	if control.RoomCreatedAt == 0 {
		control.RoomCreatedAt = rec.CreatedAt
	}
	r := m.newRoom(roomID, rules, control.RoomCreatedAt)
	r.matchID, r.control = rec.ID, control
	r.status, r.config, r.version = rec.Status, rec.ConfigJSON, data.SnapshotVersion
	if err := json.Unmarshal(rec.PlayersJSON, &r.seats); err != nil {
		return err
	}
	if len(r.seats) != rules.MaxPlayers() {
		return errors.New("invalid seat count")
	}
	for i := range r.seats {
		r.seats[i].Online = false
	}
	if r.scheduler != nil && r.bots != nil {
		r.control.Paused = r.control.Paused || r.allBots()
	}
	// The clock resumes from now, so time the server spent down is not charged
	// to any seat. Restore recovers Paused from the persisted clock state; the
	// room's control block is the source of truth and wins if they disagree.
	if len(rec.ClockJSON) > 0 {
		now := time.Now()
		var err error
		r.clock, err = clock.Restore(rec.ClockJSON, now)
		if err != nil {
			return fmt.Errorf("restore clock: %w", err)
		}
		if r.control.Paused {
			r.clock.Pause(now)
		} else {
			r.clock.Resume(now)
		}
	}
	state, err := rules.UnmarshalState(data.SnapshotJSON)
	if err != nil {
		return err
	}
	r.state = state
	for _, event := range data.Events {
		seat := engine.SeatID(event.SeatID)
		r.seenAction[actionKey(seat, event.ActionID)] = event.Version
		r.lastActionID, r.event = event.ActionID, event.EventJSON
		if event.Version <= data.SnapshotVersion {
			continue
		}
		if event.Version != r.version+1 {
			return fmt.Errorf("missing event after version %d", r.version)
		}
		r.state, _, err = rules.Apply(r.state, seat, event.ActionJSON)
		if err != nil {
			return fmt.Errorf("replay version %d: %w", event.Version, err)
		}
		r.version = event.Version
	}
	if r.version != rec.Version {
		return fmt.Errorf("restored version %d, expected %d", r.version, rec.Version)
	}
	return m.add(r)
}
