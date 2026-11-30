package guandan_ai

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nerdneilsfield/boardgame-hub/internal/bot"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine/guandan"
)

func TestDecideProjectedFixtures(t *testing.T) {
	for _, tc := range []struct {
		name  string
		hand  []int
		last  []int
		owner engine.SeatID
		hints string
		want  string
	}{
		{"lead a pair", []int{1, 27}, nil, "", `{"phase":"playing","mustLead":true}`, `{"type":"play","cards":[1,27]}`},
		{"beat opponent cheaply", []int{2, 4}, []int{14}, "s1", `{"phase":"playing","canPass":true}`, `{"type":"play","cards":[2]}`},
		{"yield to stronger ally", []int{1, 107}, []int{12}, "s2", `{"phase":"playing","canPass":true}`, `{"type":"pass"}`},
		{"finish hand before yielding", []int{3, 57}, []int{2, 56}, "s2", `{"phase":"playing","canPass":true}`, `{"type":"play","cards":[3,57]}`},
		{"tribute max", []int{4, 52, 53}, nil, "", `{"phase":"tribute","eligibleCards":[53]}`, `{"type":"tribute","card":53}`},
		{"return avoids breaking pair", []int{1, 27, 4}, nil, "", `{"phase":"return_tribute","eligibleCards":[1,27,4]}`, `{"type":"return_tribute","card":4}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			toCards := func(ids []int) []guandan.Card {
				var cards []guandan.Card
				for _, id := range ids {
					cards = append(cards, guandan.ParseCard(id))
				}
				return cards
			}
			view := map[string]any{
				"levelRank": 2, "hand": toCards(tc.hand), "seats": []string{"s0", "s1", "s2", "s3"},
				"handCounts": map[string]int{"s0": len(tc.hand), "s1": 10, "s2": 6, "s3": 20},
			}
			if len(tc.last) > 0 {
				pattern, ok := guandan.EvalPattern(toCards(tc.last), 2)
				if !ok {
					t.Fatal("invalid last play fixture")
				}
				view["lastPlay"] = map[string]any{"seat": tc.owner, "pattern": pattern}
			}
			raw, err := json.Marshal(view)
			if err != nil {
				t.Fatal(err)
			}
			got, err := New().Decide(t.Context(), bot.DecideRequest{
				GameID: "guandan", SeatID: "s0", View: raw, LegalActions: json.RawMessage(tc.hints),
			})
			if err != nil || string(got) != tc.want {
				t.Fatalf("action %s (%v), want %s", got, err, tc.want)
			}
		})
	}
}

func TestSelfPlayTwentyFixedSeeds(t *testing.T) {
	rules := guandan.New()
	player := New()
	seats := []engine.SeatID{"s0", "s1", "s2", "s3"}
	for _, mode := range []string{"single", "upgrade"} {
		for seed := range 10 {
			t.Run(fmt.Sprintf("%s-%02d", mode, seed), func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
				defer cancel()
				config, err := json.Marshal(map[string]string{"roundsMode": mode})
				if err != nil {
					t.Fatal(err)
				}
				state, err := rules.Init(config, seats, []byte(fmt.Sprintf("bot self play %s %d", mode, seed)))
				if err != nil {
					t.Fatal(err)
				}
				var maxDecision time.Duration
				for step := range 4500 {
					if result := rules.CheckResult(state); result.Finished {
						if len(result.Winners) != 2 {
							t.Fatalf("invalid winners %v", result.Winners)
						}
						t.Logf("%d moves, slowest decision %s", step, maxDecision)
						return
					}
					active := state.ActivePlayers()
					if len(active) == 0 {
						t.Fatal("nonterminal match has no active seat")
					}
					req := bot.DecideRequest{GameID: "guandan", SeatID: active[0], Level: 5}
					req.View, err = rules.Project(state, req.SeatID)
					if err != nil {
						t.Fatal(err)
					}
					req.LegalActions, err = rules.LegalActions(state, req.SeatID)
					if err != nil {
						t.Fatal(err)
					}
					now := time.Now()
					move, decideErr := player.Decide(ctx, req)
					maxDecision = max(maxDecision, time.Since(now))
					if decideErr != nil {
						t.Fatalf("step %d: %v", step, decideErr)
					}
					state, _, err = rules.Apply(state, req.SeatID, move)
					if err != nil {
						t.Fatalf("step %d uses illegal action %s: %v", step, move, err)
					}
				}
				t.Fatal("match exceeded move budget")
			})
		}
	}
}

func TestDecomposeKeepsBombAndUsesWildcard(t *testing.T) {
	var hand []guandan.Card
	for _, id := range []int{5, 18, 31, 44, 13, 3, 4, 6, 71, 1} {
		hand = append(hand, guandan.ParseCard(id))
	}
	d := decompose(context.Background(), hand, 2, true)
	if !slices.ContainsFunc(d.plays, func(p candidate) bool {
		return p.pattern.Type == "bomb" && p.pattern.Length == 5
	}) {
		t.Fatal("five-card wild bomb is missing")
	}
	if !slices.ContainsFunc(d.plays, func(p candidate) bool { return p.pattern.Type == "straight_flush" }) {
		t.Fatal("wild straight flush is missing")
	}
	if turns, control := d.estimate(d.all); turns >= len(hand) || control == 0 {
		t.Fatalf("decomposition did not improve singles: %d turns, control %d", turns, control)
	}
}

func TestDecideWithWildcardDisabled(t *testing.T) {
	var hand []guandan.Card
	for _, id := range []int{13, 5, 31, 44} {
		hand = append(hand, guandan.ParseCard(id))
	}
	if pattern, ok := guandan.EvalPattern(hand, 2); !ok || pattern.Type != "bomb" {
		t.Fatalf("fixture is not a wild bomb: %+v", pattern)
	}
	view, err := json.Marshal(map[string]any{
		"levelRank": 2, "hand": hand, "rules": map[string]bool{"wildcardEnabled": false},
	})
	if err != nil {
		t.Fatal(err)
	}
	move, err := New().Decide(t.Context(), bot.DecideRequest{
		GameID: "guandan", SeatID: "s0", View: view, LegalActions: json.RawMessage(`{"phase":"playing","mustLead":true}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	var a action
	if err = json.Unmarshal(move, &a); err != nil || a.Type != "play" {
		t.Fatalf("invalid lead %s: %v", move, err)
	}
	var played []guandan.Card
	for _, id := range a.Cards {
		if !slices.ContainsFunc(hand, func(c guandan.Card) bool { return c.ID == id }) {
			t.Fatalf("played card outside hand: %s", move)
		}
		played = append(played, guandan.ParseCard(id))
	}
	if _, ok := guandan.EvalPatternWithOptions(played, 2, false); !ok {
		t.Fatalf("bot played an illegal wild pattern: %s", move)
	}
}

func TestAnalyzeReturnsDistinctLegalPlays(t *testing.T) {
	rules := guandan.New()
	seatIDs := []engine.SeatID{"s0", "s1", "s2", "s3"}
	state, err := rules.Init(nil, seatIDs, []byte("ranked public hints"))
	if err != nil {
		t.Fatal(err)
	}
	seat := state.ActivePlayers()[0]
	view, err := rules.Project(state, seat)
	if err != nil {
		t.Fatal(err)
	}
	legal, err := rules.LegalActions(state, seat)
	if err != nil {
		t.Fatal(err)
	}
	res, err := New().(bot.HintAnalyzer).Analyze(t.Context(), bot.DecideRequest{SeatID: seat, View: view, LegalActions: legal}, 0)
	if err != nil || len(res.Lines) != 3 || res.Engine != New().Name() {
		t.Fatalf("analysis %+v (%v)", res, err)
	}
	seen := make(map[string]bool)
	for _, line := range res.Lines {
		if line.Label == "" || line.Reason == "" || seen[string(line.Action)] || rules.Validate(state, seat, line.Action) != nil {
			t.Fatalf("invalid hint: %+v", line)
		}
		seen[string(line.Action)] = true
	}
}

func TestAnalyzeUsesPublicHighCardsAndLegalExchanges(t *testing.T) {
	view := seatView{
		LevelRank: 2,
		Hand:      []guandan.Card{guandan.ParseCard(52), guandan.ParseCard(0), guandan.ParseCard(5)},
	}
	if err := json.Unmarshal([]byte(`{"playHistory":[{"seat":"s1","cards":[{"id":53,"rank":16},{"id":107,"rank":16}]},
		{"seat":"s2","cards":[{"id":53,"rank":16}]}]}`), &view); err != nil {
		t.Fatal(err)
	}
	if got := view.unseenHighCards(); got != (highCards{big: 0, small: 1, level: 7}) {
		t.Fatalf("unseen cards: %+v", got)
	}
	raw, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	analyzer := New().(bot.HintAnalyzer)
	req := bot.DecideRequest{SeatID: "s0", View: raw, LegalActions: json.RawMessage(`{"phase":"playing","mustLead":true}`)}
	res, err := analyzer.Analyze(t.Context(), req, 3)
	if err != nil || !slices.ContainsFunc(res.Lines, func(line bot.HintLine) bool {
		return string(line.Action) == `{"type":"play","cards":[52]}` && strings.Contains(line.Reason, "外场大王")
	}) {
		t.Fatalf("high-card analysis: %+v (%v)", res, err)
	}
	for _, phase := range []string{"tribute", "return_tribute"} {
		req.LegalActions = json.RawMessage(fmt.Sprintf(`{"phase":%q,"eligibleCards":[0,5]}`, phase))
		res, err = analyzer.Analyze(t.Context(), req, 3)
		if err != nil || len(res.Lines) != 2 {
			t.Fatalf("%s analysis: %+v (%v)", phase, res, err)
		}
		for _, line := range res.Lines {
			var act action
			if err = json.Unmarshal(line.Action, &act); err != nil || act.Type != phase || act.Card == nil ||
				(*act.Card != 0 && *act.Card != 5) || line.Reason == "" {
				t.Fatalf("invalid exchange %+v (%v)", line, err)
			}
		}
	}
}
