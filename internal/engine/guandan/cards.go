package guandan

import (
	"math/rand/v2"
	"slices"
)

const (
	deckSize    = 54
	cardCount   = 2 * deckSize
	seatCount   = 4
	handSize    = cardCount / seatCount
	firstRank   = 2
	ace         = 14
	smallJoker  = 15
	bigJoker    = 16
	suits       = "SHCD"
	rankCount   = ace - firstRank + 1
	suitedCards = len(suits) * rankCount
)

// Card identifies a physical card from one of the two decks.
type Card struct {
	ID   int    `json:"id"`
	Deck int    `json:"deck"`
	Suit string `json:"suit"`
	Rank int    `json:"rank"`
}

// ParseCard decodes a physical ID. Invalid IDs have rank zero.
func ParseCard(id int) Card {
	if id < 0 || id >= cardCount {
		return Card{ID: id}
	}
	deck, offset := id/deckSize, id%deckSize
	if offset >= suitedCards {
		return Card{ID: id, Deck: deck, Suit: "J", Rank: smallJoker + offset - suitedCards}
	}
	suit := offset / rankCount
	return Card{ID: id, Deck: deck, Suit: suits[suit : suit+1], Rank: firstRank + offset%rankCount}
}

func dealHands(key [32]byte, mode string) [seatCount][]int {
	rng := rand.New(rand.NewChaCha8(key))
	var deck []int
	var packets []int
	switch mode {
	case "riffle":
		deck = riffleDeck(rng)
		packets = []int{3, 3, 3, 3, 3, 3, 3, 3, 3}
	case "no_shuffle":
		deck = clusteredDeck(rng)
		packets = []int{5, 5, 5, 4, 4, 4}
	default:
		deck = make([]int, cardCount)
		for i := range deck {
			deck[i] = i
		}
		rng.Shuffle(len(deck), func(i, j int) { deck[i], deck[j] = deck[j], deck[i] })
		packets = []int{handSize}
	}
	var hands [seatCount][]int
	for i := range hands {
		hands[i] = make([]int, 0, handSize)
	}
	for _, size := range packets {
		for i := range hands {
			hands[i] = append(hands[i], deck[:size]...)
			deck = deck[size:]
		}
	}
	return hands
}

func riffleDeck(rng *rand.Rand) []int {
	deck := make([]int, 0, cardCount)
	for rank := firstRank; rank <= ace; rank++ {
		for suit := range len(suits) {
			id := suit*rankCount + rank - firstRank
			deck = append(deck, id, id+deckSize)
		}
	}
	deck = append(deck, suitedCards, suitedCards+deckSize, suitedCards+1, suitedCards+deckSize+1)
	for pass := range 3 {
		split := cardCount/2 + rng.IntN(13) - 6
		left, right := deck[:split], deck[split:]
		shuffled := make([]int, 0, cardCount)
		for len(left)+len(right) > 0 {
			if rng.IntN(len(left)+len(right)) < len(left) {
				shuffled = append(shuffled, left[0])
				left = left[1:]
			} else {
				shuffled = append(shuffled, right[0])
				right = right[1:]
			}
		}
		deck = shuffled
		if pass < 2 {
			deck = cutDeck(rng, deck)
		}
	}
	return deck
}

func clusteredDeck(rng *rand.Rand) []int {
	// Reserve five consecutive ranks for suited runs and keep a four-card
	// rank group in each deck for the remaining eight ranks.
	const runSize = 5
	low := firstRank + rng.IntN(rankCount-runSize+1)
	clusters := [][]int{{suitedCards, suitedCards + 1, suitedCards + deckSize, suitedCards + deckSize + 1}}
	for deck := range 2 {
		base := deck * deckSize
		for suit := range len(suits) {
			run := make([]int, 0, runSize)
			for rank := low; rank < low+runSize; rank++ {
				run = append(run, base+suit*rankCount+rank-firstRank)
			}
			clusters = append(clusters, run)
		}
		for rank := firstRank; rank <= ace; rank++ {
			if rank >= low && rank < low+runSize {
				continue
			}
			group := make([]int, 0, len(suits))
			for suit := range len(suits) {
				group = append(group, base+suit*rankCount+rank-firstRank)
			}
			clusters = append(clusters, group)
		}
	}
	rng.Shuffle(len(clusters), func(i, j int) { clusters[i], clusters[j] = clusters[j], clusters[i] })
	return cutDeck(rng, slices.Concat(clusters...))
}

func cutDeck(rng *rand.Rand, deck []int) []int {
	cut := rng.IntN(len(deck))
	return slices.Concat(deck[cut:], deck[:cut])
}

func wildcard(c Card, level int) bool { return c.Suit == "H" && c.Rank == level }

func rankStrength(rank, level int) int {
	switch {
	case rank >= smallJoker:
		return rank + 1
	case rank == level:
		return ace + 1
	default:
		return rank
	}
}

func visibleCards(ids []int) []Card {
	cards := make([]Card, 0, len(ids))
	for _, id := range ids {
		cards = append(cards, ParseCard(id))
	}
	return cards
}

func weakestCard(ids []int, level int) int {
	return slices.MinFunc(ids, func(a, b int) int {
		order := rankStrength(ParseCard(a).Rank, level) - rankStrength(ParseCard(b).Rank, level)
		if order != 0 {
			return order
		}
		return a - b
	})
}
