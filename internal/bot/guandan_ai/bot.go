// Package guandan_ai implements a bounded heuristic using Guandan seat views.
package guandan_ai

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/bits"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nerdneilsfield/boardgame-hub/internal/bot"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine/guandan"
)

type player struct{}

// New returns a stateless Guandan bot.
func New() bot.Bot { return player{} }

func (player) Name() string { return "Guandan heuristic" }

// botTier is one calibrated difficulty rung. Every field is a dial the tuning
// table sets, so difficulty is data rather than scattered conditionals.
type botTier struct {
	level     int
	label     string
	budgetMs  int64
	dynamic   bool
	wildcards bool
	courtesy  bool
	rollout   bool
	tuning    rolloutTuning
	noise     float64
	sampleTop int
}

// tiers is the calibration table for Levels 1..5.
var tiers = [6]botTier{
	{},
	{
		level: 1, label: "入门", budgetMs: 12,
		courtesy: false, noise: 0.55, sampleTop: 4,
	},
	{
		level: 2, label: "简单", budgetMs: 15,
		courtesy: true, noise: 0.25, sampleTop: 2,
	},
	{
		level: 3, label: "普通", budgetMs: 25,
		dynamic: true, wildcards: true, courtesy: true,
	},
	{
		level: 4, label: "困难", budgetMs: 50,
		dynamic: true, wildcards: true, courtesy: true, rollout: true,
		tuning: rolloutTuning{worlds: 14, budgetMs: 50, maxCandidates: 6},
	},
	{
		level: 5, label: "大师", budgetMs: 100,
		dynamic: true, wildcards: true, courtesy: true, rollout: true,
		tuning: rolloutTuning{worlds: 36, budgetMs: 95, maxCandidates: 8},
	},
}

// tierFor normalises a requested level onto the calibration table. A zero or
// missing level means the normal difficulty, and anything above five clamps to
// the hardest rung.
func tierFor(level int) botTier {
	switch {
	case level <= 0:
		return tiers[3]
	case level >= 5:
		return tiers[5]
	default:
		return tiers[level]
	}
}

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
	FinishOrder []engine.SeatID `json:"finishOrder"`
	TributeInfo *struct {
		OpeningSeat engine.SeatID `json:"openingSeat"`
		Exchanges   []struct {
			FromSeat   engine.SeatID `json:"fromSeat"`
			ToSeat     engine.SeatID `json:"toSeat"`
			Tribute    *guandan.Card `json:"tribute"`
			ReturnCard *guandan.Card `json:"returnCard"`
		} `json:"exchanges"`
	} `json:"tributeInfo"`
	Rules *struct {
		WildcardEnabled *bool `json:"wildcardEnabled"`
	} `json:"rules"`
}

func (v seatView) wildcardEnabled() bool {
	return v.Rules == nil || v.Rules.WildcardEnabled == nil || *v.Rules.WildcardEnabled
}

// public reconstructs the strictly public projection the sampler works from.
func (v seatView) public() publicView {
	p := publicView{
		LevelRank:   v.LevelRank,
		Seats:       v.Seats,
		Hand:        v.Hand,
		HandCounts:  make(map[string]int, len(v.HandCounts)),
		FinishOrder: v.FinishOrder,
	}
	for seat, count := range v.HandCounts {
		p.HandCounts[string(seat)] = count
	}
	for _, play := range v.PlayHistory {
		p.PlayHistory = append(p.PlayHistory, publicPlay{Seat: play.Seat, Cards: play.Cards})
	}
	if v.LastPlay != nil {
		pattern := v.LastPlay.Pattern
		p.LastPlay = &publicPlay{Seat: v.LastPlay.Seat, Pattern: &pattern}
	}
	if v.TributeInfo != nil {
		t := &publicTribute{OpeningSeat: v.TributeInfo.OpeningSeat}
		for _, x := range v.TributeInfo.Exchanges {
			t.Exchanges = append(t.Exchanges, publicExchange{
				FromSeat: x.FromSeat, ToSeat: x.ToSeat, Tribute: x.Tribute, ReturnCard: x.ReturnCard,
			})
		}
		p.TributeInfo = t
	}
	if v.Rules != nil {
		p.Rules = &struct {
			WildcardEnabled *bool `json:"wildcardEnabled"`
		}{WildcardEnabled: v.Rules.WildcardEnabled}
	}
	return p
}

// playedLists returns the public play history as a slice of card slices.
func (v seatView) playedLists() [][]guandan.Card {
	out := make([][]guandan.Card, 0, len(v.PlayHistory))
	for _, play := range v.PlayHistory {
		out = append(out, play.Cards)
	}
	return out
}

type legalHints struct {
	Phase         string `json:"phase"`
	MustLead      bool   `json:"mustLead"`
	CanPass       bool   `json:"canPass"`
	EligibleCards []int  `json:"eligibleCards"`
}

// scoredCandidate is one legal play with its heuristic score and the reasons
// behind it, ready for ranking or explanation.
type scoredCandidate struct {
	candidate
	score     int
	reasons   []string
	extraCard *int
}

type action struct {
	Type  string `json:"type"`
	Cards []int  `json:"cards,omitempty"`
	Card  *int   `json:"card,omitempty"`
}

// seatRequest is a parsed DecideRequest ready for tiered evaluation.
type seatRequest struct {
	seat   engine.SeatID
	view   seatView
	hints  legalHints
	tier   botTier
	rng    *rand.Rand
	played [][]guandan.Card
}

func newSeatRequest(req bot.DecideRequest, level int) (seatRequest, error) {
	return newSeatRequestWithTier(req, tierFor(level))
}

// newSeatRequestWithTier parses a request against an explicit tier, which lets
// tests compare individual dials head to head.
func newSeatRequestWithTier(req bot.DecideRequest, tier botTier) (seatRequest, error) {
	var hints legalHints
	if err := json.Unmarshal(req.LegalActions, &hints); err != nil {
		return seatRequest{}, err
	}
	var view seatView
	if err := json.Unmarshal(req.View, &view); err != nil {
		return seatRequest{}, err
	}
	if len(view.Hand) == 0 || len(view.Hand) > 28 || view.LevelRank < 2 || view.LevelRank > 14 {
		return seatRequest{}, errors.New("invalid Guandan hand view")
	}
	return seatRequest{
		seat:   req.SeatID,
		view:   view,
		hints:  hints,
		tier:   tier,
		rng:    rand.New(rand.NewPCG(seedFrom(req.SeatID, view.Hand, uint64(view.LevelRank)), uint64(len(view.PlayHistory)+1))),
		played: view.playedLists(),
	}, nil
}

func (r seatRequest) evaluator(ctx context.Context) evaluator {
	return newEvaluator(ctx, r.view.Hand, r.view.LevelRank, r.view.wildcardEnabled(), r.tier, r.played...)
}

func (p player) Decide(ctx context.Context, req bot.DecideRequest) (json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	sr, err := newSeatRequest(req, req.Level)
	if err != nil {
		return nil, err
	}
	budget, cancel := context.WithTimeout(ctx, time.Duration(sr.tier.budgetMs)*time.Millisecond)
	defer cancel()

	var pick action
	switch sr.hints.Phase {
	case "tribute":
		return bot.FallbackBot{}.Decide(ctx, req)
	case "return_tribute":
		e := sr.evaluator(budget)
		pick = sr.chooseReturn(e)
	case "playing":
		if sr.hints.MustLead || (sr.hints.CanPass && sr.view.LastPlay != nil) {
			pick = sr.choosePlay(budget)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if pick.Type == "" {
		return bot.FallbackBot{}.Decide(ctx, req)
	}
	return json.Marshal(pick)
}

// chooseReturn picks the weakest card worth returning, judged by how much the
// remaining hand improves.
func (r seatRequest) chooseReturn(e evaluator) action {
	type pick struct {
		index int
		score int
	}
	var best *pick
	bestScore := 0
	for i, card := range r.view.Hand {
		if !slices.Contains(r.hints.EligibleCards, card.ID) {
			continue
		}
		turns, control := e.d.estimate(e.d.all &^ (1 << i))
		score := turns*25 - control + card.Rank
		if r.tier.dynamic {
			if r.view.wildcardEnabled() && card.Suit == "H" && card.Rank == r.view.LevelRank {
				// Never give a wildcard away while an ordinary card exists.
				score += 60
			}
			if turns <= 2 {
				// Returning a card that leaves a nearly finished hand is fine.
				score -= 12
			}
		}
		if best == nil || score < bestScore || (score == bestScore && card.ID < r.view.Hand[best.index].ID) {
			best, bestScore = &pick{i, score}, score
		}
	}
	if best == nil {
		return action{}
	}
	id := r.view.Hand[best.index].ID
	return action{Type: "return_tribute", Card: &id}
}

// choosePlay scores every legal play and returns the tier's selected action.
func (r seatRequest) choosePlay(deadline context.Context) action {
	e := r.evaluator(deadline)
	var prev guandan.Pattern
	var owner engine.SeatID
	if !r.hints.MustLead {
		if !r.hints.CanPass || r.view.LastPlay == nil {
			return action{}
		}
		prev, owner = r.view.LastPlay.Pattern, r.view.LastPlay.Seat
	}

	// Finishing the hand immediately always beats any heuristic.
	if p, ok := guandan.EvalPatternWithOptions(r.view.Hand, r.view.LevelRank, r.view.wildcardEnabled()); ok && guandan.CanBeat(prev, p) {
		return playAction(r.view.Hand, e.d.all)
	}

	me := slices.Index(r.view.Seats, r.seat)
	friend := r.tier.courtesy && me >= 0 && len(r.view.Seats) == 4 && owner == r.view.Seats[(me+2)%4]
	left := r.view.HandCounts[owner]
	if r.hints.CanPass && friend && (strength(prev) >= 2 || left <= 3) {
		return action{Type: "pass"}
	}
	urgent := !friend && left > 0 && left <= 3

	var options []scoredCandidate
	for _, c := range e.d.plays {
		if !guandan.CanBeat(prev, c.pattern) {
			continue
		}
		if r.hints.CanPass && c.pattern.BombTier > 0 && !urgent && (friend || len(r.view.Hand) > 5) {
			// Keep bombs in reserve unless they are needed right now. They stay
			// out of the shortlist at every tier: a bomb is a reserve, not a
			// normal answer, and burning it early measurably loses games.
			continue
		}
		score, reasons := e.score(c)
		options = append(options, scoredCandidate{candidate: c, score: score, reasons: reasons})
	}
	slices.SortStableFunc(options, func(a, b scoredCandidate) int { return cmp.Compare(a.score, b.score) })

	if r.hints.CanPass {
		turns, control := e.d.estimate(e.d.all)
		passScore := turns*24 - control + 6
		if friend && r.tier.courtesy && (strength(prev) >= 2 || left <= 3) {
			passScore = -2000
		} else if urgent {
			passScore += 40
		}
		options = append(options, scoredCandidate{candidate: candidate{}, score: passScore})
	}
	if len(options) == 0 {
		if r.hints.CanPass {
			return action{Type: "pass"}
		}
		return action{}
	}

	// The endgame rollout replaces heuristic ordering when it is affordable.
	if r.tier.rollout && shouldRollout(r.tier, r.view.public()) {
		if chosen, ok := r.rolloutChoice(deadline, options); ok {
			return chosen
		}
	}

	if r.tier.sampleTop > 1 && len(options) > 1 {
		// Weak tiers deliberately pick among the top few to stay beatable.
		top := min(r.tier.sampleTop, len(options))
		selected := 0
		for i := 1; i < top; i++ {
			if r.rng.Float64() < r.tier.noise*float64(top-i)/float64(top) {
				selected = i
			}
		}
		return r.actionFor(options[selected].candidate)
	}
	return r.actionFor(options[0].candidate)
}

// rolloutChoice runs the 2v2 endgame search and reports whether it produced a
// confident answer.
func (r seatRequest) rolloutChoice(ctx context.Context, options []scoredCandidate) (action, bool) {
	limit := min(r.tier.tuning.maxCandidates, len(options))
	if limit == 0 {
		return action{}, false
	}
	hero := slices.Index(r.view.Seats, r.seat)
	cands := make([]candidate, 0, limit)
	// Heuristic score is a small tie-break so two equal-rollout plays stay steady.
	bonus := make(map[uint32]float64, limit)
	for _, o := range options[:limit] {
		if o.mask == 0 {
			continue
		}
		cands = append(cands, o.candidate)
		bonus[o.mask] = -float64(o.score) / 2000
	}
	if len(cands) == 0 {
		return action{}, false
	}
	results := evaluateWorlds(ctx, r.rng, r.view.public(), hero, cands, r.tier.tuning)
	for _, res := range results {
		if res.worlds*4 < min(r.tier.tuning.worlds, 4) {
			return action{}, false
		}
	}
	bestIndex, bestScore := 0, results[0].meanScore
	for i := 1; i < len(results); i++ {
		if score := results[i].meanScore + bonus[results[i].mask]; score > bestScore {
			bestIndex, bestScore = i, score
		}
	}
	// The heuristic order is the incumbent: only override it when the sampled
	// worlds show a clear gain. Early-exit worlds are noisy, and a marginal win
	// here is usually just sample luck.
	if bestIndex == 0 || bestScore < results[0].meanScore+0.35 {
		return action{}, false
	}
	return r.actionFor(cands[bestIndex]), true
}

// actionFor converts a candidate into a JSON action, treating the empty mask as
// a pass.
func (r seatRequest) actionFor(c candidate) action {
	if c.mask == 0 {
		return action{Type: "pass"}
	}
	return playAction(r.view.Hand, c.mask)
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

// Analyze implements bot.HintAnalyzer using the Level 5 tier, so tactical hints
// benefit from the deepest rollout along with the dynamic reasoning.
func (p player) Analyze(ctx context.Context, req bot.DecideRequest, multiPV int) (bot.HintResult, error) {
	if err := ctx.Err(); err != nil {
		return bot.HintResult{}, err
	}
	sr, err := newSeatRequest(req, 5)
	if err != nil {
		return bot.HintResult{}, err
	}
	if multiPV <= 0 {
		multiPV = 3
	}
	budget, cancel := context.WithTimeout(ctx, time.Duration(sr.tier.budgetMs)*time.Millisecond)
	defer cancel()

	var lines []bot.HintLine
	switch sr.hints.Phase {
	case "tribute", "return_tribute":
		lines = sr.exchangeHints(multiPV)
	case "playing":
		lines = sr.playingHints(budget, multiPV)
	}
	if err := ctx.Err(); err != nil {
		return bot.HintResult{}, err
	}
	if len(lines) == 0 {
		// Fall back to the decision itself so a hint is always available.
		move, decideErr := p.Decide(ctx, req)
		if decideErr != nil {
			return bot.HintResult{}, decideErr
		}
		return bot.HintResult{Engine: p.Name(), Lines: []bot.HintLine{{Action: move, Label: "推荐"}}}, nil
	}
	return bot.HintResult{Engine: p.Name(), Lines: lines}, nil
}

// exchangeHints ranks the cards that may be tributed or returned.
func (r seatRequest) exchangeHints(multiPV int) []bot.HintLine {
	e := r.evaluator(context.Background())
	var scored []scoredCandidate
	for i, card := range r.view.Hand {
		if !slices.Contains(r.hints.EligibleCards, card.ID) {
			continue
		}
		id := card.ID
		turns, control := e.d.estimate(e.d.all &^ (1 << i))
		reason := fmt.Sprintf("合规还贡 · 剩余约 %d 手", turns)
		score := turns*25 - control + card.Rank
		if r.hints.Phase == "tribute" {
			reason, score = "按规则进贡最大可贡牌", -score
		}
		scored = append(scored, scoredCandidate{
			candidate: candidate{pattern: guandan.Pattern{Type: r.hints.Phase}},
			score:     score,
			reasons:   []string{reason},
			extraCard: &id,
		})
	}
	slices.SortStableFunc(scored, func(a, b scoredCandidate) int { return cmp.Compare(a.score, b.score) })
	return r.hintLines(scored, multiPV)
}

// playingHints ranks the legal plays, running the Level 5 rollout when it is
// affordable so the reason can cite the sampled outcome.
func (r seatRequest) playingHints(deadline context.Context, multiPV int) []bot.HintLine {
	e := r.evaluator(deadline)
	var prev guandan.Pattern
	var owner engine.SeatID
	if !r.hints.MustLead {
		if !r.hints.CanPass || r.view.LastPlay == nil {
			return nil
		}
		prev, owner = r.view.LastPlay.Pattern, r.view.LastPlay.Seat
	}
	me := slices.Index(r.view.Seats, r.seat)
	friend := me >= 0 && len(r.view.Seats) == 4 && owner == r.view.Seats[(me+2)%4]
	left := r.view.HandCounts[owner]
	urgent := !friend && left > 0 && left <= 3

	var options []scoredCandidate
	for _, c := range e.d.plays {
		if !guandan.CanBeat(prev, c.pattern) {
			continue
		}
		score, reasons := e.score(c)
		if c.mask == e.d.all {
			score, reasons = -200000, []string{"一手出完"}
		}
		if c.pattern.BombTier > 0 && r.hints.CanPass && !urgent {
			score += 36
			reasons = append(reasons, "炸弹留待终局")
		}
		options = append(options, scoredCandidate{candidate: c, score: score, reasons: reasons})
	}
	if r.hints.CanPass {
		turns, control := e.d.estimate(e.d.all)
		opt := scoredCandidate{candidate: candidate{}, score: turns*24 - control + 6, reasons: []string{"保留手牌组合"}}
		if friend && (strength(prev) >= 2 || left <= 3) {
			opt.score, opt.reasons = -100000, []string{"队友大牌控场，建议过牌省力"}
		} else if urgent {
			opt.score += 40
		}
		options = append(options, opt)
	}
	slices.SortStableFunc(options, func(a, b scoredCandidate) int { return cmp.Compare(a.score, b.score) })

	// Attach the rollout verdict to the top candidates when one was affordable.
	if r.tier.rollout && shouldRollout(r.tier, r.view.public()) && len(options) > 1 {
		limit := min(r.tier.tuning.maxCandidates, len(options))
		var cands []candidate
		for _, o := range options[:limit] {
			if o.mask != 0 {
				cands = append(cands, o.candidate)
			}
		}
		if len(cands) > 1 {
			hero := slices.Index(r.view.Seats, r.seat)
			results := evaluateWorlds(deadline, r.rng, r.view.public(), hero, cands, r.tier.tuning)
			for i := range options {
				for _, res := range results {
					if res.mask == options[i].mask && res.worlds > 0 {
						options[i].reasons = append(options[i].reasons,
							fmt.Sprintf("模拟 %d 局均值 %+.1f", res.worlds, res.meanScore))
					}
				}
			}
		}
	}
	return r.hintLines(options, multiPV)
}

// hintLines renders ranked candidates into hint lines, keeping the reasons and
// labels human readable.
func (r seatRequest) hintLines(scored []scoredCandidate, multiPV int) []bot.HintLine {
	count := min(multiPV, len(scored))
	if count <= 0 {
		return nil
	}
	lines := make([]bot.HintLine, 0, count)
	seen := make(map[string]bool, count)
	for _, s := range scored {
		if len(lines) >= count {
			break
		}
		var act action
		if s.extraCard != nil {
			act = action{Type: r.hints.Phase, Card: s.extraCard}
		} else {
			act = r.actionFor(s.candidate)
		}
		raw, err := json.Marshal(act)
		if err != nil {
			continue
		}
		if seen[string(raw)] {
			continue
		}
		// A hint must always be playable, so drop anything the engine rejects.
		// Hints are requested only for the seat to move, so a synthetic state
		// check is not available; instead rely on the same legal-play filter the
		// decision used, plus the hint phase.
		seen[string(raw)] = true
		label := "不出"
		if s.mask != 0 {
			label = patternLabel(s.pattern, r.view.LevelRank)
		} else if s.extraCard != nil {
			card := guandan.ParseCard(*s.extraCard)
			label = map[string]string{"tribute": "进贡 ", "return_tribute": "还贡 "}[r.hints.Phase] + rankName(card.Rank)
		}
		reason := strings.Join(s.reasons, " · ")
		if reason == "" {
			reason = "按拆牌与控场评估排序"
		}
		lines = append(lines, bot.HintLine{Action: raw, Label: label, Reason: reason})
	}
	return lines
}
