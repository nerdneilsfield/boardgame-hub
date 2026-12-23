package bot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine/duel"
)

// Duel searches both public boards using the same alpha-beta traversal.
type Duel struct{}

// Name identifies the shared search engine.
func (Duel) Name() string { return "Alpha-Beta" }

// Scores are always measured for the first seat, even after an automatic pass.
func evaluate(p *duel.Position) int {
	if p.End != "" {
		return p.Winner * (100000 - p.Ply)
	}
	score := 0
	if p.Kind == duel.Reversi {
		for i, c := range p.Board {
			x, y := min(i%8, 7-i%8), min(i/8, 7-i/8)
			weight := 1
			switch {
			case x+y == 0:
				weight = 140
			case x <= 1 && y <= 1 && p.Board[(i%8/4)*7+(i/32)*56] == 0:
				weight = -32
			case x*y == 0:
				weight = 12
			}
			score += c * weight
		}
		score += p.Side * len(p.Moves()) * 5
		return score
	}
	for i, c := range p.Board {
		if c == 0 {
			continue
		}
		side := 1
		if c < 0 {
			side = -1
		}
		target := 3
		if side < 0 {
			target = 59
		}
		distance := max(i%7-3, 3-i%7) + max(i/7-target/7, target/7-i/7)
		value := [9]int{0, 65, 42, 50, 60, 72, 110, 120, 130}[c*side]
		score += side * (value + (10-distance)*6)
	}
	return score
}

const infinity = 1000000

func search(ctx context.Context, p *duel.Position, depth, alpha, beta int) int {
	if depth == 0 || p.End != "" {
		return evaluate(p)
	}
	best := -p.Side * infinity
	for _, m := range p.Moves() {
		if ctx.Err() != nil {
			return 0
		}
		next := p.Play(m)
		value := search(ctx, &next, depth-1, alpha, beta)
		if p.Side > 0 {
			best = max(best, value)
			alpha = max(alpha, best)
		} else {
			best = min(best, value)
			beta = min(beta, best)
		}
		if alpha >= beta {
			break
		}
	}
	return best
}

type choice struct {
	move  duel.Move
	value int
}

// Analyze ranks legal moves at the last fully searched depth.
func (b Duel) Analyze(ctx context.Context, req DecideRequest, limit int) (HintResult, error) {
	var p duel.Position
	if err := json.Unmarshal(req.View, &p); err != nil {
		return HintResult{}, err
	}
	if p.Side != 1 && p.Side != -1 {
		return HintResult{}, errors.New("invalid side")
	}
	moves := p.Moves()
	if len(moves) == 0 {
		return HintResult{}, errors.New("no legal moves")
	}
	level := max(1, min(req.Level, 5))
	depth := level
	if p.Kind == duel.Jungle && level >= 3 {
		depth--
	}
	budget := 550 * time.Millisecond
	if req.TimeLeftMs > 0 {
		budget = min(budget, time.Duration(max(5, req.TimeLeftMs/20))*time.Millisecond)
	}
	timed, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	result := HintResult{Engine: b.Name()}
	var ranked []choice
	for d := 1; d <= depth; d++ {
		round := make([]choice, 0, len(moves))
		for _, m := range moves {
			if ctx.Err() != nil {
				return result, ctx.Err()
			}
			next := p.Play(m)
			value := p.Side * search(timed, &next, d-1, -infinity, infinity)
			if d > 1 && timed.Err() != nil {
				break
			}
			round = append(round, choice{m, value})
		}
		if len(round) != len(moves) {
			break
		}
		ranked = round
		result.Depth = d
	}
	slices.SortStableFunc(ranked, func(a, b choice) int { return b.value - a.value })
	for _, c := range ranked[:min(len(ranked), max(1, limit))] {
		action, err := json.Marshal(c.move)
		if err != nil {
			return result, err
		}
		reason := fmt.Sprintf("局面评分 %+d", c.value)
		if p.Kind == duel.Reversi {
			reason = fmt.Sprintf("翻转 %d 子 · %s", len(p.Play(c.move).Last.Flips), reason)
		}
		result.Lines = append(result.Lines, HintLine{Action: action, Reason: reason})
	}
	return result, nil
}

// Decide samples a narrower shortlist at higher levels.
func (b Duel) Decide(ctx context.Context, req DecideRequest) (json.RawMessage, error) {
	width := [5]int{5, 3, 2, 1, 1}[max(1, min(req.Level, 5))-1]
	result, err := b.Analyze(ctx, req, width)
	if err != nil {
		return nil, err
	}
	return result.Lines[rand.IntN(len(result.Lines))].Action, nil
}
