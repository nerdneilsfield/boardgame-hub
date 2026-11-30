// Package guandan_ai implements a bounded heuristic using Guandan seat views.
package guandan_ai

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/bits"
	"slices"
	"strconv"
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
	PlayHistory []struct {
		Seat  engine.SeatID  `json:"seat"`
		Cards []guandan.Card `json:"cards"`
	} `json:"playHistory"`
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

type scoredHint struct {
	action
	score  int
	label  string
	reason string
}

func (p player) Analyze(ctx context.Context, req bot.DecideRequest, multiPV int) (bot.HintResult, error) {
	var view seatView
	if err := json.Unmarshal(req.View, &view); err != nil {
		return bot.HintResult{}, err
	}
	var hints legalHints
	if err := json.Unmarshal(req.LegalActions, &hints); err != nil {
		return bot.HintResult{}, err
	}
	if len(view.Hand) == 0 || len(view.Hand) > 28 || view.LevelRank < 2 || view.LevelRank > 14 {
		return bot.HintResult{}, errors.New("invalid Guandan hand view")
	}
	if multiPV <= 0 {
		multiPV = 3
	}
	d := decompose(ctx, view.Hand, view.LevelRank, view.wildcardEnabled())
	var choices []scoredHint
	switch hints.Phase {
	case "tribute", "return_tribute":
		choices = exchangeHints(view, d, hints)
		multiPV = min(multiPV, 2)
	case "playing":
		choices = playingHints(ctx, req.SeatID, view, d, hints)
		multiPV = min(multiPV, 3)
	}
	if err := ctx.Err(); err != nil {
		return bot.HintResult{}, err
	}
	if len(choices) == 0 {
		return bot.HintResult{}, errors.New("no legal Guandan hint")
	}
	slices.SortStableFunc(choices, func(a, b scoredHint) int { return cmp.Compare(a.score, b.score) })
	count := min(multiPV, len(choices))
	result := bot.HintResult{Engine: p.Name(), Lines: make([]bot.HintLine, 0, count)}
	for _, choice := range choices[:count] {
		raw, err := json.Marshal(choice.action)
		if err != nil {
			return bot.HintResult{}, err
		}
		result.Lines = append(result.Lines, bot.HintLine{Action: raw, Label: choice.label, Reason: choice.reason})
	}
	return result, nil
}

func exchangeHints(view seatView, d decomposition, hints legalHints) []scoredHint {
	var choices []scoredHint
	for i, card := range view.Hand {
		if !slices.Contains(hints.EligibleCards, card.ID) {
			continue
		}
		turns, control := d.estimate(d.all &^ (1 << i))
		hint := scoredHint{
			action: action{Type: hints.Phase, Card: &card.ID},
			score:  turns*25 - control + card.Rank,
			label:  "还贡 " + rankName(card.Rank),
			reason: fmt.Sprintf("合规还贡 · 剩余约 %d 手", turns),
		}
		if hints.Phase == "tribute" {
			hint.label, hint.reason = "进贡 "+rankName(card.Rank), "按规则进贡最大可贡牌"
		}
		choices = append(choices, hint)
	}
	return choices
}

func playingHints(ctx context.Context, seat engine.SeatID, view seatView, d decomposition, hints legalHints) []scoredHint {
	var prev guandan.Pattern
	var owner engine.SeatID
	if !hints.MustLead {
		if !hints.CanPass || view.LastPlay == nil {
			return nil
		}
		prev, owner = view.LastPlay.Pattern, view.LastPlay.Seat
	}
	me := slices.Index(view.Seats, seat)
	friend := me >= 0 && len(view.Seats) == 4 && owner == view.Seats[(me+2)%4]
	left := view.HandCounts[owner]
	urgent := !friend && left > 0 && left <= 3
	unseen := view.unseenHighCards()
	var choices []scoredHint
	for _, choice := range d.plays {
		if ctx.Err() != nil {
			return nil
		}
		p := choice.pattern
		if !guandan.CanBeat(prev, p) {
			continue
		}
		turns, control := d.estimate(d.all &^ choice.mask)
		hint := scoredHint{
			action: playAction(view.Hand, choice.mask),
			score:  turns*24 - control + p.MainRank - p.Length,
			label:  patternLabel(p, view.LevelRank),
			reason: fmt.Sprintf("拆牌后约余 %d 手", turns),
		}
		if p.BombTier > 0 {
			hint.score += 18 + p.BombTier*3
			if hints.CanPass && !urgent {
				hint.score += 36
			}
		}
		if reason := unseen.controlReason(p); reason != "" {
			hint.score -= 10
			hint.reason += " · " + reason
		}
		if choice.mask == d.all {
			hint.score, hint.reason = -2000, "一手出完"
		}
		choices = append(choices, hint)
	}
	if hints.CanPass {
		turns, control := d.estimate(d.all)
		hint := scoredHint{action: action{Type: "pass"}, score: turns*24 - control + 6, label: "不出", reason: "保留手牌组合"}
		if friend && (strength(prev) >= 2 || left <= 3) {
			hint.score, hint.reason = -1000, "队友大牌控场，建议过牌省力"
		} else if urgent {
			hint.score += 40
		}
		choices = append(choices, hint)
	}
	return choices
}

type highCards struct{ big, small, level int }

func (v seatView) unseenHighCards() highCards {
	h := highCards{big: 2, small: 2, level: 8}
	var seen [108]bool
	count := func(cards []guandan.Card) {
		for _, c := range cards {
			if c.ID < 0 || c.ID >= len(seen) || seen[c.ID] {
				continue
			}
			seen[c.ID] = true
			switch c.Rank {
			case 16:
				h.big--
			case 15:
				h.small--
			case v.LevelRank:
				h.level--
			}
		}
	}
	count(v.Hand)
	for _, p := range v.PlayHistory {
		count(p.Cards)
	}
	return h
}

func (h highCards) controlReason(p guandan.Pattern) string {
	if p.Type != "single" && p.Type != "pair" {
		return ""
	}
	switch {
	case p.MainRank == 17:
		return "同牌型中点数最高"
	case p.MainRank >= 16 && h.big < p.Length:
		return "外场大王不足以压过此牌型"
	case p.MainRank == 15 && max(h.big, h.small) < p.Length:
		return "外场王不足以压过此级牌组合"
	case p.MainRank == 14 && max(h.big, h.small, h.level) < p.Length:
		return "外场王和级牌不足以压过此牌型"
	default:
		return ""
	}
}

func rankName(rank int) string {
	switch rank {
	case 1, 14:
		return "A"
	case 11:
		return "J"
	case 12:
		return "Q"
	case 13:
		return "K"
	case 15:
		return "小王"
	case 16:
		return "大王"
	}
	return strconv.Itoa(rank)
}

func patternLabel(p guandan.Pattern, level int) string {
	switch p.Type {
	case "straight":
		return "顺子 " + rankName(p.MainRank-4) + "-" + rankName(p.MainRank)
	case "straight_flush":
		return "同花顺 " + rankName(p.MainRank-4) + "-" + rankName(p.MainRank)
	case "tube":
		return "连对 " + rankName(p.MainRank-2) + "-" + rankName(p.MainRank)
	case "plate":
		return "钢板 " + rankName(p.MainRank-1) + "-" + rankName(p.MainRank)
	case "joker_bomb":
		return "四王炸"
	}
	rank := p.MainRank
	if rank == 15 {
		rank = level
	} else if rank > 15 {
		rank--
	}
	if p.Type == "bomb" {
		return fmt.Sprintf("%d炸 (%s)", p.Length, rankName(rank))
	}
	names := map[string]string{"single": "单张", "pair": "对子", "triple": "三张", "full_house": "三带二"}
	return names[p.Type] + " " + rankName(rank)
}
