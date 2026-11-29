package xiangqi

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const (
	boardCols = 9
	boardRows = 10

	// startFEN is the standard opening, matching Pikafish UCI positioning.
	startFEN = "rnbakabnr/9/1c5c1/p1p1p1p1p/9/9/P1P1P1P1P/1C5C1/9/RNBAKABNR w - - 0 1"

	// sixtyMoveDraw is the half-move count without a capture that ends the
	// game as a draw (60 full moves, 120 half moves).
	sixtyMoveDraw = 120
)

// side is the color of a piece. Red moves first and starts on row 0.
type side int

const (
	red side = iota
	black
)

func (s side) opponent() side { return 1 - s }

// forward is the row delta of a pawn moving forward for this side.
func (s side) forward() int {
	if s == red {
		return 1
	}
	return -1
}

// fenChar is the FEN side-to-move letter, matching Pikafish conventions.
func (s side) fenChar() byte {
	if s == red {
		return 'w'
	}
	return 'b'
}

func parseSide(b byte) (side, bool) {
	switch b {
	case 'w', 'r':
		return red, true
	case 'b':
		return black, true
	}
	return 0, false
}

// square is a board coordinate: row 0 is the red baseline (a0) and row 9 is
// the black baseline (i9); col 0 is file a.
type square struct {
	row, col int
}

func (sq square) String() string {
	return string([]byte{byte('a' + sq.col), byte('0' + sq.row)})
}

func parseSquare(text string) (square, bool) {
	if len(text) != 2 {
		return square{}, false
	}
	col, row := text[0], text[1]
	if col < 'a' || col > 'i' || row < '0' || row > '9' {
		return square{}, false
	}
	return square{row: int(row - '0'), col: int(col - 'a')}, true
}

func inBounds(sq square) bool {
	return sq.row >= 0 && sq.row < boardRows && sq.col >= 0 && sq.col < boardCols
}

// board stores FEN letters: uppercase red, lowercase black, zero empty.
type board [boardRows][boardCols]byte

func isPieceLetter(p byte) bool {
	switch p {
	case 'R', 'N', 'B', 'A', 'K', 'C', 'P', 'r', 'n', 'b', 'a', 'k', 'c', 'p':
		return true
	}
	return false
}

func sideOf(p byte) side {
	if p >= 'a' {
		return black
	}
	return red
}

func kindOf(p byte) byte {
	if p >= 'A' && p <= 'Z' {
		return p + ('a' - 'A')
	}
	return p
}

func canLand(b *board, to square, s side) bool {
	p := b[to.row][to.col]
	return p == 0 || sideOf(p) != s
}

// crossedRiver reports whether a piece on sq has crossed into enemy territory.
func crossedRiver(sq square, s side) bool {
	if s == red {
		return sq.row >= 5
	}
	return sq.row <= 4
}

func inPalace(sq square, s side) bool {
	if sq.col < 3 || sq.col > 5 {
		return false
	}
	if s == red {
		return sq.row <= 2
	}
	return sq.row >= 7
}

type move struct {
	from, to square
}

func (m move) String() string { return m.from.String() + m.to.String() }

// moveAction is the JSON payload a seat submits.
func parseUCI(uci string) (move, bool) {
	if len(uci) != 4 {
		return move{}, false
	}
	from, ok := parseSquare(uci[:2])
	if !ok {
		return move{}, false
	}
	to, ok := parseSquare(uci[2:])
	if !ok || from == to {
		return move{}, false
	}
	return move{from: from, to: to}, true
}

// setup is a parsed FEN position.
type setup struct {
	board      board
	turn       side
	halfMove   int
	moveNumber int
}

func parseFEN(fen string) (setup, error) {
	fields := strings.Fields(fen)
	if len(fields) < 2 {
		return setup{}, fmt.Errorf("fen %q: missing side to move", fen)
	}
	var b board
	ranks := strings.Split(fields[0], "/")
	if len(ranks) != boardRows {
		return setup{}, fmt.Errorf("fen %q: expected %d ranks, got %d", fen, boardRows, len(ranks))
	}
	for i, rank := range ranks {
		row := boardRows - 1 - i
		col := 0
		for j := 0; j < len(rank); j++ {
			ch := rank[j]
			if ch >= '1' && ch <= '9' {
				col += int(ch - '0')
				if col > boardCols {
					return setup{}, fmt.Errorf("fen %q: rank %d overflows", fen, i)
				}
				continue
			}
			if !isPieceLetter(ch) {
				return setup{}, fmt.Errorf("fen %q: invalid piece %q", fen, ch)
			}
			if col >= boardCols {
				return setup{}, fmt.Errorf("fen %q: rank %d overflows", fen, i)
			}
			b[row][col] = ch
			col++
		}
		if col != boardCols {
			return setup{}, fmt.Errorf("fen %q: rank %d has %d files", fen, i, col)
		}
	}
	var turn side
	if len(fields[1]) != 1 {
		return setup{}, fmt.Errorf("fen %q: invalid side %q", fen, fields[1])
	}
	var ok bool
	turn, ok = parseSide(fields[1][0])
	if !ok {
		return setup{}, fmt.Errorf("fen %q: invalid side %q", fen, fields[1])
	}
	halfMove, moveNumber := 0, 1
	if len(fields) >= 5 {
		n, err := strconv.Atoi(fields[4])
		if err != nil || n < 0 {
			return setup{}, fmt.Errorf("fen %q: invalid halfmove clock", fen)
		}
		halfMove = n
	}
	if len(fields) >= 6 {
		n, err := strconv.Atoi(fields[5])
		if err != nil || n < 1 {
			return setup{}, fmt.Errorf("fen %q: invalid move number", fen)
		}
		moveNumber = n
	}
	if err := checkKings(&b); err != nil {
		return setup{}, err
	}
	return setup{board: b, turn: turn, halfMove: halfMove, moveNumber: moveNumber}, nil
}

func checkKings(b *board) error {
	var count [2]int
	for r := 0; r < boardRows; r++ {
		for c := 0; c < boardCols; c++ {
			if p := b[r][c]; p != 0 && kindOf(p) == 'k' {
				count[sideOf(p)]++
			}
		}
	}
	if count[red] != 1 || count[black] != 1 {
		return errors.New("fen must contain exactly one king per side")
	}
	return nil
}

// position is a mutable board snapshot used inside one rules call.
type position struct {
	board     board
	turn      side
	halfMove  int
	startMove int
	ply       int
	keys      []string
}

func (p *position) placement() string {
	var sb strings.Builder
	for row := boardRows - 1; row >= 0; row-- {
		empty := 0
		for col := 0; col < boardCols; col++ {
			piece := p.board[row][col]
			if piece == 0 {
				empty++
				continue
			}
			if empty > 0 {
				sb.WriteString(strconv.Itoa(empty))
				empty = 0
			}
			sb.WriteByte(piece)
		}
		if empty > 0 {
			sb.WriteString(strconv.Itoa(empty))
		}
		if row > 0 {
			sb.WriteByte('/')
		}
	}
	return sb.String()
}

func (p *position) fen() string {
	var sb strings.Builder
	sb.WriteString(p.placement())
	sb.WriteByte(' ')
	sb.WriteByte(p.turn.fenChar())
	sb.WriteString(" - - ")
	sb.WriteString(strconv.Itoa(p.halfMove))
	sb.WriteByte(' ')
	sb.WriteString(strconv.Itoa(p.startMove + p.ply/2))
	return sb.String()
}

// key identifies a position for repetition counting: placement and turn.
func (p *position) key() string {
	return p.placement() + string(p.turn.fenChar())
}

func (p *position) repetitions() int {
	cur := p.key()
	count := 0
	for _, key := range p.keys {
		if key == cur {
			count++
		}
	}
	return count
}

// play applies m, updating the capture clock, turn, ply and repetition keys.
func (p *position) play(m move) {
	if p.board[m.to.row][m.to.col] != 0 {
		p.halfMove = 0
	} else {
		p.halfMove++
	}
	p.board.apply(m)
	p.turn = p.turn.opponent()
	p.ply++
	p.keys = append(p.keys, p.key())
}

func (b *board) apply(m move) {
	b[m.to.row][m.to.col] = b[m.from.row][m.from.col]
	b[m.from.row][m.from.col] = 0
}

var (
	orthoSteps    = [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}}
	horseSteps    = [8][2]int{{-2, -1}, {-2, 1}, {-1, -2}, {-1, 2}, {1, -2}, {1, 2}, {2, -1}, {2, 1}}
	elephantSteps = [4][2]int{{-2, -2}, {-2, 2}, {2, -2}, {2, 2}}
	advisorSteps  = [4][2]int{{-1, -1}, {-1, 1}, {1, -1}, {1, 1}}
)

// pseudoMoves lists moves ignoring whether they leave the own king in check.
func pseudoMoves(b *board, s side) []move {
	moves := make([]move, 0, 64)
	for r := 0; r < boardRows; r++ {
		for c := 0; c < boardCols; c++ {
			piece := b[r][c]
			if piece == 0 || sideOf(piece) != s {
				continue
			}
			from := square{row: r, col: c}
			switch kindOf(piece) {
			case 'r':
				moves = genRook(b, moves, from, s)
			case 'c':
				moves = genCannon(b, moves, from, s)
			case 'n':
				moves = genHorse(b, moves, from, s)
			case 'b':
				moves = genElephant(b, moves, from, s)
			case 'a':
				moves = genAdvisor(b, moves, from, s)
			case 'k':
				moves = genKing(b, moves, from, s)
			case 'p':
				moves = genPawn(b, moves, from, s)
			}
		}
	}
	return moves
}

func genRook(b *board, moves []move, from square, s side) []move {
	for _, d := range orthoSteps {
		for step := 1; ; step++ {
			to := square{row: from.row + d[0]*step, col: from.col + d[1]*step}
			if !inBounds(to) {
				break
			}
			target := b[to.row][to.col]
			if target == 0 {
				moves = append(moves, move{from: from, to: to})
				continue
			}
			if sideOf(target) != s {
				moves = append(moves, move{from: from, to: to})
			}
			break
		}
	}
	return moves
}

func genCannon(b *board, moves []move, from square, s side) []move {
	for _, d := range orthoSteps {
		screen := false
		for step := 1; ; step++ {
			to := square{row: from.row + d[0]*step, col: from.col + d[1]*step}
			if !inBounds(to) {
				break
			}
			target := b[to.row][to.col]
			if !screen {
				if target == 0 {
					moves = append(moves, move{from: from, to: to})
					continue
				}
				screen = true
				continue
			}
			if target != 0 {
				if sideOf(target) != s {
					moves = append(moves, move{from: from, to: to})
				}
				break
			}
		}
	}
	return moves
}

func genHorse(b *board, moves []move, from square, s side) []move {
	for _, d := range horseSteps {
		to := square{row: from.row + d[0], col: from.col + d[1]}
		if !inBounds(to) {
			continue
		}
		leg := from
		if d[0] == 2 || d[0] == -2 {
			leg.row += d[0] / 2
		} else {
			leg.col += d[1] / 2
		}
		if b[leg.row][leg.col] != 0 || !canLand(b, to, s) {
			continue
		}
		moves = append(moves, move{from: from, to: to})
	}
	return moves
}

func genElephant(b *board, moves []move, from square, s side) []move {
	for _, d := range elephantSteps {
		to := square{row: from.row + d[0], col: from.col + d[1]}
		if !inBounds(to) || crossedRiver(to, s) {
			continue
		}
		eye := square{row: from.row + d[0]/2, col: from.col + d[1]/2}
		if b[eye.row][eye.col] != 0 || !canLand(b, to, s) {
			continue
		}
		moves = append(moves, move{from: from, to: to})
	}
	return moves
}

func genAdvisor(b *board, moves []move, from square, s side) []move {
	for _, d := range advisorSteps {
		to := square{row: from.row + d[0], col: from.col + d[1]}
		if !inBounds(to) || !inPalace(to, s) || !canLand(b, to, s) {
			continue
		}
		moves = append(moves, move{from: from, to: to})
	}
	return moves
}

func genKing(b *board, moves []move, from square, s side) []move {
	for _, d := range orthoSteps {
		to := square{row: from.row + d[0], col: from.col + d[1]}
		if !inBounds(to) || !inPalace(to, s) || !canLand(b, to, s) {
			continue
		}
		moves = append(moves, move{from: from, to: to})
	}
	return moves
}

func genPawn(b *board, moves []move, from square, s side) []move {
	to := square{row: from.row + s.forward(), col: from.col}
	if inBounds(to) && canLand(b, to, s) {
		moves = append(moves, move{from: from, to: to})
	}
	if !crossedRiver(from, s) {
		return moves
	}
	for _, dc := range []int{-1, 1} {
		to := square{row: from.row, col: from.col + dc}
		if inBounds(to) && canLand(b, to, s) {
			moves = append(moves, move{from: from, to: to})
		}
	}
	return moves
}

func findKing(b *board, s side) (square, bool) {
	for r := 0; r < boardRows; r++ {
		for c := 0; c < boardCols; c++ {
			if p := b[r][c]; p != 0 && sideOf(p) == s && kindOf(p) == 'k' {
				return square{row: r, col: c}, true
			}
		}
	}
	return square{}, false
}

// attacked reports whether a piece of by attacks sq. Straight lines treat
// the enemy king like a rook, which encodes the flying-general rule.
func attacked(b *board, sq square, by side) bool {
	for _, d := range orthoSteps {
		crossed := false
		for step := 1; ; step++ {
			cur := square{row: sq.row + d[0]*step, col: sq.col + d[1]*step}
			if !inBounds(cur) {
				break
			}
			piece := b[cur.row][cur.col]
			if piece == 0 {
				continue
			}
			if sideOf(piece) == by {
				kind := kindOf(piece)
				if crossed {
					if kind == 'c' {
						return true
					}
				} else if kind == 'r' || kind == 'k' {
					return true
				}
			}
			if crossed {
				break
			}
			crossed = true
		}
	}
	for _, d := range horseSteps {
		horse := square{row: sq.row + d[0], col: sq.col + d[1]}
		if !inBounds(horse) {
			continue
		}
		piece := b[horse.row][horse.col]
		if piece == 0 || sideOf(piece) != by || kindOf(piece) != 'n' {
			continue
		}
		vr, vc := sq.row-horse.row, sq.col-horse.col
		leg := horse
		if vr == 2 || vr == -2 {
			leg.row += vr / 2
		} else {
			leg.col += vc / 2
		}
		if b[leg.row][leg.col] == 0 {
			return true
		}
	}
	pawnFrom := square{row: sq.row - by.forward(), col: sq.col}
	if inBounds(pawnFrom) {
		piece := b[pawnFrom.row][pawnFrom.col]
		if piece != 0 && sideOf(piece) == by && kindOf(piece) == 'p' {
			return true
		}
	}
	for _, dc := range []int{-1, 1} {
		from := square{row: sq.row, col: sq.col + dc}
		if !inBounds(from) {
			continue
		}
		piece := b[from.row][from.col]
		if piece != 0 && sideOf(piece) == by && kindOf(piece) == 'p' && crossedRiver(from, by) {
			return true
		}
	}
	return false
}

func kingAttacked(b *board, s side) bool {
	king, ok := findKing(b, s)
	if !ok {
		return false
	}
	return attacked(b, king, s.opponent())
}

// legalMoves filters pseudo-legal moves by own king safety, including the
// flying-general rule.
func legalMoves(p *position) []move {
	pseudo := pseudoMoves(&p.board, p.turn)
	legal := make([]move, 0, len(pseudo))
	for _, m := range pseudo {
		next := p.board
		next.apply(m)
		if !kingAttacked(&next, p.turn) {
			legal = append(legal, m)
		}
	}
	return legal
}
