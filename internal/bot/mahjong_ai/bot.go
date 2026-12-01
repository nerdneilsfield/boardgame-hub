package mahjong_ai

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"

	"github.com/nerdneilsfield/boardgame-hub/internal/bot"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine/mahjong"
)

// Bot implements bot.Bot and bot.HintAnalyzer for all Mahjong variants.
type Bot struct{}

// New returns a stateless multi-ruleset Mahjong AI.
func New() Bot { return Bot{} }

// Name identifies the built-in pure-Go Mahjong AI engine.
func (Bot) Name() string { return "mahjong-ai" }

// Decide chooses one legal Mahjong action using only req.View and req.LegalActions.
func (b Bot) Decide(ctx context.Context, req bot.DecideRequest) (json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	prof := profileFor(req.Level)
	cands, err := rankCandidates(req, prof)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(cands) == 0 {
		return nil, errors.New("mahjong_ai: no legal action available")
	}
	// Derive a deterministic sampling seed solely from the public request payload.
	h := sha256.Sum256(append(append([]byte(req.SeatID), req.View...), req.LegalActions...))
	seed := binary.LittleEndian.Uint64(h[:8])
	chosen := softmaxPick(cands, prof.temp, prof.topSample, seed)
	return json.Marshal(chosen.action)
}

// Analyze returns the top multiPV (up to 3) full-strength (L5) tactical recommendations.
func (b Bot) Analyze(ctx context.Context, req bot.DecideRequest, multiPV int) (bot.HintResult, error) {
	if err := ctx.Err(); err != nil {
		return bot.HintResult{}, err
	}
	if multiPV <= 0 {
		multiPV = 3
	}
	cands, err := rankCandidates(req, profileFor(5))
	if err != nil {
		return bot.HintResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return bot.HintResult{}, err
	}
	if len(cands) == 0 {
		return bot.HintResult{}, errors.New("mahjong_ai: no legal action available")
	}
	limit := min(3, multiPV, len(cands))
	lines := make([]bot.HintLine, 0, limit)
	for i := range limit {
		raw, err := json.Marshal(cands[i].action)
		if err != nil {
			return bot.HintResult{}, err
		}
		lines = append(lines, bot.HintLine{
			Action: raw,
			Label:  cands[i].label,
			Reason: cands[i].reason,
		})
	}
	return bot.HintResult{
		Engine: b.Name(),
		Depth:  2,
		Lines:  lines,
	}, nil
}

func rankCandidates(req bot.DecideRequest, prof profile) ([]scoredCandidate, error) {
	var view mahjong.PlayerView
	if err := json.Unmarshal(req.View, &view); err != nil {
		return nil, err
	}
	var hints mahjong.ActionHints
	if err := json.Unmarshal(req.LegalActions, &hints); err != nil {
		return nil, err
	}

	switch hints.Phase {
	case mahjong.PhaseHandResult:
		if hints.CanNextHand {
			return []scoredCandidate{{
				action: mahjong.Action{Type: "next_hand"},
				score:  1,
				label:  "下一局",
				reason: "本局已结算，进入下一局",
			}}, nil
		}
		return nil, nil

	case mahjong.PhaseSwapThree:
		ec := newEvalContext(view, req.SeatID, prof)
		return ec.evaluateSwapThree(hints), nil

	case mahjong.PhaseChooseVoid:
		ec := newEvalContext(view, req.SeatID, prof)
		return ec.evaluateChooseVoid(hints), nil

	case mahjong.PhasePlaying:
		if hints.CanTsumo {
			return []scoredCandidate{{
				action: mahjong.Action{Type: "tsumo"},
				score:  1000,
				label:  "自摸和牌",
				reason: "当前已满足和牌条件，立即自摸得分",
			}}, nil
		}
		ec := newEvalContext(view, req.SeatID, prof)
		return ec.evaluateDiscards(hints), nil

	case mahjong.PhaseClaim:
		ec := newEvalContext(view, req.SeatID, prof)
		return ec.evaluateClaims(hints), nil

	default:
		return nil, nil
	}
}
