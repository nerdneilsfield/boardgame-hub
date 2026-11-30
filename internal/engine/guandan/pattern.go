package guandan

// Pattern is the canonical interpretation of a play. MainRank is its ordering
// value: sequences use the natural high rank, while groups use 15 for the level,
// 16 for the small joker and 17 for the big joker.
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

type ranks struct {
	counts   [bigJoker + 1]int
	n        int
	wild     int
	sameSuit bool
}

// EvalPattern selects the strongest interpretation with wildcards enabled.
func EvalPattern(cards []Card, levelRank int) (Pattern, bool) {
	return EvalPatternWithOptions(cards, levelRank, true)
}

// EvalPatternWithOptions selects the strongest interpretation under the wildcard rule.
func EvalPatternWithOptions(cards []Card, levelRank int, wildcardEnabled bool) (Pattern, bool) {
	if len(cards) == 0 || len(cards) > 10 || levelRank < firstRank || levelRank > ace {
		return Pattern{}, false
	}
	r := ranks{n: len(cards), sameSuit: true}
	var suit string
	for _, c := range cards {
		if c.Rank < firstRank || c.Rank > bigJoker {
			return Pattern{}, false
		}
		if wildcardEnabled && wildcard(c, levelRank) {
			r.wild++
			continue
		}
		r.counts[c.Rank]++
		if suit == "" {
			suit = c.Suit
		}
		r.sameSuit = r.sameSuit && c.Suit == suit
	}
	if r.wild > 2 || r.counts[smallJoker] > 2 || r.counts[bigJoker] > 2 {
		return Pattern{}, false
	}

	var best Pattern
	consider := func(kind string, rank, tier int) {
		if best.Type == "" || tier > best.BombTier || (tier == best.BombTier && rank > best.MainRank) {
			best = Pattern{Type: kind, MainRank: rank, Length: r.n, BombTier: tier}
		}
	}
	if r.n == 4 && r.counts[smallJoker] == 2 && r.counts[bigJoker] == 2 {
		consider("joker_bomb", 0, 9)
		return best, true
	}
	for rank := firstRank; rank <= bigJoker; rank++ {
		if r.counts[rank] != r.n-r.wild || (rank >= smallJoker && (r.wild > 0 || r.n > 2)) {
			continue
		}
		strength := rankStrength(rank, levelRank)
		switch r.n {
		case 1:
			consider("single", strength, 0)
		case 2:
			consider("pair", strength, 0)
		case 3:
			consider("triple", strength, 0)
		case 4, 5:
			consider("bomb", strength, r.n-3)
		default:
			consider("bomb", strength, r.n-2)
		}
	}

	switch r.n {
	case 5:
		for triple := firstRank; triple <= ace; triple++ {
			if r.counts[triple] > 3 || r.counts[triple]+r.wild < 3 {
				continue
			}
			for pair := firstRank; pair <= ace; pair++ {
				if pair != triple && r.counts[pair] <= 2 && r.counts[triple]+r.counts[pair] == r.n-r.wild {
					consider("full_house", rankStrength(triple, levelRank), 0)
				}
			}
		}
		if high := r.sequenceHigh(5, 1); high != 0 {
			consider("straight", high, 0)
			if r.sameSuit {
				consider("straight_flush", high, 3)
			}
		}
	case 6:
		if high := r.sequenceHigh(3, 2); high != 0 {
			consider("tube", high, 0)
		}
		if high := r.sequenceHigh(2, 3); high != 0 {
			consider("plate", high, 0)
		}
	}
	return best, best.Type != ""
}

func (r ranks) sequenceHigh(groups, copies int) int {
	for high := ace; high >= groups; high-- {
		fixed := 0
		for rank := high - groups + 1; rank <= high; rank++ {
			face := rank
			if rank == 1 {
				face = ace
			}
			if r.counts[face] > copies {
				fixed = -1
				break
			}
			fixed += r.counts[face]
		}
		if fixed == r.n-r.wild {
			return high
		}
	}
	return 0
}
