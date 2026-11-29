package room

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"go.uber.org/zap"

	"github.com/nerdneilsfield/boardgame-hub/internal/clock"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine/chess"
	"github.com/nerdneilsfield/boardgame-hub/internal/protocol"
	"github.com/nerdneilsfield/boardgame-hub/internal/store"
)

type testClient struct {
	t  *testing.T
	ws *websocket.Conn
}

func (c testClient) send(frame any) {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(c.t.Context(), 3*time.Second)
	defer cancel()
	if err := wsjson.Write(ctx, c.ws, frame); err != nil {
		c.t.Fatal(err)
	}
}

func (c testClient) read(kind string) protocol.WSEnvelope {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(c.t.Context(), 3*time.Second)
	defer cancel()
	for {
		var frame protocol.WSEnvelope
		if err := wsjson.Read(ctx, c.ws, &frame); err != nil {
			c.t.Fatalf("reading %s: %v", kind, err)
		}
		if frame.Type == kind {
			return frame
		}
		if frame.Type == "error" {
			c.t.Fatalf("reading %s: %s (%s)", kind, frame.Message, frame.Code)
		}
	}
}

func (c testClient) game(version int64) protocol.GameState {
	c.t.Helper()
	var game protocol.GameState
	if err := json.Unmarshal(c.read("game.state").Payload, &game); err != nil || game.Version != version {
		c.t.Fatalf("game version %d, want %d (%v)", game.Version, version, err)
	}
	return game
}

func (c testClient) join(server, roomID, token, role string) testClient {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(c.t.Context(), 3*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server, "http"), nil)
	if err != nil {
		c.t.Fatal(err)
	}
	c.t.Cleanup(func() { _ = ws.CloseNow() })
	client := testClient{c.t, ws}
	client.send(protocol.WSEnvelope{Type: "room.join", RoomID: roomID, Token: token, Role: role})
	return client
}

func action(id string, version int64, uci string) protocol.WSEnvelope {
	data, _ := json.Marshal(map[string]string{"uci": uci})
	return protocol.WSEnvelope{Type: "game.action", ActionID: id, ExpectedVersion: &version, Payload: data}
}

func TestWebSocketMatch(t *testing.T) {
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "matches.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var registry engine.Registry
	registry.Register(chess.New())
	manager := NewManager(t.Context(), db, &registry, zap.NewNop())
	defer manager.Close()
	server := httptest.NewServer(http.HandlerFunc(manager.ServeWS))
	defer server.Close()

	white, err := db.CreateGuest(t.Context(), "white")
	if err != nil {
		t.Fatal(err)
	}
	black, err := db.CreateGuest(t.Context(), "black")
	if err != nil {
		t.Fatal(err)
	}
	room, err := manager.Create(white.User, protocol.CreateRoomRequest{GameID: "chess"})
	if err != nil {
		t.Fatal(err)
	}
	client := testClient{t: t}
	w := client.join(server.URL, room.ID, white.Token, "player")
	w.read("room.state")
	b := client.join(server.URL, room.ID, black.Token, "player")
	b.read("room.state")
	s := client.join(server.URL, room.ID, white.Token, "spectator")
	s.read("room.state")
	w.send(protocol.WSEnvelope{Type: "room.start"})
	w.game(1)
	b.game(1)
	if view := s.game(1); string(view.LegalActions) != "[]" || view.Result.Finished {
		t.Fatalf("unexpected spectator state: %+v", view)
	}

	s.send(action("spectator", 1, "f2f3"))
	if frame := s.read("error"); frame.Code != "forbidden" {
		t.Fatalf("spectator response: %+v", frame)
	}
	w.send(action("white-1", 1, "f2f3"))
	expectAck(t, w, "white-1", 2)
	w.game(2)
	b.game(2)
	s.game(2)
	w.send(action("white-1", 1, "f2f3"))
	expectAck(t, w, "white-1", 2)
	b.send(action("stale", 1, "e7e5"))
	if frame := b.read("error"); frame.Code != "version_conflict" || frame.ActionID != "stale" ||
		frame.CurrentVersion == nil || *frame.CurrentVersion != 2 {
		t.Fatalf("conflict response: %+v", frame)
	}
	b.game(2)

	// Keep a handle to one generation so delayed commands can be injected
	// after the real replacement socket receives its snapshot.
	actor := manager.lookup(room.ID)
	stale := &ClientConn{user: black.User, role: player, send: make(chan any, 32)}
	if !actor.submit(t.Context(), roomCommand{kind: "join", conn: stale}) {
		t.Fatal("room stopped")
	}
	replacement := client.join(server.URL, room.ID, black.Token, "player")
	replacement.read("room.state")
	replacement.game(2)
	if !actor.submit(t.Context(), roomCommand{kind: "frame", conn: stale, frame: action("stale-connection", 2, "e7e5")}) ||
		!actor.submit(t.Context(), roomCommand{kind: "leave", conn: stale}) {
		t.Fatal("room stopped")
	}
	if summary, ok := manager.Get(t.Context(), room.ID); !ok || summary.Status != playing {
		t.Fatalf("room lost after replacement: %+v", summary)
	}
	closedCtx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	_, _, closeErr := b.ws.Read(closedCtx)
	if websocket.CloseStatus(closeErr) != 4001 {
		t.Fatalf("replaced connection: %v", closeErr)
	}
	replacement.send(action("black-1", 2, "e7e5"))
	expectAck(t, replacement, "black-1", 3)
	w.game(3)
	replacement.game(3)
	s.game(3)
	w.send(action("white-2", 3, "g2g4"))
	expectAck(t, w, "white-2", 4)
	w.game(4)
	replacement.game(4)
	s.game(4)
	replacement.send(action("black-2", 4, "d8h4"))
	expectAck(t, replacement, "black-2", 5)
	for _, c := range []testClient{w, replacement, s} {
		result := c.game(5).Result
		if !result.Finished || result.Reason != "checkmate" || len(result.Winners) != 1 || result.Winners[0] != "s1" {
			t.Fatalf("unexpected result: %+v", result)
		}
	}
}

func expectAck(t *testing.T, client testClient, id string, version int64) {
	t.Helper()
	frame := client.read("action.ack")
	if frame.ActionID != id || frame.CurrentVersion == nil || *frame.CurrentVersion != version {
		t.Fatalf("ACK = %+v, want %s version %d", frame, id, version)
	}
}

func TestRestartKeepsActionsBeforeAndAfterSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "matches.db")
	var registry engine.Registry
	registry.Register(chess.New())
	startServer := func() (*store.Store, *Manager, *httptest.Server) {
		t.Helper()
		db, err := store.Open(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		manager := NewManager(t.Context(), db, &registry, zap.NewNop())
		t.Cleanup(manager.Close)
		if err = manager.RestoreActive(t.Context()); err != nil {
			t.Fatal(err)
		}
		server := httptest.NewServer(http.HandlerFunc(manager.ServeWS))
		t.Cleanup(server.Close)
		return db, manager, server
	}

	db, manager, server := startServer()
	white, err := db.CreateGuest(t.Context(), "white")
	if err != nil {
		t.Fatal(err)
	}
	black, err := db.CreateGuest(t.Context(), "black")
	if err != nil {
		t.Fatal(err)
	}
	created, err := manager.Create(white.User, protocol.CreateRoomRequest{GameID: "chess"})
	if err != nil {
		t.Fatal(err)
	}
	client := testClient{t: t}
	w := client.join(server.URL, created.ID, white.Token, "player")
	w.read("room.state")
	b := client.join(server.URL, created.ID, black.Token, "player")
	b.read("room.state")
	w.send(protocol.WSEnvelope{Type: "room.start"})
	w.game(1)
	b.game(1)

	var last protocol.GameState
	line := strings.Fields("e2e4 e7e5 g1f3 b8c6 f1b5 a7a6 b5a4 g8f6 e1g1 f8e7 f1e1")
	for i, uci := range line {
		current := int64(i) + 1
		id := uci
		clientOnTurn := []testClient{w, b}[i%2]
		clientOnTurn.send(action(id, current, uci))
		expectAck(t, clientOnTurn, id, current+1)
		last = w.game(current + 1)
		b.game(current + 1)
	}
	active, err := db.LoadActiveMatches(t.Context())
	if err != nil || len(active) != 1 || active[0].SnapshotVersion != 11 {
		t.Fatalf("expected periodic snapshot at version 11, got %v (%v)", active, err)
	}
	_ = w.ws.CloseNow()
	_ = b.ws.CloseNow()
	server.Close()
	manager.Close()
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}

	db, _, server = startServer()
	w = client.join(server.URL, created.ID, white.Token, "player")
	var roster protocol.RoomState
	if err = json.Unmarshal(w.read("room.state").Payload, &roster); err != nil ||
		roster.HostID != white.ID || roster.MySeatID != "s0" || roster.Seats[1].Online {
		t.Fatalf("restored roster %+v (%v)", roster, err)
	}
	got := w.game(12)
	if string(got.View) != string(last.View) || string(got.Event) != string(last.Event) || got.LastActionID != last.LastActionID {
		t.Fatalf("restored state %+v, want %+v", got, last)
	}
	w.send(action("e2e4", 1, "e2e4"))
	expectAck(t, w, "e2e4", 2)
	w.send(action("f1e1", 11, "f1e1"))
	expectAck(t, w, "f1e1", 12)

	b = client.join(server.URL, created.ID, black.Token, "player")
	b.read("room.state")
	b.game(12)
	b.send(protocol.WSEnvelope{Type: "game.resign"})
	for _, c := range []testClient{w, b} {
		state := c.game(13)
		if !state.Result.Finished || state.Result.Reason != "resign" ||
			len(state.Result.Winners) != 1 || state.Result.Winners[0] != "s0" || len(state.ActivePlayers) != 0 {
			t.Fatalf("resignation result: %+v", state)
		}
	}
	replay, err := db.LoadReplay(t.Context(), created.ID)
	if err != nil || replay.Match.Status != finished || replay.Match.Version != 13 || len(replay.Events) != 12 {
		t.Fatalf("resignation not persisted: %+v (%v)", replay, err)
	}
}

func timedRequest(initialMs, incrementMs int64) protocol.CreateRoomRequest {
	tc, _ := json.Marshal(map[string]int64{"initialMs": initialMs, "incrementMs": incrementMs})
	return protocol.CreateRoomRequest{GameID: "chess", TimeControl: tc}
}

// startTimed creates a timed chess room, seats two players, starts the match
// and returns both clients plus the version-1 game state seen by white.
func startTimed(t *testing.T, db *store.Store, manager *Manager, server *httptest.Server, initialMs, incrementMs int64) (testClient, testClient, string, store.GuestAuth) {
	t.Helper()
	white, err := db.CreateGuest(t.Context(), "white")
	if err != nil {
		t.Fatal(err)
	}
	black, err := db.CreateGuest(t.Context(), "black")
	if err != nil {
		t.Fatal(err)
	}
	created, err := manager.Create(white.User, timedRequest(initialMs, incrementMs))
	if err != nil {
		t.Fatal(err)
	}
	client := testClient{t: t}
	w := client.join(server.URL, created.ID, white.Token, "player")
	w.read("room.state")
	b := client.join(server.URL, created.ID, black.Token, "player")
	b.read("room.state")
	w.send(protocol.WSEnvelope{Type: "room.start"})
	g := w.game(1)
	b.game(1)
	// s0 is on the clock from the start instant, so a few ms may already
	// have elapsed; s1 is inactive and must still hold the full budget.
	if !g.Clock.Enabled || g.Clock.RemainingMs["s0"] > initialMs || g.Clock.RemainingMs["s0"] < initialMs-1_000 ||
		g.Clock.RemainingMs["s1"] != initialMs {
		t.Fatalf("initial clock snapshot: %+v", g.Clock)
	}
	if len(g.Clock.ActivePlayers) != 1 || g.Clock.ActivePlayers[0] != "s0" {
		t.Fatalf("initial clock active players: %+v", g.Clock.ActivePlayers)
	}
	return w, b, created.ID, white
}

func TestClockSnapshotAlwaysPresent(t *testing.T) {
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "matches.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var registry engine.Registry
	registry.Register(chess.New())
	manager := NewManager(t.Context(), db, &registry, zap.NewNop())
	defer manager.Close()
	server := httptest.NewServer(http.HandlerFunc(manager.ServeWS))
	defer server.Close()

	// null timeControl and initialMs <= 0 both mean untimed, and the clock
	// snapshot is still emitted with enabled:false for the frontend.
	for _, tc := range []json.RawMessage{nil, json.RawMessage(`null`), json.RawMessage(`{"initialMs":0}`), json.RawMessage(`{"initialMs":-5}`)} {
		white, err := db.CreateGuest(t.Context(), "white")
		if err != nil {
			t.Fatal(err)
		}
		created, err := manager.Create(white.User, protocol.CreateRoomRequest{GameID: "chess", TimeControl: tc})
		if err != nil {
			t.Fatal(err)
		}
		client := testClient{t: t}
		w := client.join(server.URL, created.ID, white.Token, "player")
		_ = w.read("room.state")
		// Add a bot so the match can start with one human.
		w.send(protocol.WSEnvelope{Type: "room.seat_config", Payload: json.RawMessage(`{"seatId":"s1","type":"bot","botLevel":1}`)})
		w.send(protocol.WSEnvelope{Type: "room.start"})
		g := w.game(1)
		if g.Clock.Enabled {
			t.Fatalf("timeControl %s: clock enabled, want untimed", tc)
		}
		if g.Clock.RemainingMs == nil || len(g.Clock.ActivePlayers) != 1 || g.Clock.ServerNowMs == 0 {
			t.Fatalf("timeControl %s: incomplete untimed snapshot: %+v", tc, g.Clock)
		}
	}
}

func TestClockIncrementAndIllegalMoveNoIncrement(t *testing.T) {
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "matches.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var registry engine.Registry
	registry.Register(chess.New())
	manager := NewManager(t.Context(), db, &registry, zap.NewNop())
	defer manager.Close()
	server := httptest.NewServer(http.HandlerFunc(manager.ServeWS))
	defer server.Close()

	const initial, increment = 60_000, 5_000
	w, b, roomID, _ := startTimed(t, db, manager, server, initial, increment)

	// Illegal action: rejected, and the mover's remaining time must not grow.
	// A rejected action broadcasts no game.state, so freeze the clock with a
	// host pause to read the exact remaining time without further drift.
	w.send(action("illegal-1", 1, "e2e5"))
	if frame := w.read("error"); frame.Code != "illegal_action" {
		t.Fatalf("illegal action response: %+v", frame)
	}
	w.send(protocol.WSEnvelope{Type: "room.pause"})
	_ = w.read("room.state")
	illegal := w.game(1)
	if got := illegal.Clock.RemainingMs["s0"]; got > initial || got < initial-2_000 {
		t.Fatalf("illegal action changed remaining: %d, want within [%d, %d] (no increment)", got, initial-2_000, initial)
	}
	// Unpause so the rest of the test runs on a live clock. Black sees the
	// pause and resume snapshots too; drain both before moving on.
	w.send(protocol.WSEnvelope{Type: "room.resume"})
	_ = w.read("room.state")
	_ = b.game(1)
	_ = b.game(1)

	// Legal action: mover gains the increment, and the clock switches to black.
	w.send(action("white-1", 1, "e2e4"))
	expectAck(t, w, "white-1", 2)
	after := b.game(2)
	if got := after.Clock.RemainingMs["s0"]; got < initial+increment-2_000 || got > initial+increment {
		t.Fatalf("mover remaining after legal move: %d, want ~%d", got, initial+increment)
	}
	// Black is on the clock from the instant white moved, so a few ms may
	// already have been charged to s1 by the time this snapshot is rendered.
	if got := after.Clock.RemainingMs["s1"]; got > initial || got < initial-1_000 {
		t.Fatalf("opponent remaining: %d, want within [%d, %d]", got, initial-1_000, initial)
	}
	if len(after.Clock.ActivePlayers) != 1 || after.Clock.ActivePlayers[0] != "s1" {
		t.Fatalf("active players after white's move: %+v", after.Clock.ActivePlayers)
	}

	// Persisted clock JSON must reflect the increment.
	active, err := db.LoadActiveMatches(t.Context())
	if err != nil || len(active) != 1 || active[0].Match.ID != roomID {
		t.Fatalf("active matches: %+v (%v)", active, err)
	}
	var raw struct {
		RemainingMs map[string]int64 `json:"remainingMs"`
	}
	if err := json.Unmarshal(active[0].Match.ClockJSON, &raw); err != nil || raw.RemainingMs["s0"] != after.Clock.RemainingMs["s0"] {
		t.Fatalf("persisted clock mismatch: %s vs %+v (%v)", active[0].Match.ClockJSON, after.Clock.RemainingMs, err)
	}
}

func TestClockLateMoveTimesOutBeforeTicker(t *testing.T) {
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "matches.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var registry engine.Registry
	registry.Register(chess.New())
	manager := NewManager(t.Context(), db, &registry, zap.NewNop())
	defer manager.Close()
	server := httptest.NewServer(http.HandlerFunc(manager.ServeWS))
	defer server.Close()

	// 300ms budget: long enough for the room to settle, short enough that the
	// move arrives after expiry but we do not wait on the 200ms ticker.
	w, b, roomID, _ := startTimed(t, db, manager, server, 300, 0)
	time.Sleep(450 * time.Millisecond)

	// The move is sent immediately after expiry. Whether the ticker or this
	// frame settles first, the result must be a timeout loss for white with
	// no increment and no version bump from the move itself.
	w.send(action("late", 1, "e2e4"))
	for _, c := range []testClient{w, b} {
		state := c.game(2)
		if !state.Result.Finished || state.Result.Reason != "timeout" ||
			len(state.Result.Winners) != 1 || state.Result.Winners[0] != "s1" {
			t.Fatalf("timeout result: %+v", state.Result)
		}
		if state.Clock.RemainingMs["s0"] != 0 {
			t.Fatalf("timed-out seat remaining: %d, want 0", state.Clock.RemainingMs["s0"])
		}
		if state.Clock.RemainingMs["s1"] != 300 {
			t.Fatalf("winner remaining: %d, want 300 (untouched)", state.Clock.RemainingMs["s1"])
		}
	}
	replay, err := db.LoadReplay(t.Context(), roomID)
	if err != nil || replay.Match.Status != finished || replay.Match.Version != 2 || len(replay.Events) != 1 ||
		replay.Events[0].ActionID != "server:timeout" {
		t.Fatalf("timeout not persisted as server event: %+v (%v)", replay, err)
	}
}

func TestClockPauseResumeAndRestoreKeepsPause(t *testing.T) {
	path := filepath.Join(t.TempDir(), "matches.db")
	var registry engine.Registry
	registry.Register(chess.New())
	startServer := func() (*store.Store, *Manager, *httptest.Server) {
		t.Helper()
		db, err := store.Open(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		manager := NewManager(t.Context(), db, &registry, zap.NewNop())
		t.Cleanup(manager.Close)
		if err = manager.RestoreActive(t.Context()); err != nil {
			t.Fatal(err)
		}
		server := httptest.NewServer(http.HandlerFunc(manager.ServeWS))
		t.Cleanup(server.Close)
		return db, manager, server
	}

	db, manager, server := startServer()
	const initial = 10_000
	w, b, roomID, host := startTimed(t, db, manager, server, initial, 0)

	// Only the host may pause.
	b.send(protocol.WSEnvelope{Type: "room.pause"})
	if frame := b.read("error"); frame.Code != "forbidden" {
		t.Fatalf("non-host pause: %+v", frame)
	}
	w.send(protocol.WSEnvelope{Type: "room.pause"})
	paused := w.read("room.state")
	var roster protocol.RoomState
	if err := json.Unmarshal(paused.Payload, &roster); err != nil || !roster.Paused {
		t.Fatalf("room.state after pause: %+v (%v)", roster, err)
	}
	frozen := w.game(1)
	if !frozen.Clock.Paused {
		t.Fatal("game.state clock not paused")
	}
	b.game(1)

	// While paused the clock must not run; moves are rejected.
	time.Sleep(600 * time.Millisecond)
	w.send(action("while-paused", 1, "e2e4"))
	if frame := w.read("error"); frame.Code != "not_playing" {
		t.Fatalf("move while paused: %+v", frame)
	}
	w.send(protocol.WSEnvelope{Type: "room.pause"})
	stillPaused := w.game(1)
	if got, want := stillPaused.Clock.RemainingMs["s0"], frozen.Clock.RemainingMs["s0"]; got != want {
		t.Fatalf("clock moved while paused: %d, want %d", got, want)
	}
	before := stillPaused.Clock.RemainingMs["s0"]

	// Simulate downtime while paused: shut everything down, wait, restart.
	// The host's bearer token is still valid (the store keeps only its hash),
	// so the same player can rejoin and observe the restored clock.
	_ = w.ws.CloseNow()
	_ = b.ws.CloseNow()
	server.Close()
	manager.Close()
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(700 * time.Millisecond)

	db, _, server = startServer()
	active, err := db.LoadActiveMatches(t.Context())
	if err != nil || len(active) != 1 || active[0].Match.ID != roomID {
		t.Fatalf("active matches after restart: %+v (%v)", active, err)
	}
	var persisted struct {
		clock.Snapshot
		Config clock.Config `json:"config"`
	}
	if uerr := json.Unmarshal(active[0].Match.ClockJSON, &persisted); uerr != nil {
		t.Fatalf("clock json: %v (%s)", uerr, active[0].Match.ClockJSON)
	}
	if !persisted.Config.Enabled || persisted.Config.InitialMs != initial {
		t.Fatalf("restored config: %+v", persisted.Config)
	}
	if !persisted.Paused {
		t.Fatalf("restored clock not paused: %s", active[0].Match.ClockJSON)
	}
	if persisted.RemainingMs["s0"] != before {
		t.Fatalf("restored remaining %d, want %d (downtime must not be charged while paused)", persisted.RemainingMs["s0"], before)
	}
	var ctl struct {
		Paused bool `json:"paused"`
	}
	if uerr := json.Unmarshal(active[0].Match.ControlJSON, &ctl); uerr != nil || !ctl.Paused {
		t.Fatalf("restored control not paused: %s (%v)", active[0].Match.ControlJSON, uerr)
	}

	// The restored actor keeps the pause: the original host rejoins and sees
	// the same remaining time, and the clock stays frozen across a wait.
	client := testClient{t: t}
	w = client.join(server.URL, roomID, host.Token, "player")
	var restoredRoster protocol.RoomState
	if uerr := json.Unmarshal(w.read("room.state").Payload, &restoredRoster); uerr != nil || !restoredRoster.Paused {
		t.Fatalf("restored roster not paused: %+v (%v)", restoredRoster, uerr)
	}
	restoredGame := w.game(1)
	if !restoredGame.Clock.Paused || restoredGame.Clock.RemainingMs["s0"] != before {
		t.Fatalf("restored clock to client: %+v, want paused with s0=%d", restoredGame.Clock, before)
	}
	time.Sleep(500 * time.Millisecond)
	w.send(protocol.WSEnvelope{Type: "room.pause"})
	if got := w.game(1).Clock.RemainingMs["s0"]; got != before {
		t.Fatalf("restored clock moved while paused: %d, want %d", got, before)
	}

	// Resume: the clock runs again from now, and only post-resume time is charged.
	w.send(protocol.WSEnvelope{Type: "room.resume"})
	if uerr := json.Unmarshal(w.read("room.state").Payload, &restoredRoster); uerr != nil || restoredRoster.Paused {
		t.Fatalf("roster after resume: %+v (%v)", restoredRoster, uerr)
	}
	resumed := w.game(1)
	if resumed.Clock.Paused {
		t.Fatal("clock still paused after resume")
	}
	w.send(action("after-resume", 1, "e2e4"))
	expectAck(t, w, "after-resume", 2)
	moved := w.game(2)
	if got := moved.Clock.RemainingMs["s0"]; got >= before {
		t.Fatalf("clock did not run after resume: s0=%d, want < %d", got, before)
	}
	active, err = db.LoadActiveMatches(t.Context())
	if err != nil || len(active) != 1 {
		t.Fatalf("active matches after resume: %+v (%v)", active, err)
	}
	if err := json.Unmarshal(active[0].Match.ControlJSON, &ctl); err != nil || ctl.Paused {
		t.Fatalf("control still paused after resume: %s (%v)", active[0].Match.ControlJSON, err)
	}
}
