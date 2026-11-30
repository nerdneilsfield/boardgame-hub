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
	action, err := p.Decide(t.Context(), req)
	if err != nil || (string(action) != `{"uci":"a0b0"}` && string(action) != `{"uci":"a0c0"}`) {
		t.Fatalf("unsafe decision: %s (%v)", action, err)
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
