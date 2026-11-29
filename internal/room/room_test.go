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
