package doudizhu

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
)

var testSeats = []engine.SeatID{"s0", "s1", "s2"}

// cardID maps a rank to one of its four physical cards.
func cardID(rank, occurrence int) int {
	if rank >= smallJoker {
		return suitedCards + rank - smallJoker + occurrence*deckSize
	}
	return occurrence*rankCount + rank - firstRank
}

// idsOf turns ranks into distinct physical card IDs.
func idsOf(ranks ...int) []int {
	cards := cardsOf(ranks...)
	out := make([]int, 0, len(cards))
	for _, card := range cards {
		out = append(out, card.ID)
	}
	return out
}

// cardsOf builds cards for the given ranks, taking a fresh suit per repeat.
func cardsOf(ranks ...int) []Card {
	used := make(map[int]int, len(ranks))
	out := make([]Card, 0, len(ranks))
	for _, rank := range ranks {
		out = append(out, ParseCard(cardID(rank, used[rank])))
		used[rank]++
	}
	return out
}

func TestEvalPatternAllTypes(t *testing.T) {
	for _, tc := range []struct {
		name  string
		ranks []int
		want  Pattern
		ok    bool
	}{
		{"single 3", []int{3}, Pattern{TypeSingle, 3, 1, 0}, true},
		{"single 2 outranks A", []int{2}, Pattern{TypeSingle, 15, 1, 0}, true},
		{"single small joker", []int{15}, Pattern{TypeSingle, 16, 1, 0}, true},
		{"single big joker", []int{16}, Pattern{TypeSingle, 17, 1, 0}, true},
		{"pair", []int{7, 7}, Pattern{TypePair, 7, 2, 0}, true},
		{"pair of twos", []int{2, 2}, Pattern{TypePair, 15, 2, 0}, true},
		{"triple", []int{9, 9, 9}, Pattern{TypeTriple, 9, 3, 0}, true},
		{"triple one", []int{8, 8, 8, 4}, Pattern{TypeTripleSingle, 8, 4, 0}, true},
		{"triple one joker kicker", []int{8, 8, 8, 16}, Pattern{TypeTripleSingle, 8, 4, 0}, true},
		{"triple pair", []int{9, 9, 9, 4, 4}, Pattern{TypeTriplePair, 9, 5, 0}, true},
		{"straight 3-7", []int{3, 4, 5, 6, 7}, Pattern{TypeStraight, 7, 5, 0}, true},
		{"straight 10-A", []int{10, 11, 12, 13, 14}, Pattern{TypeStraight, 14, 5, 0}, true},
		{"straight twelve", []int{3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14}, Pattern{TypeStraight, 14, 12, 0}, true},
		{"pair straight", []int{3, 3, 4, 4, 5, 5}, Pattern{TypePairStraight, 5, 6, 0}, true},
		{"pair straight to A", []int{12, 12, 13, 13, 14, 14}, Pattern{TypePairStraight, 14, 6, 0}, true},
		{"airplane", []int{3, 3, 3, 4, 4, 4}, Pattern{TypeAirplane, 4, 6, 0}, true},
		{"airplane singles", []int{3, 3, 3, 4, 4, 4, 5, 6}, Pattern{TypeAirplaneSingles, 4, 8, 0}, true},
		{"airplane singles pair wings", []int{3, 3, 3, 4, 4, 4, 7, 7}, Pattern{TypeAirplaneSingles, 4, 8, 0}, true},
		{"airplane pairs", []int{3, 3, 3, 4, 4, 4, 7, 7, 8, 8}, Pattern{TypeAirplanePairs, 4, 10, 0}, true},
		{"four two singles", []int{8, 8, 8, 8, 3, 5}, Pattern{TypeFourTwoSingles, 8, 6, 0}, true},
		{"four two singles as pair", []int{8, 8, 8, 8, 3, 3}, Pattern{TypeFourTwoSingles, 8, 6, 0}, true},
		{"four two pairs", []int{8, 8, 8, 8, 3, 3, 5, 5}, Pattern{TypeFourTwoPairs, 8, 8, 0}, true},
		{"bomb", []int{9, 9, 9, 9}, Pattern{TypeBomb, 9, 4, 1}, true},
		{"bomb of twos", []int{2, 2, 2, 2}, Pattern{TypeBomb, 15, 4, 1}, true},
		{"rocket", []int{15, 16}, Pattern{TypeRocket, 17, 2, 2}, true},

		{"two different singles", []int{3, 4}, Pattern{}, false},
		{"two pairs is not a play", []int{3, 3, 4, 4}, Pattern{}, false},
		{"straight with a two", []int{11, 12, 13, 14, 2}, Pattern{}, false},
		{"straight too short", []int{3, 4, 5, 6}, Pattern{}, false},
		{"straight across the wrap", []int{13, 14, 3, 4, 5}, Pattern{}, false},
		{"pair straight with a two", []int{13, 13, 14, 14, 2, 2}, Pattern{}, false},
		{"broken triple", []int{3, 3, 4}, Pattern{}, false},
		{"airplane with a gap", []int{3, 3, 3, 5, 5, 5}, Pattern{}, false},
		{"four two pairs with bomb wings", []int{8, 8, 8, 8, 3, 3, 3, 3}, Pattern{}, false},
		{"jokers do not pair up", []int{15, 15}, Pattern{}, false},
	} {
		got, ok := EvalPattern(cardsOf(tc.ranks...))
		if ok != tc.ok {
			t.Fatalf("%s: valid = %v, want %v", tc.name, ok, tc.ok)
		}
		if ok && got != tc.want {
			t.Fatalf("%s: got %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

func TestCanBeat(t *testing.T) {
	single := Pattern{TypeSingle, 3, 1, 0}
	pair := Pattern{TypePair, 3, 2, 0}
	bombLow := Pattern{TypeBomb, 3, 4, 1}
	bombHigh := Pattern{TypeBomb, 4, 4, 1}
	rocket := Pattern{TypeRocket, 17, 2, 2}
	for _, tc := range []struct {
		name string
		prev Pattern
		next Pattern
		want bool
	}{
		{"lead accepts anything", Pattern{}, single, true},
		{"empty next never wins", single, Pattern{}, false},
		{"higher single", single, Pattern{TypeSingle, 4, 1, 0}, true},
		{"lower single", Pattern{TypeSingle, 5, 1, 0}, single, false},
		{"equal single", single, Pattern{TypeSingle, 3, 1, 0}, false},
		{"pair cannot follow single", single, pair, false},
		{"different straight lengths", Pattern{TypeStraight, 7, 5, 0}, Pattern{TypeStraight, 8, 6, 0}, false},
		{"bomb beats ordinary", single, bombLow, true},
		{"ordinary cannot beat bomb", bombLow, single, false},
		{"higher bomb", bombLow, bombHigh, true},
		{"lower bomb", bombHigh, bombLow, false},
		{"rocket beats bomb", bombHigh, rocket, true},
		{"bomb cannot beat rocket", rocket, bombHigh, false},
		{"rocket is unique", rocket, rocket, false},
	} {
		if got := CanBeat(tc.prev, tc.next); got != tc.want {
			t.Fatalf("%s: CanBeat = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestDealIsBijection(t *testing.T) {
	for _, mode := range []string{shuffleStandard, shuffleNoShuffle} {
		for seed := range 200 {
			hands, kitty := dealHands(dealKey(seed), mode)
			var seen [deckSize]bool
			var all []int
			for _, hand := range hands {
				if len(hand) != handSize {
					t.Fatalf("%s seed %d: hand size %d", mode, seed, len(hand))
				}
				all = append(all, hand...)
			}
			if len(kitty) != kittySize {
				t.Fatalf("%s seed %d: kitty size %d", mode, seed, len(kitty))
			}
			all = append(all, kitty...)
			if len(all) != deckSize {
				t.Fatalf("%s seed %d: %d cards dealt", mode, seed, len(all))
			}
			for _, id := range all {
				if id < 0 || id >= deckSize || seen[id] {
					t.Fatalf("%s seed %d: card %d repeated or out of range", mode, seed, id)
				}
				seen[id] = true
			}
		}
	}
}

func TestNoShuffleRaisesBombRate(t *testing.T) {
	standard, clustered := 0, 0
	for seed := range 200 {
		standard += bombsIn(dealKey(seed), shuffleStandard)
		clustered += bombsIn(dealKey(seed), shuffleNoShuffle)
	}
	if clustered <= standard {
		t.Fatalf("no_shuffle produced %d bombs vs %d for standard", clustered, standard)
	}
}

func bombsIn(key [32]byte, mode string) int {
	hands, _ := dealHands(key, mode)
	count := 0
	for _, hand := range hands {
		var counts [bigJoker + 1]int
		for _, id := range hand {
			counts[ParseCard(id).Rank]++
		}
		for rank := firstRank; rank <= ace; rank++ {
			if counts[rank] == 4 {
				count++
			}
		}
		if counts[smallJoker] == 1 && counts[bigJoker] == 1 {
			count++
		}
	}
	return count
}

func dealKey(seed int) [32]byte {
	return sha256.Sum256([]byte(strconv.Itoa(seed)))
}

func TestInitRejectsBadConfig(t *testing.T) {
	for _, config := range []string{`{"shuffleMode":"riffle"}`, `{"firstBidMode":"last"}`} {
		if _, err := New().Init(json.RawMessage(config), testSeats, nil); err == nil {
			t.Errorf("accepted invalid config %s", config)
		}
	}
	for _, seats := range [][]engine.SeatID{{"s0", "s1"}, {"s0", "s1", "s0"}, {"s0", "s1", ""}} {
		if _, err := New().Init(nil, seats, nil); err == nil {
			t.Errorf("accepted invalid seats %v", seats)
		}
	}
}

func TestBiddingAwardsLandlord(t *testing.T) {
	for _, tc := range []struct {
		name     string
		bids     []int
		wantLL   int
		wantBase int
	}{
		{"three ends bidding", []int{3}, 0, 3},
		{"highest wins", []int{1, 2, 0}, 1, 2},
		{"later higher wins", []int{1, 0, 3}, 2, 3},
		{"second seat wins", []int{0, 2, 0}, 1, 2},
	} {
		s := initState(t, `{"firstBidMode":"seat0"}`, nil)
		if s.Turn != 0 || s.FirstBidder != 0 {
			t.Fatalf("%s: first bidder %d", tc.name, s.Turn)
		}
		for _, bid := range tc.bids {
			s = apply(t, s, s.Seats[s.Turn], bidJSON(bid))
		}
		if s.Landlord != tc.wantLL || s.BaseScore != tc.wantBase || s.Phase != phasePlaying {
			t.Fatalf("%s: landlord %d base %d phase %s", tc.name, s.Landlord, s.BaseScore, s.Phase)
		}
		if len(s.Hands[tc.wantLL]) != handSize+kittySize {
			t.Fatalf("%s: landlord holds %d cards", tc.name, len(s.Hands[tc.wantLL]))
		}
		if len(s.Kitty) != kittySize {
			t.Fatalf("%s: kitty %d cards", tc.name, len(s.Kitty))
		}
		if s.Multiplier != tc.wantBase {
			t.Fatalf("%s: multiplier %d", tc.name, s.Multiplier)
		}
	}
}

func TestAllPassRedealsThenForcesLandlord(t *testing.T) {
	s := initState(t, `{"firstBidMode":"seat0"}`, nil)
	firstDeal := slices.Clone(s.Hands[0])
	for range seatCount {
		s = apply(t, s, s.Seats[s.Turn], bidJSON(0))
	}
	if s.RedealCount != 1 || s.Phase != phaseBidding {
		t.Fatalf("first all-pass: redeal %d phase %s", s.RedealCount, s.Phase)
	}
	if reflect.DeepEqual(firstDeal, s.Hands[0]) {
		t.Fatal("redeal reused the first hand")
	}
	for range 2 * seatCount {
		s = apply(t, s, s.Seats[s.Turn], bidJSON(0))
	}
	if s.RedealCount != maxRedeals {
		t.Fatalf("redeal count %d", s.RedealCount)
	}
	if s.Phase != phasePlaying || s.Landlord != 0 || s.BaseScore != 1 {
		t.Fatalf("deadlock break failed: phase %s landlord %d base %d", s.Phase, s.Landlord, s.BaseScore)
	}
	if len(s.Kitty) != kittySize || len(s.Hands[0]) != handSize+kittySize {
		t.Fatal("forced landlord did not collect the kitty")
	}
}

func TestBidValidation(t *testing.T) {
	s := initState(t, `{"firstBidMode":"seat0"}`, nil)
	for _, raw := range []string{
		`{"type":"bid","score":4}`,
		`{"type":"bid"}`,
		`{"type":"play","cards":[0]}`,
		`{"type":"pass"}`,
	} {
		if err := New().Validate(s, s.Seats[0], json.RawMessage(raw)); err == nil {
			t.Fatalf("accepted illegal bid action %s", raw)
		}
	}
	if err := New().Validate(s, s.Seats[1], bidJSON(2)); err == nil {
		t.Fatal("accepted a bid from a seat that is not on turn")
	}
	s = apply(t, s, s.Seats[0], bidJSON(2))
	for _, raw := range []string{`{"type":"bid","score":1}`, `{"type":"bid","score":2}`} {
		if err := New().Validate(s, s.Seats[1], json.RawMessage(raw)); err == nil {
			t.Fatalf("accepted a bid that does not beat the highest bid: %s", raw)
		}
	}
	if err := New().Validate(s, s.Seats[1], bidJSON(3)); err != nil {
		t.Fatalf("rejected a legal raise: %v", err)
	}
}

func TestPlayValidation(t *testing.T) {
	s := playingFixture(t, [seatCount][]int{{3, 4, 5}, {6, 7, 8}, {9, 10, 11}})
	if err := New().Validate(s, s.Seats[0], playJSON(3, 4)); err == nil {
		t.Fatal("accepted two different singles as one play")
	}
	if err := New().Validate(s, s.Seats[0], playJSON(6)); err == nil {
		t.Fatal("accepted a card that is not in hand")
	}
	if err := New().Validate(s, s.Seats[0], json.RawMessage(`{"type":"play","cards":[3,3]}`)); err == nil {
		t.Fatal("accepted the same card twice")
	}
	if err := New().Validate(s, s.Seats[0], json.RawMessage(`{"type":"pass"}`)); err == nil {
		t.Fatal("allowed a pass while leading")
	}
	if err := New().Validate(s, s.Seats[1], playJSON(6)); err == nil {
		t.Fatal("allowed a non-leading seat to pick its own trick")
	}
}

func TestTrickLifecycleKeepsTableAndHistory(t *testing.T) {
	s := playingFixture(t, [seatCount][]int{{3, 4}, {5, 6}, {7, 8}})
	s = apply(t, s, s.Seats[0], playJSON(3))
	if len(s.TablePlays) != 1 || len(s.PlayHistory) != 1 {
		t.Fatalf("after lead: table %d history %d", len(s.TablePlays), len(s.PlayHistory))
	}
	s = apply(t, s, s.Seats[1], json.RawMessage(`{"type":"pass"}`))
	s = apply(t, s, s.Seats[2], json.RawMessage(`{"type":"pass"}`))
	if s.LastPlay != nil {
		t.Fatal("trick did not end after both responders passed")
	}
	if len(s.TablePlays) != 3 {
		t.Fatalf("table should keep the finished trick visible, got %d entries", len(s.TablePlays))
	}
	if s.Turn != 0 {
		t.Fatalf("trick should return to the leader, turn %d", s.Turn)
	}
	s = apply(t, s, s.Seats[0], playJSON(4))
	if len(s.TablePlays) != 1 {
		t.Fatalf("new lead should clear the table, got %d entries", len(s.TablePlays))
	}
	if len(s.PlayHistory) != 2 {
		t.Fatalf("history should accumulate, got %d", len(s.PlayHistory))
	}
	if s.Phase != phaseFinished || !s.Spring {
		t.Fatalf("landlord finishing without peasant plays should spring: phase %s spring %v", s.Phase, s.Spring)
	}
	if s.Multiplier != 2 {
		t.Fatalf("spring should double the multiplier, got %d", s.Multiplier)
	}
}

func TestAntiSpringDoublesMultiplier(t *testing.T) {
	s := playingFixture(t, [seatCount][]int{{5, 9}, {6, 3}, {7, 8}})
	s = apply(t, s, s.Seats[0], playJSON(5))
	s = apply(t, s, s.Seats[1], playJSON(6))
	s = apply(t, s, s.Seats[2], json.RawMessage(`{"type":"pass"}`))
	s = apply(t, s, s.Seats[0], json.RawMessage(`{"type":"pass"}`))
	if s.Turn != 1 || s.LastPlay != nil {
		t.Fatalf("trick should pass to the peasant who played last: turn %d", s.Turn)
	}
	s = apply(t, s, s.Seats[1], playJSON(3))
	if s.Phase != phaseFinished || !s.AntiSpring {
		t.Fatalf("anti-spring expected: phase %s antiSpring %v", s.Phase, s.AntiSpring)
	}
	if s.Multiplier != 2 {
		t.Fatalf("anti-spring should double the multiplier, got %d", s.Multiplier)
	}
}

func TestEveryBombDoublesMultiplier(t *testing.T) {
	s := playingFixture(t, [seatCount][]int{{3, 3, 3, 3, 9}, {4, 4, 4, 4, 6}, {5, 5, 5, 5, 7}})
	s = apply(t, s, s.Seats[0], playJSON(3, 3, 3, 3))
	if s.BombsPlayed != 1 || s.Multiplier != 2 {
		t.Fatalf("first bomb: bombs %d multiplier %d", s.BombsPlayed, s.Multiplier)
	}
	s = apply(t, s, s.Seats[1], playJSON(4, 4, 4, 4))
	if s.BombsPlayed != 2 || s.Multiplier != 4 {
		t.Fatalf("second bomb: bombs %d multiplier %d", s.BombsPlayed, s.Multiplier)
	}
}

func TestRocketBeatsBombAndEndsMatch(t *testing.T) {
	s := playingFixture(t, [seatCount][]int{{9, 9, 9, 9, 3}, {15, 16}, {4, 5}})
	s = apply(t, s, s.Seats[0], playJSON(9, 9, 9, 9))
	if err := New().Validate(s, s.Seats[1], playJSON(9, 9, 9, 9)); err == nil {
		t.Fatal("accepted a card that is not in hand")
	}
	s = apply(t, s, s.Seats[1], playJSON(15, 16))
	// The landlord led once before the rocket emptied a peasant hand, which is
	// exactly the anti-spring condition: 1 base x2 bomb x2 rocket x2 = 8.
	if s.Phase != phaseFinished || !s.AntiSpring {
		t.Fatalf("rocket finish: phase %s antiSpring %v", s.Phase, s.AntiSpring)
	}
	if s.Multiplier != 8 {
		t.Fatalf("multiplier after bomb, rocket and anti-spring: %d, want 8", s.Multiplier)
	}
	check := New().CheckResult(s)
	if !check.Finished || len(check.Winners) != 2 || check.Reason != reasonPSWin {
		t.Fatalf("peasant win result %+v", check)
	}
}

func TestProjectSpectatorModes(t *testing.T) {
	revealed := func(v playerView) []string {
		if len(v.Hands) == 0 {
			return nil
		}
		names := make([]string, 0, len(v.Hands))
		for seat := range v.Hands {
			names = append(names, string(seat))
		}
		slices.Sort(names)
		return names
	}
	s := playingFixture(t, [seatCount][]int{{3}, {4}, {5}})
	for _, tc := range []struct {
		mode string
		want []string
	}{
		{"", nil},
		{"hidden", nil},
		{"landlord", []string{"s0"}},
		{"peasants", []string{"s1", "s2"}},
		{"all", []string{"s0", "s1", "s2"}},
	} {
		raw, err := New().(engine.SpectatorProjector).ProjectSpectator(s, tc.mode)
		if err != nil {
			t.Fatalf("%s: %v", tc.mode, err)
		}
		var v playerView
		if err := json.Unmarshal(raw, &v); err != nil {
			t.Fatal(err)
		}
		if got := revealed(v); !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("mode %q revealed %v, want %v", tc.mode, got, tc.want)
		}
	}
	if _, err := New().(engine.SpectatorProjector).ProjectSpectator(s, "everyone"); err == nil {
		t.Fatal("accepted an unknown spectator mode")
	}

	bidding := initState(t, `{"firstBidMode":"seat0"}`, nil)
	for _, tc := range []struct {
		mode string
		want []string
	}{{"landlord", []string{"s0"}}, {"peasants", []string{"s1", "s2"}}} {
		raw, _ := New().(engine.SpectatorProjector).ProjectSpectator(bidding, tc.mode)
		var v playerView
		if err := json.Unmarshal(raw, &v); err != nil {
			t.Fatal(err)
		}
		if got := revealed(v); !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("bidding mode %q revealed %v, want %v", tc.mode, got, tc.want)
		}
	}
}

func TestPlayerViewHidesHands(t *testing.T) {
	s := playingFixture(t, [seatCount][]int{{3, 4}, {5, 6}, {7, 8}})
	raw, err := New().Project(s, "s1")
	if err != nil {
		t.Fatal(err)
	}
	var v playerView
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	if len(v.Hands) != 0 {
		t.Fatalf("seat view leaked hands: %v", v.Hands)
	}
	if len(v.Hand) != 2 || v.Hand[0].Rank != 5 {
		t.Fatalf("seat hand %v", v.Hand)
	}
	if v.HandCounts["s0"] != 2 || v.Landlord != "s0" || len(v.Kitty) != 0 {
		t.Fatalf("counts %v landlord %q kitty %v", v.HandCounts, v.Landlord, v.Kitty)
	}
}

func TestBiddingViewOmitsUnbidSeatsAndKitty(t *testing.T) {
	s := initState(t, `{"firstBidMode":"seat0"}`, nil)
	s = apply(t, s, s.Seats[0], bidJSON(1))
	raw, err := New().Project(s, "")
	if err != nil {
		t.Fatal(err)
	}
	var v playerView
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	if len(v.Bids) != 1 || v.Bids["s0"] != 1 {
		t.Fatalf("bids %v", v.Bids)
	}
	if len(v.Kitty) != 0 || v.Landlord != "" {
		t.Fatalf("kitty %v landlord %q during bidding", v.Kitty, v.Landlord)
	}
	if len(v.HandCounts) != seatCount {
		t.Fatalf("hand counts %v", v.HandCounts)
	}
}

func TestResolveResign(t *testing.T) {
	s := playingFixture(t, [seatCount][]int{{3}, {4}, {5}})
	for _, tc := range []struct {
		seat    engine.SeatID
		winners []engine.SeatID
		reason  string
	}{
		{"s0", []engine.SeatID{"s1", "s2"}, reasonPSWin},
		{"s1", []engine.SeatID{"s0"}, reasonLLWin},
	} {
		result := New().(engine.ResignResolver).ResolveResign(s, tc.seat)
		if !result.Finished || !reflect.DeepEqual(result.Winners, tc.winners) || result.Reason != tc.reason {
			t.Fatalf("resign %s: %+v", tc.seat, result)
		}
	}
	bidding := initState(t, `{"firstBidMode":"seat0"}`, nil)
	result := New().(engine.ResignResolver).ResolveResign(bidding, "s0")
	if len(result.Winners) != 2 || result.Winners[0] != "s1" || result.Winners[1] != "s2" {
		t.Fatalf("bidding resign winners %v", result.Winners)
	}
}

func TestLegalActions(t *testing.T) {
	s := initState(t, `{"firstBidMode":"seat0"}`, nil)
	raw, err := New().LegalActions(s, "s0")
	if err != nil {
		t.Fatal(err)
	}
	var hints actionHints
	if err := json.Unmarshal(raw, &hints); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(hints.AllowedBids, []int{0, 1, 2, 3}) {
		t.Fatalf("fresh bids %v", hints.AllowedBids)
	}
	s = apply(t, s, s.Seats[0], bidJSON(1))
	raw, _ = New().LegalActions(s, "s1")
	if err := json.Unmarshal(raw, &hints); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(hints.AllowedBids, []int{0, 2, 3}) {
		t.Fatalf("bids after a 1-point bid: %v", hints.AllowedBids)
	}
	s = apply(t, s, s.Seats[1], bidJSON(3))
	raw, _ = New().LegalActions(s, s.ActivePlayers()[0])
	if err := json.Unmarshal(raw, &hints); err != nil {
		t.Fatal(err)
	}
	if hints.Phase != phasePlaying || !hints.MustLead || hints.CanPass {
		t.Fatalf("playing hints %+v", hints)
	}
}

func TestSnapshotRoundTrip(t *testing.T) {
	s := initState(t, `{"firstBidMode":"seat0","shuffleMode":"no_shuffle"}`, nil)
	s = apply(t, s, s.Seats[0], bidJSON(2))
	raw, err := New().MarshalState(s)
	if err != nil {
		t.Fatal(err)
	}
	back, err := New().UnmarshalState(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(s, back.(state)) {
		t.Fatalf("round trip changed the state")
	}
	for _, bad := range []string{
		`{}`,
		`{"phase":"bidding","seats":["s0","s1","s1"]}`,
		`{"phase":"bogus","seats":["s0","s1","s2"]}`,
	} {
		if _, err := New().UnmarshalState(json.RawMessage(bad)); err == nil {
			t.Errorf("accepted invalid snapshot %s", bad)
		}
	}
}

func TestCandidatesAreAllLegal(t *testing.T) {
	hand := cardsOf(3, 3, 3, 4, 4, 5, 5, 5, 6, 7, 8, 9, 10, 11, 12, 13, 15)
	isInHand := func(id int) bool {
		return slices.ContainsFunc(hand, func(card Card) bool { return card.ID == id })
	}
	for _, prev := range []Pattern{
		{},
		{TypeSingle, 6, 1, 0},
		{TypePair, 5, 2, 0},
		{TypeStraight, 8, 5, 0},
		{TypePairStraight, 6, 6, 0},
		{TypeTripleSingle, 5, 4, 0},
		{TypeBomb, 4, 4, 1},
	} {
		cands := Candidates(hand, prev)
		if prev.Type == "" && len(cands) == 0 {
			t.Fatalf("no candidates for a lead")
		}
		for _, c := range cands {
			for _, id := range c.Cards {
				if !isInHand(id) {
					t.Fatalf("candidate uses a foreign card: %v", c.Cards)
				}
			}
			p, ok := EvalPattern(visibleCards(c.Cards))
			if !ok || p != c.Pattern {
				t.Fatalf("candidate %v classified as %+v, want %+v", c.Cards, p, c.Pattern)
			}
			if !CanBeat(prev, p) {
				t.Fatalf("candidate %+v does not beat %+v", p, prev)
			}
		}
	}
	if got := Candidates(hand, Pattern{TypeRocket, 17, 2, 2}); len(got) != 0 {
		t.Fatalf("nothing should beat a rocket, got %d candidates", len(got))
	}
}

func TestCandidatesCoverKeyShapes(t *testing.T) {
	hand := cardsOf(3, 4, 5, 6, 7)
	var kinds []string
	for _, c := range Candidates(hand, Pattern{}) {
		kinds = append(kinds, c.Pattern.Type)
	}
	for _, want := range []string{TypeSingle, TypeStraight} {
		if !slices.Contains(kinds, want) {
			t.Fatalf("%s missing from candidates: %v", want, kinds)
		}
	}
}

// initState deals a fresh match with the given config.
func initState(t *testing.T, config string, seed []byte) state {
	t.Helper()
	current, err := New().Init(json.RawMessage(config), testSeats, seed)
	if err != nil {
		t.Fatalf("init %s: %v", config, err)
	}
	return current.(state)
}

func playingFixture(t *testing.T, ranks [seatCount][]int) state {
	t.Helper()
	var hands [seatCount][]int
	for i, rank := range ranks {
		hands[i] = idsOf(rank...)
	}
	return state{
		Seats: [seatCount]engine.SeatID(testSeats), Hands: hands,
		Phase: phasePlaying, Landlord: 0, Winner: -1, HighestSeat: -1, Turn: 0,
		BaseScore: 1, Multiplier: 1, ShuffleMode: shuffleStandard, FirstBidMode: bidSeat0,
		Bids: map[engine.SeatID]int{"s0": 3, "s1": -1, "s2": -1},
	}
}

func apply(t *testing.T, s state, seat engine.SeatID, raw json.RawMessage) state {
	t.Helper()
	next, _, err := New().Apply(s, seat, raw)
	if err != nil {
		t.Fatalf("%s: apply %s: %v", seat, raw, err)
	}
	return next.(state)
}

func bidJSON(score int) json.RawMessage {
	return json.RawMessage(fmt.Sprintf(`{"type":"bid","score":%d}`, score))
}

func playJSON(ranks ...int) json.RawMessage {
	ids := make([]string, 0, len(ranks))
	used := make(map[int]int, len(ranks))
	for _, rank := range ranks {
		ids = append(ids, strconv.Itoa(cardID(rank, used[rank])))
		used[rank]++
	}
	return json.RawMessage(`{"type":"play","cards":[` + strings.Join(ids, ",") + `]}`)
}
