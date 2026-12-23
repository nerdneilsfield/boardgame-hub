package cmd

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"go.uber.org/zap"

	"github.com/nerdneilsfield/boardgame-hub/internal/bot"
	"github.com/nerdneilsfield/boardgame-hub/internal/bot/mahjong_ai"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine/chess"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine/doudizhu"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine/guandan"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine/holdem"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine/mahjong"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine/xiangqi"
	"github.com/nerdneilsfield/boardgame-hub/internal/protocol"
	"github.com/nerdneilsfield/boardgame-hub/internal/room"
	"github.com/nerdneilsfield/boardgame-hub/internal/store"
)

type seatAction struct {
	seat   engine.SeatID
	action string
}

// newTestServer wires a real store, room manager, registry and mux against a
// temporary database and returns the server plus its store for seeding.
func newTestServer(t *testing.T) (*httptest.Server, *store.Store) {
	t.Helper()
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	registry := newGameRegistry()
	var bots bot.Registry
	manager := room.NewManager(t.Context(), db, registry, zap.NewNop(), bot.NewScheduler(0, 5*time.Second), &bots)
	t.Cleanup(manager.Close)
	server := httptest.NewServer(newHTTPMux(db, manager, registry, zap.NewNop()))
	t.Cleanup(server.Close)
	return server, db
}

func doRequest(t *testing.T, server *httptest.Server, method, path, body string) (int, string) {
	t.Helper()
	req := httptest.NewRequest(method, server.URL+path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	server.Config.Handler.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

// seedFinishedMatch persists a finished match exactly the way the room actor
// does: a CreateMatch with the initial snapshot, one CommitTransition per
// (seat, action) pair produced by the real engine, and the last transition
// marked finished with the engine's result. The seed is secret and must never
// appear in any API response.
func seedFinishedMatch(t *testing.T, db *store.Store, matchID string, rules engine.GameEngine, config string,
	seats []engine.SeatID, pairs []seatAction,
) {
	t.Helper()
	ctx := context.Background()
	state, err := rules.Init(json.RawMessage(config), seats, []byte("secret-seed-bytes"))
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := rules.MarshalState(state)
	if err != nil {
		t.Fatal(err)
	}
	players, _ := json.Marshal(seats)
	if err := db.CreateMatch(ctx, store.MatchRecord{
		ID: matchID, GameID: rules.ID(), ConfigJSON: json.RawMessage(config), Seed: []byte("secret-seed-bytes"),
		PlayersJSON: players, Version: 1, Status: "playing", CreatedAt: 1,
	}, snapshot); err != nil {
		t.Fatal(err)
	}
	for i, p := range pairs {
		next, event, err := rules.Apply(state, p.seat, json.RawMessage(p.action))
		if err != nil {
			t.Fatalf("pair %d (%s by %s): %v", i+1, p.action, p.seat, err)
		}
		ev := store.EventRecord{
			MatchID: matchID, Version: int64(i + 2), SeatID: string(p.seat), ActionID: fmt.Sprintf("a%d-%s", i+1, p.seat),
			ActionJSON: json.RawMessage(p.action), EventJSON: event,
		}
		tr := store.TransitionRecord{
			MatchID: matchID, Version: ev.Version, Status: "playing", PlayersJSON: players, Event: &ev,
		}
		if i == len(pairs)-1 {
			result := rules.CheckResult(next)
			if !result.Finished {
				t.Fatalf("last pair %s did not finish the match", p.action)
			}
			tr.Status = "finished"
			tr.ResultJSON, _ = json.Marshal(result)
			tr.FinishedAt = ptrInt64(2)
		}
		if err := db.CommitTransition(ctx, tr); err != nil {
			t.Fatal(err)
		}
		state = next
	}
}

// seedPlayingMatch persists a match that is still in progress.
func seedPlayingMatch(t *testing.T, db *store.Store, matchID string, rules engine.GameEngine, config string,
	seats []engine.SeatID, pairs []seatAction,
) {
	t.Helper()
	ctx := context.Background()
	state, err := rules.Init(json.RawMessage(config), seats, []byte("secret-seed-bytes"))
	if err != nil {
		t.Fatal(err)
	}
	snapshot, _ := rules.MarshalState(state)
	players, _ := json.Marshal(seats)
	if err := db.CreateMatch(ctx, store.MatchRecord{
		ID: matchID, GameID: rules.ID(), ConfigJSON: json.RawMessage(config), Seed: []byte("secret-seed-bytes"),
		PlayersJSON: players, Version: 1, Status: "playing", CreatedAt: 1,
	}, snapshot); err != nil {
		t.Fatal(err)
	}
	for i, p := range pairs {
		next, event, err := rules.Apply(state, p.seat, json.RawMessage(p.action))
		if err != nil {
			t.Fatal(err)
		}
		ev := store.EventRecord{
			MatchID: matchID, Version: int64(i + 2), SeatID: string(p.seat), ActionID: fmt.Sprintf("a%d-%s", i+1, p.seat),
			ActionJSON: json.RawMessage(p.action), EventJSON: event,
		}
		if err := db.CommitTransition(ctx, store.TransitionRecord{
			MatchID: matchID, Version: ev.Version, Status: "playing", PlayersJSON: players, Event: &ev,
		}); err != nil {
			t.Fatal(err)
		}
		state = next
	}
}

func ptrInt64(v int64) *int64 { return &v }

// guandanFallbackMatch plays a deterministic guandan match to completion with
// FallbackAction, returning every (seat, action) in order.
func guandanFallbackMatch(t *testing.T) ([]seatAction, []engine.SeatID) {
	t.Helper()
	rules := guandan.New()
	seats := []engine.SeatID{"s0", "s1", "s2", "s3"}
	state, err := rules.Init(json.RawMessage(`{"startLevel":13}`), seats, []byte("secret-seed-bytes"))
	if err != nil {
		t.Fatal(err)
	}
	var out []seatAction
	for range 1500 {
		if rules.CheckResult(state).Finished {
			return out, seats
		}
		active := state.ActivePlayers()
		if len(active) == 0 {
			t.Fatal("no active player before finish")
		}
		move, err := guandan.FallbackAction(state, active[0])
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, seatAction{active[0], string(move)})
		next, _, err := rules.Apply(state, active[0], move)
		if err != nil {
			t.Fatal(err)
		}
		state = next
	}
	t.Fatal("guandan did not finish within 1500 fallback actions")
	return nil, nil
}

func decodeReplay(t *testing.T, body string) (store.MatchSummary, []ReplayFrame) {
	t.Helper()
	var resp struct {
		Match  store.MatchSummary `json:"match"`
		Frames []ReplayFrame      `json:"frames"`
	}
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatalf("decode replay: %v", err)
	}
	return resp.Match, resp.Frames
}

func TestListMatchesEmptyIsArray(t *testing.T) {
	server, _ := newTestServer(t)
	status, body := doRequest(t, server, http.MethodGet, "/api/matches", "")
	if status != http.StatusOK || !strings.Contains(body, `"matches":[]`) {
		t.Fatalf("empty list must be []: status %d body %s", status, body)
	}
}

func TestDeleteRoomAuthorizesHostAndRemovesRoom(t *testing.T) {
	server, db := newTestServer(t)
	host, err := db.CreateGuest(t.Context(), "host")
	if err != nil {
		t.Fatal(err)
	}
	guest, err := db.CreateGuest(t.Context(), "guest")
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, path, token, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		server.Config.Handler.ServeHTTP(rec, req)
		return rec
	}
	created := request(http.MethodPost, "/api/rooms", host.Token, `{"gameId":"chess"}`)
	var summary protocol.RoomSummary
	if err := json.Unmarshal(created.Body.Bytes(), &summary); err != nil || created.Code != http.StatusCreated || summary.ID == "" {
		t.Fatalf("create room: %d %s (%v)", created.Code, created.Body, err)
	}
	path := "/api/rooms/" + summary.ID
	for _, tc := range []struct {
		token   string
		status  int
		payload string
	}{
		{"", http.StatusUnauthorized, `"code":"unauthorized"`},
		{guest.Token, http.StatusForbidden, `"code":"forbidden","message":"only the host can close the room"`},
		{host.Token, http.StatusOK, `"status":"closed"`},
		{host.Token, http.StatusNotFound, `"code":"room_not_found","message":"room not found"`},
	} {
		rec := request(http.MethodDelete, path, tc.token, "")
		if rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.payload) {
			t.Fatalf("delete room: got %d %s, want %d with %s", rec.Code, rec.Body, tc.status, tc.payload)
		}
		if tc.status == http.StatusForbidden {
			live := request(http.MethodGet, path, "", "")
			if live.Code != http.StatusOK {
				t.Fatalf("denied delete removed the room: %d %s", live.Code, live.Body)
			}
		}
		if tc.status == http.StatusOK {
			list := request(http.MethodGet, "/api/rooms", "", "")
			if list.Code != http.StatusOK || strings.TrimSpace(list.Body.String()) != `{"rooms":[]}` {
				t.Fatalf("room remained listed after DELETE: %d %s", list.Code, list.Body)
			}
		}
	}
}

func TestGameRegistry(t *testing.T) {
	registry := newGameRegistry()
	for _, id := range []string{"chess", "xiangqi", "gomoku", "reversi", "jungle", "guandan", "doudizhu", "texas_holdem", "mahjong"} {
		if registry.Lookup(id) == nil {
			t.Errorf("game %s is not registered", id)
		}
	}
}

func TestReplayChessFinished(t *testing.T) {
	server, db := newTestServer(t)
	seats := []engine.SeatID{"s0", "s1"}
	// Fool's mate: f2f3 e7e5 g2g4 d8h4 — black mates on move 2.
	pairs := []seatAction{
		{"s0", `{"uci":"f2f3"}`}, {"s1", `{"uci":"e7e5"}`}, {"s0", `{"uci":"g2g4"}`}, {"s1", `{"uci":"d8h4"}`},
	}
	seedFinishedMatch(t, db, "R-chess-fin", chess.New(), "", seats, pairs)

	status, body := doRequest(t, server, http.MethodGet, "/api/matches/R-chess-fin/replay", "")
	if status != http.StatusOK {
		t.Fatalf("status %d body %s", status, body)
	}
	if strings.Contains(body, `"seed"`) || strings.Contains(body, "secret-seed-bytes") {
		t.Fatal("replay body leaks seed")
	}
	match, frames := decodeReplay(t, body)
	if match.Status != "finished" || match.GameID != "chess" || match.Version != 5 {
		t.Fatalf("match summary: %+v", match)
	}
	if len(frames) != 5 {
		t.Fatalf("frames: %d, want 5 (initial + 4 plies)", len(frames))
	}
	first, last := frames[0], frames[4]
	if first.Version != 1 || first.SeatID != "" || first.Result.Finished {
		t.Fatalf("first frame: %+v", first)
	}
	if last.Version != 5 || last.SeatID != "s1" || !last.Result.Finished ||
		last.Result.Reason != "checkmate" || len(last.Result.Winners) != 1 || last.Result.Winners[0] != "s1" {
		t.Fatalf("last frame: %+v", last)
	}
	var view map[string]any
	if err := json.Unmarshal(last.View, &view); err != nil {
		t.Fatal(err)
	}
}

func TestXiangqiHumanVersusBotReplay(t *testing.T) {
	server, db := newTestServer(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	guest, err := db.CreateGuest(ctx, "red")
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/api/rooms", strings.NewReader(`{"gameId":"xiangqi"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+guest.Token)
	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var created protocol.RoomSummary
	decodeErr := json.NewDecoder(resp.Body).Decode(&created)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusCreated || decodeErr != nil || created.GameID != "xiangqi" || created.SeatCount != 2 {
		t.Fatalf("create room: HTTP %d, %v, %+v", resp.StatusCode, decodeErr, created)
	}

	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	send := func(frame protocol.WSEnvelope) {
		t.Helper()
		if writeErr := wsjson.Write(ctx, ws, frame); writeErr != nil {
			t.Fatal(writeErr)
		}
	}
	var views []json.RawMessage
	readGame := func(version int64) protocol.GameState {
		t.Helper()
		for {
			var frame protocol.WSEnvelope
			if readErr := wsjson.Read(ctx, ws, &frame); readErr != nil {
				t.Fatalf("read game version %d: %v", version, readErr)
			}
			switch frame.Type {
			case "error":
				t.Fatalf("read game version %d: %s (%s)", version, frame.Message, frame.Code)
			case "game.state":
				var game protocol.GameState
				if decodeErr := json.Unmarshal(frame.Payload, &game); decodeErr != nil || game.Version != version {
					t.Fatalf("game version %d, want %d (%v)", game.Version, version, decodeErr)
				}
				views = append(views, game.View)
				return game
			}
		}
	}
	send(protocol.WSEnvelope{Type: "room.join", RoomID: created.ID, Token: guest.Token, Role: "player"})
	send(protocol.WSEnvelope{Type: "room.seat_config", Payload: json.RawMessage(`{"seatId":"s1","type":"bot","botLevel":3}`)})
	send(protocol.WSEnvelope{Type: "room.start"})
	game := readGame(1)
	var initial struct {
		Board [][]string `json:"board"`
		Turn  string     `json:"turn"`
	}
	if viewErr := json.Unmarshal(game.View, &initial); viewErr != nil || initial.Turn != "s0" ||
		len(initial.Board) != 10 || len(initial.Board[0]) != 9 || len(initial.Board[9]) != 9 ||
		initial.Board[0][4] != "K" || initial.Board[9][4] != "k" {
		t.Fatalf("initial Xiangqi view: %v, %s", viewErr, game.View)
	}
	for i := range 2 {
		var legal []string
		if legalErr := json.Unmarshal(game.LegalActions, &legal); legalErr != nil || len(legal) == 0 {
			t.Fatalf("red legal actions: %v, %s", legalErr, game.LegalActions)
		}
		move := "h2e2"
		if i > 0 {
			move = legal[0]
		}
		send(protocol.WSEnvelope{
			Type: "game.action", ActionID: fmt.Sprintf("red-%d", i), ExpectedVersion: &game.Version,
			Payload: fmt.Appendf(nil, `{"uci":%q}`, move),
		})
		readGame(game.Version + 1)
		game = readGame(game.Version + 2)
	}
	active, err := db.LoadActiveMatches(ctx)
	if err != nil || len(active) != 1 || len(active[0].Match.Seed) != 32 {
		t.Fatalf("load active match with private seed: %v, got %d matches", err, len(active))
	}
	send(protocol.WSEnvelope{Type: "game.resign"})
	final := readGame(6)
	if !final.Result.Finished || final.Result.Reason != "resign" || !slices.Equal(final.Result.Winners, []engine.SeatID{"s1"}) {
		t.Fatalf("live result: %+v", final.Result)
	}

	req, err = http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/api/matches/"+created.ID+"/replay", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err = server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("replay: HTTP %d, %v, %s", resp.StatusCode, err, body)
	}
	if bytes.Contains(body, []byte(`"seed"`)) || bytes.Contains(body, []byte(base64.StdEncoding.EncodeToString(active[0].Match.Seed))) {
		t.Fatal("replay exposes the private seed")
	}
	match, frames := decodeReplay(t, string(body))
	if match.ID != created.ID || match.GameID != "xiangqi" || match.Status != "finished" || match.Version != 6 || len(frames) != len(views) {
		t.Fatalf("replay summary: %+v, %d frames", match, len(frames))
	}
	wantSeats := []engine.SeatID{"", "s0", "s1", "s0", "s1", "s0"}
	for i, frame := range frames {
		isLast := i == len(frames)-1
		if frame.Version != int64(i+1) || frame.SeatID != wantSeats[i] || frame.Result.Finished != isLast || !bytes.Equal(frame.View, views[i]) {
			t.Fatalf("replay frame %d: %+v", i, frame)
		}
	}
	if result := frames[len(frames)-1].Result; result.Reason != final.Result.Reason || !slices.Equal(result.Winners, final.Result.Winners) {
		t.Fatalf("replay result: %+v, live result: %+v", result, final.Result)
	}
}

func TestReplayGuandanFinishedShowsHands(t *testing.T) {
	server, db := newTestServer(t)
	pairs, seats := guandanFallbackMatch(t)
	seedFinishedMatch(t, db, "R-guandan-fin", guandan.New(), `{"startLevel":13}`, seats, pairs)

	status, body := doRequest(t, server, http.MethodGet, "/api/matches/R-guandan-fin/replay", "")
	if status != http.StatusOK {
		t.Fatalf("status %d body %s", status, body)
	}
	if strings.Contains(body, `"seed"`) || strings.Contains(body, "secret-seed-bytes") {
		t.Fatal("replay body leaks seed")
	}
	match, frames := decodeReplay(t, body)
	if match.GameID != "guandan" || match.Status != "finished" {
		t.Fatalf("match: %+v", match)
	}
	if len(frames) != len(pairs)+1 {
		t.Fatalf("frames: %d, want %d", len(frames), len(pairs)+1)
	}
	last := frames[len(frames)-1]
	if last.Version != match.Version || !last.Result.Finished || len(last.Result.Winners) != 2 ||
		last.Result.Reason != "guandan_win" {
		t.Fatalf("last frame: %+v", last)
	}
	var view struct {
		Hands map[engine.SeatID][]json.RawMessage `json:"hands"`
	}
	if err := json.Unmarshal(last.View, &view); err != nil || len(view.Hands) != 4 {
		t.Fatalf("final view must carry four hands: %v (%s)", err, last.View)
	}
	for seat, hand := range view.Hands {
		if hand == nil {
			t.Fatalf("seat %s hand is null, want []", seat)
		}
	}
	// Earlier frames keep the public projection without hands.
	for i, f := range frames[:len(frames)-1] {
		if strings.Contains(string(f.View), `"hands"`) {
			t.Fatalf("frame %d exposes hands before the match is over", i+1)
		}
	}
}

func TestReplayDouDizhuFinishedShowsHands(t *testing.T) {
	rules := doudizhu.New()
	config := `{"firstBidMode":"seat0"}`
	seats := []engine.SeatID{"s0", "s1", "s2"}
	state, err := rules.Init(json.RawMessage(config), seats, []byte("secret-seed-bytes"))
	if err != nil {
		t.Fatal(err)
	}
	bid := `{"type":"bid","score":3}`
	state, _, err = rules.Apply(state, "s0", json.RawMessage(bid))
	if err != nil {
		t.Fatal(err)
	}
	view, err := rules.Project(state, "s0")
	if err != nil {
		t.Fatal(err)
	}
	var landlord struct {
		Hand []doudizhu.Card `json:"hand"`
	}
	if err := json.Unmarshal(view, &landlord); err != nil || len(landlord.Hand) != 20 {
		t.Fatalf("landlord hand: %s (%v)", view, err)
	}

	// Let the landlord clear the hand one single at a time while both peasants pass.
	pairs := []seatAction{{"s0", bid}}
	for i, card := range landlord.Hand {
		pairs = append(pairs, seatAction{"s0", fmt.Sprintf(`{"type":"play","cards":[%d]}`, card.ID)})
		if i < len(landlord.Hand)-1 {
			pairs = append(pairs, seatAction{"s1", `{"type":"pass"}`}, seatAction{"s2", `{"type":"pass"}`})
		}
	}
	last := finishedCardReplay(t, rules, config, seats, pairs, []int{0, 17, 17})
	if last.Result.Reason != "landlord_win" || !slices.Equal(last.Result.Winners, []engine.SeatID{"s0"}) {
		t.Fatalf("unexpected result: %+v", last.Result)
	}
}

func TestReplayHoldemFinishedShowsHands(t *testing.T) {
	seats := []engine.SeatID{"s0", "s1"}
	pairs := []seatAction{{"s0", `{"type":"all_in"}`}, {"s1", `{"type":"call"}`}}
	last := finishedCardReplay(t, holdem.New(), `{"startingStack":200}`, seats, pairs, []int{2, 2})
	if last.Result.Reason != "holdem_win" || len(last.Result.Winners) != 1 {
		t.Fatalf("unexpected result: %+v", last.Result)
	}
}

func finishedCardReplay(t *testing.T, rules engine.GameEngine, config string, seats []engine.SeatID,
	pairs []seatAction, handSizes []int,
) ReplayFrame {
	t.Helper()
	server, db := newTestServer(t)
	id := "R-" + rules.ID()
	seedFinishedMatch(t, db, id, rules, config, seats, pairs)

	status, body := doRequest(t, server, http.MethodGet, "/api/matches/"+id+"/replay", "")
	if status != http.StatusOK {
		t.Fatalf("status %d body %s", status, body)
	}
	if strings.Contains(body, `"seed"`) || strings.Contains(body, "secret-seed-bytes") ||
		strings.Contains(body, base64.StdEncoding.EncodeToString([]byte("secret-seed-bytes"))) {
		t.Fatal("replay body leaks seed")
	}
	match, frames := decodeReplay(t, body)
	if match.GameID != rules.ID() || match.Status != "finished" || len(frames) != len(pairs)+1 {
		t.Fatalf("match %+v, frames %d, want %d", match, len(frames), len(pairs)+1)
	}
	last := frames[len(frames)-1]
	if frames[0].Version != 1 || last.Version != match.Version || last.Version != int64(len(frames)) || !last.Result.Finished {
		t.Fatalf("invalid replay bounds: versions %d..%d, match version %d, result %+v",
			frames[0].Version, last.Version, match.Version, last.Result)
	}
	for _, frame := range frames[:len(frames)-1] {
		if strings.Contains(string(frame.View), `"hands"`) {
			t.Fatalf("frame %d reveals hands before the finish", frame.Version)
		}
	}
	var view struct {
		Hands map[engine.SeatID][]json.RawMessage `json:"hands"`
	}
	if err := json.Unmarshal(last.View, &view); err != nil || len(view.Hands) != len(seats) {
		t.Fatalf("invalid final hands: %s (%v)", last.View, err)
	}
	for i, seat := range seats {
		if hand := view.Hands[seat]; hand == nil || len(hand) != handSizes[i] {
			t.Errorf("seat %s hand = %s, want %d cards", seat, mustJSON(hand), handSizes[i])
		}
	}
	return last
}

func TestReplayInProgressIsForbidden(t *testing.T) {
	server, db := newTestServer(t)
	seats := []engine.SeatID{"s0", "s1"}
	seedPlayingMatch(t, db, "R-chess-live", chess.New(), "", seats, []seatAction{{"s0", `{"uci":"e2e4"}`}})

	status, body := doRequest(t, server, http.MethodGet, "/api/matches/R-chess-live/replay", "")
	if status != http.StatusForbidden || !strings.Contains(body, `"match_in_progress"`) {
		t.Fatalf("status %d body %s", status, body)
	}
	// The same match shows up in the listing, without seed.
	status, body = doRequest(t, server, http.MethodGet, "/api/matches", "")
	if status != http.StatusOK || !strings.Contains(body, "R-chess-live") || strings.Contains(body, `"seed"`) {
		t.Fatalf("list: status %d body %s", status, body)
	}
}

func TestReplayUnknownMatchIsNotFound(t *testing.T) {
	server, _ := newTestServer(t)
	status, body := doRequest(t, server, http.MethodGet, "/api/matches/R-nope/replay", "")
	if status != http.StatusNotFound || !strings.Contains(body, `"match_not_found"`) {
		t.Fatalf("status %d body %s", status, body)
	}
}

func TestRootServesPlaceholderWhenNotBuilt(t *testing.T) {
	// Whether internal/web/dist holds a real index.html depends on whether
	// `make build-web` has been run locally; the placeholder branch itself is
	// covered by internal/web's fstest tests. Here we only require that "/"
	// answers 200 with either the built SPA or the not-built hint.
	server, _ := newTestServer(t)
	status, body := doRequest(t, server, http.MethodGet, "/", "")
	if status != http.StatusOK {
		t.Fatalf("status %d body %q", status, body)
	}
	if !strings.Contains(body, "frontend not built") && !strings.Contains(body, "<html") {
		t.Fatalf("body %q is neither the not-built hint nor index.html", body)
	}
	// API routes still win over the SPA fallback.
	if status, _ := doRequest(t, server, http.MethodGet, "/healthz", ""); status != http.StatusOK {
		t.Fatalf("healthz shadowed by web handler: %d", status)
	}
}

func TestRegisterUCISelectsConfiguredBinaryOrFallback(t *testing.T) {
	var bots bot.Registry
	logger := zap.NewNop()
	missing := filepath.Join(t.TempDir(), "missing-engine")
	if pool := registerUCI(logger, &bots, "chess", "stockfish", missing, ""); pool != nil {
		t.Fatal("registered a nonexistent engine")
	}
	if _, ok := bots.Lookup("chess").(bot.FallbackBot); !ok {
		t.Fatal("missing engine did not leave the built-in fallback")
	}
	pool := registerUCI(logger, &bots, "xiangqi", "pikafish", os.Args[0], "/tmp/weights.nnue")
	if pool == nil || bots.Lookup("xiangqi") != pool {
		t.Fatal("configured binary was not registered")
	}
	t.Cleanup(func() { _ = pool.Close() })
}

func TestVersionEndpoint(t *testing.T) {
	server, _ := newTestServer(t)
	status, body := doRequest(t, server, http.MethodGet, "/api/version", "")
	if status != http.StatusOK {
		t.Fatalf("status %d body %s", status, body)
	}
	var resp protocol.VersionResponse
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatalf("decode: %v (%s)", err, body)
	}
	if resp.Version == "" || resp.Commit == "" || resp.BuiltAt == "" || resp.GoVersion == "" {
		t.Fatalf("version response has an empty field: %+v", resp)
	}
	if !strings.HasPrefix(resp.GoVersion, "go") {
		t.Fatalf("goVersion = %q, want a go toolchain version", resp.GoVersion)
	}
	// Keys must match the documented contract exactly.
	for _, key := range []string{`"version"`, `"commit"`, `"builtAt"`, `"goVersion"`} {
		if !strings.Contains(body, key) {
			t.Fatalf("body lacks %s: %s", key, body)
		}
	}
}

func TestHelpSmoke(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {"serve", "--help"}} {
		var out bytes.Buffer
		root := NewRootCmd()
		root.SetOut(&out)
		root.SetArgs(args)
		if err := root.Execute(); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if !strings.Contains(out.String(), "Usage:") {
			t.Fatalf("%v: no Usage in help: %q", args, out.String())
		}
	}
	var out bytes.Buffer
	root := NewRootCmd()
	root.SetOut(&out)
	root.SetArgs([]string{"serve", "--help"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	for _, flag := range []string{"--addr", "--db", "--stockfish", "--pikafish", "--pikafish-nnue"} {
		if !strings.Contains(out.String(), flag) {
			t.Fatalf("serve --help lacks %s: %s", flag, out.String())
		}
	}
}

func TestResolveEnginePathOrder(t *testing.T) {
	t.Setenv(engineEnvVar("stockfish"), "")
	t.Setenv("PATH", "")

	if got := resolveEnginePath("/explicit/stockfish", "stockfish"); got != "/explicit/stockfish" {
		t.Fatalf("flag must win: %q", got)
	}
	t.Setenv(engineEnvVar("stockfish"), "/from/env/stockfish")
	if got := resolveEnginePath("", "stockfish"); got != "/from/env/stockfish" {
		t.Fatalf("env must win over dirs: %q", got)
	}
	if got := resolveEnginePath("/explicit/stockfish", "stockfish"); got != "/explicit/stockfish" {
		t.Fatalf("flag must beat env: %q", got)
	}
	t.Setenv(engineEnvVar("stockfish"), "")

	// ./engines/<name> with a relative PATH hit resolves relative to cwd.
	dir := t.TempDir()
	engines := filepath.Join(dir, "engines")
	if err := os.MkdirAll(engines, 0o755); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(engines, "stockfish")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	// filepath.Join cleans the ./ prefix, so the hit is the relative
	// "engines/stockfish" (a slash in the name keeps it out of $PATH search).
	if got := resolveEnginePath("", "stockfish"); got != filepath.Join(localEnginesDir, "stockfish") {
		t.Fatalf("./engines lookup: %q, want %q", got, filepath.Join(localEnginesDir, "stockfish"))
	}

	// Nothing found anywhere: fall back to the bare name for a clear error.
	if err := os.Remove(bin); err != nil {
		t.Fatal(err)
	}
	if got := resolveEnginePath("", "stockfish"); got != "stockfish" {
		t.Fatalf("bare-name fallback: %q", got)
	}
}

func TestResolveNNUEOrder(t *testing.T) {
	t.Setenv(engineEnvVar(pikafishNNUEName), "")
	if got := resolveNNUE("/explicit.nnue", "/anywhere/pikafish"); got != "/explicit.nnue" {
		t.Fatalf("flag must win: %q", got)
	}
	t.Setenv(engineEnvVar(pikafishNNUEName), "/from/env.nnue")
	if got := resolveNNUE("", "/anywhere/pikafish"); got != "/from/env.nnue" {
		t.Fatalf("env must win: %q", got)
	}
	if got := resolveNNUE("/explicit.nnue", "/anywhere/pikafish"); got != "/explicit.nnue" {
		t.Fatalf("flag must beat env: %q", got)
	}
	t.Setenv(engineEnvVar(pikafishNNUEName), "")

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, pikafishNNUEName), []byte("net"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	// Next to the binary beats ./engines/pikafish.nnue.
	if err := os.MkdirAll(filepath.Join(dir, localEnginesDir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, localEnginesDir, pikafishNNUEName), []byte("local"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := resolveNNUE("", filepath.Join(dir, "pikafish")); got != filepath.Join(dir, pikafishNNUEName) {
		t.Fatalf("binary-dir nnue must win: %q", got)
	}
	// Without a sibling file, ./engines is used.
	if got := resolveNNUE("", filepath.Join(t.TempDir(), "pikafish")); got != filepath.Join(localEnginesDir, pikafishNNUEName) {
		t.Fatalf("./engines nnue: %q", got)
	}
	// Nothing found: empty, so the engine keeps its default network.
	if err := os.Remove(filepath.Join(dir, localEnginesDir, pikafishNNUEName)); err != nil {
		t.Fatal(err)
	}
	if got := resolveNNUE("", filepath.Join(t.TempDir(), "pikafish")); got != "" {
		t.Fatalf("no nnue must be empty: %q", got)
	}
}

// newMahjongTestServer is newTestServer with the built-in Mahjong AI
// registered, so an all-bot room can play itself through the real HTTP mux.
func newMahjongTestServer(t *testing.T) (*httptest.Server, *store.Store) {
	t.Helper()
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "mahjong-selfplay.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	registry := newGameRegistry()
	var bots bot.Registry
	bots.Register("mahjong", mahjong_ai.New())
	manager := room.NewManager(t.Context(), db, registry, zap.NewNop(), bot.NewScheduler(0, 10*time.Second), &bots)
	t.Cleanup(manager.Close)
	server := httptest.NewServer(newHTTPMux(db, manager, registry, zap.NewNop()))
	t.Cleanup(server.Close)
	return server, db
}

// TestMahjongRoomReplayRedactsPrivateSubmissions runs a whole Sichuan hand in a
// real all-bot room and then reads it back from the public replay endpoint: the
// swap-three and choose-void submissions must arrive stripped to their action
// type, no private tiles anywhere, and only the final frame carrying hands.
func TestMahjongRoomReplayRedactsPrivateSubmissions(t *testing.T) {
	server, db := newMahjongTestServer(t)
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	host, err := db.CreateGuest(ctx, "host")
	if err != nil {
		t.Fatal(err)
	}
	create, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/api/rooms",
		strings.NewReader(`{"gameId":"mahjong","config":{"variant":"sichuan","matchLength":"single"}}`))
	if err != nil {
		t.Fatal(err)
	}
	create.Header.Set("Authorization", "Bearer "+host.Token)
	resp, err := server.Client().Do(create)
	if err != nil {
		t.Fatal(err)
	}
	var created protocol.RoomSummary
	decodeErr := json.NewDecoder(resp.Body).Decode(&created)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusCreated || decodeErr != nil || created.GameID != "mahjong" || created.SeatCount != 4 {
		t.Fatalf("create room: HTTP %d, %v, %+v", resp.StatusCode, decodeErr, created)
	}

	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	send := func(frame protocol.WSEnvelope) {
		t.Helper()
		if writeErr := wsjson.Write(ctx, ws, frame); writeErr != nil {
			t.Fatal(writeErr)
		}
	}
	send(protocol.WSEnvelope{Type: "room.join", RoomID: created.ID, Token: host.Token, Role: "spectator"})
	for i := range created.SeatCount {
		send(protocol.WSEnvelope{
			Type: "room.seat_config", Payload: fmt.Appendf(nil, `{"seatId":"s%d","type":"bot","botLevel":3}`, i),
		})
	}
	send(protocol.WSEnvelope{Type: "room.start"})
	var final protocol.GameState
	for {
		var frame protocol.WSEnvelope
		if readErr := wsjson.Read(ctx, ws, &frame); readErr != nil {
			t.Fatalf("read game state: %v", readErr)
		}
		switch frame.Type {
		case "error":
			t.Fatalf("room error: %s (%s)", frame.Message, frame.Code)
		case "game.state":
			if decodeErr = json.Unmarshal(frame.Payload, &final); decodeErr != nil {
				t.Fatalf("decode game state: %v", decodeErr)
			}
			var view struct {
				Hands map[engine.SeatID][]json.RawMessage `json:"hands"`
				Phase string                              `json:"phase"`
			}
			if decodeErr = json.Unmarshal(final.View, &view); decodeErr != nil {
				t.Fatalf("decode spectator view: %v", decodeErr)
			}
			if len(view.Hands) != 0 || strings.Contains(string(final.View), `"dealKey"`) {
				t.Fatalf("the live spectator view leaked private state: %s", final.View)
			}
		}
		if final.Result.Finished {
			break
		}
	}
	if final.Result.Reason != "mahjong_sichuan" || len(final.Result.Winners) == 0 {
		t.Fatalf("live result: %+v", final.Result)
	}

	status, body := doRequest(t, server, http.MethodGet, "/api/matches/"+created.ID+"/replay", "")
	if status != http.StatusOK {
		t.Fatalf("replay: status %d body %s", status, body)
	}
	if strings.Contains(body, "secret-seed-bytes") || strings.Contains(body, `"dealKey"`) {
		t.Fatal("the replay body leaks the deal key or seed")
	}
	match, frames := decodeReplay(t, body)
	if match.GameID != "mahjong" || match.Status != "finished" || match.Version != final.Version ||
		len(frames) != int(final.Version) {
		t.Fatalf("replay summary: %+v with %d frames, want %d", match, len(frames), final.Version)
	}

	persisted, err := db.LoadReplay(t.Context(), created.ID)
	if err != nil {
		t.Fatal(err)
	}
	committed := make(map[int64]json.RawMessage, len(persisted.Events))
	for _, ev := range persisted.Events {
		committed[ev.Version] = ev.ActionJSON
	}
	privateTypes := map[string]bool{"swap_submit": true, "void_submit": true, "claim_submit": true}
	privateCounts := make(map[string]int, len(privateTypes))
	privateFrames := 0
	for _, frame := range frames[1:] {
		var event struct {
			Type    string          `json:"type"`
			Private bool            `json:"private"`
			Tiles   json.RawMessage `json:"tiles"`
			Suit    *int            `json:"suit"`
		}
		if err = json.Unmarshal(frame.Event, &event); err != nil {
			t.Fatalf("frame %d event: %v (%s)", frame.Version, err, frame.Event)
		}
		var action map[string]json.RawMessage
		if err = json.Unmarshal(frame.Action, &action); err != nil {
			t.Fatalf("frame %d action: %v (%s)", frame.Version, err, frame.Action)
		}
		if !event.Private {
			if privateTypes[event.Type] {
				t.Fatalf("frame %d is not marked private: %s", frame.Version, frame.Event)
			}
			// Public actions arrive exactly as persisted, so no existing game
			// replay changed shape.
			if string(frame.Action) != string(committed[frame.Version]) {
				t.Fatalf("frame %d action = %s, want the persisted %s", frame.Version, frame.Action, committed[frame.Version])
			}
			continue
		}
		privateFrames++
		privateCounts[event.Type]++
		if !privateTypes[event.Type] || len(event.Tiles) != 0 || event.Suit != nil {
			t.Fatalf("frame %d leaks a private event payload: %s", frame.Version, frame.Event)
		}
		if len(action) != 1 || action["type"] == nil {
			t.Fatalf("frame %d action was not redacted to its type: %s", frame.Version, frame.Action)
		}
	}
	t.Logf("%d of %d replay frames carried a redacted private submission (%v)", privateFrames, len(frames)-1, privateCounts)
	if privateCounts["swap_submit"] != 3 || privateCounts["void_submit"] != 3 {
		t.Fatalf("Sichuan hand redacted %v, want 3 swap_submit + 3 void_submit (plus any claim_submit)", privateCounts)
	}
	var view struct {
		Hands map[engine.SeatID][]json.RawMessage `json:"hands"`
	}
	if err = json.Unmarshal(frames[len(frames)-1].View, &view); err != nil || len(view.Hands) != 4 {
		t.Fatalf("the final frame must carry every hand: %v (%s)", err, frames[len(frames)-1].View)
	}
	for _, frame := range frames[:len(frames)-1] {
		if strings.Contains(string(frame.View), `"hands"`) {
			t.Fatalf("frame %d exposes hands before the match ended", frame.Version)
		}
	}
}

// TestPublicEventPrivacyPerEngine pins the projection the replay relies on: the
// five pre-existing games keep their persisted events byte for byte (a Guandan
// return-of-tribute only drops its card, which the public view never shows),
// while Mahjong's secret submissions lose their payload and take the action
// down to its type.
func TestPublicEventPrivacyPerEngine(t *testing.T) {
	unchanged := []struct {
		name  string
		rules engine.GameEngine
		event string
	}{
		{"chess", chess.New(), `{"type":"move","uci":"e2e4"}`},
		{"xiangqi", xiangqi.New(), `{"type":"move","uci":"h2e2"}`},
		{"doudizhu", doudizhu.New(), `{"type":"play","seat":"s0","cards":[1,2,3]}`},
		{"texas_holdem", holdem.New(), `{"type":"action","action":"fold","label":"弃牌"}`},
		{"guandan-play", guandan.New(), `{"type":"play","seat":"s1","cards":[{"id":7,"rank":5,"suit":"S"}]}`},
	}
	for _, tc := range unchanged {
		got, private, err := publicEvent(tc.rules, json.RawMessage(tc.event))
		if err != nil || private || string(got) != tc.event {
			t.Fatalf("%s event changed: %s (private=%v)", tc.name, got, private)
		}
	}
	// A Guandan tribute return loses the returned card, which is hidden
	// information until the card is played.
	returned := `{"type":"return_tribute","fromSeat":"s1","toSeat":"s0","card":{"id":7,"rank":5,"suit":"S"}}`
	got, private, err := publicEvent(guandan.New(), json.RawMessage(returned))
	if err != nil || private || strings.Contains(string(got), `"card"`) || !strings.Contains(string(got), `"return_tribute"`) {
		t.Fatalf("guandan tribute return was not reduced to its seats: %s", got)
	}

	// Mahjong marks every submission whose payload is secret.
	for _, tc := range []struct {
		name, event, action, want string
	}{
		{
			"swap_submit", `{"type":"swap_submit","seat":"s1","private":true}`,
			`{"type":"swap_three","tiles":[1,2,3]}`, `{"type":"swap_three"}`,
		},
		{
			"void_submit", `{"type":"void_submit","seat":"s2","private":true}`,
			`{"type":"choose_void","suit":1}`, `{"type":"choose_void"}`,
		},
		{
			"claim_submit", `{"type":"claim_submit","seat":"s3","private":true}`,
			`{"type":"ron","windowId":4}`, `{"type":"ron"}`,
		},
	} {
		event, private, projErr := publicEvent(mahjong.New(), json.RawMessage(tc.event))
		if projErr != nil || !private || strings.Contains(string(event), `"private":false`) {
			t.Fatalf("%s was not reported private: %s (%v)", tc.name, event, projErr)
		}
		action := publicAction(json.RawMessage(tc.action), private)
		if string(action) != tc.want {
			t.Fatalf("%s action = %s, want %s", tc.name, action, tc.want)
		}
	}
	// A public Mahjong action keeps its full payload.
	discard, masked, err := publicEvent(mahjong.New(), json.RawMessage(`{"type":"discard","seat":"s0","tile":{"id":5,"kind":2}}`))
	if err != nil || masked || !strings.Contains(string(discard), `"tile"`) {
		t.Fatalf("a public discard was reduced: %s", discard)
	}
	if action := publicAction(json.RawMessage(`{"type":"discard","tile":5}`), masked); string(action) != `{"type":"discard","tile":5}` {
		t.Fatalf("a public action was redacted: %s", action)
	}
}
