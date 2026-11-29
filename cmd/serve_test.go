package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.uber.org/zap"

	"github.com/nerdneilsfield/boardgame-hub/internal/bot"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine/chess"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine/guandan"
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
	var registry engine.Registry
	registry.Register(chess.New())
	registry.Register(guandan.New())
	manager := room.NewManager(t.Context(), db, &registry, zap.NewNop(), nil, nil)
	t.Cleanup(manager.Close)
	server := httptest.NewServer(newHTTPMux(db, manager, &registry, zap.NewNop()))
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
	server, _ := newTestServer(t)
	status, body := doRequest(t, server, http.MethodGet, "/", "")
	if status != http.StatusOK || !strings.Contains(body, "frontend not built") {
		t.Fatalf("status %d body %q", status, body)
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
