// Package xiangqi_ai searches the projected Chinese chess board.
package xiangqi_ai

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/nerdneilsfield/boardgame-hub/internal/bot"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
)

type player struct{}

// New returns the built-in Chinese chess bot.
func New() bot.Bot { return player{} }

func (player) Name() string { return "象棋内置引擎" }

func (player) Decide(ctx context.Context, req bot.DecideRequest) (json.RawMessage, error) {
	depth := min(4, max(2, req.Level+1))
	hints, err := search(ctx, req, depth, 1)
	if err != nil {
		return nil, err
	}
	return hints.Lines[0].Action, nil
}

func (player) Analyze(ctx context.Context, req bot.DecideRequest, multiPV int) (bot.HintResult, error) {
	return search(ctx, req, 4, max(1, min(3, multiPV)))
}

const (
	files     = 9
	ranks     = 10
	mateScore = 32000
)

type side int

const (
	red side = iota
	black
)

func (s side) opponent() side { return 1 - s }

func (s side) forward() int {
	if s == red {
		return 1
	}
	return -1
}

func (s side) advance(rank int) int {
	if s == black {
		return ranks - 1 - rank
	}
	return rank
}

type square int

func index(file, rank int) square { return square(rank*files + file) }

func inBounds(file, rank int) bool { return file >= 0 && file < files && rank >= 0 && rank < ranks }

func (s square) name() string { return string([]byte{byte('a' + s%files), byte('0' + s/files)}) }

type move struct{ from, to square }

func (m move) uci() string { return m.from.name() + m.to.name() }

func parseMove(uci string) (move, bool) {
	if len(uci) != 4 || !inBounds(int(uci[0])-int('a'), int(uci[1])-int('0')) ||
		!inBounds(int(uci[2])-int('a'), int(uci[3])-int('0')) {
		return move{}, false
	}
	m := move{index(int(uci[0]-'a'), int(uci[1]-'0')), index(int(uci[2]-'a'), int(uci[3]-'0'))}
	return m, m.from != m.to
}

type position struct {
	cells [files * ranks]byte
	kings [2]square
}

func color(piece byte) side {
	if piece >= 'a' {
		return black
	}
	return red
}

func kind(piece byte) byte { return piece | 32 }

func readPosition(req bot.DecideRequest) (position, side, []move, error) {
	var view struct {
		Board     json.RawMessage `json:"board"`
		Turn      engine.SeatID   `json:"turn"`
		RedSeat   engine.SeatID   `json:"redSeat"`
		BlackSeat engine.SeatID   `json:"blackSeat"`
	}
	if err := json.Unmarshal(req.View, &view); err != nil {
		return position{}, red, nil, err
	}
	turn := red
	switch {
	case view.Turn != req.SeatID || view.Turn == "":
		return position{}, red, nil, errors.New("seat cannot move in this Xiangqi position")
	case view.Turn == view.BlackSeat:
		turn = black
	case view.Turn != view.RedSeat:
		return position{}, red, nil, errors.New("invalid Xiangqi turn")
	}
	var flat []string
	var grid [][]string
	if err := json.Unmarshal(view.Board, &grid); err == nil {
		for _, row := range grid {
			if len(row) != files {
				return position{}, red, nil, errors.New("invalid Xiangqi board row")
			}
			flat = append(flat, row...)
		}
	} else if err = json.Unmarshal(view.Board, &flat); err != nil {
		return position{}, red, nil, err
	}
	if len(flat) == ranks {
		var cells []string
		for _, row := range flat {
			if len(row) != files {
				return position{}, red, nil, errors.New("invalid Xiangqi board row")
			}
			for i := range len(row) {
				cells = append(cells, row[i:i+1])
			}
		}
		flat = cells
	}
	var pos position
	pos.kings = [2]square{-1, -1}
	if len(flat) != len(pos.cells) {
		return position{}, red, nil, errors.New("invalid Xiangqi board size")
	}
	for n, cell := range flat {
		if cell == "" || cell == "." {
			continue
		}
		if len(cell) != 1 || material(kind(cell[0])) == 0 {
			return position{}, red, nil, errors.New("invalid Xiangqi piece")
		}
		piece := cell[0]
		pos.cells[n] = piece
		if kind(piece) == 'k' {
			if pos.kings[color(piece)] >= 0 {
				return position{}, red, nil, errors.New("duplicate Xiangqi king")
			}
			pos.kings[color(piece)] = square(n)
		}
	}
	if pos.kings[red] < 0 || pos.kings[black] < 0 {
		return position{}, red, nil, errors.New("missing Xiangqi king")
	}
	var moves []string
	if err := json.Unmarshal(req.LegalActions, &moves); err != nil {
		return position{}, red, nil, err
	}
	legal := make([]move, 0, len(moves))
	for _, uci := range moves {
		m, ok := parseMove(uci)
		if !ok || pos.cells[m.from] == 0 || color(pos.cells[m.from]) != turn {
			return position{}, red, nil, errors.New("invalid legal Xiangqi move")
		}
		if !slices.Contains(legal, m) {
			legal = append(legal, m)
		}
	}
	if len(legal) == 0 {
		return position{}, red, nil, errors.New("no legal Xiangqi move")
	}
	return pos, turn, legal, nil
}

var (
	lines     = [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}}
	diagonals = [4][2]int{{1, 1}, {-1, 1}, {1, -1}, {-1, -1}}
	horses    = [8][2]int{{1, 2}, {-1, 2}, {1, -2}, {-1, -2}, {2, 1}, {-2, 1}, {2, -1}, {-2, -1}}
)

func palace(file, rank int, s side) bool {
	return file >= 3 && file <= 5 && s.advance(rank) <= 2
}

func horseLeg(file, rank, dx, dy int) square {
	return index(file+dx/2, rank+dy/2)
}

func (p *position) pseudo(dst []move, side side) []move {
	for i, piece := range p.cells {
		if piece == 0 || color(piece) != side {
			continue
		}
		from := square(i)
		file, rank := i%files, i/files
		add := func(x, y int) {
			if !inBounds(x, y) {
				return
			}
			to := index(x, y)
			if target := p.cells[to]; target == 0 || (kind(target) != 'k' && color(target) != side) {
				dst = append(dst, move{from, to})
			}
		}
		switch kind(piece) {
		case 'r', 'c':
			cannon := kind(piece) == 'c'
			for _, d := range lines {
				screen := false
				for x, y := file+d[0], rank+d[1]; inBounds(x, y); x, y = x+d[0], y+d[1] {
					to := index(x, y)
					target := p.cells[to]
					if target == 0 {
						if !screen {
							dst = append(dst, move{from, to})
						}
						continue
					}
					if cannon && !screen {
						screen = true
						continue
					}
					add(x, y)
					break
				}
			}
		case 'n':
			for _, d := range horses {
				x, y := file+d[0], rank+d[1]
				if inBounds(x, y) && p.cells[horseLeg(file, rank, d[0], d[1])] == 0 {
					add(x, y)
				}
			}
		case 'b':
			for _, d := range diagonals {
				x, y := file+2*d[0], rank+2*d[1]
				if inBounds(x, y) && side.advance(y) < 5 && p.cells[index(file+d[0], rank+d[1])] == 0 {
					add(x, y)
				}
			}
		case 'a', 'k':
			steps := lines
			if kind(piece) == 'a' {
				steps = diagonals
			}
			for _, d := range steps {
				x, y := file+d[0], rank+d[1]
				if inBounds(x, y) && palace(x, y, side) {
					add(x, y)
				}
			}
		case 'p':
			add(file, rank+side.forward())
			if side.advance(rank) >= 5 {
				add(file-1, rank)
				add(file+1, rank)
			}
		}
	}
	return dst
}

func (p *position) inCheck(s side) bool {
	king := p.kings[s]
	file, rank := int(king)%files, int(king)/files
	enemy := s.opponent()
	for _, d := range lines {
		screen := false
		for x, y := file+d[0], rank+d[1]; inBounds(x, y); x, y = x+d[0], y+d[1] {
			piece := p.cells[index(x, y)]
			if piece == 0 {
				continue
			}
			if color(piece) == enemy {
				k := kind(piece)
				if (screen && k == 'c') || (!screen && (k == 'r' || (k == 'k' && x == file))) {
					return true
				}
			}
			if screen {
				break
			}
			screen = true
		}
	}
	for _, d := range horses {
		x, y := file+d[0], rank+d[1]
		if inBounds(x, y) {
			piece := p.cells[index(x, y)]
			if kind(piece) == 'n' && color(piece) == enemy && p.cells[horseLeg(x, y, -d[0], -d[1])] == 0 {
				return true
			}
		}
	}
	for _, d := range [3][2]int{{0, -enemy.forward()}, {-1, 0}, {1, 0}} {
		x, y := file+d[0], rank+d[1]
		if inBounds(x, y) && (d[0] == 0 || enemy.advance(y) >= 5) {
			piece := p.cells[index(x, y)]
			if kind(piece) == 'p' && color(piece) == enemy {
				return true
			}
		}
	}
	// The opposing general, advisor and elephant cannot enter this palace.
	return false
}

func (p position) after(m move) position {
	piece := p.cells[m.from]
	p.cells[m.to], p.cells[m.from] = piece, 0
	if kind(piece) == 'k' {
		p.kings[color(piece)] = m.to
	}
	return p
}

func material(piece byte) int {
	switch piece {
	case 'r':
		return 900
	case 'c':
		return 450
	case 'n':
		return 400
	case 'a', 'b':
		return 200
	case 'p':
		return 100
	case 'k':
		return 20000
	}
	return 0
}

func abs(n int) int { return max(n, -n) }

func (p *position) evaluate(turn side) int {
	score := 0
	for i, piece := range p.cells {
		if piece == 0 {
			continue
		}
		s := color(piece)
		advance := s.advance(i / files)
		center := 4 - abs(i%files-4)
		value := material(kind(piece))
		switch kind(piece) {
		case 'c':
			value += 5*center + 2*min(advance, 9-advance)
		case 'n':
			value += 4*center + 6*min(advance, 9-advance)
		case 'r':
			value += 3*center + 3*min(advance, 9-advance)
		case 'p':
			value += 3 * advance
			if advance >= 5 {
				value += 100 + 4*center
			}
		}
		if s == turn {
			score += value
		} else {
			score -= value
		}
	}
	return score
}

func (p *position) captureOrder(m move) int {
	if p.cells[m.to] == 0 {
		return 0
	}
	return 32*material(kind(p.cells[m.to])) - material(kind(p.cells[m.from]))
}

func negamax(ctx context.Context, p position, turn side, depth, ply, alpha, beta int) (int, move) {
	if ctx.Err() != nil {
		return 0, move{}
	}
	var storage [96]move
	moves := p.pseudo(storage[:0], turn)
	if depth > 0 {
		slices.SortFunc(moves, func(a, b move) int { return cmp.Compare(p.captureOrder(b), p.captureOrder(a)) })
	}
	best, reply := -mateScore+ply, move{}
	for _, m := range moves {
		next := p.after(m)
		if next.inCheck(turn) {
			continue
		}
		if depth == 0 {
			return p.evaluate(turn), move{}
		}
		score, _ := negamax(ctx, next, turn.opponent(), depth-1, ply+1, -beta, -alpha)
		if ctx.Err() != nil {
			break
		}
		score = -score
		if score > best || reply == (move{}) {
			best, reply = score, m
		}
		alpha = max(alpha, score)
		if alpha >= beta {
			break
		}
	}
	return best, reply
}

type scoredMove struct {
	move, reply move
	score       int
	check       bool
}

func search(ctx context.Context, req bot.DecideRequest, maxDepth, limit int) (bot.HintResult, error) {
	if err := ctx.Err(); err != nil {
		return bot.HintResult{}, err
	}
	pos, turn, legal, err := readPosition(req)
	if err != nil {
		return bot.HintResult{}, err
	}
	ms := int64(500)
	if req.TimeLeftMs > 0 {
		ms = min(ms, max(1, req.TimeLeftMs/4))
	}
	budget, cancel := context.WithTimeout(ctx, time.Duration(ms)*time.Millisecond)
	defer cancel()
	ranked := make([]scoredMove, len(legal))
	next := make([]scoredMove, len(legal))
	for i, m := range legal {
		nextPos := pos.after(m)
		ranked[i] = scoredMove{move: m, score: nextPos.evaluate(turn), check: nextPos.inCheck(turn.opponent())}
	}
	depth := 0
	for d := 1; d <= maxDepth; d++ {
		for i, root := range ranked {
			score, reply := negamax(budget, pos.after(root.move), turn.opponent(), d-1, 1, -mateScore, mateScore)
			if budget.Err() != nil {
				break
			}
			next[i] = scoredMove{move: root.move, reply: reply, score: -score, check: root.check}
		}
		if budget.Err() != nil {
			break
		}
		depth = d
		slices.SortStableFunc(next, func(a, b scoredMove) int {
			if a.score == mateScore-1 && a.score == b.score && a.check != b.check {
				if a.check {
					return -1
				}
				return 1
			}
			return cmp.Compare(b.score, a.score)
		})
		ranked, next = next, ranked
	}
	if err := ctx.Err(); err != nil {
		return bot.HintResult{}, err
	}
	if depth == 0 {
		slices.SortStableFunc(ranked, func(a, b scoredMove) int { return cmp.Compare(b.score, a.score) })
	}
	result := bot.HintResult{Engine: player{}.Name(), Depth: depth, Lines: make([]bot.HintLine, 0, min(limit, len(ranked)))}
	for _, root := range ranked[:min(limit, len(ranked))] {
		result.Lines = append(result.Lines, root.hint(&pos, depth))
	}
	return result, nil
}

func (s scoredMove) hint(pos *position, depth int) bot.HintLine {
	uci := s.move.uci()
	line := bot.HintLine{
		UCI: uci, Action: json.RawMessage(`{"uci":"` + uci + `"}`), ScoreCP: &s.score,
		Label: s.move.from.name() + "→" + s.move.to.name(), PV: []string{uci},
	}
	if s.reply != (move{}) {
		line.Ponder = s.reply.uci()
		line.PV = append(line.PV, line.Ponder)
	}
	if s.score == mateScore-1 && !s.check {
		line.Reason = "一步困毙"
	} else if abs(s.score) >= mateScore-4 {
		mate := (mateScore - abs(s.score) + 1) / 2
		if s.score > 0 {
			line.Reason = fmt.Sprintf("%d步将杀", mate)
		} else {
			line.Reason = fmt.Sprintf("防%d步被杀", mate)
			mate = -mate
		}
		line.MateIn = &mate
	} else {
		line.Reason = fmt.Sprintf("%+.2f · d%d", float64(s.score)/100, depth)
		if target := pos.cells[s.move.to]; target != 0 {
			glyphs := map[byte]string{'r': "车", 'c': "炮", 'n': "马", 'a': "士", 'b': "象", 'p': "兵"}
			line.Reason = "吃" + glyphs[kind(target)] + " · " + line.Reason
		}
	}
	return line
}
