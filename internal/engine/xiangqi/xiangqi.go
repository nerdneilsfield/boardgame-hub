// Package xiangqi implements Chinese chess with the Pikafish UCI coordinate
// convention: column a-i (0-8), row 0 the red baseline, row 9 the black baseline.
package xiangqi

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
)

type rules struct{}

// New returns a stateless Chinese chess engine.
func New() engine.GameEngine { return rules{} }

// state is the immutable snapshot. Moves keeps the full UCI history so that
// repetition counts and Pikafish "position startpos moves ..." both work.
type state struct {
	Moves     []string      `json:"moves"`
	RedSeat   engine.SeatID `json:"redSeat"`
	BlackSeat engine.SeatID `json:"blackSeat"`
	StartFEN  string        `json:"startFen,omitempty"`
}

type moveAction struct {
	UCI string `json:"uci"`
}

type view struct {
	FEN           string        `json:"fen"`
	Board         [][]string    `json:"board"`
	Turn          engine.SeatID `json:"turn"`
	RedSeat       engine.SeatID `json:"redSeat"`
	BlackSeat     engine.SeatID `json:"blackSeat"`
	InCheck       bool          `json:"inCheck"`
	LastMove      string        `json:"lastMove"`
	Moves         []string      `json:"moves"`
	HalfMoveClock int           `json:"halfMoveClock"`
}

func (rules) ID() string      { return "xiangqi" }
func (rules) MinPlayers() int { return 2 }
func (rules) MaxPlayers() int { return 2 }

func (rules) Init(_ json.RawMessage, seats []engine.SeatID, _ []byte) (engine.GameState, error) {
	if len(seats) != 2 || !validSeats(seats[0], seats[1]) {
		return nil, errors.New("xiangqi requires two distinct seats")
	}
	return state{Moves: []string{}, RedSeat: seats[0], BlackSeat: seats[1], StartFEN: startFEN}, nil
}

func validSeats(redSeat, blackSeat engine.SeatID) bool {
	return redSeat != "" && blackSeat != "" && redSeat != blackSeat
}

func (s state) startFEN() string {
	if s.StartFEN == "" {
		return startFEN
	}
	return s.StartFEN
}

// buildPosition replays the move list onto the start position.
func (s state) buildPosition() (*position, error) {
	fen, err := parseFEN(s.startFEN())
	if err != nil {
		return nil, err
	}
	pos := &position{
		board:     fen.board,
		turn:      fen.turn,
		halfMove:  fen.halfMove,
		startMove: fen.moveNumber,
	}
	pos.keys = []string{pos.key()}
	for _, uci := range s.Moves {
		m, ok := parseUCI(uci)
		if !ok {
			return nil, fmt.Errorf("replay move %q: invalid UCI", uci)
		}
		piece := pos.board[m.from.row][m.from.col]
		if piece == 0 || sideOf(piece) != pos.turn {
			return nil, fmt.Errorf("replay move %q: no piece to move", uci)
		}
		if !slices.ContainsFunc(legalMoves(pos), func(candidate move) bool { return candidate == m }) {
			return nil, fmt.Errorf("replay move %q: illegal", uci)
		}
		pos.play(m)
	}
	return pos, nil
}

func (s state) seatFor(sd side) engine.SeatID {
	if sd == red {
		return s.RedSeat
	}
	return s.BlackSeat
}

func (s state) sideFor(seat engine.SeatID) (side, bool) {
	switch seat {
	case s.RedSeat:
		return red, true
	case s.BlackSeat:
		return black, true
	}
	return 0, false
}

func (s state) result(pos *position) *engine.GameResult {
	result := &engine.GameResult{Winners: []engine.SeatID{}}
	legal := legalMoves(pos)
	if len(legal) == 0 {
		// Checkmate and stalemate both lose the side to move under V1 rules.
		result.Finished = true
		result.Winners = []engine.SeatID{s.seatFor(pos.turn.opponent())}
		if kingAttacked(&pos.board, pos.turn) {
			result.Reason = "checkmate"
		} else {
			result.Reason = "stalemate"
		}
		return result
	}
	switch {
	case pos.repetitions() >= 3:
		result.Finished, result.Reason = true, "threefold_repetition"
	case pos.halfMove >= sixtyMoveDraw:
		result.Finished, result.Reason = true, "sixty_move_rule"
	}
	return result
}

func (s state) ActivePlayers() []engine.SeatID {
	pos, err := s.buildPosition()
	if err != nil || s.result(pos).Finished {
		return []engine.SeatID{}
	}
	return []engine.SeatID{s.seatFor(pos.turn)}
}

// play validates the move for seat and returns the accepted UCI string.
func (s state) play(seat engine.SeatID, action json.RawMessage) (string, error) {
	var act moveAction
	if err := json.Unmarshal(action, &act); err != nil || act.UCI == "" {
		return "", errors.New("action requires a uci move")
	}
	m, ok := parseUCI(act.UCI)
	if !ok {
		return "", errors.New("action requires a valid uci move")
	}
	pos, err := s.buildPosition()
	if err != nil {
		return "", err
	}
	sd, ok := s.sideFor(seat)
	if !ok || sd != pos.turn || s.result(pos).Finished {
		return "", errors.New("seat cannot move")
	}
	if !slices.ContainsFunc(legalMoves(pos), func(candidate move) bool { return candidate == m }) {
		return "", errors.New("illegal xiangqi move")
	}
	return m.String(), nil
}

func (rules) Validate(current engine.GameState, seat engine.SeatID, action json.RawMessage) error {
	_, err := current.(state).play(seat, action)
	return err
}

func (rules) Apply(current engine.GameState, seat engine.SeatID, action json.RawMessage) (engine.GameState, json.RawMessage, error) {
	s := current.(state)
	uci, err := s.play(seat, action)
	if err != nil {
		return nil, nil, err
	}
	s.Moves = append(slices.Clone(s.Moves), uci)
	event, err := json.Marshal(map[string]string{"type": "move", "uci": uci})
	return s, event, err
}

func (rules) MarshalState(current engine.GameState) (json.RawMessage, error) {
	return json.Marshal(current.(state))
}

func (rules) UnmarshalState(data json.RawMessage) (engine.GameState, error) {
	s := state{Moves: []string{}}
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	if !validSeats(s.RedSeat, s.BlackSeat) {
		return nil, errors.New("invalid xiangqi snapshot seats")
	}
	if _, err := s.buildPosition(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s state) viewData() (view, error) {
	pos, err := s.buildPosition()
	if err != nil {
		return view{}, err
	}
	v := view{
		FEN:           pos.fen(),
		Turn:          s.seatFor(pos.turn),
		RedSeat:       s.RedSeat,
		BlackSeat:     s.BlackSeat,
		InCheck:       kingAttacked(&pos.board, pos.turn),
		Moves:         s.Moves,
		HalfMoveClock: pos.halfMove,
	}
	if v.Moves == nil {
		v.Moves = []string{}
	}
	if len(s.Moves) > 0 {
		v.LastMove = s.Moves[len(s.Moves)-1]
	}
	v.Board = make([][]string, boardRows)
	for row := 0; row < boardRows; row++ {
		v.Board[row] = make([]string, boardCols)
		for col := 0; col < boardCols; col++ {
			if p := pos.board[row][col]; p != 0 {
				v.Board[row][col] = string(p)
			}
		}
	}
	return v, nil
}

// Project returns the public view. Row 0 is the red baseline and row 9 the
// black baseline, matching the a0-i9 coordinate system.
func (rules) Project(current engine.GameState, _ engine.SeatID) (json.RawMessage, error) {
	v, err := current.(state).viewData()
	if err != nil {
		return nil, err
	}
	return json.Marshal(v)
}

func (rules) ProjectEvent(event json.RawMessage, _ engine.SeatID) (json.RawMessage, error) {
	return event, nil
}

func (rules) LegalActions(current engine.GameState, seat engine.SeatID) (json.RawMessage, error) {
	s := current.(state)
	pos, err := s.buildPosition()
	if err != nil {
		return nil, err
	}
	legals := []string{}
	if sd, ok := s.sideFor(seat); ok && sd == pos.turn && !s.result(pos).Finished {
		for _, m := range legalMoves(pos) {
			legals = append(legals, m.String())
		}
	}
	return json.Marshal(legals)
}

func (rules) CheckResult(current engine.GameState) *engine.GameResult {
	s := current.(state)
	pos, err := s.buildPosition()
	if err != nil {
		return nil
	}
	return s.result(pos)
}
