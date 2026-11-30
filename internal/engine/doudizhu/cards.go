// Package doudizhu implements the classic three-seat Dou Dizhu rules engine.
package doudizhu

import (
	"math/rand/v2"
	"slices"
)

const (
	deckSize    = 54
	seatCount   = 3
	handSize    = 17
	kittySize   = 3
	firstRank   = 2
	ace         = 14
	smallJoker  = 15
	bigJoker    = 16
	suits       = "SHCD"
	rankCount   = ace - firstRank + 1
	suitedCards = len(suits) * rankCount
	sequenceLow = 3
)

// Card identifies one physical card from the single Dou Dizhu deck.
// Ordinary cards use ranks 2..14 with a suit; the two jokers use suit "J"
// with ranks 15 (small) and 16 (big).
type Card struct {
	ID   int    `json:"id"`
	Suit string `json:"suit"`
	Rank int    `json:"rank"`
}

// ParseCard decodes a physical ID. Invalid IDs have rank zero.
func ParseCard(id int) Card {
	if id < 0 || id >= deckSize {
		return Card{ID: id}
	}
	if id >= suitedCards {
		return Card{ID: id, Suit: "J", Rank: smallJoker + id - suitedCards}
	}
	suit := id / rankCount
	return Card{ID: id, Suit: suits[suit : suit+1], Rank: firstRank + id%rankCount}
}

// strength is Dou Dizhu ordering: 3..A keep their face value, 2 outranks A and
// the jokers sit on top.
func strength(rank int) int {
	switch rank {
	case firstRank:
		return 15
	case smallJoker:
		return 16
	case bigJoker:
		return 17
	default:
		return rank
	}
}

// sequenceRank reports whether a rank may appear in straights, pair straights
// and airplanes. Rank 2 is excluded because it outranks A.
func sequenceRank(rank int) bool { return rank >= sequenceLow && rank <= ace }

// dealHands splits a freshly shuffled deck into three hands and the kitty.
// Both modes are pure functions of key so replays reproduce the deal exactly.
func dealHands(key [32]byte, mode string) ([seatCount][]int, []int) {
	rng := rand.New(rand.NewChaCha8(key))
	var deck []int
	var packets []int
	if mode == shuffleNoShuffle {
		deck = clusteredDeck(rng)
		packets = []int{4, 4, 3, 3, 3}
	} else {
		deck = make([]int, deckSize)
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
	return hands, slices.Clone(deck)
}

// clusteredDeck builds a deck that is deliberately lumpy: a run of consecutive
// ranks is split into same-suit sequences while the remaining ranks stay as
// four-of-a-kind clusters, and the jokers travel together. The clusters still
// cover every card exactly once, so the deck remains a permutation of 0..53.
func clusteredDeck(rng *rand.Rand) []int {
	const runSize = 6
	low := sequenceLow + rng.IntN(ace-sequenceLow-runSize+2)
	clusters := [][]int{{suitedCards, suitedCards + 1}}
	for suit := range len(suits) {
		run := make([]int, 0, runSize)
		for rank := low; rank < low+runSize; rank++ {
			run = append(run, suit*rankCount+rank-firstRank)
		}
		clusters = append(clusters, run)
	}
	for rank := firstRank; rank <= ace; rank++ {
		if rank >= low && rank < low+runSize {
			continue
		}
		group := make([]int, 0, len(suits))
		for suit := range len(suits) {
			group = append(group, suit*rankCount+rank-firstRank)
		}
		clusters = append(clusters, group)
	}
	rng.Shuffle(len(clusters), func(i, j int) { clusters[i], clusters[j] = clusters[j], clusters[i] })
	return cutDeck(rng, slices.Concat(clusters...))
}

func cutDeck(rng *rand.Rand, deck []int) []int {
	cut := rng.IntN(len(deck))
	return slices.Concat(deck[cut:], deck[:cut])
}

func visibleCards(ids []int) []Card {
	cards := make([]Card, 0, len(ids))
	for _, id := range ids {
		cards = append(cards, ParseCard(id))
	}
	return cards
}

func weakestCard(ids []int) int {
	return slices.MinFunc(ids, func(a, b int) int {
		order := strength(ParseCard(a).Rank) - strength(ParseCard(b).Rank)
		if order != 0 {
			return order
		}
		return a - b
	})
}
