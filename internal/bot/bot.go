// Package bot schedules decisions using only a seat's projected game state.
package bot

import (
	"context"
	"encoding/json"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
)

// DecideRequest contains the information visible to the bot's seat.
type DecideRequest struct {
	GameID       string
	SeatID       engine.SeatID
	View         json.RawMessage
	LegalActions json.RawMessage
	TimeLeftMs   int64
	Level        int
}

// Bot decides a move for one seat.
type Bot interface {
	Name() string
	Decide(ctx context.Context, req DecideRequest) (json.RawMessage, error)
}

// Registry maps games to preferred bots. Register bots before serving requests.
type Registry struct {
	bots map[string]Bot
}

// Register sets the preferred bot for a game.
func (r *Registry) Register(gameID string, b Bot) {
	if r.bots == nil {
		r.bots = make(map[string]Bot)
	}
	r.bots[gameID] = b
}

// Lookup returns the preferred bot, or the built-in fallback.
func (r *Registry) Lookup(gameID string) Bot {
	if b := r.bots[gameID]; b != nil {
		return b
	}
	return FallbackBot{}
}
