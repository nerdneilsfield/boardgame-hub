package doudizhu

import (
	"embed"
	"sync"
)

//go:embed data/models/ts/*
var models embed.FS

var loadEmbedded = sync.OnceValues(func() (*Policy, error) {
	p := &Policy{}
	for seat := range p.seats {
		actor, err := readActorFS(models, DefaultModelRel, seat)
		if err != nil {
			return nil, err
		}
		p.seats[seat] = actor
	}
	return p, nil
})

// LoadEmbedded returns the shared inference policy loaded from embedded files.
func LoadEmbedded() (*Policy, error) {
	return loadEmbedded()
}

// NewPublicView constructs the acting player's observation from public moves
// and that player's hand. No other player's hand is required.
func NewPublicView(seat, landlord int, hand, bottom [RankSize]int32, counts [3]int, history []*Move, last *Move, passes int) *PublicView {
	role := RoleFarmer
	if seat == landlord {
		role = RoleLandlord
	}
	lastSeat := -1
	if last != nil {
		lastSeat = last.PlayerID()
	}
	return &PublicView{
		viewingPlayerID:  seat,
		viewingRole:      role,
		landlordID:       landlord,
		bottom:           bottom,
		myHand:           NewHand(hand),
		cardCounts:       counts,
		moveHistory:      history,
		lastMove:         last,
		lastMovePlayerID: lastSeat,
		activePlayerID:   seat,
		passCount:        passes,
	}
}
