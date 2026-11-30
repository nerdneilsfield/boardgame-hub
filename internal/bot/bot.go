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

// HintLine is one engine-evaluated candidate move with optional PV and score.
type HintLine struct {
	Action  json.RawMessage `json:"action"`
	UCI     string          `json:"uci,omitempty"`
	Ponder  string          `json:"ponder,omitempty"`
	PV      []string        `json:"pv,omitempty"`
	ScoreCP *int            `json:"scoreCp,omitempty"`
	MateIn  *int            `json:"mateIn,omitempty"`
	Label   string          `json:"label,omitempty"`
	Reason  string          `json:"reason,omitempty"`
}

// HintResult contains ranked recommendations produced by an engine.
type HintResult struct {
	Engine string     `json:"engine"`
	Depth  int        `json:"depth,omitempty"`
	Lines  []HintLine `json:"lines"`
}

// HintAnalyzer is an optional Bot extension that returns ranked MultiPV or scored hints.
type HintAnalyzer interface {
	Analyze(ctx context.Context, req DecideRequest, multiPV int) (HintResult, error)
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
