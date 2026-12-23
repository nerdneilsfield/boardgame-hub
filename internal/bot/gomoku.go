package bot

import (
	"context"
	"encoding/json"
	"errors"
	"math/rand/v2"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine/gomoku"
)

// Gomoku scores all five-point windows through each possible move.
type Gomoku struct{}

// Name identifies the five-in-a-row player.
func (Gomoku) Name() string { return "Gomoku" }

// Decide prioritizes wins and blocks before positional scores.
func (Gomoku) Decide(ctx context.Context, req DecideRequest) (json.RawMessage, error) {
	var v gomoku.View
	if err := json.Unmarshal(req.View, &v); err != nil {
		return nil, err
	}
	var board [gomoku.Points]int
	for i, p := range v.Moves {
		if p < 0 || p >= len(board) {
			return nil, errors.New("invalid point")
		}
		board[p] = 1 + i%2
	}
	const n = gomoku.Size
	me := 1 + len(v.Moves)%2
	level := max(1, min(5, req.Level))
	best, score := -1, -1
	for p, c := range board {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if c != 0 {
			continue
		}
		x, y := p%n, p/n
		value := 100 - (x-7)*(x-7) - (y-7)*(y-7)
		if len(v.Moves) > 0 {
			value += rand.IntN([5]int{25000, 3000, 300, 30, 1}[level-1])
		}
		win, block := false, false
		for _, d := range [][2]int{{1, 0}, {0, 1}, {1, 1}, {1, -1}} {
			for start := -4; start <= 0; start++ {
				a, b := 0, 0
				for k := start; k < start+5; k++ {
					i, j := x+k*d[0], y+k*d[1]
					if i < 0 || i >= n || j < 0 || j >= n {
						a, b = 1, 1
						break
					}
					if board[j*n+i] == me {
						a++
					} else if board[j*n+i] != 0 {
						b++
					}
				}
				if b == 0 {
					value += [5]int{0, 10, 180, 4000, 0}[a]
					win = win || a == 4
				}
				if a == 0 {
					value += [5]int{0, 9, 160, 3500, 0}[b]
					block = block || b == 4
				}
			}
		}
		if win {
			value += 1000000
		} else if block {
			value += 500000
		}
		if value > score {
			score, best = value, p
		}
	}
	if best < 0 {
		return nil, errors.New("no legal move")
	}
	return json.Marshal(map[string]int{"point": best})
}
