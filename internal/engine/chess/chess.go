// Package chess implements standard chess with automatic threefold draws.
package chess

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/notnil/chess"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
)

type rules struct{}

// New returns a stateless chess engine.
func New() engine.GameEngine { return rules{} }

type state struct {
	Moves     []string      `json:"moves"`
	WhiteSeat engine.SeatID `json:"whiteSeat"`
	BlackSeat engine.SeatID `json:"blackSeat"`
}

type moveAction struct {
	UCI string `json:"uci"`
}

type view struct {
	FEN       string        `json:"fen"`
	Turn      engine.SeatID `json:"turn"`
	WhiteSeat engine.SeatID `json:"whiteSeat"`
	BlackSeat engine.SeatID `json:"blackSeat"`
	InCheck   bool          `json:"inCheck"`
	LastMove  string        `json:"lastMove"`
	Moves     []string      `json:"moves"`
}

func (rules) ID() string      { return "chess" }
func (rules) MinPlayers() int { return 2 }
func (rules) MaxPlayers() int { return 2 }

func (rules) Init(_ json.RawMessage, seats []engine.SeatID, _ []byte) (engine.GameState, error) {
	if len(seats) != 2 || !validSeats(seats[0], seats[1]) {
		return nil, errors.New("chess requires two distinct seats")
	}
	return state{Moves: []string{}, WhiteSeat: seats[0], BlackSeat: seats[1]}, nil
}

func validSeats(white, black engine.SeatID) bool {
	return white != "" && black != "" && white != black
}

func (s state) buildGame() (*chess.Game, error) {
	game := chess.NewGame(chess.UseNotation(chess.UCINotation{}))
	for _, move := range s.Moves {
		if err := game.MoveStr(move); err != nil {
			return nil, fmt.Errorf("replay chess move %q: %w", move, err)
		}
	}
	return game, nil
}

func (s state) turn(game *chess.Game) engine.SeatID {
	if game.Position().Turn() == chess.Black {
		return s.BlackSeat
	}
	return s.WhiteSeat
}

func (s state) ActivePlayers() []engine.SeatID {
	game, err := s.buildGame()
	if err != nil || s.result(game).Finished {
		return []engine.SeatID{}
	}
	return []engine.SeatID{s.turn(game)}
}

func (s state) play(seat engine.SeatID, action json.RawMessage) (string, error) {
	var move moveAction
	if err := json.Unmarshal(action, &move); err != nil || move.UCI == "" {
		return "", errors.New("action requires a UCI move")
	}
	game, err := s.buildGame()
	if err != nil {
		return "", err
	}
	if s.result(game).Finished || seat != s.turn(game) {
		return "", errors.New("seat cannot move")
	}
	if err = game.MoveStr(move.UCI); err != nil {
		return "", errors.New("illegal chess move")
	}
	moves := game.Moves()
	return (chess.UCINotation{}).Encode(nil, moves[len(moves)-1]), nil
}

func (rules) Validate(current engine.GameState, seat engine.SeatID, action json.RawMessage) error {
	_, err := current.(state).play(seat, action)
	return err
}

func (rules) Apply(current engine.GameState, seat engine.SeatID, action json.RawMessage) (engine.GameState, json.RawMessage, error) {
	s := current.(state)
	move, err := s.play(seat, action)
	if err != nil {
		return nil, nil, err
	}
	s.Moves = append(slices.Clone(s.Moves), move)
	event, err := json.Marshal(map[string]string{"type": "move", "uci": move})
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
	if !validSeats(s.WhiteSeat, s.BlackSeat) {
		return nil, errors.New("invalid chess snapshot seats")
	}
	if _, err := s.buildGame(); err != nil {
		return nil, err
	}
	return s, nil
}

func (rules) Project(current engine.GameState, _ engine.SeatID) (json.RawMessage, error) {
	s := current.(state)
	game, err := s.buildGame()
	if err != nil {
		return nil, err
	}
	v := view{FEN: game.FEN(), Turn: s.turn(game), WhiteSeat: s.WhiteSeat, BlackSeat: s.BlackSeat, Moves: s.Moves}
	moves := game.Moves()
	if len(moves) > 0 {
		v.LastMove = s.Moves[len(s.Moves)-1]
		v.InCheck = moves[len(moves)-1].HasTag(chess.Check)
	}
	return json.Marshal(v)
}

func (rules) ProjectEvent(event json.RawMessage, _ engine.SeatID) (json.RawMessage, error) {
	return event, nil
}

func (rules) LegalActions(current engine.GameState, seat engine.SeatID) (json.RawMessage, error) {
	s := current.(state)
	game, err := s.buildGame()
	if err != nil {
		return nil, err
	}
	moves := []string{}
	if seat == s.turn(game) && !s.result(game).Finished {
		notation := chess.UCINotation{}
		for _, move := range game.ValidMoves() {
			moves = append(moves, notation.Encode(game.Position(), move))
		}
	}
	return json.Marshal(moves)
}

func (rules) CheckResult(current engine.GameState) *engine.GameResult {
	s := current.(state)
	game, err := s.buildGame()
	if err != nil {
		return nil
	}
	return s.result(game)
}

func (s state) result(game *chess.Game) *engine.GameResult {
	result := &engine.GameResult{Winners: []engine.SeatID{}}
	switch game.Outcome() {
	case chess.WhiteWon:
		result.Winners = []engine.SeatID{s.WhiteSeat}
	case chess.BlackWon:
		result.Winners = []engine.SeatID{s.BlackSeat}
	case chess.NoOutcome:
		if threefold(game) {
			result.Finished, result.Reason = true, "threefold_repetition"
		}
		return result
	}
	result.Finished = true
	switch game.Method() {
	case chess.Checkmate:
		result.Reason = "checkmate"
	case chess.Stalemate:
		result.Reason = "stalemate"
	case chess.InsufficientMaterial:
		result.Reason = "insufficient_material"
	case chess.SeventyFiveMoveRule:
		result.Reason = "seventy_five_move_rule"
	case chess.FivefoldRepetition:
		result.Reason = "fivefold_repetition"
	}
	return result
}

func threefold(game *chess.Game) bool {
	if slices.Contains(game.EligibleDraws(), chess.ThreefoldRepetition) {
		return true
	}
	// The library compares the raw en passant target even if no legal
	// capture exists. Normalize that target before comparing positions.
	current := game.Position()
	board := current.Board().String()
	target := legalEnPassantTarget(current)
	count := 0
	for _, pos := range game.Positions() {
		if pos.Turn() == current.Turn() && pos.CastleRights() == current.CastleRights() &&
			pos.Board().String() == board && legalEnPassantTarget(pos) == target {
			count++
			if count == 3 {
				return true
			}
		}
	}
	return false
}

func legalEnPassantTarget(pos *chess.Position) chess.Square {
	target := pos.EnPassantSquare()
	if target != chess.NoSquare && slices.ContainsFunc(pos.ValidMoves(), func(move *chess.Move) bool {
		return move.HasTag(chess.EnPassant)
	}) {
		return target
	}
	return chess.NoSquare
}
