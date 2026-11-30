package holdem_ai

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/nerdneilsfield/boardgame-hub/internal/bot"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine/holdem"
)

type testHints struct {
	Phase       string `json:"phase"`
	CanFold     bool   `json:"canFold"`
	CanCheck    bool   `json:"canCheck"`
	CanCall     bool   `json:"canCall"`
	CallAmount  int    `json:"callAmount"`
	CanRaise    bool   `json:"canRaise"`
	MinRaiseTo  int    `json:"minRaiseTo"`
	MaxRaiseTo  int    `json:"maxRaiseTo"`
	CanAllIn    bool   `json:"canAllIn"`
	CanNextHand bool   `json:"canNextHand"`
}

func TestName(t *testing.T) {
	if got := New().Name(); got != "德扑蒙特卡洛引擎" {
		t.Fatalf("name = %q", got)
	}
}

func TestDecideReturnsLegalAction(t *testing.T) {
	ruleset := holdem.New()
	seats := []engine.SeatID{"s0", "s1"}
	st, err := ruleset.Init(json.RawMessage(`{}`), seats, []byte("bot-legal"))
	if err != nil {
		t.Fatalf("init: %v", err)
	}
	seat := st.ActivePlayers()[0]
	view, err := ruleset.Project(st, seat)
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	legal, err := ruleset.LegalActions(st, seat)
	if err != nil {
		t.Fatalf("legal: %v", err)
	}
	raw, err := New().Decide(context.Background(), bot.DecideRequest{
		GameID: "texas_holdem", SeatID: seat, View: view, LegalActions: legal,
	})
	if err != nil {
		t.Fatalf("decide: %v", err)
	}
	if err = ruleset.Validate(st, seat, raw); err != nil {
		t.Fatalf("bot produced an illegal action %s: %v", raw, err)
	}
}

func TestDecideIsFast(t *testing.T) {
	ruleset := holdem.New()
	st, err := ruleset.Init(json.RawMessage(`{}`), []engine.SeatID{"s0", "s1", "s2"}, []byte("bot-speed"))
	if err != nil {
		t.Fatalf("init: %v", err)
	}
	seat := st.ActivePlayers()[0]
	view, _ := ruleset.Project(st, seat)
	legal, _ := ruleset.LegalActions(st, seat)
	req := bot.DecideRequest{GameID: "texas_holdem", SeatID: seat, View: view, LegalActions: legal}
	// Warm up, then measure a few decisions.
	if _, err = New().Decide(context.Background(), req); err != nil {
		t.Fatalf("warmup decide: %v", err)
	}
	start := time.Now()
	for i := 0; i < 5; i++ {
		if _, err = New().Decide(context.Background(), req); err != nil {
			t.Fatalf("decide: %v", err)
		}
	}
	if elapsed := time.Since(start); elapsed > 60*time.Millisecond {
		t.Fatalf("5 decisions took %s, expected well under 12ms each", elapsed)
	}
}

func TestAnalyzeReturnsRankedHints(t *testing.T) {
	ruleset := holdem.New()
	st, err := ruleset.Init(json.RawMessage(`{}`), []engine.SeatID{"s0", "s1"}, []byte("bot-hints"))
	if err != nil {
		t.Fatalf("init: %v", err)
	}
	seat := st.ActivePlayers()[0]
	view, _ := ruleset.Project(st, seat)
	legal, _ := ruleset.LegalActions(st, seat)
	req := bot.DecideRequest{GameID: "texas_holdem", SeatID: seat, View: view, LegalActions: legal}

	analyzer, ok := New().(bot.HintAnalyzer)
	if !ok {
		t.Fatal("holdem bot must implement HintAnalyzer")
	}
	hints, err := analyzer.Analyze(context.Background(), req, 3)
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	if hints.Engine != "德扑蒙特卡洛引擎" {
		t.Fatalf("engine = %q", hints.Engine)
	}
	if len(hints.Lines) == 0 || len(hints.Lines) > 3 {
		t.Fatalf("expected 1..3 lines, got %d", len(hints.Lines))
	}
	for i, line := range hints.Lines {
		if len(line.Action) == 0 {
			t.Fatalf("line %d has no action", i)
		}
		if line.Label == "" {
			t.Fatalf("line %d has no label", i)
		}
		if line.Reason == "" {
			t.Fatalf("line %d has no reason", i)
		}
		// Every suggestion must be legal.
		if err = ruleset.Validate(st, seat, line.Action); err != nil {
			t.Fatalf("line %d action %s is illegal: %v", i, line.Action, err)
		}
	}
	// The reason must mention equity, pot odds and the current made hand.
	if got := hints.Lines[0].Reason; len(got) == 0 {
		t.Fatal("reason is empty")
	} else if !contains(got, "胜率") || !contains(got, "赔率") {
		t.Fatalf("reason %q must mention 胜率 and 赔率", got)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestShowdownRequestsNextHand(t *testing.T) {
	ruleset := holdem.New()
	seats := []engine.SeatID{"s0", "s1", "s2"}
	st, err := ruleset.Init(json.RawMessage(`{}`), seats, []byte("bot-next"))
	if err != nil {
		t.Fatalf("init: %v", err)
	}
	// Check and call the hand down; every seat keeps chips, so the tournament
	// stays alive and has to be advanced with next_hand.
	for step := 0; step < 20; step++ {
		active := st.ActivePlayers()
		if len(active) == 0 {
			break
		}
		var h testHints
		legal, legalErr := ruleset.LegalActions(st, active[0])
		if legalErr != nil {
			t.Fatalf("legal: %v", legalErr)
		}
		if decErr := json.Unmarshal(legal, &h); decErr != nil {
			t.Fatalf("decode hints: %v", decErr)
		}
		if h.Phase == "showdown" {
			break
		}
		act := `{"type":"check"}`
		if h.CanCall {
			act = `{"type":"call"}`
		}
		next, _, applyErr := ruleset.Apply(st, active[0], json.RawMessage(act))
		if applyErr != nil {
			t.Fatalf("apply %s: %v", act, applyErr)
		}
		st = next
	}

	active := st.ActivePlayers()
	if len(active) != 1 {
		t.Fatalf("showdown should expose exactly one seat, got %v", active)
	}
	seat := active[0]
	view, err := ruleset.Project(st, seat)
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	legal, err := ruleset.LegalActions(st, seat)
	if err != nil {
		t.Fatalf("legal: %v", err)
	}
	var h testHints
	if err = json.Unmarshal(legal, &h); err != nil {
		t.Fatalf("decode hints: %v", err)
	}
	if h.Phase != "showdown" {
		t.Fatalf("phase = %q, want showdown", h.Phase)
	}
	if !h.CanNextHand {
		t.Fatalf("the active seat must be able to advance, hints = %+v", h)
	}
	raw, err := New().Decide(context.Background(), bot.DecideRequest{
		GameID: "texas_holdem", SeatID: seat, View: view, LegalActions: legal,
	})
	if err != nil {
		t.Fatalf("decide at showdown: %v", err)
	}
	var a struct {
		Type string `json:"type"`
	}
	if err = json.Unmarshal(raw, &a); err != nil {
		t.Fatalf("decode action: %v", err)
	}
	if a.Type != "next_hand" {
		t.Fatalf("showdown action = %q, want next_hand", a.Type)
	}
	// The action actually advances to the next hand.
	advanced, _, err := ruleset.Apply(st, seat, raw)
	if err != nil {
		t.Fatalf("apply next_hand: %v", err)
	}
	rawView, err := ruleset.Project(advanced, "")
	if err != nil {
		t.Fatalf("project advanced: %v", err)
	}
	var v struct {
		HandNumber int    `json:"handNumber"`
		Phase      string `json:"phase"`
	}
	if err = json.Unmarshal(rawView, &v); err != nil {
		t.Fatalf("decode advanced view: %v", err)
	}
	if v.HandNumber < 2 || v.Phase == "showdown" {
		t.Fatalf("next_hand did not start a new hand: hand=%d phase=%q", v.HandNumber, v.Phase)
	}
}

// TestFourBotTournament plays whole tournaments and checks chip conservation
// plus the absence of illegal actions.
func TestFourBotTournament(t *testing.T) {
	for seed := 0; seed < 10; seed++ {
		t.Run(fmt.Sprintf("seed_%d", seed), func(t *testing.T) {
			playTournament(t, seed)
		})
	}
}

func playTournament(t *testing.T, seed int) {
	t.Helper()
	ruleset := holdem.New()
	seats := []engine.SeatID{"s0", "s1", "s2", "s3"}
	cfg := json.RawMessage(`{"startingStack":600,"smallBlind":10,"bigBlind":20,"blindEscalation":true}`)
	st, err := ruleset.Init(cfg, seats, []byte(fmt.Sprintf("tournament-%d", seed)))
	if err != nil {
		t.Fatalf("init: %v", err)
	}
	startChips := totalChips(t, ruleset, st)
	b := New()
	hands := 0
	actions := 0
	for step := 0; step < 4000; step++ {
		active := st.ActivePlayers()
		if len(active) == 0 {
			// Match is over.
			break
		}
		seat := active[0]
		view, projectErr := ruleset.Project(st, seat)
		if projectErr != nil {
			t.Fatalf("project: %v", projectErr)
		}
		legal, legalErr := ruleset.LegalActions(st, seat)
		if legalErr != nil {
			t.Fatalf("legal: %v", legalErr)
		}
		raw, decideErr := b.Decide(context.Background(), bot.DecideRequest{
			GameID: "texas_holdem", SeatID: seat, View: view, LegalActions: legal,
		})
		if decideErr != nil {
			t.Fatalf("decide: %v", decideErr)
		}
		if validateErr := ruleset.Validate(st, seat, raw); validateErr != nil {
			t.Fatalf("illegal bot action %s at step %d: %v", raw, step, validateErr)
		}
		next, event, applyErr := ruleset.Apply(st, seat, raw)
		if applyErr != nil {
			t.Fatalf("apply: %v", applyErr)
		}
		if len(event) == 0 {
			t.Fatal("apply returned an empty event")
		}
		if got := totalChips(t, ruleset, next); got != startChips {
			t.Fatalf("chips drifted at step %d: %d != %d", step, got, startChips)
		}
		var act struct {
			Type string `json:"type"`
		}
		_ = json.Unmarshal(raw, &act)
		if act.Type != "next_hand" {
			actions++
		} else {
			hands++
		}
		st = next
	}
	result := ruleset.CheckResult(st)
	if !result.Finished {
		t.Fatalf("tournament did not finish; hands=%d actions=%d", hands, actions)
	}
	if len(result.Winners) != 1 {
		t.Fatalf("expected exactly one winner, got %v", result.Winners)
	}
	if result.Reason != "holdem_win" {
		t.Fatalf("reason = %q", result.Reason)
	}
	var sjson struct {
		Stacks []int `json:"stacks"`
	}
	raw, err := ruleset.MarshalState(st)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err = json.Unmarshal(raw, &sjson); err != nil {
		t.Fatalf("decode state: %v", err)
	}
	best := 0
	for _, stack := range sjson.Stacks {
		best = max(best, stack)
	}
	if best != startChips {
		t.Fatalf("winner stack = %d, want all %d chips", best, startChips)
	}
	if hands < 2 {
		t.Fatalf("tournament lasted only %d hands", hands)
	}
}

// totalChips sums every stack plus the chips still in the live pot, read from
// the authoritative snapshot (the projection's pot also shows already-paid
// showdown pots, which would double count).
func totalChips(t *testing.T, ruleset engine.GameEngine, st engine.GameState) int {
	t.Helper()
	var snapshot struct {
		Stacks     []int `json:"stacks"`
		TotalBet   []int `json:"totalBet"`
		SettledPot int   `json:"settledPot"`
	}
	raw, err := ruleset.MarshalState(st)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err = json.Unmarshal(raw, &snapshot); err != nil {
		t.Fatalf("decode state: %v", err)
	}
	total := 0
	for _, stack := range snapshot.Stacks {
		total += stack
	}
	for _, bet := range snapshot.TotalBet {
		total += bet
	}
	// A paid-out pot is already back in the stacks.
	return total - snapshot.SettledPot
}
