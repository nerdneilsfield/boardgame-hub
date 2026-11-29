package guandan

import (
	"math/rand/v2"
	"slices"
)

const (
	deckSize   = 54
	cardCount  = 2 * deckSize
	seatCount  = 4
	handSize   = cardCount / seatCount
	firstRank  = 2
	ace        = 14
	smallJoker = 15
	bigJoker   = 16
	suits      = "SHCD"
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
	if offset >= 52 {
		return Card{ID: id, Deck: deck, Suit: "J", Rank: smallJoker + offset - 52}
	}
	suit := offset / 13
	return Card{ID: id, Deck: deck, Suit: suits[suit : suit+1], Rank: firstRank + offset%13}
}

func shuffledHands(key [32]byte) [seatCount][]int {
	var deck [cardCount]int
	for i := range deck {
		deck[i] = i
	}
	rand.New(rand.NewChaCha8(key)).Shuffle(len(deck), func(i, j int) { deck[i], deck[j] = deck[j], deck[i] })
	var hands [seatCount][]int
	for i := range hands {
		hands[i] = slices.Clone(deck[i*handSize : (i+1)*handSize])
	}
	return hands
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
