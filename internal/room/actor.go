package room

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/coder/websocket"
	"go.uber.org/zap"

	"github.com/nerdneilsfield/boardgame-hub/internal/bot"
	"github.com/nerdneilsfield/boardgame-hub/internal/clock"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
	"github.com/nerdneilsfield/boardgame-hub/internal/protocol"
	"github.com/nerdneilsfield/boardgame-hub/internal/store"
)

type roomControl struct {
	RoomCreatedAt int64           `json:"roomCreatedAt,omitempty"`
	StartedAt     int64           `json:"startedAt,omitempty"`
	RoomID        string          `json:"roomId,omitempty"`
	HostID        string          `json:"hostId"`
	TimeControl   json.RawMessage `json:"timeControl"`
	Paused        bool            `json:"paused"`
}

// clockTick is how often the actor checks for idle timeouts. It only bounds
// detection latency; deductions always use the actual monotonic now.
const clockTick = 200 * time.Millisecond

// Once started, only the actor accesses mutable room fields.
type room struct {
	id            string
	matchID       string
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
	clock         *clock.MatchClock
	scheduler     *bot.Scheduler
	bots          *bot.Registry
	botGen        uint64
	botCancels    map[engine.SeatID]context.CancelFunc
	hintCancels   map[engine.SeatID]context.CancelFunc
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
	seatID       engine.SeatID
	version      int64
	botGen       uint64
	action       json.RawMessage
	botErr       error
	hint         bot.HintResult
	hintCtx      context.Context
	userID       string
	errCh        chan error
	joined       chan struct{}
}

func (r *room) submit(ctx context.Context, cmd roomCommand) bool {
	select {
	case <-r.done:
		// A closing room's writer still needs its reader to complete the
		// WebSocket close handshake, even if the client sends a late frame.
		return cmd.kind == "frame"
	default:
	}
	if cmd.kind == "join" {
		cmd.joined = make(chan struct{})
	}
	select {
	case <-ctx.Done():
		return false
	case <-r.done:
		return cmd.kind == "frame"
	case r.commands <- cmd:
	}
	if cmd.joined == nil {
		return true
	}
	// A queued join may never run if a close is ahead of it. Start the
	// reader and writer only after the actor has handled the connection.
	select {
	case <-cmd.joined:
		return true
	case <-r.done:
		select {
		case <-cmd.joined:
			return true
		default:
			return false
		}
	}
}

func (r *room) run(ctx context.Context) {
	defer r.cancelBots()
	defer r.cancelHints()
	closedByHost := false
	defer func() {
		code, reason := websocket.StatusGoingAway, "room stopped"
		if closedByHost {
			code, reason = websocket.StatusCode(4002), "room closed"
		}
		r.eachClient(func(c *ClientConn) { c.close(code, reason) })
	}()
	ticker := time.NewTicker(clockTick)
	defer ticker.Stop()
	r.maybeTriggerBots(ctx)
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.settle(ctx, time.Now(), nil)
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
				close(cmd.joined)
			case "close":
				err := r.closeRoom(ctx, cmd.userID)
				cmd.errCh <- err
				if err == nil {
					closedByHost = true
					return
				}
			case "leave":
				r.detach(cmd.conn, websocket.StatusNormalClosure, "")
			case "bot_action":
				r.handleBotAction(ctx, cmd)
			case "hint_result":
				r.handleHintResult(cmd)
			case "frame":
				if r.current(cmd.conn) && r.handle(ctx, cmd.conn, cmd.frame) {
					closedByHost = true
					return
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
		SeatCount: len(r.seats), SpectatorCount: len(r.spectators), CreatedAt: r.createdAt, StartedAt: r.control.StartedAt,
	}
	for _, seat := range r.seats {
		if seat.Type == botSeat {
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
		r.bindSpectator(c)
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
		r.bindPlayer(c, assigned)
		r.downgradeSpectatorViews()
	}
	r.idleSince = time.Time{}
	r.broadcastRoom()
	if r.current(c) && r.state != nil {
		r.sendGame(c)
	}
}

func (r *room) bindSpectator(c *ClientConn) {
	if old := r.spectators[c.user.ID]; old != nil && old != c {
		old.close(4001, "replaced")
	}
	c.role, c.seatID, c.spectatorView = spectator, "", r.defaultSpectatorView()
	r.spectators[c.user.ID] = c
}

func (r *room) bindPlayer(c *ClientConn, seat *protocol.Seat) {
	if r.spectators[c.user.ID] == c {
		delete(r.spectators, c.user.ID)
	}
	if old := r.conns[seat.SeatID]; old != nil && old != c {
		r.cancelHint(seat.SeatID)
		old.close(4001, "replaced")
	}
	c.role, c.seatID, c.spectatorView = player, seat.SeatID, ""
	r.conns[seat.SeatID] = c
	seat.Online = true
}

func (r *room) allBots() bool {
	count := 0
	for _, s := range r.seats {
		if s.Type == botSeat {
			count++
		} else if s.UserID != "" {
			return false
		}
	}
	return count >= r.rules.MinPlayers()
}

func (r *room) defaultSpectatorView() string {
	switch r.rules.ID() {
	case "guandan":
		return "team0"
	case "doudizhu":
		return "landlord"
	case "texas_holdem":
		return "hidden"
	case "mahjong":
		// A Mahjong spectator must never see the other three hands, so the
		// four-way private view is the default until the table is all bots.
		return "hidden"
	}
	return ""
}

func (r *room) effectiveSpectatorView(c *ClientConn) string {
	if _, ok := r.rules.(engine.SpectatorProjector); c.role != spectator || !ok {
		return ""
	}
	if c.spectatorView == "" || (c.spectatorView == "all" && !r.allBots()) {
		return r.defaultSpectatorView()
	}
	return c.spectatorView
}

func (r *room) downgradeSpectatorViews() {
	if r.allBots() {
		return
	}
	for _, c := range r.spectators {
		if c.spectatorView == "all" {
			c.spectatorView = r.defaultSpectatorView()
		}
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
		r.cancelHint(c.seatID)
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
			CreatedAt: r.createdAt, StartedAt: r.control.StartedAt,
			ID: r.id, MatchID: r.matchID, GameID: r.rules.ID(), Status: r.status, HostID: r.control.HostID,
			Paused: r.control.Paused, MySeatID: c.seatID, MyRole: c.role, Seats: seats,
			SpectatorCount: count, SpectatorView: r.effectiveSpectatorView(c),
			MinPlayers: r.rules.MinPlayers(), MaxPlayers: r.rules.MaxPlayers(),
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
	var snap clock.Snapshot
	if r.clock != nil {
		snap = r.clock.Snapshot(time.Now())
	} else {
		snap = clock.Snapshot{Paused: r.control.Paused, ActivePlayers: active, RemainingMs: map[engine.SeatID]int64{}, ServerNowMs: time.Now().UnixMilli()}
	}
	var view json.RawMessage
	var err error
	if sp, ok := r.rules.(engine.SpectatorProjector); ok && c.role == spectator {
		view, err = sp.ProjectSpectator(r.state, r.effectiveSpectatorView(c))
	} else {
		view, err = r.rules.Project(r.state, c.seatID)
	}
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
		LegalActions: legal, Event: event, Clock: snap, Result: result,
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

// fail reports a persistence error: to the requesting client when there is
// one, otherwise (ticker-detected timeout) only to the log.
func (r *room) fail(c *ClientConn, id string, err error) {
	if c == nil {
		r.logger.Error("room operation failed", zap.String("roomId", r.id), zap.Error(err))
		return
	}
	r.internalError(c, id, err)
}

// handle reports whether the command closed the room.
func (r *room) handle(ctx context.Context, c *ClientConn, frame protocol.WSEnvelope) bool {
	if frame.RoomID != "" && frame.RoomID != r.id {
		r.reject(c, frame.ActionID, "invalid_room", "connection is bound to another room")
		return false
	}
	if c.role != player {
		switch frame.Type {
		case "room.seat_config", "room.start", "room.rematch", "room.pause", "room.resume", "room.close", "seat.claim", "seat.takeover", "spectator.view":
			// These commands check their own permissions.
		default:
			r.reject(c, frame.ActionID, "forbidden", "only players can send this room command")
			return false
		}
	}
	switch frame.Type {
	case "room.ready":
		var req struct {
			Ready *bool `json:"ready"`
		}
		if r.status != waiting || json.Unmarshal(frame.Payload, &req) != nil || req.Ready == nil {
			r.reject(c, "", "invalid_ready", "ready requires a boolean in a waiting room")
			return false
		}
		r.seat(c.seatID).Ready = *req.Ready
		r.broadcastRoom()
	case "room.seat_config":
		r.configureSeat(c, frame.Payload)
	case "room.start":
		r.start(ctx, c)
	case "room.rematch":
		r.rematch(ctx, c, frame.Payload)
	case "room.close":
		err := r.closeRoom(ctx, c.user.ID)
		switch {
		case errors.Is(err, ErrForbidden):
			r.reject(c, "", "forbidden", ErrForbidden.Error())
		case err != nil:
			r.internalError(c, "", err)
		default:
			return true
		}
	case "room.pause":
		r.setPaused(ctx, c, true)
	case "room.resume":
		r.setPaused(ctx, c, false)
	case "seat.takeover":
		r.takeover(ctx, c, frame.Payload)
	case "seat.claim":
		r.seatClaim(c, frame.Payload)
	case "spectator.view":
		r.setSpectatorView(c, frame.Payload)
	case "game.action":
		r.move(ctx, c, frame)
	case "game.resign":
		r.resign(ctx, c)
	case "game.hint":
		r.requestHint(ctx, c, frame)
	default:
		r.reject(c, frame.ActionID, "unknown_message", "unsupported message type")
	}
	return false
}

func (r *room) seatClaim(c *ClientConn, payload json.RawMessage) {
	if r.status != waiting {
		r.reject(c, "", "not_waiting", "seats can only be claimed in a waiting room")
		return
	}
	var req struct {
		SeatID *engine.SeatID `json:"seatId"`
	}
	if json.Unmarshal(payload, &req) != nil || req.SeatID == nil {
		r.reject(c, "", "invalid_seat", "invalid seat")
		return
	}
	if *req.SeatID == "" {
		if c.role == player {
			r.vacateSeat(c, r.seat(c.seatID))
			r.bindSpectator(c)
		}
		r.broadcastRoom()
		return
	}
	seat := r.seat(*req.SeatID)
	if seat == nil || seat.Type != human {
		r.reject(c, "", "invalid_seat", "only a human seat can be claimed")
		return
	}
	if seat.UserID != "" && seat.UserID != c.user.ID {
		r.reject(c, "", "seat_taken", "seat is occupied")
		return
	}
	if seat.UserID == "" {
		// A spectator may also have a reserved seat or a separate player connection.
		for i := range r.seats {
			if r.seats[i].UserID == c.user.ID {
				r.vacateSeat(c, &r.seats[i])
				break
			}
		}
		seat.UserID, seat.Nickname, seat.Ready = c.user.ID, c.user.Nickname, false
	}
	r.bindPlayer(c, seat)
	r.downgradeSpectatorViews()
	r.broadcastRoom()
}

func (r *room) vacateSeat(c *ClientConn, seat *protocol.Seat) {
	if old := r.conns[seat.SeatID]; old != nil && old != c {
		old.close(4001, "seat moved")
	}
	delete(r.conns, seat.SeatID)
	seat.UserID, seat.Nickname, seat.Online, seat.Ready = "", "", false, false
}

func (r *room) setSpectatorView(c *ClientConn, payload json.RawMessage) {
	if c.role != spectator {
		r.reject(c, "", "forbidden", "only spectators can change spectator view")
		return
	}
	var req struct {
		Mode string `json:"mode"`
	}
	sp, ok := r.rules.(engine.SpectatorProjector)
	if !ok || json.Unmarshal(payload, &req) != nil || req.Mode == "" {
		r.reject(c, "", "invalid_mode", "invalid spectator mode")
		return
	}
	if req.Mode == "all" && !r.allBots() {
		r.reject(c, "", "forbidden", "all-hands view is only available in all-bot matches")
		return
	}
	if r.state != nil {
		if _, err := sp.ProjectSpectator(r.state, req.Mode); err != nil {
			r.reject(c, "", "invalid_mode", "invalid spectator mode")
			return
		}
	} else {
		gameID := r.rules.ID()
		allowed := req.Mode == "hidden" || req.Mode == "all" || req.Mode == r.defaultSpectatorView() ||
			(gameID == "guandan" && req.Mode == "team1") || (gameID == "doudizhu" && req.Mode == "peasants")
		if !allowed {
			r.reject(c, "", "invalid_mode", "invalid spectator mode")
			return
		}
	}
	c.spectatorView = req.Mode
	r.broadcastRoom()
	if r.state != nil && r.current(c) {
		r.sendGame(c)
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
	if json.Unmarshal(payload, &req) != nil || (req.Type != human && req.Type != botSeat) ||
		(req.Type == botSeat && (req.BotLevel < 1 || req.BotLevel > 10)) {
		r.reject(c, "", "invalid_seat", "invalid seat configuration")
		return
	}
	s := r.seat(req.SeatID)
	if s == nil {
		r.reject(c, "", "invalid_seat", "seat does not exist")
		return
	}
	s.Type, s.BotLevel = req.Type, 0
	if s.Type == botSeat {
		if occupant := r.conns[s.SeatID]; occupant != nil {
			delete(r.conns, s.SeatID)
			r.bindSpectator(occupant)
		}
		s.UserID, s.Nickname, s.BotLevel = "", "Bot", req.BotLevel
		s.Online, s.Ready = false, false
	} else if s.UserID == "" {
		s.Nickname = ""
	}
	r.downgradeSpectatorViews()
	r.broadcastRoom()
}

func (r *room) start(ctx context.Context, c *ClientConn) {
	if r.status != waiting || c.user.ID != r.control.HostID {
		r.reject(c, "", "forbidden", "only the host can start a waiting room")
		return
	}
	seats := r.occupiedSeats()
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
	clk := clock.New(parseTimeControl(r.control.TimeControl), seats, next.ActivePlayers())
	clockJSON, err := clk.MarshalJSON()
	if err != nil {
		r.internalError(c, "", err)
		return
	}
	control := r.control
	control.RoomID, control.Paused = r.id, false
	control.RoomCreatedAt, control.StartedAt = r.createdAt, time.Now().UnixMilli()
	players, controlJSON, err := r.persistence(control)
	if err != nil {
		r.internalError(c, "", err)
		return
	}
	txCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	matchID := r.id
	if r.matchID != "" {
		matchID += "-" + rand.Text()[:6]
	}
	if err = r.db.CreateMatch(txCtx, store.MatchRecord{
		ID: matchID, GameID: r.rules.ID(), ConfigJSON: r.config, Seed: seed, PlayersJSON: players,
		ControlJSON: controlJSON, ClockJSON: clockJSON, Version: 1, Status: playing, CreatedAt: control.StartedAt,
	}, snapshot); err != nil {
		r.internalError(c, "", err)
		return
	}
	clk.Resume(time.Now())
	r.matchID, r.control = matchID, control
	r.state, r.version, r.status, r.clock = next, 1, playing, clk
	r.result, r.event, r.lastActionID = nil, nil, ""
	clear(r.seenAction)
	r.cancelBots()
	r.broadcastRoom()
	r.eachClient(r.sendGame)
	r.maybeTriggerBots(ctx)
}

func (r *room) occupiedSeats() []engine.SeatID {
	seats := make([]engine.SeatID, 0, len(r.seats))
	for _, s := range r.seats {
		if s.UserID != "" || s.Type == botSeat {
			seats = append(seats, s.SeatID)
		}
	}
	return seats
}

func (r *room) rematch(ctx context.Context, c *ClientConn, payload json.RawMessage) {
	if c.user.ID != r.control.HostID || (r.status != playing && r.status != finished && r.status != aborted) {
		r.reject(c, "", "forbidden", "only the host can rematch after the game starts")
		return
	}
	var req struct {
		AutoStart bool `json:"autoStart"`
	}
	if len(payload) != 0 && json.Unmarshal(payload, &req) != nil {
		r.reject(c, "", "invalid_rematch", "invalid rematch options")
		return
	}
	if req.AutoStart && len(r.occupiedSeats()) < r.rules.MinPlayers() {
		r.reject(c, "", "not_enough_players", "not enough occupied seats")
		return
	}
	if err := r.abortMatch(ctx); err != nil {
		r.internalError(c, "", err)
		return
	}
	r.status, r.control.Paused = waiting, false
	r.control.StartedAt = 0
	r.state, r.version, r.result, r.clock = nil, 0, nil, nil
	r.event, r.lastActionID, r.idleSince = nil, "", time.Time{}
	clear(r.seenAction)
	for i := range r.seats {
		r.seats[i].Ready = false
	}
	if req.AutoStart {
		r.start(ctx, c)
	} else {
		r.broadcastRoom()
	}
}

func (r *room) closeRoom(ctx context.Context, userID string) error {
	if userID != r.control.HostID {
		return ErrForbidden
	}
	return r.abortMatch(ctx)
}

func (r *room) abortMatch(ctx context.Context) error {
	r.cancelBots()
	r.cancelHints()
	if r.status != playing || r.matchID == "" {
		return nil
	}
	if r.clock != nil {
		r.clock.Tick(time.Now())
	}
	event := store.EventRecord{
		Version: r.version + 1, ActionID: "server:aborted",
		ActionJSON: json.RawMessage(`{"type":"aborted"}`), EventJSON: json.RawMessage(`{"type":"aborted"}`),
	}
	result := &engine.GameResult{Finished: true, Reason: aborted, Winners: []engine.SeatID{}}
	err := r.persistTransition(ctx, aborted, r.state, result, event, r.clock)
	if err != nil {
		r.maybeTriggerBots(ctx)
	}
	return err
}

// parseTimeControl converts the room's timeControl JSON into a clock.Config.
// null, malformed input, or initialMs <= 0 all mean untimed.
func parseTimeControl(raw json.RawMessage) clock.Config {
	var cfg clock.Config
	if len(raw) == 0 || json.Unmarshal(raw, &cfg) != nil {
		return clock.Config{}
	}
	cfg.Enabled = cfg.InitialMs > 0
	if !cfg.Enabled {
		cfg = clock.Config{}
	}
	if cfg.IncrementMs < 0 {
		cfg.IncrementMs = 0
	}
	return cfg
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
	r.playAction(ctx, c, c.seatID, id, frame.Payload)
}

func (r *room) playAction(ctx context.Context, c *ClientConn, seatID engine.SeatID, actionID string, action json.RawMessage) {
	now := time.Now()
	if r.settle(ctx, now, c) {
		return
	}
	next, event, err := r.rules.Apply(r.state, seatID, action)
	if err != nil {
		if c != nil {
			r.reject(c, actionID, "illegal_action", "illegal game action")
		} else {
			r.fail(nil, actionID, err)
		}
		return
	}
	nextClock, err := copyClock(r.clock, now)
	if err != nil {
		r.fail(c, actionID, err)
		return
	}
	if nextClock != nil {
		nextClock.OnMove(now, seatID, next.ActivePlayers())
	}
	record := store.EventRecord{SeatID: string(seatID), ActionID: actionID, ActionJSON: action, EventJSON: event}
	r.commit(ctx, c, next, r.rules.CheckResult(next), record, nextClock)
}

func (r *room) resign(ctx context.Context, c *ClientConn) {
	if r.status != playing {
		r.reject(c, "", "not_playing", "game has not started or already ended")
		return
	}
	if r.settle(ctx, time.Now(), c) {
		return
	}
	winners, meta := r.opponentsOf(c.seatID)
	result := &engine.GameResult{Finished: true, Reason: "resign", Winners: winners, Meta: meta}
	event, err := json.Marshal(map[string]string{"type": "resign", "seatId": string(c.seatID)})
	if err != nil {
		r.internalError(c, "", err)
		return
	}
	record := store.EventRecord{
		SeatID: string(c.seatID), ActionID: "server:resign", ActionJSON: event, EventJSON: event,
	}
	r.commit(ctx, c, r.state, result, record, r.clock)
}

// opponentsOf lists the occupied seats that win when loser resigns or times
// out. In four-seat team games (guandan, seats 0/2 vs 1/3) only the opposing
// team wins; the loser's partner is not credited. In other games every other
// occupied seat wins.
func (r *room) opponentsOf(loser engine.SeatID) ([]engine.SeatID, json.RawMessage) {
	if resolver, ok := r.rules.(engine.ResignResolver); ok && r.state != nil {
		if result := resolver.ResolveResign(r.state, loser); result != nil {
			return result.Winners, result.Meta
		}
	}
	loserIdx := 0
	if s := r.seat(loser); s != nil {
		loserIdx = s.Index
	}
	teamGame := r.rules.ID() == "guandan"
	winners := []engine.SeatID{}
	for _, s := range r.seats {
		if s.SeatID == loser || (s.UserID == "" && s.Type != botSeat) {
			continue
		}
		if teamGame && s.Index%2 == loserIdx%2 {
			continue
		}
		winners = append(winners, s.SeatID)
	}
	return winners, nil
}

func (r *room) persistence(control roomControl) (players, controlJSON json.RawMessage, err error) {
	players, err = json.Marshal(r.seats)
	if err != nil {
		return nil, nil, err
	}
	controlJSON, err = json.Marshal(control)
	return players, controlJSON, err
}

func (r *room) persistTransition(ctx context.Context, status string, next engine.GameState, result *engine.GameResult, event store.EventRecord, nextClock *clock.MatchClock) error {
	players, control, err := r.persistence(r.control)
	if err != nil {
		return err
	}
	var clockJSON json.RawMessage
	if nextClock != nil {
		if clockJSON, err = nextClock.MarshalJSON(); err != nil {
			return err
		}
	}
	tr := store.TransitionRecord{
		MatchID: r.matchID, Version: event.Version, Status: status, PlayersJSON: players,
		ControlJSON: control, ClockJSON: clockJSON, Event: &event,
	}
	if status != playing {
		now := time.Now().UnixMilli()
		tr.FinishedAt = &now
		tr.ResultJSON, err = json.Marshal(result)
		if err != nil {
			return err
		}
	}
	if (event.Version-1)%10 == 0 || status != playing {
		tr.SnapshotJSON, err = r.rules.MarshalState(next)
		if err != nil {
			return err
		}
	}
	txCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return r.db.CommitTransition(txCtx, tr)
}

func (r *room) commit(ctx context.Context, c *ClientConn, next engine.GameState, result *engine.GameResult, event store.EventRecord, nextClock *clock.MatchClock) {
	status := playing
	if result != nil && result.Finished {
		status = finished
	}
	event.Version = r.version + 1
	if err := r.persistTransition(ctx, status, next, result, event, nextClock); err != nil {
		r.fail(c, event.ActionID, err)
		return
	}
	r.cancelBots()
	r.cancelHints()
	if status == playing && nextClock != nil {
		// The next seat starts losing time when the move is committed.
		nextClock.Resume(time.Now())
	}
	r.state, r.version, r.status, r.result, r.clock = next, event.Version, status, result, nextClock
	r.lastActionID, r.event = event.ActionID, event.EventJSON
	// Server events (timeout, resign) record under the acting seat so a client
	// cannot re-submit the same action id. Human actions record under the
	// submitting connection's seat.
	keySeat := engine.SeatID(event.SeatID)
	if c != nil {
		keySeat = c.seatID
	}
	r.seenAction[actionKey(keySeat, event.ActionID)] = event.Version
	if c != nil && event.ActionID != "server:resign" && event.ActionID != "server:timeout" {
		r.ack(c, event.ActionID, event.Version)
	}
	if r.status == finished {
		r.broadcastRoom()
		// A timeout can finish a match after everyone disconnected; without a
		// connection leaving there is no detach to start the idle timer, so the
		// room would never be reaped. Arm it now if it is still unset.
		if len(r.conns) == 0 && len(r.spectators) == 0 && r.idleSince.IsZero() {
			r.idleSince = time.Now()
		}
	}
	r.eachClient(r.sendGame)
	r.maybeTriggerBots(ctx)
}

// settle charges the clock up to now and ends the match if an active seat ran
// out of time. It reports whether the match was finished, in which case the
// caller must stop handling the current command. c may be nil for ticker
// calls; it only decides who receives an error frame on persistence failure.
func (r *room) settle(ctx context.Context, now time.Time, c *ClientConn) bool {
	if r.status != playing || r.clock == nil || r.control.Paused {
		return false
	}
	seat, timedOut := r.clock.Tick(now)
	if !timedOut {
		return false
	}
	r.finishTimeout(ctx, c, seat)
	return true
}

// finishTimeout commits the resolved result and drained clock together.
func (r *room) finishTimeout(ctx context.Context, c *ClientConn, seat engine.SeatID) {
	winners, meta := r.opponentsOf(seat)
	result := &engine.GameResult{Finished: true, Reason: "timeout", Winners: winners, Meta: meta}
	event, err := json.Marshal(map[string]string{"type": "timeout", "seatId": string(seat)})
	if err != nil {
		r.internalError(c, "", err)
		return
	}
	record := store.EventRecord{
		SeatID: string(seat), ActionID: "server:timeout", ActionJSON: event, EventJSON: event,
	}
	r.commit(ctx, c, r.state, result, record, r.clock)
}

// setPaused handles room.pause and room.resume. Only the host may toggle the
// clock, and only while the match is playing.
func (r *room) setPaused(ctx context.Context, c *ClientConn, paused bool) {
	if r.status != playing {
		r.reject(c, "", "not_playing", "game has not started or already ended")
		return
	}
	if c.user.ID != r.control.HostID {
		r.reject(c, "", "forbidden", "only the host can pause or resume the game")
		return
	}
	if r.control.Paused == paused {
		r.broadcastRoom()
		if r.current(c) {
			r.sendGame(c)
		}
		return
	}
	now := time.Now()
	if paused && r.settle(ctx, now, c) {
		return
	}
	nextClock, err := copyClock(r.clock, now)
	if err != nil {
		r.internalError(c, "", err)
		return
	}
	if nextClock != nil {
		if paused {
			nextClock.Pause(now)
		} else {
			nextClock.Resume(now)
		}
	}
	control := r.control
	control.Paused = paused
	if err = r.persistControl(ctx, r.seats, control, nextClock); err != nil {
		r.internalError(c, "", err)
		return
	}
	r.cancelBots()
	r.cancelHints()
	if !paused && nextClock != nil {
		nextClock.Resume(time.Now())
	}
	r.control, r.clock = control, nextClock
	r.broadcastRoom()
	r.eachClient(r.sendGame)
	r.maybeTriggerBots(ctx)
}

// copyClock stages changes to the active seats, increment, and pause state
// so a failed transaction keeps the clock aligned with the committed board.
func copyClock(clk *clock.MatchClock, now time.Time) (*clock.MatchClock, error) {
	if clk == nil {
		return nil, nil
	}
	data, err := clk.MarshalJSON()
	if err != nil {
		return nil, err
	}
	return clock.Restore(data, now)
}

func (r *room) persistControl(ctx context.Context, seats []protocol.Seat, control roomControl, clk *clock.MatchClock) error {
	players, err := json.Marshal(seats)
	if err != nil {
		return err
	}
	controlJSON, err := json.Marshal(control)
	if err != nil {
		return err
	}
	var clockJSON json.RawMessage
	if clk != nil {
		if clockJSON, err = clk.MarshalJSON(); err != nil {
			return err
		}
	}
	txCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return r.db.CommitTransition(txCtx, store.TransitionRecord{
		MatchID: r.matchID, Version: r.version, Status: playing, PlayersJSON: players,
		ControlJSON: controlJSON, ClockJSON: clockJSON,
	})
}

func (r *room) takeover(ctx context.Context, c *ClientConn, payload json.RawMessage) {
	if r.status != playing {
		r.reject(c, "", "not_playing", "game has not started or already ended")
		return
	}
	if c.role != spectator || slices.ContainsFunc(r.seats, func(s protocol.Seat) bool { return s.UserID == c.user.ID }) {
		r.reject(c, "", "forbidden", "only a spectator without a seat can take over")
		return
	}
	var req struct {
		SeatID engine.SeatID `json:"seatId"`
	}
	if json.Unmarshal(payload, &req) != nil {
		r.reject(c, "", "invalid_seat", "invalid seat")
		return
	}
	i := slices.IndexFunc(r.seats, func(s protocol.Seat) bool { return s.SeatID == req.SeatID })
	if i < 0 || r.seats[i].Type != botSeat {
		r.reject(c, "", "invalid_seat", "only a bot seat can be taken over")
		return
	}
	if r.settle(ctx, time.Now(), c) {
		return
	}
	seats := slices.Clone(r.seats)
	seat := &seats[i]
	seat.Type, seat.UserID, seat.Nickname = human, c.user.ID, c.user.Nickname
	seat.Online, seat.BotLevel = true, 0
	if err := r.persistControl(ctx, seats, r.control, r.clock); err != nil {
		r.internalError(c, "", err)
		return
	}
	r.cancelBots()
	r.cancelHints()
	r.seats = seats
	r.bindPlayer(c, seat)
	r.downgradeSpectatorViews()
	r.broadcastRoom()
	r.eachClient(r.sendGame)
	r.maybeTriggerBots(ctx)
}

func (r *room) cancelBots() {
	for _, cancel := range r.botCancels {
		cancel()
	}
	clear(r.botCancels)
	r.botGen++
}

func (r *room) cancelHints() {
	for _, cancel := range r.hintCancels {
		cancel()
	}
	clear(r.hintCancels)
}

func (r *room) cancelHint(seat engine.SeatID) {
	if cancel := r.hintCancels[seat]; cancel != nil {
		cancel()
		delete(r.hintCancels, seat)
	}
}

func (r *room) requestHint(ctx context.Context, c *ClientConn, frame protocol.WSEnvelope) {
	if r.status != playing || r.control.Paused || r.state == nil {
		r.reject(c, frame.ActionID, "not_playing", "game is not accepting hints")
		return
	}
	if c.role != player || c.seatID == "" {
		r.reject(c, frame.ActionID, "forbidden", "only players can request hints")
		return
	}
	if !slices.Contains(r.state.ActivePlayers(), c.seatID) {
		r.reject(c, frame.ActionID, "not_your_turn", "only an active seat can request a hint")
		return
	}
	if frame.ExpectedVersion != nil && *frame.ExpectedVersion != r.version {
		r.reject(c, frame.ActionID, "version_conflict", "game state has advanced")
		return
	}
	now := time.Now()
	if r.settle(ctx, now, c) {
		return
	}
	view, err := r.rules.Project(r.state, c.seatID)
	if err != nil {
		r.internalError(c, frame.ActionID, err)
		return
	}
	legal, err := r.rules.LegalActions(r.state, c.seatID)
	if err != nil {
		r.internalError(c, frame.ActionID, err)
		return
	}
	req := bot.DecideRequest{
		GameID: r.rules.ID(), SeatID: c.seatID, View: view, LegalActions: legal, Level: 5,
	}
	if r.clock != nil {
		req.TimeLeftMs = r.clock.Snapshot(now).RemainingMs[c.seatID]
	}
	var b bot.Bot = bot.FallbackBot{}
	if r.bots != nil {
		b = r.bots.Lookup(req.GameID)
	}
	r.cancelHint(c.seatID)
	hintCtx, cancel := context.WithCancel(ctx)
	r.hintCancels[c.seatID] = cancel
	cmd := roomCommand{kind: "hint_result", conn: c, seatID: c.seatID, version: r.version, hintCtx: hintCtx, frame: frame}
	go r.analyzeHint(b, req, cmd)
}

func (r *room) analyzeHint(b bot.Bot, req bot.DecideRequest, cmd roomCommand) {
	budget, cancel := context.WithTimeout(cmd.hintCtx, 2500*time.Millisecond)
	defer cancel()
	if analyzer, ok := b.(bot.HintAnalyzer); ok {
		cmd.hint, cmd.botErr = analyzer.Analyze(budget, req, 3)
	} else {
		var line bot.HintLine
		line.Action, cmd.botErr = b.Decide(budget, req)
		// A chess fallback still needs coordinates for the board overlay.
		var move struct {
			UCI string `json:"uci"`
		}
		if json.Unmarshal(line.Action, &move) == nil {
			line.UCI = move.UCI
		}
		cmd.hint = bot.HintResult{Engine: b.Name(), Lines: []bot.HintLine{line}}
	}
	if err := budget.Err(); err != nil {
		cmd.botErr = err
	}
	r.submit(cmd.hintCtx, cmd)
}

func (r *room) handleHintResult(cmd roomCommand) {
	c := cmd.conn
	if cmd.hintCtx.Err() != nil || !r.current(c) || r.status != playing || r.control.Paused ||
		cmd.version != r.version || c.seatID != cmd.seatID {
		return
	}
	r.cancelHint(cmd.seatID)
	if cmd.botErr != nil || len(cmd.hint.Lines) == 0 {
		r.reject(c, cmd.frame.ActionID, "hint_unavailable", "no analysis is available for this position")
		return
	}
	r.send(c, protocol.StateFrame{Type: "game.hint", RoomID: r.id, Payload: protocol.GameHint{
		Version: cmd.version, Engine: cmd.hint.Engine, Depth: cmd.hint.Depth, Lines: cmd.hint.Lines,
	}})
}

func (r *room) maybeTriggerBots(ctx context.Context) {
	if r.status != playing || r.control.Paused || r.scheduler == nil || r.bots == nil || ctx.Err() != nil {
		return
	}
	now := time.Now()
	var times map[engine.SeatID]int64
	if r.clock != nil {
		times = r.clock.Snapshot(now).RemainingMs
	}
	for _, seatID := range r.state.ActivePlayers() {
		seat := r.seat(seatID)
		if seat == nil || seat.Type != botSeat || r.botCancels[seatID] != nil {
			continue
		}
		view, err := r.rules.Project(r.state, seatID)
		if err != nil {
			r.fail(nil, "", err)
			continue
		}
		legal, err := r.rules.LegalActions(r.state, seatID)
		if err != nil {
			r.fail(nil, "", err)
			continue
		}
		gameID := r.rules.ID()
		req := bot.DecideRequest{
			GameID: gameID, SeatID: seatID, View: view, LegalActions: legal,
			TimeLeftMs: times[seatID], Level: seat.BotLevel,
		}
		botCtx, cancel := context.WithCancel(ctx)
		r.botCancels[seatID] = cancel
		cmd := roomCommand{kind: "bot_action", seatID: seatID, version: r.version, botGen: r.botGen}
		go r.decideBot(botCtx, r.bots.Lookup(gameID), req, cmd)
	}
}

func (r *room) decideBot(ctx context.Context, b bot.Bot, req bot.DecideRequest, cmd roomCommand) {
	cmd.action, cmd.botErr = r.scheduler.Decide(ctx, b, req, nil)
	if ctx.Err() == nil && !errors.Is(cmd.botErr, context.Canceled) {
		r.submit(ctx, cmd)
	}
}

func (r *room) handleBotAction(ctx context.Context, cmd roomCommand) {
	if r.status != playing || r.control.Paused || cmd.botGen != r.botGen || cmd.version != r.version {
		return
	}
	seat := r.seat(cmd.seatID)
	cancel := r.botCancels[cmd.seatID]
	if seat == nil || seat.Type != botSeat || cancel == nil || !slices.Contains(r.state.ActivePlayers(), cmd.seatID) {
		return
	}
	cancel()
	delete(r.botCancels, cmd.seatID)
	if cmd.botErr != nil {
		r.fail(nil, "", cmd.botErr)
		return
	}
	r.playAction(ctx, nil, cmd.seatID, "bot:"+rand.Text(), cmd.action)
}
