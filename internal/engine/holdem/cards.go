// Package holdem implements a no-limit Texas Hold'em tournament engine.
package holdem

import (
	"crypto/sha256"
	"encoding/binary"
	"math/rand/v2"
)

// Suits in deck order.
var suits = [4]string{"S", "H", "C", "D"}

const (
	deckSize  = 52
	rankCount = 13
	minRank   = 2
	aceRank   = 14
)

// Card is one playing card; ID is its stable 0..51 identity.
type Card struct {
	ID   int    `json:"id"`
	Suit string `json:"suit"`
	Rank int    `json:"rank"`
}

// NewCard converts a 0..51 id into its card. Suit order is S, H, C, D and
// ranks run 2..14 inside each suit, so id = suit*13 + (rank-2).
func NewCard(id int) Card {
	if id < 0 || id >= deckSize {
		return Card{}
	}
	return Card{ID: id, Suit: suits[id/rankCount], Rank: minRank + id%rankCount}
}

// Valid reports whether the card came from the deck.
func (c Card) Valid() bool { return c.ID >= 0 && c.ID < deckSize && c.Rank == minRank+c.ID%rankCount }

// NewDeck returns the 52 card ids in a deterministic shuffled order.
func NewDeck(seed [32]byte) []Card {
	deck := make([]Card, deckSize)
	for i := range deck {
		deck[i] = NewCard(i)
	}
	rng := rand.New(rand.NewChaCha8(seed))
	rng.Shuffle(deckSize, func(i, j int) { deck[i], deck[j] = deck[j], deck[i] })
	return deck
}

// handSeed derives a fresh shuffle seed for one hand of a match.
func handSeed(dealKey [32]byte, handNumber int) [32]byte {
	var buf [40]byte
	copy(buf[:32], dealKey[:])
	binary.BigEndian.PutUint64(buf[32:], uint64(handNumber))
	return sha256.Sum256(buf[:])
}
