package room

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"strings"
	"time"

	"github.com/coder/websocket"
	"go.uber.org/zap"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
	"github.com/nerdneilsfield/boardgame-hub/internal/protocol"
	"github.com/nerdneilsfield/boardgame-hub/internal/store"
)

type roomControl struct {
	HostID      string          `json:"hostId"`
	TimeControl json.RawMessage `json:"timeControl"`
	Paused      bool            `json:"paused"`
}

// Once started, only the actor accesses mutable room fields.
type room struct {
	id            string
	rules         engine.GameEngine
	createdAt     int64
	db            *store.Store
	logger        *zap.Logger
	config        json.RawMessage
	control       roomControl
	status        string
	seats         []protocol.Seat
	conns         map[engine.SeatID]*ClientConn
	spectators    map[string]*ClientConn
	state         engine.GameState
	version       int64
	seenAction    map[string]int64
	lastActionID  string
	event         json.RawMessage
	result        *engine.GameResult
	idleSince     time.Time
	presenceDirty bool
	commands      chan roomCommand
	done          chan struct{}
}

type roomCommand struct {
	kind         string
	conn         *ClientConn
	frame        protocol.WSEnvelope
	summary      chan protocol.RoomSummary
	expireBefore time.Time
}

func (r *room) submit(ctx context.Context, cmd roomCommand) bool {
	select {
	case <-r.done:
		return false
	default:
	}
	select {
	case <-ctx.Done():
		return false
	case <-r.done:
		return false
	case r.commands <- cmd:
		return true
	}
}

func (r *room) run(ctx context.Context) {
	defer close(r.done)
	defer r.eachClient(func(c *ClientConn) {
		c.close(websocket.StatusGoingAway, "room stopped")
	})
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return
		case cmd := <-r.commands:
			switch cmd.kind {
			case "summary":
				cmd.summary <- r.summary()
			case "expire":
				if !r.idleSince.IsZero() && !r.idleSince.After(cmd.expireBefore) {
					return
				}
			case "join":
				r.join(cmd.conn)
			case "leave":
				r.detach(cmd.conn, websocket.StatusNormalClosure, "")
			case "frame":
				if r.current(cmd.conn) {
					r.handle(ctx, cmd.conn, cmd.frame)
				}
			}
			for r.presenceDirty {
				r.broadcastRoom()
			}
		}
	}
}

func (r *room) getSummary(ctx context.Context) (protocol.RoomSummary, bool) {
	reply := make(chan protocol.RoomSummary, 1)
	if r.submit(ctx, roomCommand{kind: "summary", summary: reply}) {
		select {
		case <-ctx.Done():
		case <-r.done:
		case s := <-reply:
			return s, true
		}
	}
	return protocol.RoomSummary{}, false
}

func (r *room) summary() protocol.RoomSummary {
	s := protocol.RoomSummary{
		ID: r.id, GameID: r.rules.ID(), Status: r.status, HostID: r.control.HostID,
		SeatCount: len(r.seats), SpectatorCount: len(r.spectators), CreatedAt: r.createdAt,
	}
	for _, seat := range r.seats {
		if seat.Type == bot {
			s.BotCount++
		} else if seat.UserID != "" {
			s.HumanCount++
		}
	}
	return s
}

func (r *room) eachClient(f func(*ClientConn)) {
	for _, c := range r.conns {
		f(c)
	}
	for _, c := range r.spectators {
		f(c)
	}
}

func (r *room) seat(id engine.SeatID) *protocol.Seat {
	for i := range r.seats {
		if r.seats[i].SeatID == id {
			return &r.seats[i]
		}
	}
	return nil
}

func (r *room) join(c *ClientConn) {
	if c.role == spectator {
		if old := r.spectators[c.user.ID]; old != nil {
			old.close(4001, "replaced")
		}
		r.spectators[c.user.ID] = c
	} else {
		var assigned, empty *protocol.Seat
		for i := range r.seats {
			s := &r.seats[i]
			if s.Type == human && s.UserID == c.user.ID {
				assigned = s
				break
			}
			if empty == nil && s.Type == human && s.UserID == "" {
				empty = s
			}
		}
		if assigned == nil && empty != nil && r.status == waiting {
			assigned = empty
			assigned.UserID, assigned.Nickname = c.user.ID, c.user.Nickname
		}
		if assigned == nil {
			r.reject(c, "", "no_seat", "no player seat is available")
			c.close(websocket.StatusPolicyViolation, "no seat")
			return
		}
		c.seatID = assigned.SeatID
		if old := r.conns[c.seatID]; old != nil {
			old.close(4001, "replaced")
		}
		r.conns[c.seatID] = c
		assigned.Online = true
	}
	r.idleSince = time.Time{}
	r.broadcastRoom()
	if r.current(c) && r.state != nil {
		r.sendGame(c)
	}
}

func (r *room) current(c *ClientConn) bool {
	if c.role == spectator {
		return r.spectators[c.user.ID] == c
	}
	return c.seatID != "" && r.conns[c.seatID] == c
}

func (r *room) detach(c *ClientConn, code websocket.StatusCode, reason string) {
	if !r.current(c) {
		return
	}
	if c.role == spectator {
		delete(r.spectators, c.user.ID)
	} else {
		delete(r.conns, c.seatID)
		r.seat(c.seatID).Online = false
	}
	c.close(code, reason)
	r.presenceDirty = true
	if r.status != waiting && r.status != playing && len(r.conns)+len(r.spectators) == 0 {
		r.idleSince = time.Now()
	}
}

func (r *room) send(c *ClientConn, frame any) {
	select {
	case c.send <- frame:
	default:
		r.detach(c, websocket.StatusPolicyViolation, "slow client")
	}
}

func (r *room) broadcastRoom() {
	r.presenceDirty = false
	seats := append([]protocol.Seat(nil), r.seats...)
	count := len(r.spectators)
	r.eachClient(func(c *ClientConn) {
		r.send(c, protocol.StateFrame{Type: "room.state", RoomID: r.id, Payload: protocol.RoomState{
			ID: r.id, GameID: r.rules.ID(), Status: r.status, HostID: r.control.HostID,
			Paused: r.control.Paused, MySeatID: c.seatID, MyRole: c.role, Seats: seats,
			SpectatorCount: count,
		}})
	})
}

func (r *room) sendGame(c *ClientConn) {
	active := []engine.SeatID{}
	legal := json.RawMessage("[]")
	result := engine.GameResult{Winners: []engine.SeatID{}}
	if r.result != nil {
		result = *r.result
	}
	if result.Winners == nil {
		result.Winners = []engine.SeatID{}
	}
	if !result.Finished {
		active = append(active, r.state.ActivePlayers()...)
	}
	view, err := r.rules.Project(r.state, c.seatID)
	if err != nil {
		r.internalError(c, "", err)
		return
	}
	if c.seatID != "" && !result.Finished {
		legal, err = r.rules.LegalActions(r.state, c.seatID)
		if err != nil {
			r.internalError(c, "", err)
			return
		}
	}
	var event json.RawMessage
	if len(r.event) > 0 {
		event, err = r.rules.ProjectEvent(r.event, c.seatID)
		if err != nil {
			r.internalError(c, "", err)
			return
		}
	}
	r.send(c, protocol.StateFrame{Type: "game.state", RoomID: r.id, Payload: protocol.GameState{
		Version: r.version, LastActionID: r.lastActionID, ActivePlayers: active, View: view,
		LegalActions: legal, Event: event, Result: result,
	}})
}

func (r *room) reject(c *ClientConn, id, code, message string) {
	r.send(c, protocol.ActionResponse{
		Type: "error", RoomID: r.id, ActionID: id, CurrentVersion: r.version, Code: code, Message: message,
	})
}

func (r *room) ack(c *ClientConn, id string, version int64) {
	r.send(c, protocol.ActionResponse{Type: "action.ack", RoomID: r.id, ActionID: id, CurrentVersion: version})
}

func (r *room) internalError(c *ClientConn, id string, err error) {
	r.logger.Error("room operation failed", zap.String("roomId", r.id), zap.Error(err))
	r.reject(c, id, "internal_error", "room operation failed")
}

func (r *room) handle(ctx context.Context, c *ClientConn, frame protocol.WSEnvelope) {
	if frame.RoomID != "" && frame.RoomID != r.id {
		r.reject(c, frame.ActionID, "invalid_room", "connection is bound to another room")
		return
	}
	if c.role != player {
		r.reject(c, frame.ActionID, "forbidden", "only players can send room commands")
		return
	}
	switch frame.Type {
	case "room.ready":
		var req struct {
			Ready *bool `json:"ready"`
		}
		if r.status != waiting || json.Unmarshal(frame.Payload, &req) != nil || req.Ready == nil {
			r.reject(c, "", "invalid_ready", "ready requires a boolean in a waiting room")
			return
		}
		r.seat(c.seatID).Ready = *req.Ready
		r.broadcastRoom()
	case "room.seat_config":
		r.configureSeat(c, frame.Payload)
	case "room.start":
		r.start(ctx, c)
	case "game.action":
		r.move(ctx, c, frame)
	case "game.resign":
		r.resign(ctx, c)
	default:
		r.reject(c, frame.ActionID, "unknown_message", "unsupported message type")
	}
}

func (r *room) configureSeat(c *ClientConn, payload json.RawMessage) {
	if r.status != waiting || c.user.ID != r.control.HostID {
		r.reject(c, "", "forbidden", "only the host can configure seats before the game starts")
		return
	}
	var req struct {
		SeatID   engine.SeatID `json:"seatId"`
		Type     string        `json:"type"`
		BotLevel int           `json:"botLevel"`
	}
	if json.Unmarshal(payload, &req) != nil || (req.Type != human && req.Type != bot) ||
		(req.Type == bot && (req.BotLevel < 1 || req.BotLevel > 10)) {
		r.reject(c, "", "invalid_seat", "invalid seat configuration")
		return
	}
	s := r.seat(req.SeatID)
	if s == nil || (s.UserID != "" && req.Type == bot) {
		r.reject(c, "", "invalid_seat", "bot requires an unoccupied seat")
		return
	}
	s.Type, s.BotLevel = req.Type, 0
	if s.Type == bot {
		s.BotLevel = req.BotLevel
		s.Nickname = "Bot"
	} else if s.UserID == "" {
		s.Nickname = ""
	}
	r.broadcastRoom()
}

func (r *room) start(ctx context.Context, c *ClientConn) {
	if r.status != waiting || c.user.ID != r.control.HostID {
		r.reject(c, "", "forbidden", "only the host can start a waiting room")
		return
	}
	seats := make([]engine.SeatID, 0, len(r.seats))
	for _, s := range r.seats {
		if s.UserID != "" || s.Type == bot {
			seats = append(seats, s.SeatID)
		}
	}
	if len(seats) < r.rules.MinPlayers() || len(seats) > r.rules.MaxPlayers() {
		r.reject(c, "", "not_enough_players", "not enough occupied seats")
		return
	}
	seed := make([]byte, 32)
	if _, err := rand.Read(seed); err != nil {
		r.internalError(c, "", err)
		return
	}
	next, err := r.rules.Init(r.config, seats, seed)
	if err != nil {
		r.reject(c, "", "invalid_config", "cannot initialize game")
		return
	}
	snapshot, err := r.rules.MarshalState(next)
	if err != nil {
		r.internalError(c, "", err)
		return
	}
	players, control, err := r.persistence()
	if err != nil {
		r.internalError(c, "", err)
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err = r.db.CreateMatch(ctx, store.MatchRecord{
		ID: r.id, GameID: r.rules.ID(), ConfigJSON: r.config, Seed: seed, PlayersJSON: players,
		ControlJSON: control, Version: 1, Status: playing, CreatedAt: r.createdAt,
	}, snapshot); err != nil {
		r.internalError(c, "", err)
		return
	}
	r.state, r.version, r.status = next, 1, playing
	r.broadcastRoom()
	r.eachClient(r.sendGame)
}

func actionKey(seatID engine.SeatID, actionID string) string {
	return string(seatID) + ":" + actionID
}

func (r *room) move(ctx context.Context, c *ClientConn, frame protocol.WSEnvelope) {
	id := frame.ActionID
	if id == "" || len(id) > 128 || strings.HasPrefix(id, "server:") || frame.ExpectedVersion == nil {
		r.reject(c, id, "invalid_action", "actionId and expectedVersion are required")
		return
	}
	if version, ok := r.seenAction[actionKey(c.seatID, id)]; ok {
		r.ack(c, id, version)
		return
	}
	if *frame.ExpectedVersion != r.version {
		r.reject(c, id, "version_conflict", "game state has advanced")
		if r.state != nil && r.current(c) {
			r.sendGame(c)
		}
		return
	}
	if r.status != playing || r.control.Paused {
		r.reject(c, id, "not_playing", "game is not accepting moves")
		return
	}
	next, event, err := r.rules.Apply(r.state, c.seatID, frame.Payload)
	if err != nil {
		r.reject(c, id, "illegal_action", "illegal game action")
		return
	}
	record := store.EventRecord{SeatID: string(c.seatID), ActionID: id, ActionJSON: frame.Payload, EventJSON: event}
	r.commit(ctx, c, next, r.rules.CheckResult(next), record)
}

func (r *room) resign(ctx context.Context, c *ClientConn) {
	if r.status != playing {
		r.reject(c, "", "not_playing", "game has not started or already ended")
		return
	}
	result := &engine.GameResult{Finished: true, Reason: "resign"}
	for _, s := range r.seats {
		if s.SeatID != c.seatID && (s.UserID != "" || s.Type == bot) {
			result.Winners = append(result.Winners, s.SeatID)
		}
	}
	event, err := json.Marshal(map[string]string{"type": "resign", "seatId": string(c.seatID)})
	if err != nil {
		r.internalError(c, "", err)
		return
	}
	record := store.EventRecord{
		SeatID: string(c.seatID), ActionID: "server:resign", ActionJSON: event, EventJSON: event,
	}
	r.commit(ctx, c, r.state, result, record)
}

func (r *room) persistence() (players, control json.RawMessage, err error) {
	players, err = json.Marshal(r.seats)
	if err != nil {
		return nil, nil, err
	}
	control, err = json.Marshal(r.control)
	return players, control, err
}

func (r *room) commit(ctx context.Context, c *ClientConn, next engine.GameState, result *engine.GameResult, event store.EventRecord) {
	players, control, err := r.persistence()
	if err != nil {
		r.internalError(c, event.ActionID, err)
		return
	}
	event.Version = r.version + 1
	tr := store.TransitionRecord{
		MatchID: r.id, Version: event.Version, Status: playing, PlayersJSON: players,
		ControlJSON: control, Event: &event,
	}
	if result != nil && result.Finished {
		tr.Status = finished
		now := time.Now().UnixMilli()
		tr.FinishedAt = &now
		tr.ResultJSON, err = json.Marshal(result)
		if err != nil {
			r.internalError(c, event.ActionID, err)
			return
		}
	}
	if (event.Version-1)%10 == 0 || tr.Status == finished {
		tr.SnapshotJSON, err = r.rules.MarshalState(next)
		if err != nil {
			r.internalError(c, event.ActionID, err)
			return
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err = r.db.CommitTransition(ctx, tr); err != nil {
		r.internalError(c, event.ActionID, err)
		return
	}
	r.state, r.version, r.status, r.result = next, event.Version, tr.Status, result
	r.lastActionID, r.event = event.ActionID, event.EventJSON
	r.seenAction[actionKey(c.seatID, event.ActionID)] = event.Version
	if event.ActionID != "server:resign" {
		r.ack(c, event.ActionID, event.Version)
	}
	if r.status == finished {
		r.broadcastRoom()
	}
	r.eachClient(r.sendGame)
}
