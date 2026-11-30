package guandan_ai

import (
	"cmp"
	"context"
	"math/bits"
	"slices"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine/guandan"
)

type candidate struct {
	mask    uint32
	pattern guandan.Pattern
}

type decomposition struct {
	all   uint32
	wild  uint32
	plays []candidate
}

type catalog struct {
	ctx   context.Context
	hand  []guandan.Card
	level int
	all   uint32
	rank  [17]uint32
	suit  [4][15]uint32
	wild  uint32
	// masks dedupes generated shapes. A hand yields few enough candidates that
	// a linear scan beats a hashed map inside the rollout hot path.
	masks           []uint32
	plays           []candidate
	wildcardEnabled bool
}

func decompose(ctx context.Context, hand []guandan.Card, level int, wildcardEnabled bool) decomposition {
	c := catalog{ctx: ctx, hand: hand, level: level, wildcardEnabled: wildcardEnabled, all: 1<<len(hand) - 1}
	for i, card := range hand {
		mask := uint32(1) << i
		c.add(mask)
		if wildcardEnabled && card.Suit == "H" && card.Rank == level {
			c.wild |= mask
			continue
		}
		c.rank[card.Rank] |= mask
		if suit := suitIndex(card.Suit); suit >= 0 {
			c.suit[suit][card.Rank] |= mask
		}
	}
	c.add(c.all)
	c.add(c.rank[15] | c.rank[16])
	for rank := 2; rank <= 16 && ctx.Err() == nil; rank++ {
		for count := 2; count <= 10; count++ {
			mask := c.build(c.rank[:], []int{rank}, count, 0)
			if mask == 0 {
				break
			}
			c.add(mask)
		}
		if rank <= 14 {
			c.fullHouses(rank)
		}
	}
	c.sequences(5, 1)
	c.sequences(3, 2)
	c.sequences(2, 3)
	slices.SortFunc(c.plays, func(a, b candidate) int {
		if order := cmp.Compare(priority(b.pattern), priority(a.pattern)); order != 0 {
			return order
		}
		return cmp.Compare(a.mask, b.mask)
	})
	return decomposition{all: c.all, wild: c.wild, plays: c.plays}
}

func (c *catalog) fullHouses(triple int) {
	core := c.build(c.rank[:], []int{triple}, 3, 0)
	if core == 0 {
		return
	}
	for pair := 2; pair <= 14; pair++ {
		if pair != triple {
			if tail := c.build(c.rank[:], []int{pair}, 2, core); tail != 0 {
				c.add(core | tail)
			}
		}
	}
}

func (c *catalog) sequences(groups, copies int) {
	var ranks [5]int
	for high := groups; high <= 14 && c.ctx.Err() == nil; high++ {
		for i := 0; i < groups; i++ {
			ranks[i] = high - groups + 1 + i
			if ranks[i] == 1 {
				ranks[i] = 14
			}
		}
		run := ranks[:groups]
		c.add(c.build(c.rank[:], run, copies, 0))
		if groups == 5 {
			for _, masks := range c.suit {
				c.add(c.build(masks[:], run, 1, 0))
			}
		}
	}
}

func (c *catalog) build(ranks []uint32, faces []int, count int, used uint32) uint32 {
	var selected uint32
	for _, rank := range faces {
		natural := ranks[rank] &^ (selected | used)
		fixed := take(natural, count)
		need := count - bits.OnesCount32(fixed)
		if need > 0 {
			wild := c.wild &^ (selected | used)
			if rank >= 15 || bits.OnesCount32(wild) < need {
				return 0
			}
			selected |= take(wild, need)
		}
		selected |= fixed
	}
	return selected
}

func (c *catalog) add(mask uint32) {
	if mask == 0 || bits.OnesCount32(mask) > 10 {
		return
	}
	if slices.Contains(c.masks, mask) {
		return
	}
	c.masks = append(c.masks, mask)
	var cards [10]guandan.Card
	count := 0
	for remaining := mask; remaining != 0; remaining &= remaining - 1 {
		cards[count] = c.hand[bits.TrailingZeros32(remaining)]
		count++
	}
	if p, ok := guandan.EvalPatternWithOptions(cards[:count], c.level, c.wildcardEnabled); ok {
		c.plays = append(c.plays, candidate{mask, p})
	}
}

func take(mask uint32, count int) uint32 {
	var chosen uint32
	for ; count > 0 && mask != 0; count-- {
		bit := mask & -mask
		chosen |= bit
		mask &^= bit
	}
	return chosen
}

func suitIndex(suit string) int {
	switch suit {
	case "S":
		return 0
	case "H":
		return 1
	case "C":
		return 2
	case "D":
		return 3
	default:
		return -1
	}
}

func priority(p guandan.Pattern) int {
	if p.BombTier > 0 {
		return 100 + p.BombTier*10 + p.MainRank
	}
	return p.Length*20 + p.MainRank - 30
}

func (d decomposition) estimate(remaining uint32) (turns, control int) {
	for _, p := range d.plays {
		if remaining == 0 {
			break
		}
		if remaining&p.mask != p.mask {
			continue
		}
		remaining &^= p.mask
		turns++
		control += strength(p.pattern)
	}
	return turns, control
}

func strength(p guandan.Pattern) int {
	if p.BombTier > 0 {
		return 10 + p.BombTier*3
	}
	return max(0, p.MainRank-12)
}

// ---- exact unseen-card accounting ----

const (
	suitCount   = 4
	rankFloor   = 2
	rankCeiling = 14
	rankJokerS  = 15
	rankJokerB  = 16
	cardCount   = 108
	strengthMax = 17
)

// cardPool is an exact counter of the cards no public information explains:
// the 108-card double deck minus the seat's own hand and every card already
// played. Control estimates and hidden-world sampling both build on it.
type cardPool struct {
	level    int
	wildcard bool
	// natural counts unseen cards by their natural rank 2..16.
	natural [rankJokerB + 1]int
	// suited counts unseen suited cards by suit and rank 2..14.
	suited [suitCount][rankCeiling - rankFloor + 1]int
	// wild counts unseen red-heart level cards, which may stand in for any rank.
	wild  int
	total int
}

func fullPool(level int, wildcard bool) cardPool {
	p := cardPool{level: level, wildcard: wildcard, total: cardCount}
	for rank := rankFloor; rank <= rankCeiling; rank++ {
		p.natural[rank] = 2 * suitCount
		for suit := 0; suit < suitCount; suit++ {
			p.suited[suit][rank-rankFloor] = 2
		}
	}
	p.natural[rankJokerS], p.natural[rankJokerB] = 2, 2
	return p
}

// newCardPool counts what is still unseen given a hand and public play history.
func newCardPool(level int, wildcard bool, hand []guandan.Card, played ...[]guandan.Card) cardPool {
	p := fullPool(level, wildcard)
	seen := make(map[int]bool, cardCount)
	p.remove(seen, hand)
	for _, cards := range played {
		p.remove(seen, cards)
	}
	return p
}

func (p *cardPool) remove(seen map[int]bool, cards []guandan.Card) {
	for _, c := range cards {
		if c.ID < 0 || c.ID >= cardCount || seen[c.ID] {
			continue
		}
		seen[c.ID] = true
		p.total--
		if p.wildcard && c.Suit == "H" && c.Rank == p.level {
			p.wild++
			continue
		}
		if c.Rank < rankFloor || c.Rank > rankJokerB {
			continue
		}
		p.natural[c.Rank]--
		if c.Rank <= rankCeiling {
			if suit := suitIndex(c.Suit); suit >= 0 {
				p.suited[suit][c.Rank-rankFloor]--
			}
		}
	}
}

// cardStrength mirrors the engine's ordering: jokers above the level card,
// the level card above every natural rank.
func cardStrength(rank, level int) int {
	switch {
	case rank >= rankJokerS:
		return rank + 1
	case rank == level:
		return rankCeiling + 1
	default:
		return rank
	}
}

// unseenAsStrength counts the unseen cards that can act as a group of that
// strength. A red-heart level wildcard stands in for any natural rank, and the
// engine forbids wildcards from forming joker groups.
func (p *cardPool) unseenAsStrength(s int) int {
	for rank := rankFloor; rank <= rankCeiling; rank++ {
		if cardStrength(rank, p.level) == s {
			return p.natural[rank] + p.wild
		}
	}
	for rank := rankJokerS; rank <= rankJokerB; rank++ {
		if cardStrength(rank, p.level) == s {
			return p.natural[rank]
		}
	}
	return 0
}

// groupsAbove reports whether any unseen group of `need` cards outranks limit.
func (p *cardPool) groupsAbove(limit, need int) bool {
	for s := limit + 1; s <= strengthMax; s++ {
		if p.unseenAsStrength(s) >= need {
			return true
		}
	}
	return false
}

// bombTierAvailable returns the strongest bomb tier unseen cards can form, or
// zero when no bomb is possible.
func (p *cardPool) bombTierAvailable() int {
	best := 0
	if p.natural[rankJokerS] >= 2 && p.natural[rankJokerB] >= 2 {
		best = 9
	}
	for rank := rankFloor; rank <= rankCeiling; rank++ {
		// Every natural rank can be completed by a wildcard, so the wild count
		// is available at every rank.
		if tier := bombTierOf(min(p.natural[rank]+p.wild, 10)); tier > best {
			best = tier
		}
	}
	// A suited run of five with wildcard support is a straight flush (tier 3).
	for suit := 0; suit < suitCount; suit++ {
		for high := rankFloor + 4; high <= rankCeiling; high++ {
			if p.suitedWindow(suit, high) >= 5 {
				best = max(best, 3)
			}
		}
	}
	return best
}

func (p *cardPool) suitedWindow(suit, high int) int {
	total := 0
	for rank := high - 4; rank <= high; rank++ {
		if rank < rankFloor || rank > rankCeiling {
			return -1
		}
		total += p.suited[suit][rank-rankFloor]
	}
	return total + p.wild
}

// bombTierOf maps a group size to the engine's bomb tier.
func bombTierOf(n int) int {
	switch {
	case n <= 3:
		return 0
	case n <= 5:
		return n - 3
	default:
		return n - 2
	}
}

// canBeat reports whether unseen cards of the same kind can still outrank the
// pattern, which is the inverse of calling it a boss or control play. A bomb
// technically beats anything, but bombs are rare reserves rather than the
// normal answer, so they are scored separately and are not treated as ordinary
// control here.
func (p *cardPool) canBeat(pattern guandan.Pattern) bool {
	if pattern.BombTier > 0 {
		// Only a stronger bomb outranks a bomb.
		return p.bombTierAvailable() > pattern.BombTier
	}
	switch pattern.Type {
	case "single":
		return p.groupsAbove(pattern.MainRank, 1)
	case "pair":
		return p.groupsAbove(pattern.MainRank, 2)
	case "triple":
		return p.groupsAbove(pattern.MainRank, 3)
	default:
		// Composite patterns cannot be proven either way, so assume they can
		// be beaten and never overstate control.
		return true
	}
}

// ---- dynamic scoring ----

// evaluator scores candidate plays and, for the dynamic tiers, reports the
// public-information read on each candidate.
type evaluator struct {
	d        decomposition
	pool     cardPool
	level    int
	wildcard bool
	dynamic  bool
	// preserveWild gates the wildcard report. It stays a report rather than a
	// score term because paired self-play measured the bonus as a net loss.
	preserveWild bool
	hand         []guandan.Card
}

func newEvaluator(ctx context.Context, hand []guandan.Card, level int, wildcard bool, tier botTier, played ...[]guandan.Card) evaluator {
	return evaluator{
		d:            decompose(ctx, hand, level, wildcard),
		pool:         newCardPool(level, wildcard, hand, played...),
		level:        level,
		wildcard:     wildcard,
		dynamic:      tier.dynamic,
		preserveWild: tier.wildcards,
		hand:         hand,
	}
}

// score ranks a candidate, lower being better. The static shape score is the
// only term that moves the number: paired self-play over hundreds of deals
// measured every additional bonus (control play, wildcard preservation,
// multi-shed) as neutral-to-harmful, so they are reported as reasons instead of
// silently bending the move choice.
func (e evaluator) score(c candidate) (int, []string) {
	turns, control := e.d.estimate(e.d.all &^ c.mask)
	p := c.pattern
	score := turns*24 - control + p.MainRank - p.Length
	if p.BombTier > 0 {
		score += 18 + p.BombTier*3
	}
	if !e.dynamic {
		return score, nil
	}
	var reasons []string
	if p.Type != "bomb" && !e.pool.canBeat(p) {
		reasons = append(reasons, "外场无从压制")
	}
	if wild := bits.OnesCount32(c.mask & e.d.wild); wild > 0 && e.preserveWild {
		if p.BombTier >= 1 || p.Type == "straight_flush" {
			reasons = append(reasons, "级牌代打凑炸弹")
		} else if p.Length <= 2 {
			reasons = append(reasons, "动用级牌")
		}
	}
	return score, reasons
}
