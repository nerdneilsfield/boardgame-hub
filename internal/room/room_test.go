package room

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"go.uber.org/zap"

	"github.com/nerdneilsfield/boardgame-hub/internal/bot"
	"github.com/nerdneilsfield/boardgame-hub/internal/bot/guandan_ai"
	"github.com/nerdneilsfield/boardgame-hub/internal/bot/mahjong_ai"
	"github.com/nerdneilsfield/boardgame-hub/internal/clock"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine/chess"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine/doudizhu"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine/guandan"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine/mahjong"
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

func (c testClient) command(kind, payload string) {
	c.t.Helper()
	c.send(protocol.WSEnvelope{Type: kind, Payload: json.RawMessage(payload)})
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

func (c testClient) expectRoomClosed() {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(c.t.Context(), 3*time.Second)
	defer cancel()
	for {
		_, _, err := c.ws.Read(ctx)
		if err == nil {
			continue
		}
		var closed websocket.CloseError
		if !errors.As(err, &closed) || closed.Code != 4002 || closed.Reason != "room closed" {
			c.t.Fatalf("expected close 4002 room closed, got %v", err)
		}
		return
	}
}

func TestHostClosesWaitingRoomOverWebSocket(t *testing.T) {
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "matches.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var registry engine.Registry
	registry.Register(chess.New())
	manager := NewManager(t.Context(), db, &registry, zap.NewNop(), nil, nil)
	defer manager.Close()
	server := httptest.NewServer(http.HandlerFunc(manager.ServeWS))
	defer server.Close()

	host, err := db.CreateGuest(t.Context(), "host")
	if err != nil {
		t.Fatal(err)
	}
	guest, err := db.CreateGuest(t.Context(), "guest")
	if err != nil {
		t.Fatal(err)
	}
	created, err := manager.Create(host.User, protocol.CreateRoomRequest{GameID: "chess"})
	if err != nil {
		t.Fatal(err)
	}
	hostConn := (testClient{t: t}).join(server.URL, created.ID, host.Token, spectator)
	hostConn.roomState()
	guestConn := (testClient{t: t}).join(server.URL, created.ID, guest.Token, player)
	guestConn.roomState()

	if err := manager.CloseRoom(t.Context(), created.ID, guest.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-host manager close: %v", err)
	}
	guestConn.command("room.close", "")
	if frame := guestConn.read("error"); frame.Code != "forbidden" {
		t.Fatalf("non-host websocket close: %+v", frame)
	}
	if rooms := manager.List(t.Context()); len(rooms) != 1 || rooms[0].Status != waiting {
		t.Fatalf("denied close changed waiting room: %+v", rooms)
	}

	hostConn.command("room.close", "")
	hostConn.expectRoomClosed()
	guestConn.expectRoomClosed()
	if rooms := manager.List(t.Context()); len(rooms) != 0 {
		t.Fatalf("closed waiting room still listed: %+v", rooms)
	}
}

func TestClosePlayingCardRoomAbortsMatch(t *testing.T) {
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "matches.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var registry engine.Registry
	registry.Register(doudizhu.New())
	decisions := make(gatedBot)
	var bots bot.Registry
	bots.Register("doudizhu", decisions)
	manager := NewManager(t.Context(), db, &registry, zap.NewNop(), bot.NewScheduler(0, 5*time.Second), &bots)
	defer manager.Close()
	server := httptest.NewServer(http.HandlerFunc(manager.ServeWS))
	defer server.Close()

	client, id, host := startAllBots(t, db, manager, server, protocol.CreateRoomRequest{
		GameID: "doudizhu", Config: json.RawMessage(`{"firstBidMode":"seat0"}`),
	}, "")
	client.game(1)
	pending := expectDecision(t, decisions, "s0")
	if err := manager.CloseRoom(t.Context(), id, host.ID); err != nil {
		t.Fatal(err)
	}
	if manager.lookup(id) != nil || len(manager.List(t.Context())) != 0 {
		t.Fatal("CloseRoom returned before removing the room")
	}
	expectCanceled(t, pending)
	client.expectRoomClosed()
	assertAbortedReplay(t, db, id, 2)

	manager.Close()
	restored := NewManager(t.Context(), db, &registry, zap.NewNop(), nil, nil)
	defer restored.Close()
	if err := restored.RestoreActive(t.Context()); err != nil {
		t.Fatal(err)
	}
	if rooms := restored.List(t.Context()); len(rooms) != 0 {
		t.Fatalf("closed match restored a room: %+v", rooms)
	}
}

func assertAbortedReplay(t *testing.T, db *store.Store, id string, version int64) {
	t.Helper()
	replay, err := db.LoadReplay(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	match := replay.Match
	if match.Status != aborted || match.FinishedAt == nil || match.Version != version {
		t.Fatalf("aborted match metadata: %+v", match)
	}
	var result engine.GameResult
	if err := json.Unmarshal(match.ResultJSON, &result); err != nil || !result.Finished || result.Reason != aborted ||
		result.Winners == nil || len(result.Winners) != 0 {
		t.Fatalf("aborted game result: %s (%v)", match.ResultJSON, err)
	}
	if len(replay.Events) == 0 || replay.Events[len(replay.Events)-1].ActionID != "server:aborted" ||
		replay.Events[len(replay.Events)-1].Version != version {
		t.Fatalf("missing terminal replay event at version %d: %+v", version, replay.Events)
	}
}

func TestHostRematchesWhilePlaying(t *testing.T) {
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "matches.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var registry engine.Registry
	registry.Register(doudizhu.New())
	manager := NewManager(t.Context(), db, &registry, zap.NewNop(), nil, nil)
	defer manager.Close()
	server := httptest.NewServer(http.HandlerFunc(manager.ServeWS))
	defer server.Close()

	client, first, _ := startAllBots(t, db, manager, server, protocol.CreateRoomRequest{GameID: "doudizhu"}, "")
	client.game(1)
	client.command("room.rematch", `{"autoStart":false}`)
	if roster := client.roomState(); roster.Status != waiting || roster.ID != first {
		t.Fatalf("expected the same room to return to waiting: %+v", roster)
	}
	assertAbortedReplay(t, db, first, 2)
	client.command("room.start", "")
	second := client.roomState().MatchID
	client.game(1)

	client.command("room.rematch", `{"autoStart":true}`)
	roster := client.roomState()
	if roster.Status != playing || roster.ID != first || second == "" || second == first || roster.MatchID == "" || roster.MatchID == second {
		t.Fatalf("expected another match in the same room, previous %q: %+v", second, roster)
	}
	client.game(1)
	assertAbortedReplay(t, db, second, 2)
	active, err := db.LoadActiveMatches(t.Context())
	if err != nil || len(active) != 1 || active[0].Match.ID != roster.MatchID {
		t.Fatalf("active matches after rematch: %+v (%v)", active, err)
	}
}

func TestWebSocketMatch(t *testing.T) {
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "matches.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var registry engine.Registry
	registry.Register(chess.New())
	manager := NewManager(t.Context(), db, &registry, zap.NewNop(), nil, nil)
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
		manager := NewManager(t.Context(), db, &registry, zap.NewNop(), nil, nil)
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
	manager := NewManager(t.Context(), db, &registry, zap.NewNop(), nil, nil)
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
	manager := NewManager(t.Context(), db, &registry, zap.NewNop(), nil, nil)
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
	manager := NewManager(t.Context(), db, &registry, zap.NewNop(), nil, nil)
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
		manager := NewManager(t.Context(), db, &registry, zap.NewNop(), nil, nil)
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
	// A local WS round trip can be shorter than the clock's millisecond unit.
	time.Sleep(15 * time.Millisecond)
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

type gatedDecision struct {
	ctx  context.Context
	req  bot.DecideRequest
	move chan string
}

type gatedBot chan gatedDecision

func (gatedBot) Name() string { return "gated test bot" }

func (b gatedBot) Decide(ctx context.Context, req bot.DecideRequest) (json.RawMessage, error) {
	d := gatedDecision{ctx: ctx, req: req, move: make(chan string, 1)}
	select {
	case b <- d:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	select {
	case uci := <-d.move:
		return json.Marshal(map[string]string{"uci": uci})
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func expectDecision(t *testing.T, decisions gatedBot, seat engine.SeatID) gatedDecision {
	t.Helper()
	select {
	case d := <-decisions:
		if d.req.SeatID != seat {
			t.Fatalf("bot thinking for %s, want %s", d.req.SeatID, seat)
		}
		return d
	case <-time.After(3 * time.Second):
		t.Fatalf("no bot decision started for %s", seat)
		return gatedDecision{}
	}
}

func expectCanceled(t *testing.T, d gatedDecision) {
	t.Helper()
	select {
	case <-d.ctx.Done():
	case <-time.After(3 * time.Second):
		t.Fatalf("decision for %s was not canceled", d.req.SeatID)
	}
}

func (c testClient) roomState() protocol.RoomState {
	c.t.Helper()
	var state protocol.RoomState
	if err := json.Unmarshal(c.read("room.state").Payload, &state); err != nil {
		c.t.Fatal(err)
	}
	return state
}

func TestRematchKeepsReplaysAndRestoresUnderRoomID(t *testing.T) {
	for _, tc := range []struct {
		name, payload string
		autoStart     bool
	}{
		{name: "manual"}, {name: "auto", payload: `{"autoStart":true}`, autoStart: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "rematch.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = db.Close() })
			var rules engine.Registry
			rules.Register(chess.New())
			startServer := func() (*Manager, *httptest.Server) {
				t.Helper()
				m := NewManager(t.Context(), db, &rules, zap.NewNop(), nil, nil)
				t.Cleanup(m.Close)
				if restoreErr := m.RestoreActive(t.Context()); restoreErr != nil {
					t.Fatal(restoreErr)
				}
				server := httptest.NewServer(http.HandlerFunc(m.ServeWS))
				t.Cleanup(server.Close)
				return m, server
			}
			m, server := startServer()
			host, err := db.CreateGuest(t.Context(), "host")
			if err != nil {
				t.Fatal(err)
			}
			guest, err := db.CreateGuest(t.Context(), "guest")
			if err != nil {
				t.Fatal(err)
			}
			created, err := m.Create(host.User, protocol.CreateRoomRequest{GameID: "chess"})
			if err != nil {
				t.Fatal(err)
			}
			client := testClient{t: t}
			white := client.join(server.URL, created.ID, host.Token, player)
			white.roomState()
			black := client.join(server.URL, created.ID, guest.Token, player)
			black.roomState()
			white.roomState()
			white.command("room.ready", `{"ready":true}`)
			white.roomState()
			white.command("room.start", "")
			if roster := white.roomState(); roster.CreatedAt != created.CreatedAt || roster.StartedAt < created.CreatedAt || roster.MatchID != created.ID || !roster.Seats[0].Ready {
				t.Fatalf("first match: %+v", roster)
			}
			white.game(1)
			white.send(action("first-move", 1, "e2e4"))
			expectAck(t, white, "first-move", 2)
			white.game(2)
			white.command("game.resign", "")
			if game := white.game(3); game.Result.Reason != "resign" {
				t.Fatalf("first result: %+v", game.Result)
			}
			black.command("room.rematch", tc.payload)
			if frame := black.read("error"); frame.Code != "forbidden" {
				t.Fatalf("non-host rematch: %+v", frame)
			}

			owner := white
			if tc.autoStart {
				owner = client.join(server.URL, created.ID, host.Token, spectator)
				owner.roomState()
				owner.game(3)
			}
			owner.command("room.rematch", tc.payload)
			if !tc.autoStart {
				if roster := owner.roomState(); roster.Status != waiting || roster.MatchID != created.ID || roster.Seats[0].Ready {
					t.Fatalf("waiting rematch: %+v", roster)
				}
				owner.command("room.start", "")
			}
			roster := owner.roomState()
			matchID := roster.MatchID
			if roster.ID != created.ID || !strings.HasPrefix(matchID, created.ID+"-") || roster.Status != playing || roster.Seats[0].Ready ||
				roster.Seats[0].UserID != host.ID || roster.Seats[1].UserID != guest.ID || !roster.Seats[0].Online || !roster.Seats[1].Online {
				t.Fatalf("second match: %+v", roster)
			}
			if game := white.game(1); game.LastActionID != "" || game.Result.Finished || string(game.Event) != "null" {
				t.Fatalf("second match initial state: %+v", game)
			}
			white.send(action("first-move", 1, "d2d4"))
			expectAck(t, white, "first-move", 2)
			white.game(2)
			owner.command("room.pause", "")
			if got := owner.roomState(); !got.Paused {
				t.Fatalf("pause second match: %+v", got)
			}
			m.Close()
			server.Close()

			_, server = startServer()
			white = client.join(server.URL, created.ID, host.Token, player)
			if got := white.roomState(); got.CreatedAt != created.CreatedAt || got.StartedAt != roster.StartedAt || got.ID != created.ID || got.MatchID != matchID || !got.Paused {
				t.Fatalf("restored rematch: %+v", got)
			}
			if game := white.game(2); game.LastActionID != "first-move" {
				t.Fatalf("restored second match move: %+v", game)
			}
			white.command("game.resign", "")
			white.game(3)
			for id, wantMove := range map[string]string{created.ID: `{"uci":"e2e4"}`, matchID: `{"uci":"d2d4"}`} {
				replay, replayErr := db.LoadReplay(t.Context(), id)
				if replayErr != nil || replay.Match.Status != finished || replay.Match.Version != 3 || len(replay.Events) != 2 ||
					string(replay.Events[0].ActionJSON) != wantMove || replay.Events[1].ActionID != "server:resign" {
					t.Fatalf("replay %s: %+v (%v)", id, replay, replayErr)
				}
			}
		})
	}
}

func TestGuandanSeatClaimAndSpectatorViews(t *testing.T) {
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "guandan-seats.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	var rules engine.Registry
	rules.Register(guandan.New())
	m := NewManager(t.Context(), db, &rules, zap.NewNop(), nil, nil)
	t.Cleanup(m.Close)
	server := httptest.NewServer(http.HandlerFunc(m.ServeWS))
	t.Cleanup(server.Close)
	host, err := db.CreateGuest(t.Context(), "host")
	if err != nil {
		t.Fatal(err)
	}
	guest, err := db.CreateGuest(t.Context(), "guest")
	if err != nil {
		t.Fatal(err)
	}
	room, err := m.Create(host.User, protocol.CreateRoomRequest{GameID: "guandan"})
	if err != nil {
		t.Fatal(err)
	}
	owner := (testClient{t: t}).join(server.URL, room.ID, host.Token, player)
	owner.roomState()
	other := (testClient{t: t}).join(server.URL, room.ID, guest.Token, player)
	readRoom := func() protocol.RoomState {
		t.Helper()
		owner.roomState()
		return other.roomState()
	}
	readRoom()
	reject := func(kind, payload, code string) {
		t.Helper()
		other.command(kind, payload)
		if frame := other.read("error"); frame.Code != code {
			t.Fatalf("%s: got %s, want %s", kind, frame.Code, code)
		}
	}
	configure := func(seat, kind string) protocol.RoomState {
		t.Helper()
		owner.command("room.seat_config", fmt.Sprintf(`{"seatId":%q,"type":%q,"botLevel":3}`, seat, kind))
		return readRoom()
	}
	reject("seat.claim", `{"seatId":"s0"}`, "seat_taken")
	if roster := configure("s1", botSeat); roster.MyRole != spectator || roster.MySeatID != "" || roster.SpectatorView != "team0" {
		t.Fatalf("demoted player: %+v", roster)
	}
	reject("seat.claim", `{"seatId":"s1"}`, "invalid_seat")
	other.command("seat.claim", `{"seatId":"s2"}`)
	if roster := readRoom(); roster.MySeatID != "s2" || roster.MyRole != player || roster.SpectatorView != "" || roster.SpectatorCount != 0 {
		t.Fatalf("claimed seat: %+v", roster)
	}
	reject("spectator.view", `{"mode":"team1"}`, "forbidden")
	other.command("room.ready", `{"ready":true}`)
	readRoom()
	other.command("seat.claim", `{"seatId":"s3"}`)
	if roster := readRoom(); roster.MySeatID != "s3" || roster.Seats[2].UserID != "" || roster.Seats[2].Nickname != "" || roster.Seats[2].Ready || roster.Seats[2].Online || roster.Seats[3].Ready {
		t.Fatalf("moved seat: %+v", roster)
	}
	for range 2 {
		other.command("seat.claim", `{"seatId":""}`)
		if roster := readRoom(); roster.Seats[3].UserID != "" || roster.MyRole != spectator || roster.MySeatID != "" || roster.SpectatorView != "team0" || roster.SpectatorCount != 1 {
			t.Fatalf("stood up: %+v", roster)
		}
	}
	reject("spectator.view", `{"mode":"all"}`, "forbidden")
	for _, seat := range []string{"s0", "s2", "s3"} {
		configure(seat, botSeat)
	}
	other.command("spectator.view", `{"mode":"all"}`)
	if roster := readRoom(); roster.SpectatorView != "all" {
		t.Fatalf("all-bot spectator view: %+v", roster)
	}
	if roster := configure("s1", human); roster.SpectatorView != "team0" {
		t.Fatalf("spectator retained all-hands view with a human seat: %+v", roster)
	}
	if roster := configure("s1", botSeat); roster.SpectatorView != "team0" {
		t.Fatalf("all-hands view unexpectedly restored: %+v", roster)
	}
	other.command("spectator.view", `{"mode":"all"}`)
	readRoom()
	owner.command("room.start", "")
	readRoom()
	owner.game(1)
	assertHands := func(want ...engine.SeatID) {
		t.Helper()
		game := other.game(1)
		var view struct {
			Hand  []guandan.Card                   `json:"hand"`
			Hands map[engine.SeatID][]guandan.Card `json:"hands"`
		}
		if err := json.Unmarshal(game.View, &view); err != nil || view.Hand == nil || len(view.Hand) != 0 || len(view.Hands) != len(want) || string(game.LegalActions) != "[]" {
			t.Fatalf("spectator view: %s (%v)", game.View, err)
		}
		for _, seat := range want {
			if len(view.Hands[seat]) != 27 {
				t.Fatalf("spectator hand for %s: %v", seat, view.Hands[seat])
			}
		}
	}
	assertHands("s0", "s1", "s2", "s3")
	owner.command("seat.takeover", `{"seatId":"s0"}`)
	if roster := readRoom(); roster.SpectatorView != "team0" {
		t.Fatalf("spectator not downgraded after takeover: %+v", roster)
	}
	owner.game(1)
	assertHands("s0", "s2")
	reject("seat.claim", `{"seatId":"s0"}`, "not_waiting")
	reject("spectator.view", `{"mode":"all"}`, "forbidden")
	for _, mode := range []string{"team1", "hidden"} {
		other.command("spectator.view", fmt.Sprintf(`{"mode":%q}`, mode))
		if roster := readRoom(); roster.SpectatorView != mode {
			t.Fatalf("spectator mode %q: %+v", mode, roster)
		}
		if mode == "team1" {
			assertHands("s1", "s3")
		} else {
			assertHands()
		}
	}
}

func startAllBots(t *testing.T, db *store.Store, manager *Manager, server *httptest.Server, req protocol.CreateRoomRequest, view string) (testClient, string, store.GuestAuth) {
	t.Helper()
	host, err := db.CreateGuest(t.Context(), "host")
	if err != nil {
		t.Fatal(err)
	}
	created, err := manager.Create(host.User, req)
	if err != nil {
		t.Fatal(err)
	}
	c := (testClient{t: t}).join(server.URL, created.ID, host.Token, spectator)
	c.roomState()
	for i := range created.SeatCount {
		c.send(protocol.WSEnvelope{
			Type: "room.seat_config", Payload: fmt.Appendf(nil, `{"seatId":"s%d","type":"bot","botLevel":3}`, i),
		})
		roster := c.roomState()
		if s := roster.Seats[i]; s.Type != botSeat || s.UserID != "" || s.BotLevel != 3 {
			t.Fatalf("seat configuration: %+v", s)
		}
	}
	if view != "" {
		c.command("spectator.view", fmt.Sprintf(`{"mode":%q}`, view))
		c.roomState()
	}
	c.send(protocol.WSEnvelope{Type: "room.start"})
	if roster := c.roomState(); roster.Status != playing || roster.MyRole != spectator {
		t.Fatalf("spectator could not start all-bot game: %+v", roster)
	}
	return c, created.ID, host
}

func TestBotPauseGenerationTakeoverAndRestore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bots.db")
	var engines engine.Registry
	engines.Register(chess.New())
	decisions := make(gatedBot, 8)
	var bots bot.Registry
	bots.Register("chess", decisions)
	start := func() (*store.Store, *Manager, *httptest.Server) {
		t.Helper()
		db, err := store.Open(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		m := NewManager(t.Context(), db, &engines, zap.NewNop(), bot.NewScheduler(0, 10*time.Second), &bots)
		t.Cleanup(m.Close)
		if err = m.RestoreActive(t.Context()); err != nil {
			t.Fatal(err)
		}
		server := httptest.NewServer(http.HandlerFunc(m.ServeWS))
		t.Cleanup(server.Close)
		return db, m, server
	}

	db, m, srv := start()
	host, id, guest := startAllBots(t, db, m, srv, protocol.CreateRoomRequest{GameID: "chess"}, "")
	host.game(1)
	expectDecision(t, decisions, "s0").move <- "e2e4"
	host.game(2)
	old := expectDecision(t, decisions, "s1")
	host.send(protocol.WSEnvelope{Type: "room.pause"})
	if roster := host.roomState(); !roster.Paused {
		t.Fatal("all-bot match did not pause")
	}
	host.game(2)
	expectCanceled(t, old)
	select {
	case d := <-decisions:
		t.Fatalf("paused room started a decision for %s", d.req.SeatID)
	default:
	}
	host.send(protocol.WSEnvelope{Type: "room.resume"})
	if roster := host.roomState(); roster.Paused {
		t.Fatal("all-bot match did not resume")
	}
	host.game(2)
	fresh := expectDecision(t, decisions, "s1")

	actor := m.lookup(id)
	if !actor.submit(t.Context(), roomCommand{
		kind: "bot_action", seatID: "s1", version: 2, botGen: 0, action: json.RawMessage(`{"uci":"e7e5"}`),
	}) {
		t.Fatal("room stopped")
	}
	if _, ok := m.Get(t.Context(), id); !ok {
		t.Fatal("room stopped before draining commands")
	}
	matches, err := db.LoadActiveMatches(t.Context())
	if err != nil || len(matches) != 1 || matches[0].Match.Version != 2 {
		t.Fatalf("stale bot reply advanced the game: %+v (%v)", matches, err)
	}
	fresh.move <- "e7e5"
	host.game(3)
	beforeRestart := expectDecision(t, decisions, "s0")

	m.Close()
	expectCanceled(t, beforeRestart)
	srv.Close()
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db, m, srv = start()
	host = (testClient{t: t}).join(srv.URL, id, guest.Token, spectator)
	if state := host.roomState(); !state.Paused {
		t.Fatal("restored all-bot match did not wait paused")
	}
	if game := host.game(3); !game.Clock.Paused {
		t.Fatal("restored all-bot clock was running")
	}
	host.send(protocol.WSEnvelope{Type: "room.resume"})
	host.roomState()
	host.game(3)
	replaced := expectDecision(t, decisions, "s0")
	host.send(protocol.WSEnvelope{Type: "seat.takeover", Payload: json.RawMessage(`{"seatId":"s0"}`)})
	roster := host.roomState()
	if roster.MySeatID != "s0" || roster.MyRole != player || roster.SpectatorCount != 0 ||
		roster.Seats[0].UserID != guest.ID || !roster.Seats[0].Online {
		t.Fatalf("takeover did not bind the connection: %+v", roster)
	}
	var legal []string
	if err = json.Unmarshal(host.game(3).LegalActions, &legal); err != nil || !slices.Contains(legal, "g1f3") {
		t.Fatalf("new player did not see legal moves: %v (%v)", legal, err)
	}
	expectCanceled(t, replaced)
	matches, err = db.LoadActiveMatches(t.Context())
	if err != nil || len(matches) != 1 || matches[0].Match.Version != 3 {
		t.Fatalf("takeover did not keep the match version: %+v (%v)", matches, err)
	}
	var persisted []protocol.Seat
	if err = json.Unmarshal(matches[0].Match.PlayersJSON, &persisted); err != nil ||
		persisted[0].UserID != guest.ID || persisted[0].Type != human {
		t.Fatalf("takeover was not persisted before next move: %+v (%v)", persisted, err)
	}
	host.send(action("after-takeover", 3, "g1f3"))
	expectAck(t, host, "after-takeover", 4)
	host.game(4)
	expectDecision(t, decisions, "s1")

	m.Close()
	srv.Close()
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	_, _, srv = start()
	expectDecision(t, decisions, "s1")
	reconnected := (testClient{t: t}).join(srv.URL, id, guest.Token, player)
	if state := reconnected.roomState(); state.MySeatID != "s0" || state.Seats[0].UserID != guest.ID || state.Seats[0].Type != human {
		t.Fatalf("restored takeover: %+v", state)
	}
	reconnected.game(4)
	watching := (testClient{t: t}).join(srv.URL, id, guest.Token, spectator)
	watching.roomState()
	watching.game(4)
	watching.send(protocol.WSEnvelope{Type: "seat.takeover", Payload: json.RawMessage(`{"seatId":"s1"}`)})
	if frame := watching.read("error"); frame.Code != "forbidden" {
		t.Fatalf("second seat was not denied: %+v", frame)
	}
}

func TestGuandanAllBotsWithPublicSpectator(t *testing.T) {
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "guandan-bots.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	var engines engine.Registry
	engines.Register(guandan.New())
	var bots bot.Registry
	bots.Register("guandan", guandan_ai.New())
	m := NewManager(t.Context(), db, &engines, zap.NewNop(), bot.NewScheduler(0, time.Second), &bots)
	t.Cleanup(m.Close)
	server := httptest.NewServer(http.HandlerFunc(m.ServeWS))
	t.Cleanup(server.Close)
	viewer, id, _ := startAllBots(t, db, m, server, protocol.CreateRoomRequest{
		GameID: "guandan", Config: json.RawMessage(`{"roundsMode":"single"}`),
	}, "hidden")
	for version := int64(1); version < 400; version++ {
		game := viewer.game(version)
		var view struct {
			Hand       []guandan.Card        `json:"hand"`
			HandCounts map[engine.SeatID]int `json:"handCounts"`
		}
		if err = json.Unmarshal(game.View, &view); err != nil || view.Hand == nil || len(view.Hand) != 0 || len(view.HandCounts) != 4 ||
			string(game.LegalActions) != "[]" || strings.Contains(string(game.View), `"dealKey"`) ||
			strings.Contains(string(game.View), `"hands"`) || strings.Contains(string(game.View), `"seed"`) {
			t.Fatalf("spectator received private or malformed state: %s (%v)", game.View, err)
		}
		if game.Result.Finished {
			replay, replayErr := db.LoadReplay(t.Context(), id)
			if replayErr != nil || replay.Match.Version != version || len(replay.Events) != int(version-1) {
				t.Fatalf("finished bot match was not committed: %+v (%v)", replay.Match, replayErr)
			}
			for _, event := range replay.Events {
				if !strings.HasPrefix(event.ActionID, "bot:") {
					t.Fatalf("expected an engine action from a bot, got %q", event.ActionID)
				}
			}
			return
		}
	}
	t.Fatal("all-bot Guandan match failed to finish within 400 versions")
}

func TestGuandanResignAwardsOnlyOpposingTeam(t *testing.T) {
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "guandan-resign.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	var engines engine.Registry
	engines.Register(guandan.New())
	var bots bot.Registry
	bots.Register("guandan", guandan_ai.New())
	// Slow scheduler so the bots do not race the resignation.
	m := NewManager(t.Context(), db, &engines, zap.NewNop(), bot.NewScheduler(time.Hour, time.Hour), &bots)
	t.Cleanup(m.Close)
	server := httptest.NewServer(http.HandlerFunc(m.ServeWS))
	t.Cleanup(server.Close)

	host, err := db.CreateGuest(t.Context(), "host")
	if err != nil {
		t.Fatal(err)
	}
	created, err := m.Create(host.User, protocol.CreateRoomRequest{
		GameID: "guandan", Config: json.RawMessage(`{"roundsMode":"single"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	client := testClient{t: t}
	s0 := client.join(server.URL, created.ID, host.Token, "player")
	s0.read("room.state")
	// Seats 1,2,3 become bots so the four-seat table can start with one human.
	for _, seat := range []string{"s1", "s2", "s3"} {
		s0.send(protocol.WSEnvelope{
			Type: "room.seat_config", Payload: fmt.Appendf(nil, `{"seatId":"%s","type":"bot","botLevel":1}`, seat),
		})
		s0.read("room.state")
	}
	s0.send(protocol.WSEnvelope{Type: "room.start"})
	s0.game(1)

	// s0 resigns. Teams are s0+s2 vs s1+s3: only the opposing team wins and
	// s0's partner s2 must not be credited.
	s0.send(protocol.WSEnvelope{Type: "game.resign"})
	state := s0.game(2)
	if !state.Result.Finished || state.Result.Reason != "resign" {
		t.Fatalf("resign result: %+v", state.Result)
	}
	got := []string{}
	for _, w := range state.Result.Winners {
		got = append(got, string(w))
	}
	if slices.Equal(got, []string{"s1", "s3"}) == false {
		t.Fatalf("winners = %v, want [s1 s3] (partner s2 excluded)", got)
	}
	if slices.Contains(got, "s2") {
		t.Fatal("partner s2 must not be a winner when s0 resigns")
	}
	// The persisted result matches the broadcast one.
	replay, err := db.LoadReplay(t.Context(), created.ID)
	if err != nil || replay.Match.Status != finished {
		t.Fatalf("resign not persisted as finished: %+v (%v)", replay.Match, err)
	}
	var persisted engine.GameResult
	if err := json.Unmarshal(replay.Match.ResultJSON, &persisted); err != nil || len(persisted.Winners) != 2 ||
		persisted.Winners[0] != "s1" || persisted.Winners[1] != "s3" {
		t.Fatalf("persisted winners: %+v (%v)", persisted.Winners, err)
	}
}

type gatedAnalyzer struct{ gatedBot }

func (b gatedAnalyzer) Analyze(ctx context.Context, req bot.DecideRequest, count int) (bot.HintResult, error) {
	if count != 3 {
		return bot.HintResult{}, fmt.Errorf("unexpected multiPV %d", count)
	}
	raw, err := b.Decide(ctx, req)
	return bot.HintResult{Engine: b.Name(), Lines: []bot.HintLine{{Action: raw}}}, err
}

func TestGameHintIsPrivateAndCanceledWhenPositionChanges(t *testing.T) {
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "hints.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	var engines engine.Registry
	engines.Register(chess.New())
	decisions := make(gatedBot)
	var bots bot.Registry
	bots.Register("chess", gatedAnalyzer{decisions})
	m := NewManager(t.Context(), db, &engines, zap.NewNop(), bot.NewScheduler(time.Hour, time.Hour), &bots)
	t.Cleanup(m.Close)
	server := httptest.NewServer(http.HandlerFunc(m.ServeWS))
	t.Cleanup(server.Close)
	w, b, roomID, host := startTimed(t, db, m, server, 60_000, 0)
	viewer := (testClient{t: t}).join(server.URL, roomID, host.Token, spectator)
	viewer.game(1)
	w.roomState()
	b.roomState()

	version := int64(1)
	hint := protocol.WSEnvelope{Type: "game.hint", ExpectedVersion: &version}
	stale := int64(0)
	w.send(protocol.WSEnvelope{Type: "game.hint", ExpectedVersion: &stale})
	if got := w.read("error"); got.Code != "version_conflict" {
		t.Fatalf("stale request: %+v", got)
	}
	w.send(hint)
	first := expectDecision(t, decisions, "s0")
	if first.req.GameID != "chess" || first.req.TimeLeftMs <= 0 || !strings.Contains(string(first.req.LegalActions), `"e2e4"`) {
		t.Fatalf("hint request: %+v", first.req)
	}
	w.send(hint)
	second := expectDecision(t, decisions, "s0")
	expectCanceled(t, first)
	second.move <- "e2e4"
	var result protocol.GameHint
	if err = json.Unmarshal(w.read("game.hint").Payload, &result); err != nil || result.Version != version ||
		result.Engine != "gated test bot" || len(result.Lines) != 1 || string(result.Lines[0].Action) != `{"uci":"e2e4"}` {
		t.Fatalf("unicast hint: %+v (%v)", result, err)
	}
	for _, peer := range []struct {
		c    testClient
		code string
	}{{b, "not_your_turn"}, {viewer, "forbidden"}} {
		peer.c.send(hint)
		var frame protocol.WSEnvelope
		readCtx, cancel := context.WithTimeout(t.Context(), time.Second)
		readErr := wsjson.Read(readCtx, peer.c.ws, &frame)
		cancel()
		if readErr != nil || frame.Type != "error" || frame.Code != peer.code {
			t.Fatalf("peer received a private hint or unexpected frame: %+v (%v)", frame, readErr)
		}
	}

	w.send(hint)
	beforePause := expectDecision(t, decisions, "s0")
	w.command("room.pause", "")
	if !w.roomState().Paused {
		t.Fatal("pause did not take effect")
	}
	expectCanceled(t, beforePause)
	w.game(1)
	w.send(hint)
	if got := w.read("error"); got.Code != "not_playing" {
		t.Fatalf("paused request: %+v", got)
	}
	w.command("room.resume", "")
	w.game(1)
	w.send(hint)
	beforeMove := expectDecision(t, decisions, "s0")
	w.send(action("move-after-hint", 1, "e2e4"))
	expectAck(t, w, "move-after-hint", 2)
	w.game(2)
	expectCanceled(t, beforeMove)
}

type variableRules struct{ engine.GameEngine }

func (variableRules) ID() string      { return "doudizhu" }
func (variableRules) MaxPlayers() int { return 4 }

func (rules variableRules) ProjectSpectator(s engine.GameState, mode string) (json.RawMessage, error) {
	switch mode {
	case "hidden", "all", "landlord", "peasants":
		return rules.Project(s, "")
	default:
		return nil, fmt.Errorf("unsupported spectator mode %s", mode)
	}
}

func (variableRules) ResolveResign(_ engine.GameState, seat engine.SeatID) *engine.GameResult {
	return &engine.GameResult{Winners: []engine.SeatID{}, Meta: fmt.Appendf(nil, `{"resigned":%q}`, seat)}
}

func TestVariablePlayerStartRematchAndSpectatorModes(t *testing.T) {
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "variable-players.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	var engines engine.Registry
	engines.Register(variableRules{chess.New()})
	m := NewManager(t.Context(), db, &engines, zap.NewNop(), nil, nil)
	t.Cleanup(m.Close)
	server := httptest.NewServer(http.HandlerFunc(m.ServeWS))
	t.Cleanup(server.Close)
	host, err := db.CreateGuest(t.Context(), "host")
	if err != nil {
		t.Fatal(err)
	}
	guest, err := db.CreateGuest(t.Context(), "guest")
	if err != nil {
		t.Fatal(err)
	}
	created, err := m.Create(host.User, protocol.CreateRoomRequest{GameID: "doudizhu"})
	if err != nil {
		t.Fatal(err)
	}
	c := testClient{t: t}
	p := c.join(server.URL, created.ID, host.Token, player)
	if roster := p.roomState(); roster.MinPlayers != 2 || roster.MaxPlayers != 4 {
		t.Fatalf("incorrect player bounds: %+v", roster)
	}
	p.command("room.start", "")
	if got := p.read("error"); got.Code != "not_enough_players" {
		t.Fatalf("underfilled room started: %+v", got)
	}
	q := c.join(server.URL, created.ID, guest.Token, player)
	q.roomState()
	q.command("seat.claim", `{"seatId":"s3"}`)
	if got := q.roomState(); got.MySeatID != "s3" {
		t.Fatalf("seat claim: %+v", got)
	}
	p.command("room.start", "")
	if game := p.game(1); !slices.Equal(game.ActivePlayers, []engine.SeatID{"s0"}) {
		t.Fatalf("first turn: %+v", game)
	}
	q.game(1)

	v := c.join(server.URL, created.ID, host.Token, spectator)
	if got := v.roomState(); got.SpectatorView != "landlord" {
		t.Fatalf("default spectator view: %+v", got)
	}
	v.game(1)
	v.command("spectator.view", `{"mode":"peasants"}`)
	if got := v.roomState(); got.SpectatorView != "peasants" {
		t.Fatalf("spectator mode: %+v", got)
	}
	v.game(1)
	for _, mode := range []struct{ name, code string }{{"team0", "invalid_mode"}, {"all", "forbidden"}} {
		v.command("spectator.view", fmt.Sprintf(`{"mode":%q}`, mode.name))
		if got := v.read("error"); got.Code != mode.code {
			t.Fatalf("mode %s: %+v", mode.name, got)
		}
	}

	p.send(action("sparse-room-action", 1, "e2e4"))
	expectAck(t, p, "sparse-room-action", 2)
	if game := p.game(2); !slices.Equal(game.ActivePlayers, []engine.SeatID{"s3"}) {
		t.Fatalf("unoccupied seats reached the engine: %+v", game)
	}
	q.command("game.resign", "")
	if game := p.game(3); !game.Result.Finished || game.Result.Reason != "resign" ||
		len(game.Result.Winners) != 0 || string(game.Result.Meta) != `{"resigned":"s3"}` {
		t.Fatalf("custom resignation result: %+v", game.Result)
	}
	p.command("room.rematch", `{"autoStart":true}`)
	if game := p.game(1); game.Result.Finished || !slices.Equal(game.ActivePlayers, []engine.SeatID{"s0"}) {
		t.Fatalf("sparse rematch failed: %+v", game)
	}
}

// mahjongView is the subset of the Mahjong player view these room tests assert.
type mahjongView struct {
	Phase      string                              `json:"phase"`
	HandNumber int                                 `json:"handNumber"`
	Hand       []json.RawMessage                   `json:"hand"`
	Hands      map[engine.SeatID][]json.RawMessage `json:"hands"`
	HandCounts map[engine.SeatID]int               `json:"handCounts"`
}

// newMahjongStack wires a Mahjong-only manager with the built-in AI on dbPath
// and serves its WebSocket endpoint.
func newMahjongStack(t *testing.T, dbPath string) (*store.Store, *Manager, *httptest.Server) {
	t.Helper()
	db, err := store.Open(t.Context(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	var rules engine.Registry
	rules.Register(mahjong.New())
	var bots bot.Registry
	bots.Register("mahjong", mahjong_ai.New())
	manager := NewManager(t.Context(), db, &rules, zap.NewNop(), bot.NewScheduler(0, 10*time.Second), &bots)
	t.Cleanup(func() {
		manager.Close()
		_ = db.Close()
	})
	if err = manager.RestoreActive(t.Context()); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(manager.ServeWS))
	t.Cleanup(server.Close)
	return db, manager, server
}

// readGameState returns the next game.state frame decoded, so a caller that
// does not know the version (all-bot rooms advance on their own) can still
// inspect the position that is actually on the wire.
func readGameState(t *testing.T, c testClient) protocol.GameState {
	t.Helper()
	var game protocol.GameState
	if err := json.Unmarshal(c.read("game.state").Payload, &game); err != nil {
		t.Fatalf("decode game.state: %v", err)
	}
	return game
}

func decodeMahjongView(t *testing.T, game protocol.GameState) mahjongView {
	t.Helper()
	var view mahjongView
	if err := json.Unmarshal(game.View, &view); err != nil {
		t.Fatalf("decode mahjong view: %v (%s)", err, game.View)
	}
	if strings.Contains(string(game.View), `"dealKey"`) || strings.Contains(string(game.View), `"seed"`) {
		t.Fatalf("the public Mahjong view leaks the deal key or seed: %s", game.View)
	}
	return view
}

// TestMahjongAllBotRoomsFinishForEveryVariant plays a full hand (and a full
// East round for Sichuan) through the real room actor: four bots, the server's
// scheduler, the persisted transitions and the spectator broadcast.
func TestMahjongAllBotRoomsFinishForEveryVariant(t *testing.T) {
	cases := []struct {
		variant string
		length  string
		hands   int
		phases  []string
	}{
		// A single-hand match skips hand_result: the hand ends the match.
		{mahjong.VariantRiichi, mahjong.LengthSingle, 1, []string{mahjong.PhasePlaying}},
		{mahjong.VariantSichuan, mahjong.LengthEast, 2, []string{
			mahjong.PhaseSwapThree, mahjong.PhaseChooseVoid, mahjong.PhasePlaying, mahjong.PhaseHandResult,
		}},
		{mahjong.VariantMCR, mahjong.LengthSingle, 1, []string{mahjong.PhasePlaying}},
	}
	for _, tc := range cases {
		t.Run(tc.variant, func(t *testing.T) {
			db, manager, server := newMahjongStack(t, filepath.Join(t.TempDir(), "mahjong-"+tc.variant+".db"))
			config := fmt.Sprintf(`{"variant":%q,"matchLength":%q}`, tc.variant, tc.length)
			viewer, id, _ := startAllBots(t, db, manager, server, protocol.CreateRoomRequest{
				GameID: "mahjong", Config: json.RawMessage(config),
			}, "")
			seen := make(map[string]bool)
			maxHand := 0
			for version := int64(1); version < 2000; version++ {
				game := viewer.game(version)
				view := decodeMahjongView(t, game)
				seen[view.Phase] = true
				maxHand = max(maxHand, view.HandNumber)
				if len(view.Hand) != 0 || view.Hands != nil || len(view.HandCounts) != 4 ||
					string(game.LegalActions) != "[]" {
					t.Fatalf("version %d: spectator received a private or malformed state: %s", version, game.View)
				}
				if !game.Result.Finished {
					continue
				}
				if len(game.Result.Winners) == 0 || game.Result.Reason != "mahjong_"+tc.variant {
					t.Fatalf("finished result: %+v", game.Result)
				}
				for _, phase := range append(tc.phases, mahjong.PhaseFinished) {
					if !seen[phase] {
						t.Fatalf("phase %q never reached, saw %v", phase, seen)
					}
				}
				if maxHand < tc.hands {
					t.Fatalf("played %d hands, want at least %d", maxHand, tc.hands)
				}
				t.Logf("%s %s match finished at version %d after %d hands", tc.variant, tc.length, version, maxHand)
				replay, err := db.LoadReplay(t.Context(), id)
				if err != nil || replay.Match.Status != finished || replay.Match.Version != version ||
					len(replay.Events) != int(version-1) {
					t.Fatalf("finished match was not fully persisted: %+v (%v)", replay.Match, err)
				}
				events := make(map[string]int)
				for _, ev := range replay.Events {
					var persisted struct {
						Type    string `json:"type"`
						Private bool   `json:"private"`
					}
					if err = json.Unmarshal(ev.EventJSON, &persisted); err != nil {
						t.Fatalf("event %d: %v (%s)", ev.Version, err, ev.EventJSON)
					}
					events[persisted.Type]++
					if !strings.HasPrefix(ev.ActionID, "bot:") {
						t.Fatalf("event %d came from %q, want a bot action", ev.Version, ev.ActionID)
					}
					// A private event persists its type and seat only: the
					// submitted tiles and the chosen void suit stay out.
					if persisted.Private &&
						(strings.Contains(string(ev.EventJSON), `"tiles"`) || strings.Contains(string(ev.EventJSON), `"suit"`)) {
						t.Fatalf("private event %d leaks its payload: %s", ev.Version, ev.EventJSON)
					}
				}
				if tc.variant == mahjong.VariantSichuan && (events["swap_submit"] == 0 || events["void_submit"] == 0) {
					t.Fatalf("Sichuan hand recorded no private submission: %v", events)
				}
				return
			}
			t.Fatalf("all-bot Mahjong %s match did not finish within 2000 versions", tc.variant)
		})
	}
}

// TestMahjongSpectatorViewsHideHandsUnlessTableIsAllBots covers the default
// hidden view, the four-way "all" view of an all-bot table, and the rejection
// of "all" as soon as a human takes a seat.
func TestMahjongSpectatorViewsHideHandsUnlessTableIsAllBots(t *testing.T) {
	db, manager, server := newMahjongStack(t, filepath.Join(t.TempDir(), "mahjong-views.db"))
	viewer, roomID, _ := startAllBots(t, db, manager, server, protocol.CreateRoomRequest{
		GameID: "mahjong", Config: json.RawMessage(`{"variant":"riichi","matchLength":"single"}`),
	}, "")
	// Freeze the bots so both views describe the same position.
	viewer.command("room.pause", "")
	if roster := viewer.roomState(); !roster.Paused || roster.SpectatorView != "hidden" || roster.Status != playing {
		t.Fatalf("all-bot spectator roster: %+v", roster)
	}
	hidden := decodeMahjongView(t, readGameState(t, viewer))
	if hidden.Phase == mahjong.PhaseFinished || len(hidden.Hands) != 0 || len(hidden.Hand) != 0 ||
		len(hidden.HandCounts) != 4 {
		t.Fatalf("the default Mahjong spectator view exposes hands: %+v", hidden)
	}
	viewer.command("spectator.view", `{"mode":"all"}`)
	if roster := viewer.roomState(); roster.SpectatorView != "all" {
		t.Fatalf("spectator could not switch to the all-hands view: %+v", roster)
	}
	revealed := decodeMahjongView(t, readGameState(t, viewer))
	if len(revealed.Hands) != 4 {
		t.Fatalf("all-hands view carries %d hands: %+v", len(revealed.Hands), revealed)
	}
	hands := make(map[string]engine.SeatID, 4)
	for seat, count := range revealed.HandCounts {
		hand := revealed.Hands[seat]
		if len(hand) != count || count == 0 {
			t.Fatalf("seat %s hand has %d tiles, handCounts says %d", seat, len(hand), count)
		}
		if other, dup := hands[string(mustMarshal(t, hand))]; dup {
			t.Fatalf("seats %s and %s were dealt the same hand", other, seat)
		}
		hands[string(mustMarshal(t, hand))] = seat
	}

	// A human seat means the all-hands view is no longer allowed.
	human, err := db.CreateGuest(t.Context(), "human")
	if err != nil {
		t.Fatal(err)
	}
	watcher, err := db.CreateGuest(t.Context(), "watcher")
	if err != nil {
		t.Fatal(err)
	}
	other, err := manager.Create(human.User, protocol.CreateRoomRequest{
		GameID: "mahjong", Config: json.RawMessage(`{"variant":"sichuan","matchLength":"single"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	player := (testClient{t: t}).join(server.URL, other.ID, human.Token, player)
	player.roomState()
	guest := (testClient{t: t}).join(server.URL, other.ID, watcher.Token, spectator)
	if roster := guest.roomState(); roster.SpectatorView != "hidden" {
		t.Fatalf("a Mahjong spectator must default to hidden, got %+v", roster)
	}
	for i := 1; i < other.SeatCount; i++ {
		player.send(protocol.WSEnvelope{
			Type: "room.seat_config", Payload: fmt.Appendf(nil, `{"seatId":"s%d","type":"bot","botLevel":3}`, i),
		})
		player.roomState()
	}
	// Before the start both modes are checked too: hidden is always legal,
	// while all-hands still needs a table without humans (the host sits in s0).
	guest.command("spectator.view", `{"mode":"hidden"}`)
	if roster := guest.roomState(); roster.SpectatorView != "hidden" || roster.Status != waiting {
		t.Fatalf("pre-start hidden view: %+v", roster)
	}
	guest.command("spectator.view", `{"mode":"all"}`)
	if frame := guest.read("error"); frame.Code != "forbidden" {
		t.Fatalf("pre-start all-hands view with a human seat: %+v", frame)
	}
	player.send(protocol.WSEnvelope{Type: "room.start"})
	// Every seat_config and spectator command broadcasts a room.state, so the
	// player's queue still holds the waiting snapshots; read up to the start.
	started := false
	for range 10 {
		if roster := player.roomState(); roster.Status == playing {
			started = true
			break
		}
	}
	if !started {
		t.Fatal("the mixed Mahjong room never started")
	}
	// Read the spectator's opening game.state before sending a forbidden
	// spectator.view command: guest.read("error") discards intervening frames,
	// which would swallow the opening snapshot once bots finish their swap turns
	// and wait on the human host.
	playable := decodeMahjongView(t, readGameState(t, guest))
	if len(playable.Hands) != 0 {
		t.Fatalf("hidden view leaked hands in a mixed table: %+v", playable)
	}
	if _, ok := playable.HandCounts["s0"]; !ok || len(playable.HandCounts) != 4 {
		t.Fatalf("hidden view lost the hand counts: %+v", playable)
	}
	guest.command("spectator.view", `{"mode":"all"}`)
	if frame := guest.read("error"); frame.Code != "forbidden" {
		t.Fatalf("all-hands view with a human seat: %+v", frame)
	}
	_ = roomID
}

// mustMarshal is a test-only helper that fails the test instead of returning
// an error for values the engine has already serialised.
func mustMarshal(t *testing.T, v any) []byte {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// TestMahjongRestartRestoresPausedSnapshot freezes an all-bot Sichuan match in
// the middle of play, restarts the server on the same database, and requires
// the restored room to broadcast a byte-identical private view before it plays
// the match to the end. That covers snapshot fidelity across the multi-active
// windows (swap three, choose void, claim) Mahjong uses.
func TestMahjongRestartRestoresPausedSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mahjong-restore.db")
	db, manager, server := newMahjongStack(t, path)
	viewer, roomID, host := startAllBots(t, db, manager, server, protocol.CreateRoomRequest{
		GameID: "mahjong", Config: json.RawMessage(`{"variant":"sichuan","matchLength":"east"}`),
	}, "hidden")

	var frozen protocol.GameState
	frozenPhase := ""
	for version := int64(1); version < 200; version++ {
		view := decodeMahjongView(t, viewer.game(version))
		// Let the hand get going before freezing so the snapshot carries melds,
		// discards and claim windows rather than the initial deal.
		if version < 20 && view.Phase != mahjong.PhaseClaim {
			continue
		}
		viewer.command("room.pause", "")
		if roster := viewer.roomState(); !roster.Paused || roster.Status != playing {
			t.Fatalf("pause rejected: %+v", roster)
		}
		frozen = readGameState(t, viewer)
		frozenPhase = decodeMahjongView(t, frozen).Phase
		if frozen.Version < version {
			t.Fatalf("paused state went backwards: read version %d, then %d", version, frozen.Version)
		}
		break
	}
	if frozen.Version == 0 {
		t.Fatal("never managed to pause the match")
	}
	t.Logf("froze the match at version %d in phase %q", frozen.Version, frozenPhase)
	_ = viewer.ws.CloseNow()
	server.Close()
	manager.Close()
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	db, _, server = newMahjongStack(t, path)
	restored := (testClient{t: t}).join(server.URL, roomID, host.Token, spectator)
	roster := restored.roomState()
	if roster.Status != playing || !roster.Paused || roster.SpectatorView != "hidden" || roster.GameID != "mahjong" {
		t.Fatalf("restored roster: %+v", roster)
	}
	game := readGameState(t, restored)
	if game.Version != frozen.Version || string(game.View) != string(frozen.View) {
		t.Fatalf("restored snapshot differs at version %d:\n%s\nwant\n%s", game.Version, game.View, frozen.View)
	}

	restored.command("room.resume", "")
	if resumed := restored.roomState(); resumed.Paused {
		t.Fatalf("resume did not take effect: %+v", resumed)
	}
	// Resume re-sends the frozen position before the bots continue.
	if resumed := readGameState(t, restored); resumed.Version != frozen.Version {
		t.Fatalf("resume broadcast version %d, want %d", resumed.Version, frozen.Version)
	}
	version := frozen.Version
	for version < 2000 {
		version++
		game = restored.game(version)
		if game.Result.Finished {
			break
		}
	}
	if !game.Result.Finished || len(game.Result.Winners) == 0 || game.Result.Reason != "mahjong_"+mahjong.VariantSichuan {
		t.Fatalf("restored match result: %+v", game.Result)
	}
	t.Logf("restored match finished at version %d", version)
	replay, err := db.LoadReplay(t.Context(), roomID)
	if err != nil || replay.Match.Status != finished || replay.Match.Version != version ||
		len(replay.Events) != int(version-1) {
		t.Fatalf("restored match was not persisted: %+v (%v)", replay.Match, err)
	}
}

// TestMahjongHintIsMultiPVForTheActiveSeatOnly checks that game.hint reaches a
// Mahjong seat on turn as a three-line analysis and never leaks to the other
// seats or a spectator.
func TestMahjongHintIsMultiPVForTheActiveSeatOnly(t *testing.T) {
	db, manager, server := newMahjongStack(t, filepath.Join(t.TempDir(), "mahjong-hints.db"))
	guests := make([]store.GuestAuth, 5)
	for i := range guests {
		guest, err := db.CreateGuest(t.Context(), fmt.Sprintf("p%d", i))
		if err != nil {
			t.Fatal(err)
		}
		guests[i] = guest
	}
	created, err := manager.Create(guests[0].User, protocol.CreateRoomRequest{
		GameID: "mahjong", Config: json.RawMessage(`{"variant":"riichi","matchLength":"single"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	client := testClient{t: t}
	players := make([]testClient, 4)
	for i := range players {
		players[i] = client.join(server.URL, created.ID, guests[i].Token, player)
		players[i].roomState()
	}
	spectator := client.join(server.URL, created.ID, guests[4].Token, spectator)
	spectator.roomState()
	players[0].send(protocol.WSEnvelope{Type: "room.start"})
	opening := players[0].game(1)
	if !slices.Equal(opening.ActivePlayers, []engine.SeatID{"s0"}) {
		t.Fatalf("dealer should be the only active seat: %+v", opening.ActivePlayers)
	}
	var hints mahjong.ActionHints
	if err = json.Unmarshal(opening.LegalActions, &hints); err != nil || len(hints.CanDiscardIDs) == 0 {
		t.Fatalf("dealer has no discard: %s (%v)", opening.LegalActions, err)
	}

	// Inactive seats and spectators may only ask for their own hint.
	version := int64(1)
	for _, peer := range []struct {
		c    testClient
		code string
	}{{players[1], "not_your_turn"}, {players[2], "not_your_turn"}, {spectator, "forbidden"}} {
		peer.c.send(protocol.WSEnvelope{Type: "game.hint", ExpectedVersion: &version})
		if got := peer.c.read("error"); got.Code != peer.code {
			t.Fatalf("peer hint request: got %s, want %s", got.Code, peer.code)
		}
	}

	players[0].send(protocol.WSEnvelope{Type: "game.hint", ExpectedVersion: &version})
	var hint protocol.GameHint
	if err = json.Unmarshal(players[0].read("game.hint").Payload, &hint); err != nil {
		t.Fatal(err)
	}
	if hint.Version != 1 || hint.Engine != "mahjong-ai" || len(hint.Lines) != 3 {
		t.Fatalf("hint must be a three-line analysis of version 1: %+v", hint)
	}
	seen := make(map[string]bool, len(hint.Lines))
	for _, line := range hint.Lines {
		var act mahjong.Action
		if err = json.Unmarshal(line.Action, &act); err != nil || act.Type == "" {
			t.Fatalf("hint line %s: %v", line.Action, err)
		}
		if line.Label == "" || line.Reason == "" {
			t.Fatalf("hint line lacks Chinese explanation: %+v", line)
		}
		if act.Type == "discard" && (act.Tile == nil || !slices.Contains(hints.CanDiscardIDs, *act.Tile)) {
			t.Fatalf("hint suggests discarding %v, legal discards are %v", act.Tile, hints.CanDiscardIDs)
		}
		if seen[string(line.Action)] {
			t.Fatalf("duplicate hint line %s", line.Action)
		}
		seen[string(line.Action)] = true
	}

	// The hint is a unicast: the spectator, whose queue is drained by the
	// rejection above, never receives a game.hint frame for it. This read is
	// the last use of that connection because a timed-out read closes it.
	readCtx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	var frame protocol.WSEnvelope
	if readErr := wsjson.Read(readCtx, spectator.ws, &frame); readErr == nil && frame.Type == "game.hint" {
		t.Fatalf("the analysis of seat s0 was also sent to the spectator")
	}
}
