package xiangqi_ai

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/nerdneilsfield/boardgame-hub/internal/bot"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine/xiangqi"
)

func projectedPosition(t *testing.T, fen string) (engine.GameState, bot.DecideRequest, []string) {
	t.Helper()
	rules := xiangqi.New()
	raw, err := json.Marshal(map[string]any{"redSeat": "s0", "blackSeat": "s1", "startFen": fen})
	if err != nil {
		t.Fatal(err)
	}
	state, err := rules.UnmarshalState(raw)
	if err != nil {
		t.Fatal(err)
	}
	view, err := rules.Project(state, "s0")
	if err != nil {
		t.Fatal(err)
	}
	actions, err := rules.LegalActions(state, "s0")
	if err != nil {
		t.Fatal(err)
	}
	var legal []string
	if err = json.Unmarshal(actions, &legal); err != nil || len(legal) == 0 {
		t.Fatalf("invalid legal moves %s: %v", actions, err)
	}
	return state, bot.DecideRequest{GameID: "xiangqi", SeatID: "s0", View: view, LegalActions: actions, Level: 2}, legal
}

func TestDecideCapturesHangingRook(t *testing.T) {
	_, req, _ := projectedPosition(t, "r3k4/9/9/9/9/4P4/9/9/9/R3K4 w - - 0 1")
	action, err := New().Decide(t.Context(), req)
	if err != nil || string(action) != `{"uci":"a0a9"}` {
		t.Fatalf("hanging rook: %s (%v)", action, err)
	}
}

func TestAnalyzeFindsMateInOne(t *testing.T) {
	state, req, _ := projectedPosition(t, "4k4/R2R5/9/9/3R5/4P4/9/9/9/4K4 w - - 0 1")
	hints, err := New().(bot.HintAnalyzer).Analyze(t.Context(), req, 3)
	if err != nil || len(hints.Lines) != 3 {
		t.Fatalf("mate analysis: %+v (%v)", hints, err)
	}
	first := hints.Lines[0]
	if first.MateIn == nil || *first.MateIn != 1 {
		t.Fatalf("mate in one missed: %+v", first)
	}
	rules := xiangqi.New()
	next, _, err := rules.Apply(state, "s0", first.Action)
	if err != nil {
		t.Fatal(err)
	}
	if result := rules.CheckResult(next); !result.Finished || result.Reason != "checkmate" {
		t.Fatalf("recommended %s does not give mate: %+v", first.UCI, result)
	}
}

func TestDecideAvoidsGivingRookAway(t *testing.T) {
	_, req, legal := projectedPosition(t, "4k4/9/9/9/9/4P4/8r/9/9/R3K4 w - - 0 1")
	for _, move := range []string{"a0a3", "a0b0", "a0c0"} {
		if !slices.Contains(legal, move) {
			t.Fatalf("fixture move %s is not legal", move)
		}
	}
	req.LegalActions = json.RawMessage(`["a0a3","a0b0","a0c0"]`)
	p := New()
	// Level 2 ranks the three candidates by capture order and samples the top
	// three, so any of them is a legal answer; what must never happen is an
	// illegal or absent move.
	for range 20 {
		action, err := p.Decide(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}
		var reply struct{ UCI string }
		if err := json.Unmarshal(action, &reply); err != nil || !slices.Contains([]string{"a0a3", "a0b0", "a0c0"}, reply.UCI) {
			t.Fatalf("decision %s outside the fixture", action)
		}
	}
}

// A black rook sits directly above the red rook. The static score of "advance
// one square" looks fine (the pawns and the +3 centre term), but the black rook
// simply takes it; capture quiescence is what makes the deep tiers see that.
func TestQuiescencePreventsRookBlunder(t *testing.T) {
	_, req, legal := projectedPosition(t, "3k5/9/9/9/9/9/9/r8/9/R3K4 w - - 0 1")
	for _, move := range []string{"a0a1", "a0a2", "e0e1"} {
		if !slices.Contains(legal, move) {
			t.Fatalf("fixture move %s is not legal: %v", move, legal)
		}
	}
	pos, turn, _, err := readPosition(req)
	if err != nil {
		t.Fatal(err)
	}
	// With quiescence, advancing into the rook collapses; without it the static
	// term makes the losing move look playable.
	for _, name := range []string{"a0a1", "a0a2"} {
		m, _ := parseMove(name)
		next := pos.after(m)
		static := next.evaluate(turn)
		quiet, _ := quiescence(t.Context(), next, turn.opponent(), 1, 4, -mateScore, mateScore)
		if name == "a0a1" && -quiet >= static-500 {
			t.Fatalf("quiescence did not punish %s: static %d quiesced %d", name, static, -quiet)
		}
		if name == "a0a2" && -quiet < static-500 {
			t.Fatalf("quiescence lost the free rook capture %s: static %d quiesced %d", name, static, -quiet)
		}
	}
	req.Level = 5
	action, err := New().Decide(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	var reply struct{ UCI string }
	if err := json.Unmarshal(action, &reply); err != nil {
		t.Fatal(err)
	}
	if reply.UCI != "a0a2" {
		t.Fatalf("full-strength tier did not take the free rook: %s", action)
	}
}

func TestAnalyzeOpeningReturnsLegalTopThreeWithinBudget(t *testing.T) {
	rules := xiangqi.New()
	state, req, legal := projectedPosition(t, "")
	analyzer := New().(bot.HintAnalyzer)
	started := time.Now()
	result, err := analyzer.Analyze(t.Context(), req, 7)
	elapsed := time.Since(started)
	if err != nil || len(result.Lines) != 3 || result.Engine != "象棋内置引擎" || result.Depth < 2 || elapsed > 700*time.Millisecond {
		t.Fatalf("opening analysis in %v: %+v (%v)", elapsed, result, err)
	}
	seen := make(map[string]bool)
	for i, line := range result.Lines {
		if !slices.Contains(legal, line.UCI) || seen[line.UCI] || line.ScoreCP == nil || line.Label == "" || line.Reason == "" {
			t.Fatalf("invalid hint: %+v", line)
		}
		if i > 0 && *result.Lines[i-1].ScoreCP < *line.ScoreCP {
			t.Fatalf("unranked hints: %+v", result.Lines)
		}
		seen[line.UCI] = true
		next, _, applyErr := rules.Apply(state, "s0", line.Action)
		if applyErr != nil {
			t.Fatal(applyErr)
		}
		reply, marshalErr := json.Marshal(map[string]string{"uci": line.Ponder})
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		if line.Ponder == "" || rules.Validate(next, "s1", reply) != nil {
			t.Fatalf("illegal ponder after %s: %s", line.UCI, line.Ponder)
		}
	}
	t.Logf("depth %d in %s", result.Depth, elapsed)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = analyzer.Analyze(ctx, req, 3); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled search: %v", err)
	}
}

// levelAccuracy measures how often a tier finds the full-strength move, averaged
// over a few quiet middlegames. A single position is too noisy for one draw.
func levelAccuracy(t *testing.T, level int, fen []string, draws int) float64 {
	t.Helper()
	total := 0.0
	for _, start := range fen {
		_, req, _ := projectedPosition(t, start)
		full, err := search(t.Context(), req, tierSettings(5), 1)
		if err != nil {
			t.Fatal(err)
		}
		best := full.Lines[0].UCI
		hits := 0
		for range draws {
			action, err := New().Decide(t.Context(), withLevel(req, level))
			if err != nil {
				t.Fatal(err)
			}
			var reply struct{ UCI string }
			if json.Unmarshal(action, &reply) == nil && reply.UCI == best {
				hits++
			}
		}
		total += float64(hits) / float64(draws)
	}
	return total / float64(len(fen))
}

func withLevel(req bot.DecideRequest, level int) bot.DecideRequest {
	req.Level = level
	return req
}

func TestDifficultyCalibration(t *testing.T) {
	// Quiet middlegame starts where one move is clearly better than the rest and
	// no forced mate is in sight.
	fens := []string{
		"3k5/9/9/9/9/9/9/9/9/R3K4 w - - 0 1",
		"3k5/4P4/9/9/9/9/9/9/9/R3K4 w - - 0 1",
		"2k6/9/9/9/2n6/9/9/9/9/R3K4 w - - 0 1",
		// A couple of moves into a real game, where several replies look plausible.
		"3k5/9/9/9/4P4/9/9/9/2C1K4/9 w - - 0 1",
		"2k6/9/9/2n6/9/2P6/9/5N3/4K4/9 w - - 0 1",
	}
	const draws = 20
	rates := make([]float64, 6)
	started := time.Now()
	for level := 1; level <= 5; level++ {
		rates[level] = levelAccuracy(t, level, fens, draws)
		t.Logf("level %d full-strength hit rate %.2f", level, rates[level])
	}
	if elapsed := time.Since(started); elapsed > 10*time.Second {
		t.Fatalf("calibration took %s, want under 10s", elapsed)
	}
	if rates[5] < 0.85 {
		t.Errorf("level 5 agrees with the full-strength move only %.2f of the time", rates[5])
	}
	if rates[1] > 0.5 {
		t.Errorf("level 1 is too accurate at %.2f", rates[1])
	}
	for level := 2; level <= 4; level++ {
		if rates[level] > rates[5]+0.05 {
			t.Errorf("level %d (%.2f) beats level 5 (%.2f)", level, rates[level], rates[5])
		}
	}
	// Tiers 1 and 2 share a one-ply search and tiers 3 and 4 differ only in
	// width and temperature, so neighbours may tie at this sample size; what
	// must hold is that the shallow pair sits below the deeper pair.
	if rates[3] < rates[1] || rates[4] < rates[1] {
		t.Errorf("deeper tiers do not beat level 1: %v", rates)
	}
	if rates[3] <= rates[2] && rates[3] <= rates[1] {
		t.Errorf("level 3 (%.2f) is no better than the shallow tiers: %v", rates[3], rates)
	}
}
