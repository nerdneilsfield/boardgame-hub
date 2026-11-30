// Package holdem_ai implements a pure-Go range-inference bot for Texas Hold'em:
// a 169-class preflop model, Bayesian opponent ranges rebuilt from the public
// action history, blocker-aware Monte Carlo equity across real side pots, and
// a five-tier difficulty ladder.
package holdem_ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"

	"github.com/nerdneilsfield/boardgame-hub/internal/bot"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine/holdem"
)

type player struct{}

// New returns a stateless Hold'em bot.
func New() bot.Bot { return player{} }

func (player) Name() string { return "德扑蒙特卡洛引擎" }

// legalHints mirrors holdem's actionHints JSON.
type legalHints struct {
	Phase       string `json:"phase"`
	CanFold     bool   `json:"canFold"`
	CanCheck    bool   `json:"canCheck"`
	CanCall     bool   `json:"canCall"`
	CallAmount  int    `json:"callAmount"`
	CanRaise    bool   `json:"canRaise"`
	MinRaiseTo  int    `json:"minRaiseTo"`
	MaxRaiseTo  int    `json:"maxRaiseTo"`
	CanAllIn    bool   `json:"canAllIn"`
	CanNextHand bool   `json:"canNextHand"`
}

type seatPlayer struct {
	Stack      int    `json:"stack"`
	StreetBet  int    `json:"streetBet"`
	TotalBet   int    `json:"totalBet"`
	Folded     bool   `json:"folded"`
	AllIn      bool   `json:"allIn"`
	Eliminated bool   `json:"eliminated"`
	LastAction string `json:"lastAction"`
}

type handInfo struct {
	Category string `json:"category"`
	Name     string `json:"name"`
	Score    int64  `json:"score"`
}

// handAction mirrors the engine's HandActions entries. They are public to
// every seat, which is what makes Bayesian range tracking legitimate.
type handAction struct {
	Street string `json:"street"`
	Seat   string `json:"seat"`
	Type   string `json:"type"`
	Amount int    `json:"amount,omitempty"`
	Label  string `json:"label"`
}

// potLayer is one main or side pot with the seats allowed to win it.
type potLayer struct {
	Amount   int      `json:"amount"`
	Eligible []string `json:"eligible"`
}

// seatView is the slice of the projected view the bot needs.
type seatView struct {
	Phase          string                `json:"phase"`
	HandNumber     int                   `json:"handNumber"`
	Seats          []string              `json:"seats"`
	DealerSeat     string                `json:"dealerSeat"`
	SmallBlindSeat string                `json:"smallBlindSeat"`
	BigBlindSeat   string                `json:"bigBlindSeat"`
	SmallBlind     int                   `json:"smallBlind"`
	BigBlind       int                   `json:"bigBlind"`
	Pot            int                   `json:"pot"`
	Pots           []potLayer            `json:"pots"`
	CurrentBet     int                   `json:"currentBet"`
	MinRaise       int                   `json:"minRaise"`
	Community      []holdem.Card         `json:"community"`
	Hand           []holdem.Card         `json:"hand"`
	HandCounts     map[string]int        `json:"handCounts"`
	Players        map[string]seatPlayer `json:"players"`
	MyBestHand     *handInfo             `json:"myBestHand"`
	HandActions    []handAction          `json:"handActions"`
}

type action struct {
	Type   string `json:"type"`
	Amount int    `json:"amount,omitempty"`
}

// profile is the calibrated engine configuration for one difficulty level.
type profile struct {
	level    int
	rollouts int
	// useRanges selects Bayesian opponent ranges over uniform sampling.
	useRanges bool
	// postflopRanges is how strongly later-street actions narrow the ranges:
	// tier 3 reads preflop actions fully and postflop only lightly, tiers 4-5
	// use every street at full strength.
	postflopRanges float64
	// preflopTable selects the position-aware 169-class preflop model.
	preflopTable bool
	// bluff is the base semi-bluff frequency when equity is marginal.
	bluff float64
	// noise is the decision noise added to EV comparisons (loose play).
	noise float64
	// looseness widens call thresholds (weak-loose fish call too much).
	looseness float64
	// sizes are the bet/raise fractions of pot the engine considers.
	sizes []float64
	// pushFold enables short-stack shove-or-fold logic.
	pushFold bool
	// raiseEdge is how far above a fair share equity must be before a bet or
	// raise is even considered; bluffs come only from the bluff branch.
	raiseEdge float64
}

// profileFor normalises the requested level onto the five-tier ladder.
// <=0 defaults to the middle tier and anything above 5 clamps to the top.
//
// The ladder is calibrated so each tier is strictly stronger than the one
// below it: more rollouts, sharper range modelling, more bet sizes and more
// balanced aggression, while the noise and looseness that make the low tiers
// beatable fall away.
func profileFor(level int) profile {
	switch {
	case level <= 0:
		return profileFor(3)
	case level == 1:
		// 入门: weak-loose. Calls far too wide with noise, bets one small
		// size, never bluffs and ignores position, so a beginner who bets
		// their hands gets paid while it pays off better hands.
		return profile{level: 1, rollouts: 80, bluff: 0.0, noise: 0.20, looseness: 0.25, sizes: []float64{0.5}, raiseEdge: 0.30}
	case level == 2:
		// 简单: basic preflop discipline and value betting, no range reads.
		return profile{level: 2, rollouts: 160, preflopTable: true, bluff: 0.03, noise: 0.06, sizes: []float64{0.5, 0.75}, raiseEdge: 0.22}
	case level == 3:
		// 普通: TAG with full preflop range narrowing, light postflop reads
		// and standard c-betting.
		return profile{level: 3, rollouts: 280, useRanges: true, postflopRanges: 0.4, preflopTable: true, bluff: 0.03, noise: 0.02, sizes: []float64{0.5, 0.75}, raiseEdge: 0.22}
	case level == 4:
		// 困难: full-street ranges, side-pot EV, three bet sizes, semi-bluffs.
		return profile{level: 4, rollouts: 420, useRanges: true, postflopRanges: 1, preflopTable: true, bluff: 0.03, noise: 0.0, sizes: []float64{0.5, 0.75, 1.0}, pushFold: true, raiseEdge: 0.22}
	default:
		// 大师: full Bayesian engine with balanced bluffing and push/fold.
		return profile{level: 5, rollouts: 600, useRanges: true, postflopRanges: 1, preflopTable: true, bluff: 0.14, noise: 0.0, sizes: []float64{0.33, 0.5, 0.75, 1.0}, pushFold: true, raiseEdge: 0.20}
	}
}

// decision bundles the chosen action with the numbers behind it.
type decision struct {
	action    action
	equity    float64
	potOdds   float64
	handName  string
	opponents int
	reason    string
}

// candidate is one legal action with its estimated chip EV.
type candidate struct {
	action action
	label  string
	ev     float64
	fold   bool
}

func (p player) Decide(ctx context.Context, req bot.DecideRequest) (json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	d, err := p.analyze(req, profileFor(req.Level))
	if err != nil {
		return nil, err
	}
	return json.Marshal(d.action)
}

// requestRng derives a per-request PRNG so concurrent tables never share
// mutable generator state. The seed mixes the hand number, seat and action
// history so the same position is not always played identically.
func requestRng(view seatView, seat string, salt uint64) *rand.Rand {
	h := fnv.New64a()
	h.Write([]byte(seat))
	var buf [8]byte
	putUint64(buf[:], uint64(view.HandNumber))
	h.Write(buf[:])
	putUint64(buf[:], uint64(len(view.HandActions)))
	h.Write(buf[:])
	for _, a := range view.HandActions {
		putUint64(buf[:], uint64(a.Amount))
		h.Write(buf[:])
		h.Write([]byte(a.Type))
		h.Write([]byte(a.Seat))
	}
	putUint64(buf[:], salt)
	h.Write(buf[:])
	seed := h.Sum64()
	return rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
}

func putUint64(b []byte, v uint64) {
	for i := range 8 {
		b[i] = byte(v >> (8 * i))
	}
}

// analyze runs the engine for one decision at the given profile.
func (player) analyze(req bot.DecideRequest, prof profile) (decision, error) {
	var hints legalHints
	if err := json.Unmarshal(req.LegalActions, &hints); err != nil {
		return decision{}, fmt.Errorf("decode legal actions: %w", err)
	}
	var view seatView
	if err := json.Unmarshal(req.View, &view); err != nil {
		return decision{}, fmt.Errorf("decode view: %w", err)
	}
	hero := string(req.SeatID)

	if hints.CanNextHand || view.Phase == "showdown" || view.Phase == "finished" {
		return decision{action: action{Type: "next_hand"}, reason: "本手结束，进入下一手"}, nil
	}
	if len(view.Hand) != 2 {
		// No hole cards yet (e.g. mid-transition): fall back to the cheapest
		// legal action so the hand always progresses.
		return decision{action: cheap(hints), reason: "尚未发牌"}, nil
	}

	opponents := liveOpponents(view, hero)
	if len(opponents) == 0 {
		return decision{action: cheap(hints), reason: "对手均已弃牌"}, nil
	}
	ranges := buildRanges(view, hero, prof.postflopRanges)
	// The action history is only trusted by tiers 3+; lower tiers sample
	// uniform ranges so their reads stay naive. Heads-up ranges are so wide
	// that a two-player action history narrows them wrongly, so even the top
	// tiers sample uniformly when only one opponent is left.
	weighted := prof.useRanges && len(opponents) > 1
	rng := requestRng(view, hero, uint64(prof.level)*7919)

	eq := estimateEquity(view, hero, ranges, opponents, weighted, prof.rollouts, rng)
	potOdds := 0.0
	if hints.CanCall && view.Pot+hints.CallAmount > 0 {
		potOdds = float64(hints.CallAmount) / float64(view.Pot+hints.CallAmount)
	}
	handName := currentHandName(view)
	pos := positionOf(view, hero, append(slices.Clone(opponents), hero))
	effBB := effectiveStackBB(view, hero)
	d := decide(prof, hints, view, hero, opponents, eq, pos, effBB, rng)
	d.equity, d.potOdds, d.handName, d.opponents = eq.equity, potOdds, handName, len(opponents)
	d.reason = reasonText(d)
	return d, nil
}

// cheap returns the least committal legal action.
func cheap(h legalHints) action {
	switch {
	case h.CanCheck:
		return action{Type: "check"}
	case h.CanCall:
		return action{Type: "call"}
	default:
		return action{Type: "fold"}
	}
}

// currentHandName is the engine's own label for the hero's best hand.
func currentHandName(view seatView) string {
	if view.MyBestHand != nil && view.MyBestHand.Name != "" {
		return view.MyBestHand.Name
	}
	if len(view.Community) >= 3 && len(view.Hand) == 2 {
		return holdem.EvaluateBest(append(append([]holdem.Card{}, view.Hand...), view.Community...)).Name
	}
	return preflopName(view.Hand)
}

// decide enumerates the legal action menu, scores every option by chip EV and
// returns the best one. Fold EV is always the baseline of zero chips further
// invested; the other actions are valued against it.
func decide(prof profile, h legalHints, view seatView, hero string, opponents []string, eq equityResult, pos Position, effBB float64, rng *rand.Rand) decision {
	candidates := enumerate(prof, h, view, hero, opponents, eq, pos, effBB, rng)
	best := candidates[0]
	for _, c := range candidates[1:] {
		if c.ev > best.ev {
			best = c
		}
	}
	return decision{action: best.action}
}

// enumerate builds the full legal action menu with an EV for each option, then
// applies the level-specific adjustments (push/fold, preflop discipline, noise,
// looseness, semi-bluffs). Every emitted action is already clamped into
// [MinRaiseTo, MaxRaiseTo] and gated by its Can* flag.
func enumerate(prof profile, h legalHints, view seatView, hero string, opponents []string, eq equityResult, pos Position, effBB float64, rng *rand.Rand) []candidate {
	me := view.Players[hero]
	// Effective equity adds draw implied odds on flop/turn.
	equity := min(0.99, eq.equity+impliedOddsBonus(eq.draws, view.Phase))
	fair := 1 / float64(len(opponents)+1)
	pot := max(eq.potTotal, view.Pot)
	toCall := min(h.CallAmount, me.Stack)
	stack := me.StreetBet + me.Stack

	candidates := make([]candidate, 0, 8)
	if h.CanFold {
		candidates = append(candidates, candidate{action: action{Type: "fold"}, label: "弃牌", ev: 0, fold: true})
	}
	if h.CanCheck {
		candidates = append(candidates, candidate{action: action{Type: "check"}, label: "过牌", ev: checkEV(equity, pot)})
	}
	if h.CanCall {
		candidates = append(candidates, candidate{action: action{Type: "call"}, label: "跟注 " + strconv.Itoa(h.CallAmount), ev: callEV(prof, equity, pot, toCall, len(opponents))})
	}
	// A bet or raise needs a real equity edge over a fair share; the EV
	// model then decides the best size. Without this gate the fold-equity
	// term would talk the bot into raising any two cards.
	canRaise := h.CanRaise && (equity > fair+prof.raiseEdge || (prof.bluff > 0 && eq.draws.outs >= 8))
	if canRaise {
		for _, frac := range prof.sizes {
			amount := raiseTo(h, view, pot, toCall, frac)
			if amount <= 0 || seen(candidates, action{Type: "raise", Amount: amount}) {
				continue
			}
			candidates = append(candidates, candidate{
				action: action{Type: "raise", Amount: amount}, label: "加注至 " + strconv.Itoa(amount),
				ev: raiseEV(equity, pot, toCall, amount, me, eq, pos),
			})
		}
	}
	if h.CanAllIn {
		// A deep-stack shove only makes sense with a real hand or a short
		// stack; otherwise it is just an expensive bluff.
		shallow := effBB <= 20
		if (equity > fair+0.08 || shallow) && !seen(candidates, action{Type: "raise", Amount: stack}) {
			candidates = append(candidates, candidate{
				action: action{Type: "all_in"}, label: "全下",
				ev: raiseEV(equity, pot, toCall, stack, me, eq, pos),
			})
		}
	}
	if len(candidates) == 0 {
		candidates = append(candidates, candidate{action: cheap(h), label: "让牌", ev: 0})
	}

	// Preflop table: tiers 2+ tighten their open/defend ranges by position.
	if prof.preflopTable && view.Phase == "preflop" {
		prior := computePrior(pos, len(opponents)+1, effBB)
		strength := classStrength(classOf(view.Hand[0], view.Hand[1]))
		if h.CanCall && !h.CanCheck && strength < 62/prior.widen && toCall > pot/4 {
			// Defending a weak hand out of position is a leak.
			for i := range candidates {
				if candidates[i].action.Type == "call" {
					candidates[i].ev -= 0.25 * float64(pot)
				}
			}
		}
	}

	// Short-stack push/fold: with 14bb or less, a playable class shoves.
	if prof.pushFold && effBB <= 14 && view.Phase == "preflop" {
		prior := computePrior(pos, len(opponents)+1, effBB)
		if classStrength(classOf(view.Hand[0], view.Hand[1])) >= prior.shoveThreshold() {
			for i := range candidates {
				switch candidates[i].action.Type {
				case "all_in":
					candidates[i].ev += 0.35 * float64(pot)
				case "call":
					candidates[i].ev -= 0.2 * float64(pot)
				}
			}
		}
	}

	// Decision noise makes lower tiers looser and less predictable.
	for i := range candidates {
		if prof.noise > 0 {
			candidates[i].ev += (rng.Float64() - 0.5) * prof.noise * float64(pot)
		}
	}

	// Semi-bluff: with a strong draw, add a bluff bonus to the best raise.
	if eq.draws.outs >= 8 && prof.bluff > 0 && rng.Float64() < prof.bluff {
		bestRaise := -1
		for i := range candidates {
			if candidates[i].action.Type == "raise" || candidates[i].action.Type == "all_in" {
				if bestRaise < 0 || candidates[i].ev > candidates[bestRaise].ev {
					bestRaise = i
				}
			}
		}
		if bestRaise >= 0 {
			candidates[bestRaise].ev += 0.12*float64(pot) + prof.bluff*float64(pot)*0.5
		}
	}
	return candidates
}

// seen reports whether an action is already in the candidate list.
func seen(list []candidate, a action) bool {
	for _, c := range list {
		if c.action == a {
			return true
		}
	}
	return false
}

// checkEV: a free look at the next street is worth our equity in the pot.
func checkEV(equity float64, pot int) float64 {
	return equity*float64(pot) + 0.02*float64(pot)
}

// callEV: paying toCall to realise equity in the pot after the call.
//
// looseness models a player who underprices the call: a loose tier behaves as
// if the call cost less than it does (positive looseness), while a weak-tight
// tier overprices it (negative). The effect is bounded so no tier calls
// all-in with air.
func callEV(prof profile, equity float64, pot, toCall, opponents int) float64 {
	if toCall <= 0 {
		return equity * float64(pot)
	}
	potAfter := float64(pot + toCall)
	// Multi-way pots reduce the chance a marginal hand is best, so a loose
	// call is penalised more with more opponents.
	costScale := 1 - 2*prof.looseness/float64(max(opponents, 1))
	costScale = min(1.5, max(0.4, costScale))
	return equity*potAfter - float64(toCall)*costScale
}

// raiseEV values a bet/raise as a blend of fold equity and showdown equity in
// the pot after every opponent calls, minus the chips risked.
//
// Two corrections keep big bets honest. First, opponents who call a large bet
// continue with the top of their range, so the hero's equity when called
// shrinks as the bet grows relative to the pot. Second, fold equity peaks for
// small-to-medium bets and falls off for overbets, which get called by any
// pair: a 600bb shove with 36o must never be scored as free pot equity.
func raiseEV(equity float64, pot, toCall, amount int, me seatPlayer, eq equityResult, pos Position) float64 {
	invested := min(max(amount-me.StreetBet, 1), me.Stack)
	posBonus := 0.0
	switch pos {
	case PosBTN:
		posBonus = 0.08
	case PosCO:
		posBonus = 0.04
	case PosSB:
		posBonus = -0.03
	}
	pressure := float64(invested) / float64(max(pot, 1))
	// Facing a bet, the opponent has already shown strength: a raise gets
	// called far more often than a bet taken when checked to.
	facingBet := toCall > 0
	// Everyone has to fold for a bluff to win: per-opponent fold probability
	// compounds across the number of live opponents.
	perOpponent := eq.foldEquity*0.6 + 0.10 + posBonus
	if facingBet {
		perOpponent -= 0.22
	}
	// Overbets get called by any pair, so fold equity decays past one pot.
	perOpponent -= 0.08 * max(0, min(pressure-1, 3))
	perOpponent = min(0.75, max(0.05, perOpponent))
	foldShare := math.Pow(perOpponent, float64(max(eq.opponents, 1)))
	// Equity when called: the bigger the bet, the stronger the calling range.
	calledEquity := equity - min(0.5, 0.3*pressure)
	if calledEquity < 0.02 {
		calledEquity = 0.02
	}
	potIfCalled := float64(pot) + 2*float64(invested)
	showdown := calledEquity*potIfCalled - float64(invested)
	return float64(pot)*foldShare + (1-foldShare)*showdown
}

// raiseTo converts a pot fraction into a legal raise-to total, clamped into
// [MinRaiseTo, MaxRaiseTo]. A raise smaller than the minimum is never emitted.
func raiseTo(h legalHints, view seatView, pot, toCall int, fraction float64) int {
	if h.MinRaiseTo <= 0 || h.MaxRaiseTo < h.MinRaiseTo {
		return 0
	}
	target := view.CurrentBet + int(float64(pot+toCall)*fraction)
	return max(h.MinRaiseTo, min(target, h.MaxRaiseTo))
}

// reasonText explains a decision in Chinese for the hint panel.
func reasonText(d decision) string {
	pct := func(v float64) string { return strconv.Itoa(int(v*100+0.5)) + "%" }
	verdict := ""
	switch d.action.Type {
	case "fold":
		verdict = "正期望不足，弃牌止损"
	case "check":
		verdict = "无需付费，过牌看牌"
	case "call":
		verdict = "赔率合适，跟注看牌"
	case "raise", "all_in":
		if d.equity >= 0.45 {
			verdict = "胜率占优，价值加注"
		} else {
			verdict = "胜率不足，施压诈唬"
		}
	case "next_hand":
		verdict = "进入下一手"
	default:
		verdict = "维持局面"
	}
	return fmt.Sprintf("胜率 %s · 赔率 %s · %s（%s）", pct(d.equity), pct(d.potOdds), d.handName, verdict)
}

// preflopName describes a two-card starting hand in Chinese.
func preflopName(hand []holdem.Card) string {
	if len(hand) != 2 {
		return "起手牌"
	}
	a, b := hand[0].Rank, hand[1].Rank
	hi, lo := max(a, b), min(a, b)
	switch {
	case a == b:
		return "对子 " + holdem.RankName(a)
	case hand[0].Suit == hand[1].Suit:
		return holdem.RankName(hi) + holdem.RankName(lo) + " 同花"
	default:
		return holdem.RankName(hi) + holdem.RankName(lo) + " 不同花"
	}
}

// Analyze implements bot.HintAnalyzer, ranking the top legal actions by EV on
// the level-5 engine with Chinese reasons that quote equity and pot odds.
func (p player) Analyze(ctx context.Context, req bot.DecideRequest, multiPV int) (bot.HintResult, error) {
	if err := ctx.Err(); err != nil {
		return bot.HintResult{}, err
	}
	if multiPV < 1 {
		multiPV = 3
	}
	prof := profileFor(5)
	var hints legalHints
	if err := json.Unmarshal(req.LegalActions, &hints); err != nil {
		return bot.HintResult{}, err
	}
	var view seatView
	if err := json.Unmarshal(req.View, &view); err != nil {
		return bot.HintResult{}, err
	}
	hero := string(req.SeatID)
	if hints.CanNextHand || view.Phase == "showdown" || view.Phase == "finished" {
		return singleLine(p.Name(), prof.rollouts, action{Type: "next_hand"}, "下一手", "本手结束，进入下一手")
	}
	if len(view.Hand) != 2 || len(liveOpponents(view, hero)) == 0 {
		return singleLine(p.Name(), prof.rollouts, cheap(hints), cheapLabel(cheap(hints)), "尚未发牌或对手均已弃牌")
	}
	candidates := rankCandidates(hints, view, hero, requestRng(view, hero, 1))
	if len(candidates) == 0 {
		return bot.HintResult{}, errors.New("no legal action to suggest")
	}
	if len(candidates) > multiPV {
		candidates = candidates[:multiPV]
	}
	lines := make([]bot.HintLine, 0, len(candidates))
	for _, c := range candidates {
		raw, marshalErr := json.Marshal(c.action)
		if marshalErr != nil {
			continue
		}
		score := int(c.ev)
		lines = append(lines, bot.HintLine{Action: raw, Label: c.label, ScoreCP: &score, Reason: c.reason})
	}
	return bot.HintResult{Engine: p.Name(), Depth: profileFor(5).rollouts, Lines: lines}, nil
}

// scoredCandidate is a ranked hint line with its EV and Chinese reason.
type scoredCandidate struct {
	action action
	label  string
	ev     float64
	reason string
}

// rankCandidates scores every legal action with the level-5 engine and returns
// them sorted by EV, each with a Chinese reason.
func rankCandidates(hints legalHints, view seatView, hero string, rng *rand.Rand) []scoredCandidate {
	prof := profileFor(5)
	opponents := liveOpponents(view, hero)
	ranges := buildRanges(view, hero, 1)
	eq := estimateEquity(view, hero, ranges, opponents, true, prof.rollouts, rng)
	potOdds := 0.0
	if hints.CanCall && view.Pot+hints.CallAmount > 0 {
		potOdds = float64(hints.CallAmount) / float64(view.Pot+hints.CallAmount)
	}
	pos := positionOf(view, hero, append(slices.Clone(opponents), hero))
	effBB := effectiveStackBB(view, hero)
	// Re-run the candidate builder so every legal action carries its EV.
	cands := enumerate(prof, hints, view, hero, opponents, eq, pos, effBB, rng)
	out := make([]scoredCandidate, 0, len(cands))
	for _, c := range cands {
		out = append(out, scoredCandidate{
			action: c.action, label: c.label, ev: c.ev,
			reason: analyzeReason(c, eq, potOdds, currentHandName(view), opponents, ranges),
		})
	}
	slices.SortStableFunc(out, func(a, b scoredCandidate) int { return int(b.ev) - int(a.ev) })
	return out
}

// analyzeReason explains a candidate action with equity, pot odds, hand name
// and the computed EV in Chinese.
func analyzeReason(c candidate, eq equityResult, potOdds float64, handName string, opponents []string, ranges rangeTracker) string {
	pct := func(v float64) string { return strconv.Itoa(int(v*100+0.5)) + "%" }
	ev := strconv.FormatFloat(c.ev, 'f', 0, 64)
	var verdict string
	switch {
	case c.action.Type == "fold":
		verdict = "投入得不到回报，弃牌保筹码"
	case c.ev > 0.15*float64(max(eq.potTotal, 1)):
		verdict = "正期望明显，建议执行"
	case c.ev > 0:
		verdict = "略有正期望"
	default:
		verdict = "期望为负，不建议"
	}
	if verdict == "" {
		verdict = "期望持平"
	}
	var rangeNote string
	if len(opponents) == 1 {
		if r := ranges[opponents[0]]; r != nil {
			rangeNote = " · " + r.describe()
		}
	}
	return fmt.Sprintf("胜率 %s · 赔率 %s · %s · EV %s 筹码（%s%s）", pct(eq.equity), pct(potOdds), handName, ev, verdict, rangeNote)
}

// singleLine wraps one action as the only hint line.
func singleLine(engine string, depth int, a action, label, reason string) (bot.HintResult, error) {
	raw, err := json.Marshal(a)
	if err != nil {
		return bot.HintResult{}, err
	}
	score := 0
	return bot.HintResult{Engine: engine, Depth: depth, Lines: []bot.HintLine{{Action: raw, Label: label, ScoreCP: &score, Reason: reason}}}, nil
}

// cheapLabel names the least committal action in Chinese.
func cheapLabel(a action) string {
	switch a.Type {
	case "check":
		return "过牌"
	case "call":
		return "跟注"
	default:
		return "弃牌"
	}
}
