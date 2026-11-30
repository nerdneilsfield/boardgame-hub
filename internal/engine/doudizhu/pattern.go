package doudizhu

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
)

// Pattern type names used by both the engine and the bot.
const (
	TypeSingle          = "single"
	TypePair            = "pair"
	TypeTriple          = "triple"
	TypeTripleSingle    = "triple_single"
	TypeTriplePair      = "triple_pair"
	TypeStraight        = "straight"
	TypePairStraight    = "pair_straight"
	TypeAirplane        = "airplane"
	TypeAirplaneSingles = "airplane_singles"
	TypeAirplanePairs   = "airplane_pairs"
	TypeFourTwoSingles  = "four_two_singles"
	TypeFourTwoPairs    = "four_two_pairs"
	TypeBomb            = "bomb"
	TypeRocket          = "rocket"
)

// maxHand is the largest playable Dou Dizhu combination (a twenty-card
// airplane with pair wings).
const maxHand = 20

// Pattern is the canonical interpretation of a play. MainRank is its ordering
// value: groups use strength, while sequences use their highest rank (both
// agree on 3..A). BombTier separates ordinary combinations (0) from bombs (1)
// and the rocket (2).
type Pattern struct {
	Type     string `json:"type"`
	MainRank int    `json:"mainRank"`
	Length   int    `json:"length"`
	BombTier int    `json:"bombTier"`
}

// CanBeat reports whether next can follow prev, which is empty for a lead.
func CanBeat(prev, next Pattern) bool {
	if next.Type == "" {
		return false
	}
	if prev.Type == "" {
		return true
	}
	if next.BombTier != prev.BombTier {
		return next.BombTier > prev.BombTier
	}
	return next.Type == prev.Type && next.Length == prev.Length && next.MainRank > prev.MainRank
}

// EvalPattern classifies cards as exactly one Dou Dizhu combination.
func EvalPattern(cards []Card) (Pattern, bool) {
	if len(cards) == 0 || len(cards) > maxHand {
		return Pattern{}, false
	}
	var counts [bigJoker + 1]int
	for _, c := range cards {
		if c.Rank < firstRank || c.Rank > bigJoker {
			return Pattern{}, false
		}
		counts[c.Rank]++
	}
	n := len(cards)
	patternOf := func(kind string, main, tier int) Pattern {
		return Pattern{Type: kind, MainRank: main, Length: n, BombTier: tier}
	}

	if n == 2 && counts[smallJoker] == 1 && counts[bigJoker] == 1 {
		return patternOf(TypeRocket, strength(bigJoker), 2), true
	}
	for rank := firstRank; rank <= bigJoker; rank++ {
		if counts[rank] != n {
			continue
		}
		switch n {
		case 1:
			return patternOf(TypeSingle, strength(rank), 0), true
		case 2:
			return patternOf(TypePair, strength(rank), 0), true
		case 3:
			return patternOf(TypeTriple, strength(rank), 0), true
		case 4:
			return patternOf(TypeBomb, strength(rank), 1), true
		}
	}

	switch n {
	case 4:
		if triple, ok := findTriple(counts); ok {
			return patternOf(TypeTripleSingle, strength(triple), 0), true
		}
	case 5:
		if triple, ok := findTriple(counts); ok && countPairs(counts) == 1 {
			return patternOf(TypeTriplePair, strength(triple), 0), true
		}
	case 6:
		if four, ok := findFour(counts); ok {
			return patternOf(TypeFourTwoSingles, strength(four), 0), true
		}
	case 8:
		if four, ok := findFour(counts); ok && countPairs(counts) == 2 {
			return patternOf(TypeFourTwoPairs, strength(four), 0), true
		}
	}

	if ranks := uniformRanks(counts, n, 1); len(ranks) >= 5 && len(ranks) <= 12 && contiguous(ranks) {
		return patternOf(TypeStraight, ranks[len(ranks)-1], 0), true
	}
	if ranks := uniformRanks(counts, n, 2); len(ranks) >= 3 && contiguous(ranks) {
		return patternOf(TypePairStraight, ranks[len(ranks)-1], 0), true
	}
	if ranks := uniformRanks(counts, n, 3); len(ranks) >= 2 && contiguous(ranks) {
		return patternOf(TypeAirplane, ranks[len(ranks)-1], 0), true
	}
	if n%4 == 0 {
		if top, ok := airplaneTop(counts, n/4); ok && leftoverCards(counts, n/4) == n/4 {
			return patternOf(TypeAirplaneSingles, top, 0), true
		}
	}
	if n%5 == 0 {
		if top, ok := airplaneTop(counts, n/5); ok && leftoverPairs(counts, top, n/5) == n/5 {
			return patternOf(TypeAirplanePairs, top, 0), true
		}
	}
	return Pattern{}, false
}

// findTriple returns the only rank carrying exactly three cards.
func findTriple(counts [bigJoker + 1]int) (int, bool) {
	for rank := firstRank; rank <= ace; rank++ {
		if counts[rank] == 3 {
			return rank, true
		}
	}
	return 0, false
}

// findFour returns the only rank carrying exactly four cards.
func findFour(counts [bigJoker + 1]int) (int, bool) {
	for rank := firstRank; rank <= ace; rank++ {
		if counts[rank] == 4 {
			return rank, true
		}
	}
	return 0, false
}

func countPairs(counts [bigJoker + 1]int) int {
	pairs := 0
	for rank := firstRank; rank <= bigJoker; rank++ {
		if counts[rank] == 2 {
			pairs++
		}
	}
	return pairs
}

// uniformRanks returns the ascending ranks present when every rank carries
// exactly copies cards and the total is n, or nil when the shape differs.
func uniformRanks(counts [bigJoker + 1]int, n, copies int) []int {
	if n%copies != 0 {
		return nil
	}
	var ranks []int
	for rank := firstRank; rank <= bigJoker; rank++ {
		switch counts[rank] {
		case 0:
		case copies:
			ranks = append(ranks, rank)
		default:
			return nil
		}
	}
	if len(ranks)*copies != n {
		return nil
	}
	return ranks
}

func contiguous(ranks []int) bool {
	for i, rank := range ranks {
		if !sequenceRank(rank) {
			return false
		}
		if i > 0 && rank != ranks[i-1]+1 {
			return false
		}
	}
	return true
}

// airplaneTop returns the highest top rank of a window of size consecutive
// ranks inside 3..A where every rank carries at least three cards.
func airplaneTop(counts [bigJoker + 1]int, size int) (int, bool) {
	if size < 2 {
		return 0, false
	}
	for top := ace; top-size+1 >= sequenceLow; top-- {
		complete := true
		for rank := top - size + 1; rank <= top; rank++ {
			if counts[rank] < 3 {
				complete = false
				break
			}
		}
		if complete {
			return top, true
		}
	}
	return 0, false
}

// leftoverCards counts the cards left once the airplane core is removed.
func leftoverCards(counts [bigJoker + 1]int, size int) int {
	rest := 0
	for rank := firstRank; rank <= bigJoker; rank++ {
		rest += counts[rank]
	}
	return rest - 3*size
}

// leftoverPairs counts the pairs remaining after the airplane core is removed,
// returning -1 when the remainder is not made of pairs alone.
func leftoverPairs(counts [bigJoker + 1]int, top, size int) int {
	rest := counts
	for rank := top - size + 1; rank <= top; rank++ {
		rest[rank] -= 3
	}
	pairs := 0
	for rank := firstRank; rank <= bigJoker; rank++ {
		switch rest[rank] {
		case 0:
		case 2:
			pairs++
		default:
			return -1
		}
	}
	return pairs
}

// Candidate is one legal play derived from a hand.
type Candidate struct {
	Cards   []int   `json:"cards"`
	Pattern Pattern `json:"pattern"`
}

// Candidates enumerates legal plays that beat prev. An empty prev means a lead,
// where every combination in the hand is offered.
func Candidates(hand []Card, prev Pattern) []Candidate {
	if prev.BombTier >= 2 {
		return nil
	}
	byRank := handIndex(hand)
	var out []Candidate
	seen := make(map[string]bool)
	add := func(ids []int) {
		if len(ids) == 0 {
			return
		}
		p, ok := EvalPattern(visibleCards(ids))
		if !ok || !CanBeat(prev, p) {
			return
		}
		sorted := slices.Clone(ids)
		slices.Sort(sorted)
		key := keyOf(sorted)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, Candidate{Cards: sorted, Pattern: p})
	}

	for rank := firstRank; rank <= bigJoker; rank++ {
		ids := byRank[rank]
		for size := 1; size <= 4; size++ {
			if len(ids) >= size {
				add(ids[:size])
			}
		}
	}
	if len(byRank[smallJoker]) == 1 && len(byRank[bigJoker]) == 1 {
		add([]int{byRank[smallJoker][0], byRank[bigJoker][0]})
	}

	var core [bigJoker + 1]bool
	for rank := firstRank; rank <= ace; rank++ {
		if len(byRank[rank]) < 3 {
			continue
		}
		core[rank] = true
		if wings := pickSingleKickers(byRank, core, 1); wings != nil {
			add(slices.Concat(byRank[rank][:3:3], wings))
		}
		if wings := pickPairKickers(byRank, core, 1); wings != nil {
			add(slices.Concat(byRank[rank][:3:3], wings))
		}
		core[rank] = false
	}

	for size := 5; size <= 12; size++ {
		for low := sequenceLow; low+size-1 <= ace; low++ {
			addRun(byRank, low, size, 1, add)
		}
	}
	for size := 3; size <= len(hand)/2 && size <= 12; size++ {
		for low := sequenceLow; low+size-1 <= ace; low++ {
			addRun(byRank, low, size, 2, add)
		}
	}
	for size := 2; size <= len(hand)/3 && size <= 12; size++ {
		for low := sequenceLow; low+size-1 <= ace; low++ {
			addRun(byRank, low, size, 3, add)
			addAirplaneWings(byRank, low, size, 1, add)
			addAirplaneWings(byRank, low, size, 2, add)
		}
	}

	for rank := firstRank; rank <= ace; rank++ {
		if len(byRank[rank]) != 4 {
			continue
		}
		core[rank] = true
		if wings := pickSingleKickers(byRank, core, 2); wings != nil {
			add(slices.Concat(byRank[rank][:4:4], wings))
		}
		if wings := pickPairKickers(byRank, core, 2); wings != nil {
			add(slices.Concat(byRank[rank][:4:4], wings))
		}
		core[rank] = false
	}

	slices.SortFunc(out, func(a, b Candidate) int {
		if d := cmp.Compare(len(a.Cards), len(b.Cards)); d != 0 {
			return d
		}
		return cmp.Compare(keyOf(a.Cards), keyOf(b.Cards))
	})
	return out
}

func keyOf(ids []int) string {
	var b strings.Builder
	for i, id := range ids {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.Itoa(id))
	}
	return b.String()
}

func handIndex(hand []Card) [bigJoker + 1][]int {
	var byRank [bigJoker + 1][]int
	for _, c := range hand {
		if c.Rank < firstRank || c.Rank > bigJoker {
			continue
		}
		byRank[c.Rank] = append(byRank[c.Rank], c.ID)
	}
	for rank := range byRank {
		slices.Sort(byRank[rank])
	}
	return byRank
}

func addRun(byRank [bigJoker + 1][]int, low, size, copies int, add func([]int)) {
	ids := make([]int, 0, size*copies)
	for rank := low; rank < low+size; rank++ {
		if len(byRank[rank]) < copies {
			return
		}
		ids = append(ids, byRank[rank][:copies]...)
	}
	add(ids)
}

func addAirplaneWings(byRank [bigJoker + 1][]int, low, size, wings int, add func([]int)) {
	var core [bigJoker + 1]bool
	ids := make([]int, 0, size*3)
	for rank := low; rank < low+size; rank++ {
		if len(byRank[rank]) < 3 {
			return
		}
		core[rank] = true
		ids = append(ids, byRank[rank][:3]...)
	}
	var extra []int
	if wings == 1 {
		extra = pickSingleKickers(byRank, core, size)
	} else {
		extra = pickPairKickers(byRank, core, size)
	}
	if extra != nil {
		add(slices.Concat(ids, extra))
	}
}

// pickSingleKickers selects need loose cards outside the core, cheapest first.
// The first pass never splits a triple or spends a joker; the second pass gives
// up that protection so a legal play stays available.
func pickSingleKickers(byRank [bigJoker + 1][]int, core [bigJoker + 1]bool, need int) []int {
	ranks := kickerRanks(byRank, core)
	for _, careful := range []bool{true, false} {
		out := make([]int, 0, need)
		for _, rank := range ranks {
			if len(out) == need {
				break
			}
			if careful && (len(byRank[rank]) >= 3 || rank >= smallJoker) {
				continue
			}
			take := min(need-len(out), min(len(byRank[rank]), 2))
			out = append(out, byRank[rank][:take]...)
		}
		if len(out) == need {
			return out
		}
	}
	return nil
}

// pickPairKickers selects need pairs outside the core, cheapest first.
func pickPairKickers(byRank [bigJoker + 1][]int, core [bigJoker + 1]bool, need int) []int {
	ranks := kickerRanks(byRank, core)
	for _, careful := range []bool{true, false} {
		out := make([]int, 0, need*2)
		for _, rank := range ranks {
			if len(out) == need*2 {
				break
			}
			if len(byRank[rank]) < 2 {
				continue
			}
			if careful && len(byRank[rank]) != 2 {
				continue
			}
			out = append(out, byRank[rank][:2]...)
		}
		if len(out) == need*2 {
			return out
		}
	}
	return nil
}

func kickerRanks(byRank [bigJoker + 1][]int, core [bigJoker + 1]bool) []int {
	ranks := make([]int, 0, bigJoker)
	for rank := firstRank; rank <= bigJoker; rank++ {
		if core[rank] || len(byRank[rank]) == 0 {
			continue
		}
		ranks = append(ranks, rank)
	}
	slices.SortFunc(ranks, func(a, b int) int {
		if d := strength(a) - strength(b); d != 0 {
			return d
		}
		return a - b
	})
	return ranks
}
