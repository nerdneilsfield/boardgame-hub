package guandan

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
)

var seats = []engine.SeatID{"s0", "s1", "s2", "s3"}

func cardID(deck int, suit string, rank int) int {
	if suit == "J" {
		return deck*54 + 52 + rank - 15
	}
	return deck*54 + strings.Index("SHCD", suit)*13 + rank - 2
}

func card(deck int, suit string, rank int) Card {
	return ParseCard(cardID(deck, suit, rank))
}

func TestPatterns(t *testing.T) {
	wild := card(0, "H", 2)
	cases := []struct {
		name  string
		cards []Card
		kind  string
		rank  int
	}{
		{"wild straight chooses high end", []Card{card(0, "S", 5), card(0, "C", 6), card(0, "D", 7), card(0, "H", 8), wild}, "straight", 9},
		{"wild fills low end beside ace", []Card{card(0, "S", 11), card(0, "C", 12), card(0, "D", 13), card(0, "H", 14), wild}, "straight", 14},
		{"low ace", []Card{card(0, "S", 14), card(0, "C", 2), card(0, "D", 3), card(0, "H", 4), card(0, "S", 5)}, "straight", 5},
		{"same suit wins ambiguity", []Card{card(0, "S", 5), card(0, "S", 6), card(0, "S", 7), card(0, "S", 8), wild}, "straight_flush", 9},
		{"wild five bomb", []Card{card(0, "S", 7), card(0, "C", 7), card(0, "D", 7), card(1, "S", 7), wild}, "bomb", 7},
		{"wild full house", []Card{card(0, "S", 7), card(0, "C", 7), card(0, "S", 9), card(0, "C", 9), wild}, "full_house", 9},
		{"wild tube", []Card{card(0, "S", 7), card(0, "C", 7), card(0, "S", 8), card(0, "C", 8), card(0, "S", 9), wild}, "tube", 9},
		{"wild plate", []Card{card(0, "S", 7), card(0, "C", 7), card(0, "D", 7), card(0, "S", 8), card(0, "C", 8), wild}, "plate", 8},
		{"wild cannot pair a joker", []Card{card(0, "J", 15), wild}, "", 0},
		{"same-size joker pair", []Card{card(0, "J", 15), card(1, "J", 15)}, "pair", 16},
		{"mixed joker pair", []Card{card(0, "J", 15), card(1, "J", 16)}, "", 0},
		{"joker pair forbidden in full house", []Card{card(0, "J", 15), card(1, "J", 15), card(0, "S", 7), card(0, "C", 7), wild}, "", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, ok := EvalPattern(tc.cards, 2)
			if ok != (tc.kind != "") || p.Type != tc.kind || p.MainRank != tc.rank {
				t.Fatalf("pattern = %+v, ok %v, want %q rank %d", p, ok, tc.kind, tc.rank)
			}
		})
	}
}

func TestBombOrder(t *testing.T) {
	wild := card(0, "H", 2)
	rankCards := func(rank, n int) []Card {
		out := make([]Card, 0, n)
		for deck := range 2 {
			for _, suit := range []string{"S", "H", "C", "D"} {
				out = append(out, card(deck, suit, rank))
			}
		}
		if rank != 2 {
			out = append(out, wild, card(1, "H", 2))
		}
		return out[:n]
	}
	line := [][]Card{
		rankCards(7, 4), rankCards(7, 5),
		{card(0, "S", 8), card(0, "S", 9), card(0, "S", 10), card(0, "S", 11), card(0, "S", 12)},
		rankCards(7, 6), rankCards(8, 6), rankCards(7, 7), rankCards(7, 8), rankCards(7, 9), rankCards(7, 10),
		{card(0, "J", 15), card(1, "J", 15), card(0, "J", 16), card(1, "J", 16)},
	}
	for i, cards := range line {
		p, ok := EvalPattern(cards, 2)
		if !ok || p.BombTier == 0 || CanBeat(p, p) {
			t.Fatalf("invalid bomb at %d: %+v", i, p)
		}
		if i == 0 {
			continue
		}
		prev, _ := EvalPattern(line[i-1], 2)
		if !CanBeat(prev, p) || CanBeat(p, prev) {
			t.Fatalf("bomb order: %+v must beat %+v", p, prev)
		}
	}
	level, _ := EvalPattern([]Card{card(0, "S", 2)}, 2)
	ace, _ := EvalPattern([]Card{card(0, "S", 14)}, 2)
	joker, _ := EvalPattern([]Card{card(0, "J", 15)}, 2)
	if !CanBeat(ace, level) || !CanBeat(level, joker) {
		t.Fatalf("single order: ace %+v, level %+v, joker %+v", ace, level, joker)
	}
}

func TestDealAndProjectionPrivacy(t *testing.T) {
	rules := New()
	s, err := rules.Init(nil, seats, []byte("secret seed"))
	if err != nil {
		t.Fatal(err)
	}
	copyState, err := rules.Init(nil, seats, []byte("secret seed"))
	if err != nil {
		t.Fatal(err)
	}
	before, err := rules.MarshalState(s)
	if err != nil {
		t.Fatal(err)
	}
	other, err := rules.MarshalState(copyState)
	if err != nil || string(before) != string(other) {
		t.Fatalf("deal not reproducible: %v", err)
	}
	all := make(map[int]bool)
	for _, seat := range seats {
		view := project(t, s, seat)
		if len(view.Hand) != 27 || view.HandCounts[seat] != 27 {
			t.Fatalf("%s has view %+v", seat, view)
		}
		for _, c := range view.Hand {
			if all[c.ID] || c.ID < 0 || c.ID >= 108 {
				t.Fatalf("duplicate or invalid physical card %+v", c)
			}
			all[c.ID] = true
		}
	}
	if len(all) != 108 || len(project(t, s, "").Hand) != 0 {
		t.Fatal("deck or spectator projection invalid")
	}
	viewJSON, err := rules.Project(s, "")
	if err != nil || strings.Contains(string(viewJSON), "dealKey") || strings.Contains(string(viewJSON), "secret seed") {
		t.Fatalf("spectator view leaks deal material: %s (%v)", viewJSON, err)
	}
	id := project(t, s, "s0").Hand[0].ID
	if err = rules.Validate(s, "s0", encode(t, action{Type: "play", Cards: []int{id, id}})); err == nil {
		t.Fatal("duplicate physical card accepted")
	}
	foreignID := project(t, s, "s1").Hand[0].ID
	if err = rules.Validate(s, "s0", encode(t, action{Type: "play", Cards: []int{foreignID}})); err == nil {
		t.Fatal("another seat's card accepted")
	}
	next, e := apply(t, s, "s0", action{Type: "play", Cards: []int{id}})
	if project(t, next, "s0").HandCounts["s0"] != 26 || e.Pattern == nil || e.Pattern.Type != "single" {
		t.Fatalf("play didn't remove exactly one card or normalize pattern: %+v", e)
	}
	unchanged, err := rules.MarshalState(s)
	if err != nil || string(unchanged) != string(before) {
		t.Fatal("Apply mutated original state")
	}
	assertRoundTrip(t, next)
}

func TestDoubleTributeTieAndPrivateReturn(t *testing.T) {
	first := cardID(0, "J", 15)
	second := cardID(1, "J", 15)
	s := fixture([4][]int{
		{cardID(0, "S", 12), cardID(0, "S", 13)},
		{first, cardID(0, "C", 3)},
		{cardID(0, "D", 5), cardID(0, "D", 8)},
		{second, cardID(0, "C", 4)},
	})
	s.beginTribute([]int{0, 2, 3, 1})
	if !slices.Equal(s.ActivePlayers(), []engine.SeatID{"s3", "s1"}) {
		t.Fatal(s.ActivePlayers())
	}
	next, _ := apply(t, s, "s3", action{Type: "tribute", Card: &second})
	next, _ = apply(t, next, "s1", action{Type: "tribute", Card: &first})
	if got := project(t, next, "").TributeInfo; got.OpeningSeat != "s1" || !slices.Equal(next.ActivePlayers(), []engine.SeatID{"s2", "s0"}) {
		t.Fatalf("tie tribute: %+v, active %v", got, next.ActivePlayers())
	}
	bad := cardID(0, "S", 13)
	if err := New().Validate(next, "s0", encode(t, action{Type: "return_tribute", Card: &bad})); err == nil {
		t.Fatal("higher fallback return was allowed")
	}
	fallback, err := FallbackAction(next, "s0")
	if err != nil {
		t.Fatal(err)
	}
	var returned action
	if err = json.Unmarshal(fallback, &returned); err != nil || returned.Card == nil || *returned.Card != cardID(0, "S", 12) {
		t.Fatalf("fallback return = %s (%v)", fallback, err)
	}
	before, err := New().MarshalState(next)
	if err != nil {
		t.Fatal(err)
	}
	newState, e := apply(t, next, "s0", returned)
	original, err := New().MarshalState(next)
	if err != nil || string(original) != string(before) {
		t.Fatal("return mutated old state")
	}
	if e.FromSeat != "s0" || e.ToSeat != "s1" || e.Card == nil || e.Card.Rank != 12 {
		t.Fatalf("return event = %+v", e)
	}
	for _, viewer := range []engine.SeatID{"", "s0", "s1", "s2", "s3"} {
		allowed := viewer == "s0" || viewer == "s1"
		filtered, filterErr := New().ProjectEvent(encode(t, e), viewer)
		if filterErr != nil {
			t.Fatal(filterErr)
		}
		var fields map[string]json.RawMessage
		if err = json.Unmarshal(filtered, &fields); err != nil {
			t.Fatal(err)
		}
		if _, visible := fields["card"]; visible != allowed || (!allowed && len(fields) != 3) {
			t.Fatalf("private card exposed or missing for %q: %s", viewer, filtered)
		}
		info := project(t, newState, viewer).TributeInfo
		for _, exchange := range info.Exchanges {
			if exchange.FromSeat == "s1" && (!exchange.Returned || (exchange.ReturnCard != nil) != allowed || exchange.Tribute == nil) {
				t.Fatalf("return projection for %q: %+v", viewer, exchange)
			}
		}
	}
	assertRoundTrip(t, newState)
	chosen := cardID(0, "D", 5)
	final, _ := apply(t, newState, "s2", action{Type: "return_tribute", Card: &chosen})
	if !slices.Equal(final.ActivePlayers(), []engine.SeatID{"s1"}) || project(t, final, "").Phase != "playing" {
		t.Fatalf("opening after return = %v", final.ActivePlayers())
	}
}

func TestTributeAndResistance(t *testing.T) {
	bigOne := cardID(0, "J", 16)
	bigTwo := cardID(1, "J", 16)
	s := fixture([4][]int{{0}, {bigOne}, {2}, {bigTwo}})
	s.beginTribute([]int{0, 2, 1, 3})
	if !slices.Equal(s.ActivePlayers(), []engine.SeatID{"s0"}) || !project(t, s, "").TributeInfo.Resisted {
		t.Fatal("double tribute should be resisted by one big joker per donor")
	}
	s = fixture([4][]int{{0}, {bigOne, bigTwo}, {2}, {3}})
	s.beginTribute([]int{0, 3, 2, 1})
	if !slices.Equal(s.ActivePlayers(), []engine.SeatID{"s0"}) || !project(t, s, "").TributeInfo.Resisted {
		t.Fatal("single tribute should be resisted by two big jokers")
	}

	level := cardID(0, "D", 2)
	wild := cardID(0, "H", 2)
	ace := cardID(0, "D", 14)
	s = fixture([4][]int{{0}, {level, wild, ace}, {2}, {3}})
	s.beginTribute([]int{0, 3, 2, 1})
	if !slices.Equal(s.ActivePlayers(), []engine.SeatID{"s1"}) {
		t.Fatal(s.ActivePlayers())
	}
	for _, illegal := range []int{wild, ace} {
		if err := New().Validate(s, "s1", encode(t, action{Type: "tribute", Card: &illegal})); err == nil {
			t.Fatalf("invalid tribute %d accepted", illegal)
		}
	}
	next, e := apply(t, s, "s1", action{Type: "tribute", Card: &level})
	if e.Card == nil || e.Card.ID != level || !slices.Equal(next.ActivePlayers(), []engine.SeatID{"s0"}) {
		t.Fatalf("single tribute: %+v, active %v", e, next.ActivePlayers())
	}
}

func TestCatchWindCountsOnlyRemainingSeats(t *testing.T) {
	s := fixture([4][]int{{cardID(0, "S", 8)}, {cardID(0, "C", 3)}, {cardID(0, "S", 6)}, {}})
	s.FinishOrder = []int{3}
	next, _ := apply(t, s, "s0", action{Type: "play", Cards: s.Hands[0]})
	next, _ = apply(t, next, "s1", action{Type: "pass"})
	next, _ = apply(t, next, "s2", action{Type: "pass"})
	view := project(t, next, "s2")
	if !slices.Equal(view.ActivePlayers, []engine.SeatID{"s2"}) || view.LastPlay != nil || view.PassCount != 0 {
		t.Fatalf("teammate didn't catch wind: %+v", view)
	}
	if err := New().Validate(next, "s2", []byte(`{"type":"pass"}`)); err == nil {
		t.Fatal("leader was allowed to pass")
	}
}

func TestUpgradeAndFinish(t *testing.T) {
	cases := []struct {
		name, mode string
		level      int
		levelTeam  int
		order      []int
		last       int
		wantLevel  int
		finished   bool
	}{
		{"king caps at ace", "upgrade", 13, 0, []int{0}, 2, 14, false},
		{"ace double first", "upgrade", 14, 0, []int{0}, 2, 14, true},
		{"ace first and third", "upgrade", 14, 0, []int{0, 1}, 2, 14, true},
		{"ace first and last stays ace", "upgrade", 14, 0, []int{0, 1}, 3, 14, false},
		{"ace belongs to the other team", "upgrade", 14, 1, []int{0}, 2, 14, false},
		{"single does not redeal", "single", 2, 0, []int{0}, 2, 2, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := fixture([4][]int{{0}, {1}, {2}, {3}})
			s.RoundsMode, s.LevelRank, s.LevelTeam, s.Turn = tc.mode, tc.level, tc.levelTeam, tc.last
			s.TeamLevels = [2]int{tc.level, tc.level}
			s.FinishOrder = tc.order
			for _, seat := range tc.order {
				s.Hands[seat] = nil
			}
			next, _ := apply(t, s, seats[tc.last], action{Type: "play", Cards: s.Hands[tc.last]})
			result := New().CheckResult(next)
			v := project(t, next, "")
			if result.Finished != tc.finished || v.TeamLevels[0] != tc.wantLevel {
				t.Fatalf("result %+v, levels %v, want finished %v & level %d", result, v.TeamLevels, tc.finished, tc.wantLevel)
			}
			if tc.finished {
				if v.Phase != "finished" || len(v.ActivePlayers) != 0 || !slices.Equal(result.Winners, []engine.SeatID{"s0", "s2"}) {
					t.Fatalf("end state %s, active %v, winners %v", v.Phase, v.ActivePlayers, result.Winners)
				}
			} else if v.Round != 2 {
				t.Fatalf("round = %d, want 2", v.Round)
			}
		})
	}
}

func fixture(hands [4][]int) state {
	return state{
		Hands: hands, Seats: [4]engine.SeatID{"s0", "s1", "s2", "s3"}, Phase: "playing",
		Round: 1, RoundsMode: "upgrade", LevelRank: 2, TeamLevels: [2]int{2, 2},
	}
}

func encode(t *testing.T, value any) json.RawMessage {
	t.Helper()
	output, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return output
}

func apply(t *testing.T, s engine.GameState, seat engine.SeatID, input action) (engine.GameState, event) {
	t.Helper()
	next, raw, err := New().Apply(s, seat, encode(t, input))
	if err != nil {
		t.Fatalf("%s %+v: %v", seat, input, err)
	}
	var e event
	if err = json.Unmarshal(raw, &e); err != nil {
		t.Fatal(err)
	}
	return next, e
}

func project(t *testing.T, s engine.GameState, seat engine.SeatID) playerView {
	t.Helper()
	raw, err := New().Project(s, seat)
	if err != nil {
		t.Fatal(err)
	}
	var v playerView
	if err = json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func assertRoundTrip(t *testing.T, s engine.GameState) {
	t.Helper()
	rules := New()
	raw, err := rules.MarshalState(s)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := rules.UnmarshalState(raw)
	if err != nil {
		t.Fatal(err)
	}
	second, err := rules.MarshalState(restored)
	if err != nil || string(second) != string(raw) {
		t.Fatalf("snapshot changed: %s -> %s (%v)", raw, second, err)
	}
}

func TestFallbackCompletesUpgradeMatchAfterSnapshot(t *testing.T) {
	rules := New()
	current, err := rules.Init([]byte(`{"startLevel":13}`), seats, []byte("upgrade match"))
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := rules.MarshalState(current)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := rules.UnmarshalState(snapshot)
	if err != nil {
		t.Fatal(err)
	}

	for range 1500 {
		active := current.ActivePlayers()
		if len(active) == 0 {
			result := rules.CheckResult(current)
			if !result.Finished || len(result.Winners) != 2 || project(t, current, "").Round < 2 {
				t.Fatalf("upgrade game stopped without a team winning after a redeal: %+v", result)
			}
			return
		}
		move, moveErr := FallbackAction(current, active[0])
		if moveErr != nil {
			t.Fatal(moveErr)
		}
		current, _, err = rules.Apply(current, active[0], move)
		if err != nil {
			t.Fatalf("fallback %s failed: %v", move, err)
		}
		restored, _, err = rules.Apply(restored, active[0], move)
		if err != nil {
			t.Fatalf("restored match rejected %s: %v", move, err)
		}
		a, marshalErr := rules.MarshalState(current)
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		b, marshalErr := rules.MarshalState(restored)
		if marshalErr != nil || string(a) != string(b) {
			t.Fatalf("restored match diverged after %s: %v", move, marshalErr)
		}
	}
	t.Fatal("upgrade match did not finish within 1500 fallback actions")
}
