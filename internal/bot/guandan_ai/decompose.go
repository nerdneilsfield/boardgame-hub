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
	plays []candidate
}

type catalog struct {
	ctx             context.Context
	hand            []guandan.Card
	level           int
	all             uint32
	rank            [17]uint32
	suit            [4][15]uint32
	wild            uint32
	seen            map[uint32]struct{}
	plays           []candidate
	wildcardEnabled bool
}

func decompose(ctx context.Context, hand []guandan.Card, level int, wildcardEnabled bool) decomposition {
	c := catalog{ctx: ctx, hand: hand, level: level, wildcardEnabled: wildcardEnabled, all: 1<<len(hand) - 1, seen: make(map[uint32]struct{})}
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
	return decomposition{all: c.all, plays: c.plays}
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
	if _, ok := c.seen[mask]; ok {
		return
	}
	c.seen[mask] = struct{}{}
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
