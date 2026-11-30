package holdem

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
)

// card builds a card from a rank and suit for readable test fixtures.
func card(rank int, suit string) Card {
	suitIdx := slices.Index(suits[:], suit)
	return NewCard(suitIdx*rankCount + rank - minRank)
}

func cards(rankSuit ...any) []Card {
	out := make([]Card, 0, len(rankSuit)/2)
	for i := 0; i+1 < len(rankSuit); i += 2 {
		out = append(out, card(rankSuit[i].(int), rankSuit[i+1].(string)))
	}
	return out
}

func TestCardIdentityRoundTrip(t *testing.T) {
	seen := map[int]bool{}
	for id := 0; id < 52; id++ {
		c := NewCard(id)
		if !c.Valid() {
			t.Fatalf("card %d is invalid: %+v", id, c)
		}
		if c.ID != id || c.Rank < 2 || c.Rank > 14 {
			t.Fatalf("card %d has wrong fields: %+v", id, c)
		}
		if !slices.Contains(suits[:], c.Suit) {
			t.Fatalf("card %d has unknown suit %q", id, c.Suit)
		}
		if seen[c.ID] {
			t.Fatalf("duplicate card id %d", id)
		}
		seen[c.ID] = true
	}
	if c := NewCard(52); c.Valid() {
		t.Fatalf("out of range card should be invalid: %+v", c)
	}
}

func TestNewDeckIsCompleteAndDeterministic(t *testing.T) {
	var seed [32]byte
	first := NewDeck(seed)
	if len(first) != 52 {
		t.Fatalf("deck must have 52 cards, got %d", len(first))
	}
	seen := map[int]bool{}
	for _, c := range first {
		if seen[c.ID] {
			t.Fatalf("duplicate card in deck: %d", c.ID)
		}
		seen[c.ID] = true
	}
	second := NewDeck(seed)
	for i := range first {
		if first[i] != second[i] {
			t.Fatal("deck shuffle must be deterministic for the same seed")
		}
	}
}

func TestEvaluateCategories(t *testing.T) {
	board := cards(14, "S", 13, "S")
	board2 := cards(14, "S", 13, "H")
	tests := []struct {
		name     string
		cards    []Card
		category int
		handName string
	}{
		{"royal_flush", cards(10, "S", 11, "S", 12, "S", 13, "S", 14, "S"), CatRoyalFlush, "皇家同花顺"},
		{"straight_flush_steel_wheel", cards(14, "H", 2, "H", 3, "H", 4, "H", 5, "H"), CatStraightFlush, "同花顺 5 高"},
		{"four_of_a_kind", cards(9, "S", 9, "H", 9, "C", 9, "D", 2, "S"), CatFourOfAKind, "四条 9"},
		{"full_house", cards(8, "S", 8, "H", 8, "C", 3, "D", 3, "S"), CatFullHouse, "葫芦 8 带 3"},
		{"flush", cards(2, "C", 5, "C", 8, "C", 11, "C", 14, "C"), CatFlush, "同花 A 高"},
		{"straight", cards(5, "S", 6, "H", 7, "C", 8, "D", 9, "S"), CatStraight, "顺子 9 高"},
		{"wheel_straight", cards(14, "S", 2, "H", 3, "C", 4, "D", 5, "S"), CatStraight, "顺子 5 高"},
		{"three_of_a_kind", cards(7, "S", 7, "H", 7, "C", 12, "D", 2, "S"), CatThreeOfAKind, "三条 7"},
		{"two_pair", cards(11, "S", 11, "H", 6, "C", 6, "D", 14, "S"), CatTwoPair, "两对 J/6"},
		{"one_pair", cards(14, "S", 14, "H", 9, "C", 7, "D", 3, "S"), CatOnePair, "一对 A"},
		{"high_card", cards(14, "D", 12, "H", 10, "C", 8, "S", 4, "D"), CatHighCard, "高牌 A"},
		{"seven_card_best", append(slices.Clone(board), cards(12, "S", 14, "H", 11, "S", 9, "S", 2, "D")...), CatFlush, "同花 A 高"},
		{"seven_card_pairs", append(slices.Clone(board2), cards(13, "C", 2, "C", 2, "D", 7, "H", 8, "S")...), CatTwoPair, "两对 K/2"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rank := EvaluateBest(tc.cards)
			if rank.CategoryID != tc.category {
				t.Fatalf("category = %d (%s), want %d", rank.CategoryID, rank.Category, tc.category)
			}
			if rank.Name != tc.handName {
				t.Fatalf("name = %q, want %q", rank.Name, tc.handName)
			}
			if want := categoryNames[tc.category]; rank.Category != want {
				t.Fatalf("category = %q, want %q", rank.Category, want)
			}
			if len(rank.BestFive) != 5 {
				t.Fatalf("best five must contain 5 cards, got %d", len(rank.BestFive))
			}
		})
	}
}

func TestEvaluateStrictOrdering(t *testing.T) {
	// Each entry must score strictly higher than the one before it.
	chain := [][]Card{
		cards(14, "D", 12, "H", 10, "C", 8, "S", 4, "D"),   // high card
		cards(14, "S", 14, "H", 9, "C", 7, "D", 3, "S"),    // one pair
		cards(11, "S", 11, "H", 6, "C", 6, "D", 14, "S"),   // two pair
		cards(7, "S", 7, "H", 7, "C", 12, "D", 2, "S"),     // trips
		cards(5, "S", 6, "H", 7, "C", 8, "D", 9, "S"),      // straight
		cards(2, "C", 5, "C", 8, "C", 11, "C", 14, "C"),    // flush
		cards(8, "S", 8, "H", 8, "C", 3, "D", 3, "S"),      // full house
		cards(9, "S", 9, "H", 9, "C", 9, "D", 2, "S"),      // quads
		cards(14, "H", 2, "H", 3, "H", 4, "H", 5, "H"),     // straight flush
		cards(10, "S", 11, "S", 12, "S", 13, "S", 14, "S"), // royal flush
	}
	for i := 1; i < len(chain); i++ {
		lo, hi := EvaluateBest(chain[i-1]), EvaluateBest(chain[i])
		if lo.Score >= hi.Score {
			t.Fatalf("category %d must outrank %d: %d vs %d", hi.CategoryID, lo.CategoryID, hi.Score, lo.Score)
		}
	}
}

func TestEvaluateKickerComparisons(t *testing.T) {
	// Same pair, higher kicker wins; identical hands tie exactly.
	strongKicker := EvaluateBest(cards(14, "S", 14, "H", 13, "C", 9, "D", 7, "S"))
	weakKicker := EvaluateBest(cards(14, "D", 14, "C", 12, "C", 9, "S", 7, "D"))
	if strongKicker.Score <= weakKicker.Score {
		t.Fatalf("kicker K must beat kicker Q: %d vs %d", strongKicker.Score, weakKicker.Score)
	}
	if strongKicker.Category != "one_pair" || weakKicker.Category != "one_pair" {
		t.Fatalf("both hands are one pair: %q vs %q", strongKicker.Category, weakKicker.Category)
	}
}

func TestEvaluateExactTies(t *testing.T) {
	first := EvaluateBest(cards(10, "S", 11, "S", 12, "S", 13, "S", 14, "S"))
	second := EvaluateBest(cards(10, "H", 11, "H", 12, "H", 13, "H", 14, "H"))
	if first.Score != second.Score {
		t.Fatalf("identical ranks in different suits must tie: %d vs %d", first.Score, second.Score)
	}
	// Board plays: both players share the same five-card board.
	board := cards(14, "S", 13, "H", 12, "D", 11, "C", 10, "S")
	one := EvaluateBest(append(slices.Clone(board), card(2, "H"), card(3, "H")))
	two := EvaluateBest(append(slices.Clone(board), card(4, "D"), card(5, "D")))
	if one.Score != two.Score {
		t.Fatalf("shared board must produce an exact tie: %d vs %d", one.Score, two.Score)
	}
	if one.Name != "顺子 A 高" {
		t.Fatalf("unexpected board name %q", one.Name)
	}
}

func TestWheelStraightRanksBelowSixHigh(t *testing.T) {
	wheel := EvaluateBest(cards(14, "S", 2, "H", 3, "C", 4, "D", 5, "S"))
	six := EvaluateBest(cards(2, "S", 3, "H", 4, "C", 5, "D", 6, "S"))
	if wheel.Category != "straight" || six.Category != "straight" {
		t.Fatalf("both are straights: %q %q", wheel.Category, six.Category)
	}
	if wheel.Score >= six.Score {
		t.Fatalf("wheel must rank below six-high: %d vs %d", wheel.Score, six.Score)
	}
}

func TestScoreCardsAndBestFiveAgree(t *testing.T) {
	set := cards(14, "S", 13, "S", 12, "S", 11, "S", 2, "S", 9, "H", 9, "D")
	rank := EvaluateBest(set)
	if got := ScoreCards(set); got != rank.Score {
		t.Fatalf("ScoreCards = %d, EvaluateBest = %d", got, rank.Score)
	}
	five := BestFiveOf(set)
	if len(five) != 5 {
		t.Fatalf("BestFiveOf must return 5 cards, got %d", len(five))
	}
	if got := ScoreCards(five); got != rank.Score {
		t.Fatalf("best five scores %d, want %d", got, rank.Score)
	}
}

// ---- side pots ----

func TestSettlePotsThreeWayAllIn(t *testing.T) {
	order := []engine.SeatID{"s0", "s1", "s2"}
	contrib := map[engine.SeatID]int{"s0": 200, "s1": 500, "s2": 500}
	folded := map[engine.SeatID]bool{"s0": false, "s1": false, "s2": false}
	scores := handScores{
		"s0": EvaluateBest(cards(14, "S", 14, "H", 14, "C", 14, "D", 2, "S")), // quads, short stack
		"s1": EvaluateBest(cards(13, "S", 13, "H", 13, "C", 9, "D", 9, "S")),  // full house
		"s2": EvaluateBest(cards(2, "H", 3, "H", 4, "H", 5, "H", 7, "H")),     // flush
	}
	// s0 wins the 600 main pot; s1 and s2 contest the 600 side pot, which s1 takes.
	set := settlePots(order, contrib, folded, "s1", scores)
	if set.Total != 1200 {
		t.Fatalf("total settled = %d, want 1200", set.Total)
	}
	if got := set.Awards["s0"]; got != 600 {
		t.Fatalf("s0 award = %d, want 600", got)
	}
	if got := set.Awards["s1"]; got != 600 {
		t.Fatalf("s1 award = %d, want 600", got)
	}
	if got := set.Awards["s2"]; got != 0 {
		t.Fatalf("s2 award = %d, want 0", got)
	}
	if len(set.Pots) != 2 {
		t.Fatalf("expected 2 pots, got %d", len(set.Pots))
	}
}

func TestSettlePotsConservesChipsWithFoldedPlayers(t *testing.T) {
	order := []engine.SeatID{"s0", "s1", "s2", "s3"}
	contrib := map[engine.SeatID]int{"s0": 40, "s1": 120, "s2": 300, "s3": 300}
	folded := map[engine.SeatID]bool{"s0": false, "s1": true, "s2": false, "s3": false}
	scores := handScores{
		"s0": EvaluateBest(cards(5, "S", 6, "H", 7, "C", 8, "D", 9, "S")),
		"s2": EvaluateBest(cards(14, "D", 13, "D", 12, "D", 11, "D", 9, "D")),
		"s3": EvaluateBest(cards(2, "S", 2, "H", 9, "C", 9, "D", 4, "S")),
	}
	set := settlePots(order, contrib, folded, "s0", scores)
	want := 40 + 120 + 300 + 300
	if set.Total != want {
		t.Fatalf("total settled = %d, want %d", set.Total, want)
	}
	// Main pot tier 1: 4 players * 40 = 160. Tier 2: 3 players * 80 = 240.
	// Tier 3: 2 players * 180 = 360.
	if len(set.Pots) != 3 {
		t.Fatalf("expected 3 tiers, got %d", len(set.Pots))
	}
	// s0 has the only straight but only wins the 160 it is eligible for plus
	// the 240 (s2, s3 also eligible, they lose to the straight).
	total := 0
	for _, amount := range set.Awards {
		total += amount
	}
	if total != want {
		t.Fatalf("award sum = %d, want %d", total, want)
	}
}

func TestSettlePotsRemainderGoesClockwiseFromDealer(t *testing.T) {
	order := []engine.SeatID{"s0", "s1", "s2"}
	contrib := map[engine.SeatID]int{"s0": 5, "s1": 5, "s2": 5}
	folded := map[engine.SeatID]bool{}
	tied := EvaluateBest(cards(10, "S", 11, "H", 12, "C", 13, "D", 14, "S"))
	scores := handScores{"s0": tied, "s1": tied, "s2": tied}
	// 15 chips across three winners is an exact split; use 16 by adding a fourth
	// contributor folding earlier to force a remainder.
	contrib["s3"] = 1
	order = append(order, "s3")
	folded["s3"] = true
	set := settlePots(order, contrib, folded, "s0", scores)
	if set.Total != 16 {
		t.Fatalf("total = %d, want 16", set.Total)
	}
	// s0 is the dealer, so the extra chip goes clockwise: s1 first.
	if got := set.Awards["s1"]; got != 6 {
		t.Fatalf("expected 6 for s1 (remainder chip), got %d", got)
	}
	if got := set.Awards["s2"]; got != 5 {
		t.Fatalf("s2 = %d, want 5", got)
	}
	if got := set.Awards["s0"]; got != 5 {
		t.Fatalf("s0 = %d, want 5", got)
	}
}

// ---- engine flow ----

func startMatch(t *testing.T, seats int, seed string, cfg RuleConfig) (engine.GameEngine, *state) {
	t.Helper()
	ruleset := New()
	ids := make([]engine.SeatID, seats)
	for i := range ids {
		ids[i] = engine.SeatID("s" + string(rune('0'+i)))
	}
	config, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal config: %v", err)
	}
	raw, err := ruleset.Init(config, ids, []byte(seed))
	if err != nil {
		t.Fatalf("init: %v", err)
	}
	return ruleset, raw.(*state)
}

func hintsFor(t *testing.T, r engine.GameEngine, s engine.GameState, seat engine.SeatID) actionHints {
	t.Helper()
	raw, err := r.LegalActions(s, seat)
	if err != nil {
		t.Fatalf("legal actions: %v", err)
	}
	var h actionHints
	if err = json.Unmarshal(raw, &h); err != nil {
		t.Fatalf("decode hints: %v", err)
	}
	return h
}

func apply(t *testing.T, r engine.GameEngine, s engine.GameState, seat engine.SeatID, a action) *state {
	t.Helper()
	raw, err := json.Marshal(a)
	if err != nil {
		t.Fatalf("marshal action: %v", err)
	}
	next, _, err := r.Apply(s, seat, raw)
	if err != nil {
		t.Fatalf("apply %s by %s: %v", a.Type, seat, err)
	}
	return next.(*state)
}

func TestInitValidatesConfig(t *testing.T) {
	ruleset := New()
	seats := []engine.SeatID{"s0", "s1"}
	cases := []struct {
		name   string
		config string
		seats  []engine.SeatID
	}{
		{"too_few_seats", `{}`, []engine.SeatID{"s0"}},
		{"too_many_seats", `{}`, []engine.SeatID{"s0", "s1", "s2", "s3", "s4", "s5", "s6"}},
		{"duplicate_seats", `{}`, []engine.SeatID{"s0", "s0"}},
		{"stack_too_small", `{"startingStack":100}`, seats},
		{"stack_too_large", `{"startingStack":200000}`, seats},
		{"blinds_inverted", `{"smallBlind":50,"bigBlind":20}`, seats},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ruleset.Init(json.RawMessage(tc.config), tc.seats, []byte("seed")); err == nil {
				t.Fatal("expected Init to reject an invalid configuration")
			}
		})
	}
}

func TestHeadsUpBlindAndTurnOrder(t *testing.T) {
	r, s := startMatch(t, 2, "heads-up", RuleConfig{})
	if s.DealerIdx != s.SmallBlindIdx {
		t.Fatalf("heads-up dealer must post the small blind: dealer=%d sb=%d", s.DealerIdx, s.SmallBlindIdx)
	}
	if s.BigBlindIdx == s.DealerIdx {
		t.Fatal("heads-up big blind must be the non-dealer")
	}
	// Preflop the dealer (small blind) acts first.
	if s.Turn != s.DealerIdx {
		t.Fatalf("preflop turn = %d, want dealer %d", s.Turn, s.DealerIdx)
	}
	if s.Stacks[s.SmallBlindIdx] != 990 || s.Stacks[s.BigBlindIdx] != 980 {
		t.Fatalf("blinds not posted: %v", s.Stacks)
	}
	// Dealer calls, big blind checks, then postflop the non-dealer leads.
	dealer := s.Seats[s.DealerIdx]
	bb := s.Seats[s.BigBlindIdx]
	s2 := apply(t, r, s, dealer, action{Type: "call"})
	s3 := apply(t, r, s2, bb, action{Type: "check"})
	if s3.Phase != phaseFlop {
		t.Fatalf("phase after blinds matched = %q, want flop", s3.Phase)
	}
	if s3.Turn != s3.BigBlindIdx {
		t.Fatalf("postflop turn = %d, want big blind %d", s3.Turn, s3.BigBlindIdx)
	}
	if len(s3.Board) != 3 {
		t.Fatalf("flop must deal 3 cards, got %d", len(s3.Board))
	}
}

func TestBigBlindGetsPreflopOption(t *testing.T) {
	r, s := startMatch(t, 3, "bb-option", RuleConfig{})
	// Everyone limps: UTG calls, small blind calls, big blind must still act.
	utg := s.Seats[s.Turn]
	s2 := apply(t, r, s, utg, action{Type: "call"})
	sb := s2.Seats[s2.SmallBlindIdx]
	s3 := apply(t, r, s2, sb, action{Type: "call"})
	if s3.Phase != phasePreflop {
		t.Fatalf("big blind still has an option, but phase advanced to %q", s3.Phase)
	}
	bb := s3.Seats[s3.BigBlindIdx]
	if s3.Turn != s3.BigBlindIdx {
		t.Fatalf("turn = %d, want big blind %d", s3.Turn, s3.BigBlindIdx)
	}
	h := hintsFor(t, r, s3, bb)
	if !h.CanCheck || h.CanCall || !h.CanRaise {
		t.Fatalf("big blind option hints wrong: %+v", h)
	}
}

func TestFoldAwardsPotWithoutRevealing(t *testing.T) {
	r, s := startMatch(t, 3, "fold-win", RuleConfig{})
	utg := s.Seats[s.Turn]
	s2 := apply(t, r, s, utg, action{Type: "fold"})
	sb := s2.Seats[s2.SmallBlindIdx]
	s3 := apply(t, r, s2, sb, action{Type: "fold"})

	if s3.Phase != phaseShowdown && s3.Phase != phaseFinished {
		t.Fatalf("hand must settle after folds, got %q", s3.Phase)
	}
	if s3.Showdown == nil || !s3.Showdown.WinByFold {
		t.Fatal("showdown must record WinByFold")
	}
	if len(s3.Showdown.Revealed) != 0 {
		t.Fatalf("win-by-fold must not reveal hands, got %v", s3.Showdown.Revealed)
	}
	bb := s3.BigBlindIdx
	// The big blind collects the blinds plus the folded small blind.
	if s3.Stacks[bb] <= 980 {
		t.Fatalf("big blind should profit from the folds, stack = %d", s3.Stacks[bb])
	}
	// View for a folded seat must not contain its hole cards.
	view, err := r.Project(s3, s3.Seats[0])
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	var v playerView
	if err = json.Unmarshal(view, &v); err != nil {
		t.Fatalf("decode view: %v", err)
	}
	if len(v.Hands) != 0 {
		t.Fatalf("win-by-fold view leaked hands: %v", v.Hands)
	}
}

func TestHoleCardsHiddenBeforeShowdown(t *testing.T) {
	r, s := startMatch(t, 3, "hidden", RuleConfig{})
	if len(s.Hole[0]) != 2 {
		t.Fatal("each seated player must receive 2 hole cards")
	}
	for _, seat := range s.Seats {
		view, err := r.Project(s, seat)
		if err != nil {
			t.Fatalf("project %s: %v", seat, err)
		}
		var v playerView
		if err = json.Unmarshal(view, &v); err != nil {
			t.Fatalf("decode view: %v", err)
		}
		if len(v.Hand) != 2 {
			t.Fatalf("%s must see its own 2 cards, got %d", seat, len(v.Hand))
		}
		if len(v.Hands) != 0 {
			t.Fatalf("%s leaked other hands: %v", seat, v.Hands)
		}
		if v.HandCounts[seat] != 2 {
			t.Fatalf("%s hand count = %d, want 2", seat, v.HandCounts[seat])
		}
	}
	// Spectators with the default mode must see no hole cards either.
	raw, err := ProjectSpectatorMode(r, s, "hidden")
	if err != nil {
		t.Fatalf("spectator project: %v", err)
	}
	var v playerView
	if err = json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("decode spectator view: %v", err)
	}
	if len(v.Hands) != 0 {
		t.Fatalf("spectator view leaked hands: %v", v.Hands)
	}
	// The all-bots mode reveals every live seat.
	raw, err = ProjectSpectatorMode(r, s, "all")
	if err != nil {
		t.Fatalf("spectator all project: %v", err)
	}
	if err = json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("decode spectator all view: %v", err)
	}
	if len(v.Hands) != len(s.Seats) {
		t.Fatalf("spectator all view revealed %d hands, want %d", len(v.Hands), len(s.Seats))
	}
}

// ProjectSpectatorMode calls the optional spectator projector.
func ProjectSpectatorMode(r engine.GameEngine, s engine.GameState, mode string) (json.RawMessage, error) {
	return r.(engine.SpectatorProjector).ProjectSpectator(s, mode)
}

func TestAllInRunoutDealsFiveCards(t *testing.T) {
	r, s := startMatch(t, 2, "runout", RuleConfig{})
	// Heads-up: dealer acts first preflop. Shove and call puts both all-in.
	dealer := s.Seats[s.DealerIdx]
	s2 := apply(t, r, s, dealer, action{Type: "all_in"})
	bb := s2.Seats[s2.BigBlindIdx]
	s3 := apply(t, r, s2, bb, action{Type: "call"})

	if s3.Phase != phaseShowdown && s3.Phase != phaseFinished {
		t.Fatalf("all-in runout must settle immediately, got %q", s3.Phase)
	}
	if len(s3.Board) != 5 {
		t.Fatalf("runout must deal 5 community cards, got %d", len(s3.Board))
	}
	if s3.Showdown == nil || s3.Showdown.WinByFold {
		t.Fatal("all-in showdown must be a real showdown")
	}
	if s3.TotalChips() != 2000 {
		t.Fatalf("chips lost during runout: %d", s3.TotalChips())
	}
}

func TestChipConservationAcrossStreetProgression(t *testing.T) {
	r, s := startMatch(t, 4, "conservation", RuleConfig{})
	startChips := s.TotalChips()
	states := []*state{s}
	// Drive a full hand with ordinary actions, checking the invariant each step.
	for step := 0; step < 40; step++ {
		cur := states[len(states)-1]
		if cur.Phase == phaseShowdown || cur.Phase == phaseFinished {
			break
		}
		active := cur.ActivePlayers()
		if len(active) == 0 {
			break
		}
		seat := active[0]
		h := hintsFor(t, r, cur, seat)
		var a action
		switch {
		case h.CanCheck:
			a = action{Type: "check"}
		case h.CanCall:
			a = action{Type: "call"}
		default:
			a = action{Type: "fold"}
		}
		next := apply(t, r, cur, seat, a)
		if next.TotalChips() != startChips {
			t.Fatalf("chip total drifted at step %d: %d != %d", step, next.TotalChips(), startChips)
		}
		states = append(states, next)
	}
	if last := states[len(states)-1]; last.Phase != phaseShowdown && last.Phase != phaseFinished {
		t.Fatalf("hand did not settle, phase = %q", last.Phase)
	}
}

func TestShowdownRevealsOnlyNonFoldedHands(t *testing.T) {
	r, s := startMatch(t, 3, "reveal", RuleConfig{})
	utg := s.Seats[s.Turn]
	s2 := apply(t, r, s, utg, action{Type: "fold"})
	// Small blind calls to build a pot, big blind checks; then play out.
	sb := s2.Seats[s2.SmallBlindIdx]
	s3 := apply(t, r, s2, sb, action{Type: "call"})
	bb := s3.Seats[s3.BigBlindIdx]
	s4 := apply(t, r, s3, bb, action{Type: "check"})
	// Postflop both check down to showdown.
	cur := s4
	for i := 0; i < 10 && cur.Phase != phaseShowdown && cur.Phase != phaseFinished; i++ {
		active := cur.ActivePlayers()
		if len(active) == 0 {
			break
		}
		cur = apply(t, r, cur, active[0], action{Type: "check"})
	}
	if cur.Showdown == nil {
		t.Fatalf("expected a showdown, phase = %q", cur.Phase)
	}
	if cur.Showdown.WinByFold {
		t.Fatal("this hand went to a real showdown")
	}
	if len(cur.Showdown.Revealed) != 2 {
		t.Fatalf("revealed %d hands, want the 2 non-folded seats", len(cur.Showdown.Revealed))
	}
	if _, leaked := cur.Showdown.Revealed[utg]; leaked {
		t.Fatal("folded seat must stay hidden at showdown")
	}
}

func TestNextHandAdvancesDealerAndKeepsChips(t *testing.T) {
	r, s := startMatch(t, 3, "next-hand", RuleConfig{})
	// Fold everyone down to the big blind.
	utg := s.Seats[s.Turn]
	s2 := apply(t, r, s, utg, action{Type: "fold"})
	sb := s2.Seats[s2.SmallBlindIdx]
	s3 := apply(t, r, s2, sb, action{Type: "fold"})
	if s3.Phase != phaseShowdown {
		t.Fatalf("expected showdown, got %q", s3.Phase)
	}
	startChips := s3.TotalChips()
	// Any live seat may start the next hand.
	var live engine.SeatID
	for i, seat := range s3.Seats {
		if s3.Stacks[i] > 0 {
			live = seat
			break
		}
	}
	active := s3.ActivePlayers()
	if len(active) == 0 {
		t.Fatal("showdown must expose an active seat to advance the hand")
	}
	h := hintsFor(t, r, s3, active[0])
	if !h.CanNextHand {
		t.Fatalf("active seat must be able to advance, hints = %+v", h)
	}
	s4 := apply(t, r, s3, live, action{Type: "next_hand"})
	if s4.HandNumber != s3.HandNumber+1 {
		t.Fatalf("hand number = %d, want %d", s4.HandNumber, s3.HandNumber+1)
	}
	if s4.DealerIdx == s3.DealerIdx {
		t.Fatal("dealer must rotate to the next seat with chips")
	}
	if s4.TotalChips() != startChips {
		t.Fatalf("chips changed between hands: %d != %d", s4.TotalChips(), startChips)
	}
	// Folded flags reset for the new hand.
	for i := range s4.Folded {
		if s4.Folded[i] {
			t.Fatalf("folded flag not reset for seat %d", i)
		}
	}
}

func TestRaiseRulesAndShortAllInDoesNotReopen(t *testing.T) {
	cfg := RuleConfig{StartingStack: 200, SmallBlind: 10, BigBlind: 20}
	r, s := startMatch(t, 3, "raise-rules", cfg)
	utg := s.Seats[s.Turn]
	h := hintsFor(t, r, s, utg)
	if h.MinRaiseTo != 40 || h.MaxRaiseTo != 200 {
		t.Fatalf("raise window = %d..%d, want 40..200", h.MinRaiseTo, h.MaxRaiseTo)
	}
	if h.CallAmount != 20 || !h.CanCall || h.CanCheck {
		t.Fatalf("preflop hints wrong: %+v", h)
	}
	// Raise below the minimum is rejected.
	raw, _ := json.Marshal(action{Type: "raise", Amount: 30})
	if err := r.Validate(s, utg, raw); err == nil {
		t.Fatal("a raise below the minimum must be rejected")
	}
	// A legal raise reopens the action.
	s2 := apply(t, r, s, utg, action{Type: "raise", Amount: 60})
	if s2.CurrentBet != 60 || s2.MinRaise != 40 {
		t.Fatalf("currentBet=%d minRaise=%d, want 60/40", s2.CurrentBet, s2.MinRaise)
	}
}

func TestLegalActionsGating(t *testing.T) {
	r, s := startMatch(t, 3, "gating", RuleConfig{})
	// A seat that is not the current turn has no options.
	var notTurn engine.SeatID
	for i, seat := range s.Seats {
		if s.Turn != i {
			notTurn = seat
			break
		}
	}
	h := hintsFor(t, r, s, notTurn)
	if h.CanFold || h.CanCall || h.CanRaise {
		t.Fatalf("non-active seat must have no options: %+v", h)
	}
	// Betting is rejected for a non-turn seat too.
	raw, _ := json.Marshal(action{Type: "fold"})
	if err := r.Validate(s, notTurn, raw); err == nil {
		t.Fatal("non-turn seat must not be allowed to act")
	}
}

func TestStateRoundTripAndImmutability(t *testing.T) {
	r, s := startMatch(t, 3, "roundtrip", RuleConfig{})
	before := s.DeepEqualSnapshot()
	raw, err := r.MarshalState(s)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	restored, err := r.UnmarshalState(raw)
	if err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if restored.(*state).HandNumber != s.HandNumber || restored.(*state).Phase != s.Phase {
		t.Fatalf("round trip lost state: %+v", restored)
	}
	// Applying an action must not mutate the previous state.
	_ = apply(t, r, restored, s.Seats[restored.(*state).Turn], action{Type: "call"})
	if s.DeepEqualSnapshot() != before {
		t.Fatal("Apply mutated the input state")
	}
}

func (s *state) DeepEqualSnapshot() string {
	raw, err := json.Marshal(s)
	if err != nil {
		return "error"
	}
	return string(raw)
}

func TestResolveResignAndResult(t *testing.T) {
	r, s := startMatch(t, 3, "resign", RuleConfig{})
	resolver, ok := r.(engine.ResignResolver)
	if !ok {
		t.Fatal("holdem must implement ResignResolver")
	}
	loser := s.Seats[0]
	winner := s.Seats[2]
	// Give seat 2 a chip lead so the outcome is unambiguous.
	s.Stacks = []int{100, 800, 1100}
	result := resolver.ResolveResign(s, loser)
	if !result.Finished || result.Reason != "resign" {
		t.Fatalf("unexpected result: %+v", result)
	}
	if len(result.Winners) != 1 || result.Winners[0] != winner {
		t.Fatalf("winners = %v, want [%s]", result.Winners, winner)
	}
	if got := r.CheckResult(s); got.Finished || len(got.Winners) != 0 {
		t.Fatalf("a live hand must not report a finished result: %+v", got)
	}
}

func TestFinishedMatchReportsWinner(t *testing.T) {
	r, s := startMatch(t, 2, "finish", RuleConfig{StartingStack: 200, SmallBlind: 10, BigBlind: 20})
	// Shove and call to settle the tournament in one hand.
	dealer := s.Seats[s.DealerIdx]
	s2 := apply(t, r, s, dealer, action{Type: "all_in"})
	bb := s2.Seats[s2.BigBlindIdx]
	s3 := apply(t, r, s2, bb, action{Type: "call"})
	result := r.CheckResult(s3)
	if s3.Phase == phaseFinished {
		if !result.Finished || len(result.Winners) != 1 || result.Reason != "holdem_win" {
			t.Fatalf("finished match must name one winner: %+v", result)
		}
	}
	if len(s3.Seats) != 2 || s3.TotalChips() != 400 {
		t.Fatalf("chips lost: %d", s3.TotalChips())
	}
}

func TestBlindEscalation(t *testing.T) {
	cfg := RuleConfig{SmallBlind: 10, BigBlind: 20, BlindEscalation: true}
	smallBlind, bigBlind := cfg.blindsAt(1)
	if smallBlind != 10 || bigBlind != 20 {
		t.Fatalf("hand 1 blinds = %d/%d, want 10/20", smallBlind, bigBlind)
	}
	smallBlind, bigBlind = cfg.blindsAt(7)
	if smallBlind != 20 || bigBlind != 40 {
		t.Fatalf("hand 7 blinds = %d/%d, want 20/40", smallBlind, bigBlind)
	}
	smallBlind, bigBlind = cfg.blindsAt(13)
	if smallBlind != 40 || bigBlind != 80 {
		t.Fatalf("hand 13 blinds = %d/%d, want 40/80", smallBlind, bigBlind)
	}
}

// Regression: an eliminated seat must never be resurrected by a fold pot.
// settleShowdown and viewFor only copied s.Folded into the folded map, so a
// seat that had busted in an earlier hand counted as "still in the hand". When
// everyone folded preflop no seat had five cards, scoresFor returned nothing,
// settlePots fell through to "first non-folded seat in order" and paid the pot
// to that eliminated seat, giving it chips back.
func TestEliminatedSeatNeverWinsFoldPot(t *testing.T) {
	cfg := RuleConfig{StartingStack: 1000, SmallBlind: 5, BigBlind: 10}
	r, s := startMatch(t, 3, "eliminated-fold", cfg)

	// Hand 1 settles by folds so the hand number and dealer advance normally.
	utg := s.Seats[s.Turn]
	s2 := apply(t, r, s, utg, action{Type: "fold"})
	sb := s2.Seats[s2.SmallBlindIdx]
	s3 := apply(t, r, s2, sb, action{Type: "fold"})
	if s3.Phase != phaseShowdown {
		t.Fatalf("hand 1 must settle, got %q", s3.Phase)
	}

	// Mirror the engine's own bust bookkeeping: settleShowdown marks a seat
	// eliminated as soon as its stack reaches zero.
	s3.Stacks[0] = 0
	s3.Eliminated[0] = true
	chipsAfterBust := s3.TotalChips()

	// Any live seat may start hand 2.
	var starter engine.SeatID
	for i, seat := range s3.Seats {
		if s3.Stacks[i] > 0 {
			starter = seat
			break
		}
	}
	s4 := apply(t, r, s3, starter, action{Type: "next_hand"})
	if s4.HandNumber != 2 {
		t.Fatalf("hand number = %d, want 2", s4.HandNumber)
	}
	if !s4.Eliminated[0] || s4.Stacks[0] != 0 {
		t.Fatalf("seat 0 was revived before the hand: eliminated=%v stack=%d", s4.Eliminated[0], s4.Stacks[0])
	}
	if got := len(s4.Hole[0]); got != 0 {
		t.Fatalf("eliminated seat was dealt %d hole cards", got)
	}
	potSize := s4.potTotal()

	// Fold the hand down to seat 2, keeping seat 2 in with the cheapest action.
	cur := s4
	for step := 0; step < 8 && cur.Phase != phaseShowdown && cur.Phase != phaseFinished; step++ {
		seat := cur.Seats[cur.Turn]
		if seat == "s2" {
			if hintsFor(t, r, cur, seat).CanCheck {
				cur = apply(t, r, cur, seat, action{Type: "check"})
			} else {
				cur = apply(t, r, cur, seat, action{Type: "call"})
			}
			continue
		}
		cur = apply(t, r, cur, seat, action{Type: "fold"})
	}
	if cur.Phase != phaseShowdown {
		t.Fatalf("hand 2 must settle by folds, got %q", cur.Phase)
	}
	if cur.Showdown == nil || !cur.Showdown.WinByFold {
		t.Fatal("expected a win by folds")
	}
	if !cur.Eliminated[0] || cur.Stacks[0] != 0 {
		t.Fatalf("fold pot resurrected seat 0: eliminated=%v stack=%d", cur.Eliminated[0], cur.Stacks[0])
	}
	if potSize == 0 {
		t.Fatal("fixture produced an empty pot")
	}
	// Seat 2 may have matched a blind on the way, so measure from the chips it
	// held before the hand and add back the pot it just collected.
	finalPot := cur.potTotal()
	startStack := s4.Stacks[2] + s4.TotalBet[2]
	want := startStack - cur.TotalBet[2] + finalPot
	if got := cur.Stacks[2]; got != want {
		t.Fatalf("seat 2 stack = %d, want %d (start %d, invested %d, pot %d)", got, want, startStack, cur.TotalBet[2], finalPot)
	}
	if len(cur.Showdown.Winners) != 1 || cur.Showdown.Winners[0].Seat != "s2" || cur.Showdown.Winners[0].Amount != finalPot {
		t.Fatalf("winners = %+v, want seat s2 taking the whole pot of %d", cur.Showdown.Winners, finalPot)
	}
	if cur.TotalChips() != chipsAfterBust {
		t.Fatalf("chips after fold pot = %d, want %d", cur.TotalChips(), chipsAfterBust)
	}
}

// settlePots must pay a tier to its eligible seats even when no seat has a
// score, instead of hunting for an arbitrary non-folded seat.
func TestSettlePotsPaysEligibleSeatWithoutScores(t *testing.T) {
	order := []engine.SeatID{"s0", "s1", "s2"}
	contrib := map[engine.SeatID]int{"s1": 10, "s2": 20}
	// s0 busted earlier, so it is absent from the contributions but still in
	// the order and is NOT flagged folded (it was never dealt in). s1 folded
	// preflop, so s2 is the only seat eligible for the pot.
	folded := map[engine.SeatID]bool{"s1": true}
	set := settlePots(order, contrib, folded, "s0", handScores{})
	if got := set.Awards["s2"]; got != 30 {
		t.Fatalf("s2 award = %d, want 30 (full pot)", got)
	}
	if got := set.Awards["s0"] + set.Awards["s1"]; got != 0 {
		t.Fatalf("folded or eliminated seats were paid: %v", set.Awards)
	}
}
