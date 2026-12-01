package guandan

import (
	"crypto/sha256"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
)

var seats = []engine.SeatID{"s0", "s1", "s2", "s3"}

func TestRulePresetsAndOverrides(t *testing.T) {
	for _, tc := range []struct {
		config string
		mode   string
		level  int
		want   RulesView
	}{
		{"", "upgrade", 2, RulesView{
			Preset: "standard", ShuffleMode: "standard", TributeEnabled: true, ReturnMaxRank: 10,
			WildcardEnabled: true, PassAMode: "standard", FirstLeadMode: "random",
		}},
		{`{"preset":"jiangsu"}`, "upgrade", 2, RulesView{
			Preset: "jiangsu", ShuffleMode: "riffle", TributeEnabled: true, ReturnMaxRank: 10,
			WildcardEnabled: true, PassAMode: "three_fail_reset", MustPlayLevels: []int{2, 5, 10, 14}, FirstLeadMode: "random",
		}},
		{`{"preset":"anhui"}`, "upgrade", 2, RulesView{
			Preset: "anhui", ShuffleMode: "no_shuffle", TributeEnabled: false, ReturnMaxRank: 14,
			WildcardEnabled: true, PassAMode: "any_head", FirstLeadMode: "random",
		}},
		{`{"preset":"custom","roundsMode":"single","startLevel":7,"shuffleMode":"riffle","tributeEnabled":false,"returnMaxRank":14,"wildcardEnabled":false,"passAMode":"any_head","mustPlayLevels":[14,5,5,2],"firstLeadMode":"seat0"}`, "single", 7, RulesView{
			Preset: "custom", ShuffleMode: "riffle", TributeEnabled: false, ReturnMaxRank: 14,
			WildcardEnabled: false, PassAMode: "any_head", MustPlayLevels: []int{2, 5, 14}, FirstLeadMode: "seat0",
		}},
		{`{"preset":"jiangsu","mustPlayLevels":[],"shuffleMode":"standard"}`, "upgrade", 2, RulesView{
			Preset: "jiangsu", ShuffleMode: "standard", TributeEnabled: true, ReturnMaxRank: 10,
			WildcardEnabled: true, PassAMode: "three_fail_reset", MustPlayLevels: []int{}, FirstLeadMode: "random",
		}},
	} {
		current, err := New().Init(json.RawMessage(tc.config), seats, nil)
		if err != nil {
			t.Fatalf("%s: %v", tc.config, err)
		}
		s := current.(state)
		if s.RoundsMode != tc.mode || s.LevelRank != tc.level || s.TeamLevels != [2]int{tc.level, tc.level} || !reflect.DeepEqual(s.Rules, tc.want) {
			t.Fatalf("%s: mode %s, levels %v, rules %+v", tc.config, s.RoundsMode, s.TeamLevels, s.Rules)
		}
		view := project(t, s, "")
		if len(tc.want.MustPlayLevels) == 0 {
			tc.want.MustPlayLevels = nil // omitempty omits empty overrides after resolution.
		}
		if !reflect.DeepEqual(view.Rules, tc.want) {
			t.Fatalf("%s: projected rules %+v, want %+v", tc.config, view.Rules, tc.want)
		}
		if s.Rules.FirstLeadMode == "seat0" && (s.Turn != 0 || s.OpeningSeat != 0) {
			t.Fatalf("seat0 mode opened on seats %d, %d", s.Turn, s.OpeningSeat)
		}
		assertRoundTrip(t, s)
	}
	for _, config := range []string{
		`{"preset":"regional"}`, `{"roundsMode":"unknown"}`, `{"startLevel":1}`, `{"startLevel":15}`,
		`{"shuffleMode":"unknown"}`, `{"returnMaxRank":11}`, `{"passAMode":"unknown"}`,
		`{"mustPlayLevels":[2,15]}`, `{"mustPlayLevels":[1]}`, `{"firstLeadMode":"unknown"}`,
	} {
		if _, err := New().Init(json.RawMessage(config), seats, nil); err == nil {
			t.Errorf("accepted invalid config %s", config)
		}
	}
}

func TestLegacySnapshotRuleDefaults(t *testing.T) {
	s := fixture([4][]int{{0}, {1}, {2}, {3}})
	s.Turn = 2
	var snapshot map[string]json.RawMessage
	if err := json.Unmarshal(encode(t, s), &snapshot); err != nil {
		t.Fatal(err)
	}
	delete(snapshot, "rules")
	current, err := New().UnmarshalState(encode(t, snapshot))
	if err != nil {
		t.Fatal(err)
	}
	want := standardRules()
	want.FirstLeadMode = "seat0"
	if got := current.(state); !reflect.DeepEqual(got.Rules, want) || got.Turn != 2 {
		t.Fatalf("legacy snapshot: rules %+v, turn %d", got.Rules, got.Turn)
	}
	snapshot["rules"] = json.RawMessage(`{"tributeEnabled":false,"wildcardEnabled":false,"aceFails":[0,2]}`)
	current, err = New().UnmarshalState(encode(t, snapshot))
	if err != nil {
		t.Fatal(err)
	}
	want.TributeEnabled, want.WildcardEnabled, want.AceFails = false, false, [2]int{0, 2}
	if got := current.(state).Rules; !reflect.DeepEqual(got, want) {
		t.Fatalf("partial snapshot: rules %+v, want %+v", got, want)
	}
}

func TestShuffleModesAndRandomLeader(t *testing.T) {
	modes := []string{"standard", "riffle", "no_shuffle"}
	var bombs, straightFlushes [3]int
	var leaders [seatCount]bool
	for seed := range 200 {
		seedBytes := []byte{byte(seed)}
		key := sha256.Sum256(seedBytes)
		var previous [seatCount][]int
		for i, mode := range modes {
			hands := dealHands(key, mode)
			if !reflect.DeepEqual(hands, dealHands(key, mode)) || reflect.DeepEqual(hands, previous) {
				t.Fatalf("%s seed %d: inconsistent or identical to the preceding mode", mode, seed)
			}
			previous = hands
			var seen [cardCount]bool
			for _, hand := range hands {
				if len(hand) != handSize {
					t.Fatalf("%s seed %d: got %d cards", mode, seed, len(hand))
				}
				var ranks [ace + 1]int
				var suitRanks [len(suits)]uint16
				for _, id := range hand {
					if id < 0 || id >= cardCount || seen[id] {
						t.Fatalf("%s seed %d: invalid or repeated card %d", mode, seed, id)
					}
					seen[id] = true
					card := ParseCard(id)
					if rank := card.Rank; rank <= ace {
						ranks[rank]++
						if ranks[rank] == 4 {
							bombs[i]++
						}
						suit := strings.Index(suits, card.Suit)
						suitRanks[suit] |= 1 << rank
						if rank == ace {
							suitRanks[suit] |= 1 << 1
						}
					}
				}
				for _, mask := range suitRanks {
					for low := 1; low <= ace-4; low++ {
						if (mask>>low)&0b11111 == 0b11111 {
							straightFlushes[i]++
						}
					}
				}
			}
		}
		current, err := New().Init(nil, seats, seedBytes)
		if err != nil {
			t.Fatal(err)
		}
		s := current.(state)
		if s.OpeningSeat != s.Turn || s.ActivePlayers()[0] != seats[s.Turn] {
			t.Fatalf("seed %d: active seats %v, opening seat %d", seed, s.ActivePlayers(), s.OpeningSeat)
		}
		leaders[s.Turn] = true
	}
	t.Logf("natural four-of-a-kind groups across 200 deals: standard %d, riffle %d, no_shuffle %d", bombs[0], bombs[1], bombs[2])
	if bombs[2]*5 < bombs[0]*6 {
		t.Fatalf("no_shuffle dealt less than 20%% more four-of-a-kind groups than standard: %v", bombs)
	}
	t.Logf("natural straight flushes across 200 deals: standard %d, riffle %d, no_shuffle %d", straightFlushes[0], straightFlushes[1], straightFlushes[2])
	if straightFlushes[2]*5 < straightFlushes[0]*6 {
		t.Fatalf("no_shuffle dealt less than 20%% more straight flushes than standard: %v", straightFlushes)
	}
	if leaders != [seatCount]bool{true, true, true, true} {
		t.Fatalf("not all seats opened: %v", leaders)
	}
}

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
	leader := s.ActivePlayers()[0]
	id := project(t, s, leader).Hand[0].ID
	if err = rules.Validate(s, leader, encode(t, action{Type: "play", Cards: []int{id, id}})); err == nil {
		t.Fatal("duplicate physical card accepted")
	}
	foreign := seats[nextSeat(slices.Index(seats, leader))]
	foreignID := project(t, s, foreign).Hand[0].ID
	if err = rules.Validate(s, leader, encode(t, action{Type: "play", Cards: []int{foreignID}})); err == nil {
		t.Fatal("another seat's card accepted")
	}
	next, e := apply(t, s, leader, action{Type: "play", Cards: []int{id}})
	if project(t, next, leader).HandCounts[leader] != 26 || e.Pattern == nil || e.Pattern.Type != "single" {
		t.Fatalf("play didn't remove exactly one card or normalize pattern: %+v", e)
	}
	unchanged, err := rules.MarshalState(s)
	if err != nil || string(unchanged) != string(before) {
		t.Fatal("Apply mutated original state")
	}
	assertRoundTrip(t, next)
}

func TestSpectatorTeamHands(t *testing.T) {
	rules := New()
	s, err := rules.Init(nil, seats, []byte("spectator projection"))
	if err != nil {
		t.Fatal(err)
	}
	sp := rules.(engine.SpectatorProjector)
	public, err := rules.Project(s, "")
	if err != nil || strings.Contains(string(public), `"hands"`) {
		t.Fatalf("public view: %s (%v)", public, err)
	}
	for _, tc := range []struct {
		mode  string
		seats []engine.SeatID
	}{
		{"", nil},
		{"hidden", nil},
		{"team0", []engine.SeatID{"s0", "s2"}},
		{"team1", []engine.SeatID{"s1", "s3"}},
		{"all", seats},
	} {
		raw, projectErr := sp.ProjectSpectator(s, tc.mode)
		if projectErr != nil {
			t.Fatal(projectErr)
		}
		var view playerView
		if decodeErr := json.Unmarshal(raw, &view); decodeErr != nil || view.Hand == nil || len(view.Hand) != 0 || len(view.Hands) != len(tc.seats) {
			t.Fatalf("%q spectator view: %s (%v)", tc.mode, raw, decodeErr)
		}
		if len(tc.seats) == 0 && string(raw) != string(public) {
			t.Fatalf("%q differs from public view", tc.mode)
		}
		for _, seat := range tc.seats {
			if !slices.Equal(view.Hands[seat], project(t, s, seat).Hand) {
				t.Fatalf("%q hand for %s differs from player view", tc.mode, seat)
			}
		}
	}
	if _, err = sp.ProjectSpectator(s, "team2"); err == nil {
		t.Fatal("invalid spectator mode accepted")
	}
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

func TestTablePlaysAndRoundHistory(t *testing.T) {
	s := fixture([4][]int{
		{cardID(0, "S", 3), cardID(0, "S", 9)},
		{cardID(0, "S", 4), cardID(0, "S", 6), cardID(0, "S", 7)},
		{cardID(0, "S", 5)},
		{cardID(0, "S", 8)},
	})
	lead, first := apply(t, s, "s0", action{Type: "play", Cards: s.Hands[0][:1]})
	leadState := lead.(state)
	leadState.PlayHistory = slices.Grow(leadState.PlayHistory, 1)
	beforeLead := encode(t, leadState)
	alternative, _ := apply(t, leadState, "s1", action{Type: "play", Cards: s.Hands[1][1:2]})
	beforeAlternative := encode(t, alternative)
	follow, second := apply(t, leadState, "s1", action{Type: "play", Cards: s.Hands[1][:1]})
	if string(encode(t, leadState)) != string(beforeLead) || string(encode(t, alternative)) != string(beforeAlternative) {
		t.Fatal("follow mutated the previous state or another branch")
	}

	history := []play{
		{Seat: first.Seat, Cards: first.Cards, Pattern: *first.Pattern},
		{Seat: second.Seat, Cards: second.Cards, Pattern: *second.Pattern},
	}
	table := map[engine.SeatID]tableAction{
		"s0": {Type: "play", Cards: first.Cards, Pattern: first.Pattern},
		"s1": {Type: "play", Cards: second.Cards, Pattern: second.Pattern},
	}
	if v := project(t, follow, ""); !reflect.DeepEqual(v.TablePlays, table) || !reflect.DeepEqual(v.PlayHistory, history) {
		t.Fatalf("follow: table %+v, history %+v", v.TablePlays, v.PlayHistory)
	}

	beforeFollow := encode(t, follow)
	next := follow
	for _, seat := range []engine.SeatID{"s2", "s3", "s0"} {
		next, _ = apply(t, next, seat, action{Type: "pass"})
		table[seat] = tableAction{Type: "pass"}
		if v := project(t, next, ""); !reflect.DeepEqual(v.TablePlays, table) || !reflect.DeepEqual(v.PlayHistory, history) {
			t.Fatalf("%s pass: table %+v, history %+v", seat, v.TablePlays, v.PlayHistory)
		}
	}
	if string(encode(t, follow)) != string(beforeFollow) {
		t.Fatal("pass mutated the previous state")
	}
	v := project(t, next, "s2")
	if v.LastPlay != nil || !reflect.DeepEqual(v.TablePlays, table) || !reflect.DeepEqual(v.PlayHistory, history) {
		t.Fatalf("completed trick: last play %+v, table %+v, history %+v", v.LastPlay, v.TablePlays, v.PlayHistory)
	}
	assertRoundTrip(t, next)

	lead, third := apply(t, next, "s1", action{Type: "play", Cards: s.Hands[1][1:2]})
	v = project(t, lead, "")
	history = append(history, play{Seat: third.Seat, Cards: third.Cards, Pattern: *third.Pattern})
	table = map[engine.SeatID]tableAction{"s1": {Type: "play", Cards: third.Cards, Pattern: third.Pattern}}
	if !reflect.DeepEqual(v.TablePlays, table) || !reflect.DeepEqual(v.PlayHistory, history) {
		t.Fatalf("next trick: table %+v, history %+v", v.TablePlays, v.PlayHistory)
	}
}

func TestLegacySnapshotPublicPlays(t *testing.T) {
	s := fixture([4][]int{
		{cardID(0, "S", 3), cardID(0, "S", 5)}, {cardID(0, "S", 4)}, {cardID(0, "S", 6)}, {cardID(0, "S", 7)},
	})
	current, _ := apply(t, s, "s0", action{Type: "play", Cards: s.Hands[0][:1]})
	var snapshot map[string]json.RawMessage
	if err := json.Unmarshal(encode(t, current), &snapshot); err != nil {
		t.Fatal(err)
	}
	delete(snapshot, "tablePlays")
	delete(snapshot, "playHistory")
	legacy, err := New().UnmarshalState(encode(t, snapshot))
	if err != nil {
		t.Fatal(err)
	}
	v := project(t, legacy, "")
	if v.LastPlay == nil || v.TablePlays == nil || len(v.TablePlays) != 0 || v.PlayHistory == nil || len(v.PlayHistory) != 0 {
		t.Fatalf("legacy view: last play %+v, table %#v, history %#v", v.LastPlay, v.TablePlays, v.PlayHistory)
	}
	next, _ := apply(t, legacy, "s1", action{Type: "pass"})
	if got := project(t, next, "").TablePlays; !reflect.DeepEqual(got, map[engine.SeatID]tableAction{"s1": {Type: "pass"}}) {
		t.Fatalf("pass after restore: table %+v", got)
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
			next, final := apply(t, s, seats[tc.last], action{Type: "play", Cards: s.Hands[tc.last]})
			result := New().CheckResult(next)
			v := project(t, next, "")
			if result.Finished != tc.finished || v.TeamLevels[0] != tc.wantLevel {
				t.Fatalf("result %+v, levels %v, want finished %v & level %d", result, v.TeamLevels, tc.finished, tc.wantLevel)
			}
			if tc.finished {
				if v.Phase != "finished" || len(v.ActivePlayers) != 0 || !slices.Equal(result.Winners, []engine.SeatID{"s0", "s2"}) {
					t.Fatalf("end state %s, active %v, winners %v", v.Phase, v.ActivePlayers, result.Winners)
				}
				want := []play{{Seat: final.Seat, Cards: final.Cards, Pattern: *final.Pattern}}
				if !reflect.DeepEqual(v.PlayHistory, want) || !reflect.DeepEqual(v.TablePlays[final.Seat], tableAction{
					Type: "play", Cards: final.Cards, Pattern: final.Pattern,
				}) {
					t.Fatalf("finished match lost public plays: table %+v, history %+v", v.TablePlays, v.PlayHistory)
				}
			} else if v.Round != 2 || len(v.PlayHistory) != 0 || len(v.TablePlays) != 0 {
				t.Fatalf("redeal: round %d, table %+v, history %+v", v.Round, v.TablePlays, v.PlayHistory)
			}
		})
	}
}

func TestConfiguredTributeAndWildcardRules(t *testing.T) {
	t.Run("skip tribute and preserve shuffle", func(t *testing.T) {
		s := fixture([4][]int{})
		s.Rules.TributeEnabled = false
		s.Rules.ShuffleMode = "no_shuffle"
		s.FinishOrder = []int{1, 3}
		s.endRound()
		if s.Phase != phasePlaying || s.Turn != 1 || s.OpeningSeat != 1 || s.Exchanges != nil || s.Resisted || s.Round != 2 {
			t.Fatalf("unexpected state after skip: %+v", s)
		}
		if !reflect.DeepEqual(s.Hands, dealHands(s.DealKey, "no_shuffle")) {
			t.Fatal("redeal lost the selected shuffle mode")
		}
	})

	t.Run("return high cards without jokers or wildcards", func(t *testing.T) {
		head := []int{cardID(0, "S", 4), cardID(0, "C", 11), cardID(0, "C", 12), cardID(0, "C", 13), cardID(0, "C", 14)}
		heartLevel := cardID(0, "H", 11)
		joker := cardID(0, "J", smallJoker)
		s := fixture([4][]int{append(slices.Clone(head), heartLevel, joker)})
		s.LevelRank = 11
		s.Phase, s.Exchanges = phaseReturn, []exchange{{From: 3, To: 0}}
		rules := New()
		for _, maxRank := range []int{10, 14} {
			s.Rules.ReturnMaxRank = maxRank
			for i, id := range head {
				err := rules.Validate(s, "s0", encode(t, action{Type: phaseReturn, Card: &id}))
				if (err == nil) != (maxRank == 14 || i == 0) {
					t.Fatalf("return rank %d (max %d): %v", ParseCard(id).Rank, maxRank, err)
				}
			}
			for _, id := range []int{heartLevel, joker} {
				if err := rules.Validate(s, "s0", encode(t, action{Type: phaseReturn, Card: &id})); err == nil {
					t.Fatalf("return max %d accepted %v", maxRank, ParseCard(id))
				}
			}
		}
	})

	t.Run("heart level card without wildcard exemption", func(t *testing.T) {
		heartLevel := cardID(0, "H", 2)
		bomb := []int{heartLevel, cardID(0, "S", 7), cardID(0, "D", 7), cardID(0, "C", 7)}
		s := fixture([4][]int{bomb})
		play := encode(t, action{Type: "play", Cards: bomb})
		rules := New()
		if err := rules.Validate(s, "s0", play); err != nil {
			t.Fatal(err)
		}
		s.Rules.WildcardEnabled = false
		if err := rules.Validate(s, "s0", play); err == nil {
			t.Fatal("wildcard-disabled engine accepted a wild bomb")
		}
		// 关闭逢人配时，红桃级牌不再被豁免：进贡端它是最大牌，还贡端无 ≤10 普通牌时它比小王更小可作为兜底还贡。
		s.Hands[0], s.Hands[3] = []int{cardID(0, "J", smallJoker)}, []int{heartLevel, cardID(0, "S", 14)}
		s.beginTribute([]int{0, 1, 2, 3})
		next, _ := apply(t, s, "s3", action{Type: phaseTribute, Card: &heartLevel})
		final, _ := apply(t, next, "s0", action{Type: phaseReturn, Card: &heartLevel})
		if result := final.(state); result.Phase != phasePlaying || !slices.Contains(result.Hands[3], heartLevel) {
			t.Fatalf("heart-level exchange: %+v", result.Exchanges)
		}
	})
}

func TestMandatoryLevelsAndAceModes(t *testing.T) {
	for _, tc := range []struct{ from, want int }{{4, 5}, {8, 10}, {12, 14}} {
		s := fixture([4][]int{})
		s.Rules.MustPlayLevels = []int{2, 5, 10, 14}
		s.TeamLevels[0], s.LevelRank = tc.from, tc.from
		s.FinishOrder = []int{0, 2}
		s.endRound()
		if s.LevelRank != tc.want || s.TeamLevels[0] != tc.want || s.LevelTeam != 0 || s.Phase == phaseFinished {
			t.Fatalf("upgrade from %d: level %d, team levels %v, phase %s", tc.from, s.LevelRank, s.TeamLevels, s.Phase)
		}
	}
	s := fixture([4][]int{})
	s.LevelRank, s.TeamLevels[0] = ace, ace
	s.FinishOrder = []int{0, 1, 3}
	s.Rules.PassAMode = "any_head"
	anyHead := s
	anyHead.FinishOrder = slices.Clone(s.FinishOrder)
	anyHead.endRound()
	if !New().CheckResult(anyHead).Finished {
		t.Fatal("any_head did not pass A on first and last")
	}
	s.Rules.PassAMode = "three_fail_reset"
	for attempt := 1; attempt <= 3; attempt++ {
		s.FinishOrder = []int{0, 1, 3}
		s.endRound()
		level, fails := ace, attempt
		if attempt == 3 {
			level, fails = firstRank, 0
		}
		if s.Phase == phaseFinished || s.LevelRank != level || s.LevelTeam != 0 || s.TeamLevels[0] != level || s.Rules.AceFails != [2]int{fails, 0} {
			t.Fatalf("attempt %d: phase %s, level %d, team levels %v, failures %v", attempt, s.Phase, s.LevelRank, s.TeamLevels, s.Rules.AceFails)
		}
		assertRoundTrip(t, s)
	}
	s.LevelRank, s.LevelTeam, s.TeamLevels[1] = ace, 1, ace
	s.Rules.AceFails[1] = 2
	s.FinishOrder = []int{0, 2}
	s.endRound()
	if s.TeamLevels[1] != ace || s.Rules.AceFails[1] != 2 {
		t.Fatalf("losing head changed opposing team's A attempt: level %d, failures %v", s.TeamLevels[1], s.Rules.AceFails)
	}
}

func fixture(hands [4][]int) state {
	return state{
		Hands: hands, Seats: [4]engine.SeatID{"s0", "s1", "s2", "s3"}, Phase: "playing",
		Round: 1, RoundsMode: "upgrade", LevelRank: 2, TeamLevels: [2]int{2, 2}, Rules: standardRules(),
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

func TestStraightVsStraightFlushComparison(t *testing.T) {
	// 杂花 Q♥ J♥ 10♠ 9♠ 8♠ 只能识别为普通顺子，压不过 5 张 4 炸弹；同花顺（含逢人配补同花）炸弹 3 级可压 5 炸、压不过 6 炸。
	wild := card(0, "H", 2)
	for _, tc := range []struct {
		name  string
		cards []Card
		want  string
	}{
		{"mixed-suit Q-8 is plain straight", []Card{card(0, "H", 12), card(0, "H", 11), card(0, "S", 10), card(0, "S", 9), card(0, "S", 8)}, "straight"},
		{"same-suit Q-8 is straight flush", []Card{card(0, "S", 12), card(0, "S", 11), card(0, "S", 10), card(0, "S", 9), card(0, "S", 8)}, "straight_flush"},
		{"wild fills same-suit Q-8 straight flush", []Card{wild, card(0, "S", 11), card(0, "S", 10), card(0, "S", 9), card(0, "S", 8)}, "straight_flush"},
	} {
		got, ok := EvalPattern(tc.cards, 2)
		if !ok || got.Type != tc.want {
			t.Errorf("%s: got (%+v, %v), want %q", tc.name, got, ok, tc.want)
		}
	}

	fiveBomb, _ := EvalPattern([]Card{card(0, "S", 4), card(0, "C", 4), card(0, "D", 4), card(1, "S", 4), card(1, "D", 4)}, 2)
	mixedStraight, _ := EvalPattern([]Card{card(0, "H", 12), card(0, "H", 11), card(0, "S", 10), card(0, "S", 9), card(0, "S", 8)}, 2)
	flush, _ := EvalPattern([]Card{card(0, "S", 12), card(0, "S", 11), card(0, "S", 10), card(0, "S", 9), card(0, "S", 8)}, 2)
	sixBomb, _ := EvalPattern([]Card{card(0, "S", 3), card(0, "C", 3), card(0, "D", 3), card(0, "H", 3), card(1, "S", 3), card(1, "C", 3)}, 2)
	if CanBeat(fiveBomb, mixedStraight) {
		t.Fatal("plain straight must not beat 5-card bomb")
	}
	if !CanBeat(fiveBomb, flush) {
		t.Fatal("straight flush must beat 5-card bomb")
	}
	if CanBeat(sixBomb, flush) {
		t.Fatal("straight flush must not beat 6-card bomb")
	}
}

func TestReturnTributeExcludesLevelCardsUnder10(t *testing.T) {
	// 打 5 时黑桃 5 是级牌（牌力 15），在 returnMaxRank=10 规则下不能作为 ≤10 牌还贡。
	hand := []int{cardID(0, "S", 5), cardID(0, "H", 5), cardID(0, "C", 8), cardID(0, "D", 13)}
	got := bestExchangeCards(hand, 5, false, true, 10)
	if !slices.Equal(got, []int{cardID(0, "C", 8)}) {
		t.Fatalf("bestExchangeCards(level=5, max=10) = %v, want only club 8", got)
	}
	// 全手只有级牌、大牌和王时，按最小牌力兜底选非逢人配牌（这里是黑桃 K，牌力 13 < 级牌 15）。
	onlyHigh := []int{cardID(0, "S", 5), cardID(0, "H", 5), cardID(0, "S", 13), cardID(0, "J", 16)}
	fallback := bestExchangeCards(onlyHigh, 5, false, true, 10)
	if !slices.Equal(fallback, []int{cardID(0, "S", 13)}) {
		t.Fatalf("fallback return = %v, want spade K", fallback)
	}
}
