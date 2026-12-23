// Package gomoku implements freestyle five-in-a-row on a 15×15 board.
package gomoku

import (
	"encoding/json"
	"errors"
	"slices"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
)

// Board dimensions for freestyle Gomoku.
const (
	Size   = 15
	Points = Size * Size
)

type rules struct{}

// New creates the freestyle rule set.
func New() engine.GameEngine  { return rules{} }
func (rules) ID() string      { return "gomoku" }
func (rules) MinPlayers() int { return 2 }
func (rules) MaxPlayers() int { return 2 }

// View is public. Points are numbered from zero in row-major order.
type View struct {
	Seats   [2]engine.SeatID `json:"seats"`
	Moves   []int            `json:"moves"`
	Winning []int            `json:"winning,omitempty"`
}
type state struct {
	View
	board [Points]int
}

func (rules) Init(_ json.RawMessage, seats []engine.SeatID, _ []byte) (engine.GameState, error) {
	if len(seats) != 2 || seats[0] == seats[1] || seats[0] == "" || seats[1] == "" {
		return nil, errors.New("gomoku requires two distinct seats")
	}
	return state{View: View{Seats: [2]engine.SeatID(seats), Moves: []int{}}}, nil
}

func (s state) ActivePlayers() []engine.SeatID {
	if len(s.Winning) > 0 || len(s.Moves) == Points {
		return []engine.SeatID{}
	}
	return []engine.SeatID{s.Seats[len(s.Moves)%2]}
}

func (s state) valid(p int) bool {
	return p >= 0 && p < Points && s.board[p] == 0 && len(s.Winning) == 0
}

func parse(s state, seat engine.SeatID, raw json.RawMessage) (int, error) {
	var move struct {
		Point *int `json:"point"`
	}
	if !slices.Contains(s.ActivePlayers(), seat) || json.Unmarshal(raw, &move) != nil || move.Point == nil || !s.valid(*move.Point) {
		return 0, errors.New("illegal gomoku move")
	}
	return *move.Point, nil
}

func (rules) Validate(g engine.GameState, seat engine.SeatID, raw json.RawMessage) error {
	_, err := parse(g.(state), seat, raw)
	return err
}

func (s *state) place(p int) {
	color := 1 + len(s.Moves)%2
	s.board[p] = color
	s.Moves = append(s.Moves, p)
	for _, d := range [][2]int{{1, 0}, {0, 1}, {1, 1}, {1, -1}} {
		line := []int{p}
		for _, sign := range []int{-1, 1} {
			dx, dy := sign*d[0], sign*d[1]
			for x, y := p%Size+dx, p/Size+dy; x >= 0 && x < Size && y >= 0 && y < Size && s.board[y*Size+x] == color; x, y = x+dx, y+dy {
				line = append(line, y*Size+x)
			}
		}
		if len(line) >= 5 {
			s.Winning = line
			return
		}
	}
}

func (rules) Apply(g engine.GameState, seat engine.SeatID, raw json.RawMessage) (engine.GameState, json.RawMessage, error) {
	s := g.(state)
	p, err := parse(s, seat, raw)
	if err != nil {
		return nil, nil, err
	}
	s.Moves = slices.Clone(s.Moves)
	s.place(p)
	event, err := json.Marshal(map[string]int{"point": p})
	return s, event, err
}

func (rules) MarshalState(g engine.GameState) (json.RawMessage, error) {
	return json.Marshal(g.(state).View)
}

func (r rules) UnmarshalState(raw json.RawMessage) (engine.GameState, error) {
	var v View
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	g, err := r.Init(nil, v.Seats[:], nil)
	if err != nil {
		return nil, err
	}
	s := g.(state)
	for _, p := range v.Moves {
		if !s.valid(p) {
			return nil, errors.New("invalid gomoku snapshot")
		}
		s.place(p)
	}
	return s, nil
}

func (r rules) Project(g engine.GameState, _ engine.SeatID) (json.RawMessage, error) {
	return r.MarshalState(g)
}

func (rules) ProjectEvent(event json.RawMessage, _ engine.SeatID) (json.RawMessage, error) {
	return event, nil
}

func (rules) LegalActions(g engine.GameState, seat engine.SeatID) (json.RawMessage, error) {
	s := g.(state)
	moves := []int{}
	if slices.Contains(s.ActivePlayers(), seat) {
		for p, c := range s.board {
			if c == 0 {
				moves = append(moves, p)
			}
		}
	}
	return json.Marshal(moves)
}

func (rules) CheckResult(g engine.GameState) *engine.GameResult {
	s := g.(state)
	if len(s.Winning) > 0 {
		return &engine.GameResult{Finished: true, Winners: []engine.SeatID{s.Seats[(len(s.Moves)-1)%2]}, Reason: "five_in_row"}
	}
	if len(s.Moves) == Points {
		return &engine.GameResult{Finished: true, Winners: []engine.SeatID{}, Reason: "board_full"}
	}
	return nil
}
