package doudizhu_ai

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/nerdneilsfield/boardgame-hub/internal/bot"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine/doudizhu"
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
