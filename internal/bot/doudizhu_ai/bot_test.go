package doudizhu_ai

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/nerdneilsfield/boardgame-hub/internal/bot"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine/doudizhu"
	esrrhs "github.com/nerdneilsfield/boardgame-hub/third_party/esrrhs-doudizhu_ai-f21caa0"
)

var testSeats = []engine.SeatID{"s0", "s1", "s2"}

// cardFor builds a card from its rank, taking a fresh suit per repeat.
func cardFor(rank, occurrence int) doudizhu.Card {
	if rank >= 15 {
		return doudizhu.ParseCard(52 + rank - 15)
	}
	return doudizhu.ParseCard(occurrence*13 + rank - 2)
}

func handOf(ranks ...int) []doudizhu.Card {
	used := make(map[int]int, len(ranks))
	out := make([]doudizhu.Card, 0, len(ranks))
	for _, rank := range ranks {
		out = append(out, cardFor(rank, used[rank]))
		used[rank]++
	}
	return out
}

func TestEmbeddedWeights(t *testing.T) {
	for role, want := range []string{
		"26119fd78e176d28523e68d9b70320d9883da53eb7a2798697332a4ca02df782",
		"3284f4c76f11b0827132b656ee226ba59d486a5af2568f58ef1440d65f6655dc",
		"89b827e288c50bfa2eb98b42e10677b71ecd1064c396df78622a7f136f15e9f5",
	} {
		name := filepath.Join("../../../third_party/esrrhs-doudizhu_ai-f21caa0", esrrhs.DefaultModelRel, fmt.Sprintf("actor%d_ts.pt", role))
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprintf("%x", sha256.Sum256(data)); got != want {
			t.Fatalf("role %d model SHA-256 = %s, want %s", role, got, want)
		}
	}
	t.Chdir(t.TempDir())
	policy, err := esrrhs.LoadEmbedded()
	if err != nil || policy == nil {
		t.Fatalf("load embedded model with empty working directory: %v", err)
	}
	again, err := esrrhs.LoadEmbedded()
	if err != nil || again != policy {
		t.Fatalf("embedded policy was not shared: %v", err)
	}
}

// This fixture holds complete deals only inside the rules engine. The bot
// receives the real engine projection on each turn.
func playingFixture(t *testing.T, ranks [3][]int, bottomRanks []int) (engine.GameEngine, engine.GameState) {
	t.Helper()
	const landlord = 1
	var hands [3][]int
	var taken [54]bool
	var copies [17]int
	for i, hand := range ranks {
		for _, rank := range hand {
			id := cardFor(rank, copies[rank]).ID
			if id < 0 || id >= len(taken) || taken[id] {
				t.Fatalf("invalid fixture card rank %d for seat %d", rank, i)
			}
			hands[i] = append(hands[i], id)
			taken[id] = true
			copies[rank]++
		}
	}
	for i, size := range [3]int{17, 20, 17} {
		for id, used := range taken {
			if len(hands[i]) == size {
				break
			}
			if !used {
				hands[i] = append(hands[i], id)
				taken[id] = true
			}
		}
	}
	kitty := fixtureCards(t, hands[landlord], bottomRanks)
	snapshot, err := json.Marshal(map[string]any{
		"seats": testSeats, "hands": hands, "kitty": kitty,
		"phase": "playing", "turn": landlord, "landlord": landlord, "winner": -1,
		"baseScore": 3, "multiplier": 3, "shuffleMode": "standard", "firstBidMode": "seat0",
	})
	if err != nil {
		t.Fatal(err)
	}
	game := doudizhu.New()
	state, err := game.UnmarshalState(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	return game, state
}

func fixtureCards(t *testing.T, hand []int, ranks []int) []int {
	t.Helper()
	ids := make([]int, 0, len(ranks))
	for _, rank := range ranks {
		index := slices.IndexFunc(hand, func(id int) bool {
			return !slices.Contains(ids, id) && doudizhu.ParseCard(id).Rank == rank
		})
		if index < 0 {
			t.Fatalf("missing rank %d in fixture hand %v", rank, hand)
		}
		ids = append(ids, hand[index])
	}
	slices.Sort(ids)
	return ids
}

func projectedRequest(t *testing.T, game engine.GameEngine, state engine.GameState, level int) bot.DecideRequest {
	t.Helper()
	seat := state.ActivePlayers()[0]
	view, err := game.Project(state, seat)
	if err != nil {
		t.Fatal(err)
	}
	legal, err := game.LegalActions(state, seat)
	if err != nil {
		t.Fatal(err)
	}
	return bot.DecideRequest{GameID: game.ID(), SeatID: seat, View: view, LegalActions: legal, Level: level}
}

func fixturePlay(t *testing.T, game engine.GameEngine, state engine.GameState, ranks ...int) engine.GameState {
	t.Helper()
	req := projectedRequest(t, game, state, 5)
	_, view, err := parseRequest(req)
	if err != nil {
		t.Fatal(err)
	}
	hand := make([]int, len(view.Hand))
	for i, card := range view.Hand {
		hand[i] = card.ID
	}
	action := playAction{Type: "pass"}
	if len(ranks) > 0 {
		action = playAction{Type: "play", Cards: fixtureCards(t, hand, ranks)}
	}
	raw, err := json.Marshal(action)
	if err != nil {
		t.Fatal(err)
	}
	next, _, err := game.Apply(state, req.SeatID, raw)
	if err != nil {
		t.Fatalf("%s %s: %v", req.SeatID, raw, err)
	}
	return next
}

func TestNeuralGoldenParity(t *testing.T) {
	// First four decisions in upstream data/golden/golden24.txt.gz, game 0.
	game, state := playingFixture(t, [3][]int{
		{3, 3, 5, 6, 7, 7, 8, 8, 9, 10, 11, 11, 12, 12, 13, 2, 15},
		{3, 3, 4, 4, 4, 5, 5, 6, 6, 6, 8, 9, 10, 10, 10, 11, 13, 14, 14, 16},
		{4, 5, 7, 7, 8, 9, 9, 11, 12, 12, 13, 13, 14, 14, 2, 2, 2},
	}, []int{4, 10, 13})
	for step, tc := range []struct {
		ranks []int
		logit float64
	}{
		{[]int{3, 3, 4, 4, 5, 5}, -214.107498},
		{[]int{12, 12, 13, 13, 14, 14}, -142.271713},
		{nil, -193.376572},
		{nil, -196.821167},
	} {
		req := projectedRequest(t, game, state, 5)
		hints, view, err := parseRequest(req)
		if err != nil {
			t.Fatal(err)
		}
		plays, err := scoreNeural(req.SeatID, view, hints)
		if err != nil {
			t.Fatal(err)
		}
		var hand []int
		for _, card := range view.Hand {
			hand = append(hand, card.ID)
		}
		want := fixtureCards(t, hand, tc.ranks)
		if !slices.Equal(plays[0].Cards, want) || math.Abs(plays[0].score-tc.logit) >= 1e-3 {
			t.Fatalf("step %d: got %v at %.6f, want %v at %.6f", step, plays[0].Cards, plays[0].score, want, tc.logit)
		}
		state = fixturePlay(t, game, state, tc.ranks...)
	}
}

func TestNeuralPublicHistory(t *testing.T) {
	game, state := playingFixture(t, [3][]int{
		{9, 9, 9, 9},
		{3, 3, 3, 4, 4, 4, 5, 6, 13, 14, 2},
		{15, 16, 7, 7, 7, 7, 8, 10},
	}, []int{13, 14, 2})
	for _, ranks := range [][]int{{3, 3, 3, 4, 4, 4, 5, 6}, nil, {9, 9, 9, 9}, nil, {15, 16}, nil, nil} {
		state = fixturePlay(t, game, state, ranks...)
	}
	req := projectedRequest(t, game, state, 5)
	_, view, err := parseRequest(req)
	if err != nil {
		t.Fatal(err)
	}
	public, err := neuralView(req.SeatID, view)
	if err != nil {
		t.Fatal(err)
	}
	if req.SeatID != "s2" || public.LastMove() != nil || public.PassCount() != 0 {
		t.Fatalf("two passes should return the lead to s2, got %s, %v", req.SeatID, public.LastMove())
	}
	if got := public.MoveHistory(); len(got) != 7 {
		t.Fatalf("history length %d, want 7", len(got))
	} else {
		for i, want := range []esrrhs.CardType{
			esrrhs.CardAirplanePlusSingles, esrrhs.CardPass, esrrhs.CardBomb,
			esrrhs.CardPass, esrrhs.CardRocket, esrrhs.CardPass, esrrhs.CardPass,
		} {
			if got[i].Type() != want || got[i].PlayerID() != (i+1)%3 {
				t.Fatalf("history move %d: %v", i, got[i])
			}
		}
		if got[4].Counts() != (rankCounts{13: 1, 14: 1}) {
			t.Fatalf("rocket rank mapping: %v", got[4].Counts())
		}
	}
	if public.BottomCounts() != (rankCounts{10: 1, 11: 1, 12: 1}) {
		t.Fatalf("kitty rank mapping: %v", public.BottomCounts())
	}
	state = fixturePlay(t, game, state, 7, 7, 7, 7, 8, 10)
	req = projectedRequest(t, game, state, 5)
	_, view, err = parseRequest(req)
	if err != nil {
		t.Fatal(err)
	}
	public, err = neuralView(req.SeatID, view)
	if err != nil {
		t.Fatal(err)
	}
	if public.LastMove().Type() != esrrhs.CardFourPlusTwo || len(public.MoveHistory()) != 8 {
		t.Fatalf("four-with-two was not reconstructed: %v", public.LastMove())
	}
}

func TestNeuralScoresLocalAirplaneWithCoreWing(t *testing.T) {
	ranks := []int{3, 3, 3, 3, 4, 4, 4, 5}
	game, state := playingFixture(t, [3][]int{nil, append(slices.Clone(ranks), 13, 14, 2), nil}, []int{13, 14, 2})
	req := projectedRequest(t, game, state, 5)
	hints, view, err := parseRequest(req)
	if err != nil {
		t.Fatal(err)
	}
	want, err := countRanks(handOf(ranks...))
	if err != nil {
		t.Fatal(err)
	}
	plays, err := scoreNeural(req.SeatID, view, hints)
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, play := range plays {
		var cards rankCounts
		for _, id := range play.Cards {
			cards[rankIndex(doudizhu.ParseCard(id).Rank)]++
		}
		if cards == want {
			found++
			action, err := json.Marshal(actionFor(play.Candidate))
			if err != nil {
				t.Fatal(err)
			}
			if err := game.Validate(state, req.SeatID, action); err != nil {
				t.Fatal(err)
			}
		}
	}
	if found != 1 {
		t.Fatalf("core-wing airplane scored %d times, want once", found)
	}
}

func TestNeuralHintsUseOnlyOwnProjection(t *testing.T) {
	game, state := playingFixture(t, [3][]int{{}, {13, 14, 2}, {}}, []int{13, 14, 2})
	req := projectedRequest(t, game, state, 5)
	hints, view, err := parseRequest(req)
	if err != nil {
		t.Fatal(err)
	}
	ranked, err := scoreNeural(req.SeatID, view, hints)
	if err != nil {
		t.Fatal(err)
	}
	analyzer := New().(bot.HintAnalyzer)
	top, err := analyzer.Analyze(t.Context(), req, 3)
	if err != nil || len(top.Lines) != 3 {
		t.Fatalf("neural top 3: %+v, %v", top, err)
	}
	for i, line := range top.Lines {
		want, marshalErr := json.Marshal(actionFor(ranked[i].Candidate))
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		if !bytes.Equal(line.Action, want) || line.ScoreCP == nil || line.Label == "" || line.Reason == "" {
			t.Fatalf("line %d does not match neural ranking: %+v", i, line)
		}
		if validateErr := game.Validate(state, req.SeatID, line.Action); validateErr != nil {
			t.Fatalf("line %d is illegal: %v", i, validateErr)
		}
	}
	req.View = append(bytes.Clone(req.View[:len(req.View)-1]), `,"hands":{"s0":[{"id":18,"rank":7}]},"dealKey":[9]}`...)
	extra, err := analyzer.Analyze(t.Context(), req, 3)
	if err != nil {
		t.Fatal(err)
	}
	for i, line := range extra.Lines {
		if !bytes.Equal(line.Action, top.Lines[i].Action) || *line.ScoreCP != *top.Lines[i].ScoreCP {
			t.Fatalf("non-public JSON changed the analysis: %+v", extra)
		}
	}
}

func TestDifficultyCalibration(t *testing.T) {
	const deals = 10
	game := doudizhu.New()
	p := New()
	if _, err := esrrhs.LoadEmbedded(); err != nil {
		t.Fatal(err)
	}
	type results struct {
		wins, points int
		latency      []time.Duration
	}
	var stats [6]results
	record := func(level int, seat engine.SeatID, result *engine.GameResult) {
		stake := 1
		if seat == testSeats[0] {
			stake = 2
		}
		if slices.Contains(result.Winners, seat) {
			stats[level].wins++
			stats[level].points += stake
		} else {
			stats[level].points -= stake
		}
	}
	started := time.Now()
	for deal := range deals {
		initial, err := game.Init(json.RawMessage(`{"firstBidMode":"seat0"}`), testSeats, fmt.Appendf(nil, "difficulty-%d", deal))
		if err != nil {
			t.Fatal(err)
		}
		// Compare play after the same bid. Each challenger takes all three
		// roles on each deal against the otherwise unchanged legacy lineup.
		opening, _, err := game.Apply(initial, testSeats[0], json.RawMessage(`{"type":"bid","score":3}`))
		if err != nil {
			t.Fatal(err)
		}
		// The all-legacy control is identical for every challenger seat.
		control := calibrationGame(t, game, opening, p, "", 0, &stats[0].latency)
		for _, challenger := range testSeats {
			record(0, challenger, control)
			for level := 1; level < len(stats); level++ {
				result := calibrationGame(t, game, opening, p, challenger, level, &stats[level].latency)
				record(level, challenger, result)
			}
		}
	}
	const gamesPerLevel = deals * 3
	t.Logf("%d fixed deals, %d matches per level, %s total", deals, gamesPerLevel, time.Since(started).Round(time.Millisecond))
	for level, stats := range stats {
		slices.Sort(stats.latency)
		p50 := stats.latency[(len(stats.latency)-1)*50/100]
		p95 := stats.latency[(len(stats.latency)-1)*95/100]
		t.Logf("level %d: %d/%d wins (%.1f%%), normalized points %+d, decision p50 %s, p95 %s", level, stats.wins, gamesPerLevel,
			100*float64(stats.wins)/gamesPerLevel, stats.points, p50.Round(time.Microsecond), p95.Round(time.Microsecond))
		if p95 > 50*time.Millisecond {
			t.Errorf("level %d p95 %s exceeds 50ms", level, p95)
		}
	}
	if stats[5].wins <= stats[3].wins || stats[3].wins <= stats[1].wins || stats[5].wins <= stats[2].wins {
		t.Error("expected master > normal > beginner and master > easy")
	}
	if stats[5].wins-stats[0].wins < gamesPerLevel/10 {
		t.Error("expected master to win at least 10 percentage points more than legacy")
	}
}

func calibrationGame(t *testing.T, game engine.GameEngine, state engine.GameState, p bot.Bot,
	challenger engine.SeatID, level int, latency *[]time.Duration,
) *engine.GameResult {
	t.Helper()
	for steps := 0; steps < 200; steps++ {
		if result := game.CheckResult(state); result.Finished {
			return result
		}
		req := projectedRequest(t, game, state, level)
		started := time.Now()
		var action json.RawMessage
		var err error
		if req.SeatID == challenger {
			action, err = p.Decide(t.Context(), req)
		} else {
			var hints legalHints
			var view seatView
			hints, view, err = parseRequest(req)
			if err == nil {
				var pick doudizhu.Candidate
				pick, err = choosePlay(req.SeatID, view, hints)
				if err == nil {
					action, err = json.Marshal(actionFor(pick))
				}
			}
		}
		if req.SeatID == challenger || level == 0 {
			*latency = append(*latency, time.Since(started))
		}
		if err != nil {
			t.Fatal(err)
		}
		state, _, err = game.Apply(state, req.SeatID, action)
		if err != nil {
			t.Fatalf("level %d step %d by %s: %s: %v", level, steps, req.SeatID, action, err)
		}
	}
	t.Fatalf("level %d did not finish within 200 moves", level)
	return nil
}

func TestSelfPlayFinishesCleanly(t *testing.T) {
	ctx := context.Background()
	for seed := range 20 {
		game := doudizhu.New()
		player := New()
		state, err := game.Init(
			json.RawMessage(`{"shuffleMode":"standard"}`), testSeats,
			[]byte(fmt.Sprintf("selfplay-%d", seed)),
		)
		if err != nil {
			t.Fatalf("seed %d: init: %v", seed, err)
		}
		steps := 0
		for {
			result := game.CheckResult(state)
			if result.Finished {
				break
			}
			active := state.ActivePlayers()
			if len(active) != 1 {
				t.Fatalf("seed %d: %d active seats", seed, len(active))
			}
			seat := active[0]
			view, projectErr := game.Project(state, seat)
			if projectErr != nil {
				t.Fatalf("seed %d: project: %v", seed, projectErr)
			}
			legal, legalErr := game.LegalActions(state, seat)
			if legalErr != nil {
				t.Fatalf("seed %d: legal: %v", seed, legalErr)
			}
			action, decideErr := player.Decide(ctx, bot.DecideRequest{
				GameID: "doudizhu", SeatID: seat, View: view, LegalActions: legal,
			})
			if decideErr != nil {
				t.Fatalf("seed %d: decide: %v", seed, decideErr)
			}
			if validateErr := game.Validate(state, seat, action); validateErr != nil {
				t.Fatalf("seed %d step %d: illegal %s: %v", seed, steps, action, validateErr)
			}
			next, _, applyErr := game.Apply(state, seat, action)
			if applyErr != nil {
				t.Fatalf("seed %d step %d: apply: %v", seed, steps, applyErr)
			}
			state = next
			steps++
			if steps > 400 {
				t.Fatalf("seed %d: match did not finish in %d steps", seed, steps)
			}
		}
		final := game.CheckResult(state)
		if len(final.Winners) != 1 && len(final.Winners) != 2 {
			t.Fatalf("seed %d: winners %v", seed, final.Winners)
		}
		if final.Reason != "landlord_win" && final.Reason != "peasants_win" {
			t.Fatalf("seed %d: reason %q", seed, final.Reason)
		}
		// The winner's hand must be empty.
		raw, err := game.(engine.SpectatorProjector).ProjectSpectator(state, "all")
		if err != nil {
			t.Fatalf("seed %d: spectator: %v", seed, err)
		}
		var view struct {
			Hands map[engine.SeatID][]doudizhu.Card `json:"hands"`
		}
		if err := json.Unmarshal(raw, &view); err != nil {
			t.Fatal(err)
		}
		// The seat that ran out is a winner; its partner may still hold cards.
		emptied := false
		for _, winner := range final.Winners {
			if len(view.Hands[winner]) == 0 {
				emptied = true
			}
		}
		if !emptied {
			t.Fatalf("seed %d: no winner emptied their hand (%v)", seed, final.Winners)
		}
	}
}

func TestBiddingHeuristic(t *testing.T) {
	for _, tc := range []struct {
		name  string
		ranks []int
		want  int
	}{
		{"weak hand passes", []int{3, 4, 5, 6, 7, 8, 9, 10, 11}, 0},
		{"two jokers and a bomb bid three", []int{16, 15, 2, 2, 2, 2, 14}, 3},
		{"moments below the top tier bid two", []int{2, 2, 2, 14, 14, 13, 12}, 2},
		{"a single joker bids one", []int{16, 5, 6, 7, 8, 9}, 1},
		{"joker plus bomb bids three", []int{16, 2, 2, 2, 2, 9, 8}, 3},
	} {
		if got := chooseBid(handOf(tc.ranks...), []int{0, 1, 2, 3}); got != tc.want {
			t.Fatalf("%s: bid %d, want %d", tc.name, got, tc.want)
		}
	}
	if got := chooseBid(handOf(2, 2, 2, 14, 14, 13, 12), []int{0, 3}); got != 0 {
		t.Fatalf("wanted a 2 but only {0,3} was allowed, bid %d", got)
	}
	if got := chooseBid(handOf(16, 15, 2, 2, 2, 2, 14), []int{0, 2, 3}); got != 3 {
		t.Fatalf("strong hand should take the top allowed bid, got %d", got)
	}
}

func TestPeasantYieldsToRunningTeammate(t *testing.T) {
	view := seatView{
		Phase: "playing", Seats: testSeats,
		Hand:       handOf(4, 4, 7, 9, 11),
		HandCounts: map[engine.SeatID]int{"s0": 17, "s1": 3, "s2": 5},
		Landlord:   "s0",
		LastPlay: &lastPlay{
			Seat:    "s1",
			Pattern: doudizhu.Pattern{Type: doudizhu.TypePair, MainRank: 3, Length: 2, BombTier: 0},
		},
	}
	pick, err := choosePlay("s2", view, legalHints{Phase: "playing", CanPass: true})
	if err != nil {
		t.Fatal(err)
	}
	if pick.Pattern.Type != "" {
		t.Fatalf("peasant should yield to a 3-card teammate, played %+v", pick.Pattern)
	}
	// Against the landlord a peasant must fight back when it can.
	view.LastPlay.Seat = "s0"
	view.HandCounts["s0"] = 5
	pick, err = choosePlay("s2", view, legalHints{Phase: "playing", CanPass: true})
	if err != nil {
		t.Fatal(err)
	}
	if pick.Pattern.Type == "" {
		t.Fatal("peasant passed while the landlord was about to finish")
	}
}

func TestLeaderShedsMultiCardFirst(t *testing.T) {
	view := seatView{
		Phase: "playing", Seats: testSeats,
		Hand:       handOf(3, 4, 5, 6, 7, 15, 16, 2),
		HandCounts: map[engine.SeatID]int{"s0": 8, "s1": 17, "s2": 17},
		Landlord:   "s0",
	}
	pick, err := choosePlay("s0", view, legalHints{Phase: "playing", MustLead: true})
	if err != nil {
		t.Fatal(err)
	}
	if pick.Pattern.Type != doudizhu.TypeStraight {
		t.Fatalf("expected to lead the straight, got %+v", pick.Pattern)
	}
	if pick.Pattern.Length != 5 {
		t.Fatalf("straight length %d", pick.Pattern.Length)
	}
}

func TestAnalyzeReturnsChineseHintLines(t *testing.T) {
	ctx := context.Background()
	game := doudizhu.New()
	state, err := game.Init(json.RawMessage(`{"firstBidMode":"seat0"}`), testSeats, []byte("hints"))
	if err != nil {
		t.Fatal(err)
	}
	build := func(seat engine.SeatID) bot.DecideRequest {
		view, projectErr := game.Project(state, seat)
		legal, legalErr := game.LegalActions(state, seat)
		if projectErr != nil || legalErr != nil {
			t.Fatalf("request build: %v %v", projectErr, legalErr)
		}
		return bot.DecideRequest{GameID: "doudizhu", SeatID: seat, View: view, LegalActions: legal}
	}
	player := New().(bot.HintAnalyzer)
	bids, err := player.Analyze(ctx, build("s0"), 3)
	if err != nil {
		t.Fatal(err)
	}
	if bids.Engine != engineName {
		t.Fatalf("engine label %q", bids.Engine)
	}
	if len(bids.Lines) == 0 || len(bids.Lines) > 3 {
		t.Fatalf("bid lines %d", len(bids.Lines))
	}
	for _, line := range bids.Lines {
		if line.Label == "" || line.Reason == "" || len(line.Action) == 0 {
			t.Fatalf("incomplete bid hint %+v", line)
		}
		if validateErr := game.Validate(state, "s0", line.Action); validateErr != nil {
			t.Fatalf("hint action %s is not legal: %v", line.Action, validateErr)
		}
	}

	next, _, err := game.Apply(state, "s0", bids.Lines[0].Action)
	if err != nil {
		t.Fatal(err)
	}
	state = next
	for _, seat := range state.ActivePlayers() {
		hints, err := player.Analyze(ctx, build(seat), 3)
		if err != nil {
			t.Fatal(err)
		}
		if len(hints.Lines) < 2 {
			t.Fatalf("playing hints too thin: %d lines", len(hints.Lines))
		}
		for _, line := range hints.Lines {
			if line.Label == "" || line.Reason == "" {
				t.Fatalf("incomplete play hint %+v", line)
			}
			if err := game.Validate(state, seat, line.Action); err != nil {
				t.Fatalf("hint action %s is not legal for %s: %v", line.Action, seat, err)
			}
		}
	}
}

func TestDecideAlwaysReturnsALegalJSONAction(t *testing.T) {
	ctx := context.Background()
	game := doudizhu.New()
	state, err := game.Init(json.RawMessage(`{"firstBidMode":"seat0"}`), testSeats, []byte("decide"))
	if err != nil {
		t.Fatal(err)
	}
	player := New()
	for steps := 0; steps < 40; steps++ {
		result := game.CheckResult(state)
		if result.Finished {
			break
		}
		seat := state.ActivePlayers()[0]
		view, _ := game.Project(state, seat)
		legal, _ := game.LegalActions(state, seat)
		action, err := player.Decide(ctx, bot.DecideRequest{GameID: "doudizhu", SeatID: seat, View: view, LegalActions: legal})
		if err != nil {
			t.Fatalf("step %d: %v", steps, err)
		}
		var probe map[string]any
		if unmarshalErr := json.Unmarshal(action, &probe); unmarshalErr != nil {
			t.Fatalf("action is not JSON: %s", action)
		}
		if probe["type"] == "play" {
			ids, ok := probe["cards"].([]any)
			if !ok || len(ids) == 0 {
				t.Fatalf("empty play: %s", action)
			}
		}
		if validateErr := game.Validate(state, seat, action); validateErr != nil {
			t.Fatalf("step %d: illegal %s: %v", steps, action, validateErr)
		}
		next, _, applyErr := game.Apply(state, seat, action)
		if applyErr != nil {
			t.Fatalf("step %d: apply: %v", steps, applyErr)
		}
		state = next
	}
}

func TestCancelledContextPropagates(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	player := New()
	if _, err := player.Decide(ctx, bot.DecideRequest{GameID: "doudizhu"}); err == nil {
		t.Fatal("expected the cancelled context to abort the decision")
	}
	if _, err := player.(bot.HintAnalyzer).Analyze(ctx, bot.DecideRequest{GameID: "doudizhu"}, 2); err == nil {
		t.Fatal("expected the cancelled context to abort the analysis")
	}
}

func TestDescriberLabelsEveryPattern(t *testing.T) {
	kinds := []struct {
		ranks []int
		want  string
	}{
		{[]int{3}, "单张 3"},
		{[]int{9, 9}, "对子 99"},
		{[]int{9, 9, 9}, "三张 999"},
		{[]int{8, 8, 8, 4}, "三带一 888+4"},
		{[]int{9, 9, 9, 4, 4}, "三带对 999+44"},
		{[]int{3, 4, 5, 6, 7}, "顺子 3-7"},
		{[]int{3, 3, 4, 4, 5, 5}, "连对 33-55"},
		{[]int{3, 3, 3, 4, 4, 4}, "飞机 333-444"},
		{[]int{3, 3, 3, 4, 4, 4, 5, 6}, "飞机带单 333+444+5+6"},
		{[]int{3, 3, 3, 4, 4, 4, 7, 7, 8, 8}, "飞机带对 333+444+77+88"},
		{[]int{8, 8, 8, 8, 3, 5}, "四带二 8888+3+5"},
		{[]int{8, 8, 8, 8, 3, 3, 5, 5}, "四带二对 8888+33+55"},
		{[]int{9, 9, 9, 9}, "炸弹 9999"},
		{[]int{15, 16}, "王炸 大小王"},
	}
	for _, tc := range kinds {
		cands := doudizhu.Candidates(handOf(tc.ranks...), doudizhu.Pattern{})
		var found bool
		for _, c := range cands {
			label, reason := describe(c, doudizhu.Pattern{})
			if label == tc.want {
				found = true
				if reason == "" {
					t.Fatalf("%s: empty reason", tc.want)
				}
			}
		}
		if !found {
			var seen []string
			for _, c := range cands {
				label, _ := describe(c, doudizhu.Pattern{})
				seen = append(seen, label)
			}
			t.Fatalf("label %q not produced for %v; got %v", tc.want, tc.ranks, seen)
		}
	}
}

func TestSameSideHelper(t *testing.T) {
	for _, tc := range []struct {
		a, b     engine.SeatID
		landlord engine.SeatID
		want     bool
	}{
		{"s0", "s1", "s0", false},
		{"s1", "s2", "s0", true},
		{"s0", "s0", "s0", true},
		{"s1", "s1", "s0", true},
	} {
		if got := sameSide(tc.a, tc.b, tc.landlord); got != tc.want {
			t.Fatalf("sameSide(%s,%s,%s) = %v", tc.a, tc.b, tc.landlord, got)
		}
	}
	if !slices.Contains([]string{"s0", "s1", "s2"}, "s0") {
		t.Fatal("seat fixture is broken")
	}
}
