package bot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine/guandan"
)

// FallbackBot selects a cheap legal action from the seat's projected data.
type FallbackBot struct{}

// Name identifies the built-in fallback.
func (FallbackBot) Name() string { return "built-in fallback" }

// Decide selects the first legal chess move or a phase-appropriate Guandan action.
func (FallbackBot) Decide(ctx context.Context, req DecideRequest) (json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	switch req.GameID {
	case "chess", "xiangqi":
		var moves []string
		if err := json.Unmarshal(req.LegalActions, &moves); err != nil {
			return nil, err
		}
		if len(moves) == 0 {
			return nil, errors.New("no legal move")
		}
		return json.Marshal(struct {
			UCI string `json:"uci"`
		}{moves[0]})
	case "guandan":
		return fallbackGuandan(req)
	default:
		return nil, fmt.Errorf("no fallback for %q", req.GameID)
	}
}

func fallbackGuandan(req DecideRequest) (json.RawMessage, error) {
	var hints struct {
		Phase         string `json:"phase"`
		MustLead      bool   `json:"mustLead"`
		CanPass       bool   `json:"canPass"`
		EligibleCards []int  `json:"eligibleCards"`
	}
	if err := json.Unmarshal(req.LegalActions, &hints); err != nil {
		return nil, err
	}
	if hints.Phase == "playing" && hints.CanPass {
		return json.RawMessage(`{"type":"pass"}`), nil
	}
	var view struct {
		LevelRank int            `json:"levelRank"`
		Hand      []guandan.Card `json:"hand"`
	}
	if err := json.Unmarshal(req.View, &view); err != nil {
		return nil, err
	}

	var best guandan.Card
	picked := false
	for _, card := range view.Hand {
		switch hints.Phase {
		case "playing":
			if !hints.MustLead {
				continue
			}
		case "tribute", "return_tribute":
			if !slices.Contains(hints.EligibleCards, card.ID) {
				continue
			}
		default:
			continue
		}
		rank, bestRank := guandanStrength(card.Rank, view.LevelRank), guandanStrength(best.Rank, view.LevelRank)
		better := rank < bestRank
		if hints.Phase == "tribute" {
			better = rank > bestRank
		}
		if !picked || better || (rank == bestRank && card.ID < best.ID) {
			best, picked = card, true
		}
	}
	if !picked {
		return nil, errors.New("no legal Guandan fallback")
	}
	if hints.Phase == "playing" {
		return json.Marshal(struct {
			Type  string `json:"type"`
			Cards []int  `json:"cards"`
		}{"play", []int{best.ID}})
	}
	return json.Marshal(struct {
		Type string `json:"type"`
		Card int    `json:"card"`
	}{hints.Phase, best.ID})
}

func guandanStrength(rank, level int) int {
	switch {
	case rank >= 15:
		return rank + 1
	case rank == level:
		return 15
	default:
		return rank
	}
}
