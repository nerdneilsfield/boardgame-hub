// Package engine defines the contract for game rules and per-seat views.
package engine

import "encoding/json"

// SeatID identifies a seat for the lifetime of a match.
type SeatID string

// GameResult describes whether and how a match ended.
type GameResult struct {
	Finished bool            `json:"finished"`
	Winners  []SeatID        `json:"winners"`
	Reason   string          `json:"reason"`
	Meta     json.RawMessage `json:"meta,omitempty"`
}

// GameState exposes the seats currently allowed to act.
type GameState interface {
	ActivePlayers() []SeatID
}

// GameEngine applies rules to immutable states. An empty viewer is a spectator.
type GameEngine interface {
	ID() string
	MinPlayers() int
	MaxPlayers() int
	Init(config json.RawMessage, seats []SeatID, seed []byte) (GameState, error)
	Validate(state GameState, seat SeatID, action json.RawMessage) error
	Apply(state GameState, seat SeatID, action json.RawMessage) (next GameState, event json.RawMessage, err error)
	MarshalState(state GameState) (json.RawMessage, error)
	UnmarshalState(data json.RawMessage) (GameState, error)
	Project(state GameState, viewer SeatID) (json.RawMessage, error)
	ProjectEvent(event json.RawMessage, viewer SeatID) (json.RawMessage, error)
	LegalActions(state GameState, seat SeatID) (json.RawMessage, error)
	CheckResult(state GameState) *GameResult
}

// SpectatorProjector is an optional GameEngine extension for spectator views
// that reveal selected hands (e.g., one team in a team card game).
type SpectatorProjector interface {
	ProjectSpectator(state GameState, mode string) (json.RawMessage, error)
}

// ResignResolver is an optional GameEngine extension that computes the winners
// (and optional meta) when a seat resigns or times out.
type ResignResolver interface {
	ResolveResign(state GameState, seat SeatID) *GameResult
}
