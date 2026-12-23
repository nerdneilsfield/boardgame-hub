// Package duel implements public, alternating board games with automatic passes.
package duel

import (
	"encoding/json"
	"errors"
	"slices"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
)

// Game identifiers used by the room registry.
const (
	Reversi = "reversi"
	Jungle  = "jungle"
)

type rules string

// NewReversi creates an eight-by-eight disc game.
func NewReversi() engine.GameEngine { return rules(Reversi) }

// NewJungle creates a seven-by-nine animal chess game.
func NewJungle() engine.GameEngine { return rules(Jungle) }
func (r rules) ID() string         { return string(r) }
func (rules) MinPlayers() int      { return 2 }
func (rules) MaxPlayers() int      { return 2 }

// Move uses zero-based row-major indices. Reversi placements have no source.
type Move struct {
	From int `json:"from"`
	To   int `json:"to"`
}
type event struct {
	Move
	Flips    []int `json:"flips,omitempty"`
	Captured int   `json:"captured,omitempty"`
	Passed   bool  `json:"passed,omitempty"`
}

// Position is shared by the rules and the search. Positive pieces belong to seat zero.
type Position struct {
	Kind   string           `json:"kind"`
	Seats  [2]engine.SeatID `json:"seats"`
	Board  [64]int          `json:"board"`
	Side   int              `json:"side"`
	Ply    int              `json:"ply"`
	Quiet  int              `json:"quiet"`
	Last   *event           `json:"last,omitempty"`
	End    string           `json:"end,omitempty"`
	Winner int              `json:"winner"`
}

func (r rules) Init(_ json.RawMessage, seats []engine.SeatID, _ []byte) (engine.GameState, error) {
	if len(seats) != 2 || seats[0] == "" || seats[1] == "" || seats[0] == seats[1] {
		return nil, errors.New("two distinct seats required")
	}
	p := Position{Seats: [2]engine.SeatID(seats), Kind: r.ID(), Side: 1}
	if r == Reversi {
		p.Board[27], p.Board[36], p.Board[28], p.Board[35] = -1, -1, 1, 1
	} else {
		// Red starts at the bottom. Mirror both armies by a half turn.
		for i, piece := range map[int]int{56: 6, 62: 7, 50: 2, 54: 3, 42: 8, 44: 4, 46: 5, 48: 1} {
			p.Board[i] = piece
			p.Board[62-i] = -piece
		}
	}
	return p, nil
}

func (p *Position) seat(side int) engine.SeatID {
	if side == 1 {
		return p.Seats[0]
	}
	return p.Seats[1]
}

// ActivePlayers returns the next seat after any forced pass.
func (p Position) ActivePlayers() []engine.SeatID {
	if p.End != "" {
		return []engine.SeatID{}
	}
	return []engine.SeatID{p.seat(p.Side)}
}

// Moves enumerates every legal action for the current seat.
func (p *Position) Moves() []Move {
	if p.End != "" {
		return nil
	}
	if p.Kind == Reversi {
		return p.placements()
	}
	return p.steps()
}

func (p *Position) parse(seat engine.SeatID, raw json.RawMessage) (Move, error) {
	var a struct{ From, To *int }
	if p.End != "" || seat != p.seat(p.Side) || json.Unmarshal(raw, &a) != nil || a.To == nil {
		return Move{}, errors.New("invalid action or turn")
	}
	m := Move{-1, *a.To}
	if a.From != nil {
		m.From = *a.From
	}
	if !slices.Contains(p.Moves(), m) {
		return Move{}, errors.New("illegal move")
	}
	return m, nil
}

func (rules) Validate(g engine.GameState, seat engine.SeatID, raw json.RawMessage) error {
	p := g.(Position)
	_, err := p.parse(seat, raw)
	return err
}

func (rules) Apply(g engine.GameState, seat engine.SeatID, raw json.RawMessage) (engine.GameState, json.RawMessage, error) {
	p := g.(Position)
	m, err := p.parse(seat, raw)
	if err != nil {
		return nil, nil, err
	}
	next := p.Play(m)
	e, err := json.Marshal(next.Last)
	return next, e, err
}

// Play returns a new position after a move from Moves.
func (p Position) Play(m Move) Position {
	p.Ply++
	p.Last = &event{Move: m}
	if p.Kind == Reversi {
		p.place(m.To)
	} else {
		p.step(m)
	}
	return p
}

func (rules) CheckResult(g engine.GameState) *engine.GameResult {
	p := g.(Position)
	if p.End == "" {
		return nil
	}
	result := &engine.GameResult{Finished: true, Reason: p.End, Winners: []engine.SeatID{}}
	if p.Winner != 0 {
		result.Winners = append(result.Winners, p.seat(p.Winner))
	}
	return result
}
func (rules) MarshalState(g engine.GameState) (json.RawMessage, error) { return json.Marshal(g) }
func (r rules) UnmarshalState(raw json.RawMessage) (engine.GameState, error) {
	var p Position
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	if p.Kind != r.ID() || (p.Side != 1 && p.Side != -1) || p.Seats[0] == "" || p.Seats[1] == "" || p.Seats[0] == p.Seats[1] || p.Ply < 0 {
		return nil, errors.New("invalid board snapshot")
	}
	for i, c := range p.Board {
		if c < -8 || c > 8 || (r == Reversi && (c < -1 || c > 1)) || (r == Jungle && (i == 63 && c != 0 || water(i) && (c < -1 || c > 1))) {
			return nil, errors.New("invalid piece")
		}
	}
	if p.End == "" && len(p.Moves()) == 0 {
		return nil, errors.New("no playable turn")
	}
	return p, nil
}

func (r rules) Project(g engine.GameState, _ engine.SeatID) (json.RawMessage, error) {
	return r.MarshalState(g)
}

func (rules) ProjectEvent(e json.RawMessage, _ engine.SeatID) (json.RawMessage, error) { return e, nil }

func (rules) LegalActions(g engine.GameState, seat engine.SeatID) (json.RawMessage, error) {
	p := g.(Position)
	if p.End != "" || seat != p.seat(p.Side) {
		return json.RawMessage("[]"), nil
	}
	return json.Marshal(p.Moves())
}
