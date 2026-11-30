// Package guandan_ai implements a bounded heuristic using Guandan seat views.
package guandan_ai

import (
	"context"
	"encoding/json"
	"errors"
	"math/bits"
	"slices"
	"time"

	"github.com/nerdneilsfield/boardgame-hub/internal/bot"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine/guandan"
)

type player struct{}

// New returns a stateless Guandan bot.
func New() bot.Bot { return player{} }

func (player) Name() string { return "Guandan heuristic" }

type seatView struct {
	LevelRank  int                   `json:"levelRank"`
	Hand       []guandan.Card        `json:"hand"`
	Seats      []engine.SeatID       `json:"seats"`
	HandCounts map[engine.SeatID]int `json:"handCounts"`
	LastPlay   *struct {
		Seat    engine.SeatID   `json:"seat"`
		Pattern guandan.Pattern `json:"pattern"`
	} `json:"lastPlay"`
	Rules *struct {
		WildcardEnabled *bool `json:"wildcardEnabled"`
	} `json:"rules"`
}

func (v seatView) wildcardEnabled() bool {
	return v.Rules == nil || v.Rules.WildcardEnabled == nil || *v.Rules.WildcardEnabled
}

type legalHints struct {
	Phase         string `json:"phase"`
	MustLead      bool   `json:"mustLead"`
	CanPass       bool   `json:"canPass"`
	EligibleCards []int  `json:"eligibleCards"`
}

type action struct {
	Type  string `json:"type"`
	Cards []int  `json:"cards,omitempty"`
	Card  *int   `json:"card,omitempty"`
}

func (player) Decide(ctx context.Context, req bot.DecideRequest) (json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	fallback := bot.FallbackBot{}.Decide
	var hints legalHints
	if err := json.Unmarshal(req.LegalActions, &hints); err != nil {
		return nil, err
	}
	if hints.Phase == "tribute" {
		return fallback(ctx, req)
	}

	var view seatView
	if err := json.Unmarshal(req.View, &view); err != nil {
		return nil, err
	}
	// The tribute recipient temporarily holds 28 cards before returning one.
	if len(view.Hand) == 0 || len(view.Hand) > 28 || view.LevelRank < 2 || view.LevelRank > 14 {
		return nil, errors.New("invalid Guandan hand view")
	}
	budget, cancel := context.WithTimeout(ctx, 12*time.Millisecond)
	defer cancel()
	var pick action
	switch hints.Phase {
	case "return_tribute":
		d := decompose(budget, view.Hand, view.LevelRank, view.wildcardEnabled())
		pick = returnCard(budget, view, d, hints.EligibleCards)
	case "playing":
		if hints.MustLead || (hints.CanPass && view.LastPlay != nil) {
			pick = playCards(budget, req.SeatID, view, hints.CanPass)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if pick.Type == "" {
		return fallback(ctx, req)
	}
	return json.Marshal(pick)
}

func returnCard(ctx context.Context, view seatView, d decomposition, eligible []int) action {
	var chosen *int
	bestScore := 0
	for i, card := range view.Hand {
		if ctx.Err() != nil {
			break
		}
		if !slices.Contains(eligible, card.ID) {
			continue
		}
		turns, control := d.estimate(d.all &^ (1 << i))
		score := turns*25 - control + card.Rank
		if chosen == nil || score < bestScore || (score == bestScore && card.ID < *chosen) {
			id := card.ID
			chosen, bestScore = &id, score
		}
	}
	if chosen == nil {
		return action{}
	}
	return action{Type: "return_tribute", Card: chosen}
}

func playCards(ctx context.Context, seat engine.SeatID, view seatView, canPass bool) action {
	var prev guandan.Pattern
	var owner engine.SeatID
	if view.LastPlay != nil {
		prev, owner = view.LastPlay.Pattern, view.LastPlay.Seat
	}
	wildcardEnabled := view.wildcardEnabled()
	if p, ok := guandan.EvalPatternWithOptions(view.Hand, view.LevelRank, wildcardEnabled); ok && guandan.CanBeat(prev, p) {
		return playAction(view.Hand, 1<<len(view.Hand)-1)
	}
	me := slices.Index(view.Seats, seat)
	friend := me >= 0 && len(view.Seats) == 4 && owner == view.Seats[(me+2)%4]
	left := view.HandCounts[owner]
	if canPass && friend && (strength(prev) >= 2 || left <= 3) {
		return action{Type: "pass"}
	}
	urgent := !friend && left > 0 && left <= 3

	d := decompose(ctx, view.Hand, view.LevelRank, wildcardEnabled)
	var best candidate
	bestScore := 0
	for _, p := range d.plays {
		if ctx.Err() != nil {
			break
		}
		if !guandan.CanBeat(prev, p.pattern) {
			continue
		}
		if canPass && p.pattern.BombTier > 0 && (friend || (!urgent && len(view.Hand) > 5)) {
			continue
		}
		turns, control := d.estimate(d.all &^ p.mask)
		score := turns*24 - control + p.pattern.MainRank - p.pattern.Length
		if p.pattern.BombTier > 0 {
			score += 18 + p.pattern.BombTier*3
		}
		if best.mask == 0 || score < bestScore || (score == bestScore && p.pattern.MainRank < best.pattern.MainRank) {
			best, bestScore = p, score
		}
	}
	if best.mask != 0 {
		return playAction(view.Hand, best.mask)
	}
	if canPass {
		return action{Type: "pass"}
	}
	return action{}
}

func playAction(hand []guandan.Card, mask uint32) action {
	ids := make([]int, 0, bits.OnesCount32(mask))
	for mask != 0 {
		ids = append(ids, hand[bits.TrailingZeros32(mask)].ID)
		mask &= mask - 1
	}
	slices.Sort(ids)
	return action{Type: "play", Cards: ids}
}
