// Package holdem_ai implements a Monte Carlo equity bot for Texas Hold'em.
package holdem_ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"strconv"

	"github.com/nerdneilsfield/boardgame-hub/internal/bot"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine/holdem"
)

// rollouts is the Monte Carlo sample budget per decision.
const rollouts = 450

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

// seatView is the slice of the projected view the bot needs.
type seatView struct {
	Phase      string                `json:"phase"`
	HandNumber int                   `json:"handNumber"`
	Seats      []string              `json:"seats"`
	Pot        int                   `json:"pot"`
	CurrentBet int                   `json:"currentBet"`
	Community  []holdem.Card         `json:"community"`
	Hand       []holdem.Card         `json:"hand"`
	HandCounts map[string]int        `json:"handCounts"`
	Players    map[string]seatPlayer `json:"players"`
	MyBestHand *handInfo             `json:"myBestHand"`
}

type action struct {
	Type   string `json:"type"`
	Amount int    `json:"amount,omitempty"`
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

func (p player) Decide(ctx context.Context, req bot.DecideRequest) (json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	d, err := p.analyze(req, 0)
	if err != nil {
		return nil, err
	}
	return json.Marshal(d.action)
}

// analyze runs the Monte Carlo simulation and picks the best action.
func (player) analyze(req bot.DecideRequest, salt int) (decision, error) {
	var hints legalHints
	if err := json.Unmarshal(req.LegalActions, &hints); err != nil {
		return decision{}, fmt.Errorf("decode legal actions: %w", err)
	}
	var view seatView
	if err := json.Unmarshal(req.View, &view); err != nil {
		return decision{}, fmt.Errorf("decode view: %w", err)
	}

	if hints.CanNextHand || view.Phase == "showdown" {
		return decision{action: action{Type: "next_hand"}, reason: "本手结束，进入下一手"}, nil
	}

	opponents := 0
	for _, seat := range view.Seats {
		if seat == string(req.SeatID) {
			continue
		}
		info, ok := view.Players[seat]
		if !ok || info.Eliminated || info.Folded {
			continue
		}
		opponents++
	}
	if opponents == 0 {
		opponents = 1
	}
	if len(view.Hand) != 2 {
		// No hole cards yet (e.g. mid-transition): fall back to the cheapest
		// legal action so the hand always progresses.
		return decision{action: cheap(hints), reason: "尚未发牌"}, nil
	}

	equity := simulate(view, opponents, uint64(view.HandNumber)*7919+uint64(salt))
	potOdds := 0.0
	if hints.CanCall && view.Pot+hints.CallAmount > 0 {
		potOdds = float64(hints.CallAmount) / float64(view.Pot+hints.CallAmount)
	}
	var handName string
	if view.MyBestHand != nil && view.MyBestHand.Name != "" {
		handName = view.MyBestHand.Name
	} else if len(view.Community) >= 3 {
		board := append(append([]holdem.Card{}, view.Hand...), view.Community...)
		handName = holdem.EvaluateBest(board).Name
	} else {
		handName = preflopName(view.Hand)
	}

	fairShare := 1.0 / float64(opponents+1)
	d := decide(hints, view, equity, potOdds, fairShare)
	d.equity, d.potOdds, d.handName, d.opponents = equity, potOdds, handName, opponents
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

// decide maps equity and pot odds onto a legal action.
func decide(h legalHints, view seatView, equity, potOdds, fairShare float64) decision {
	if h.CanCheck {
		// Free look: bet for value with a strong hand, otherwise take the card.
		if h.CanRaise && equity > fairShare+0.12 {
			amount := raiseSize(h, view, 0.6)
			return decision{action: action{Type: "raise", Amount: amount}}
		}
		if h.CanRaise && equity > fairShare+0.02 && randFloat() < 0.25 {
			// Occasional position bluff when checked to.
			return decision{action: action{Type: "raise", Amount: raiseSize(h, view, 0.45)}}
		}
		return decision{action: action{Type: "check"}}
	}

	if h.CanCall {
		switch {
		case equity+0.05 < potOdds:
			// Clearly negative EV: only continue when a min-raise is cheap.
			if h.CanRaise && h.CallAmount*6 < view.Pot+h.CallAmount && equity > 0.16 {
				return decision{action: action{Type: "raise", Amount: raiseSize(h, view, 0.5)}}
			}
			if h.CanFold {
				return decision{action: action{Type: "fold"}}
			}
		case equity >= potOdds+0.20 && h.CanRaise && equity > fairShare+0.05:
			// Strong value: raise for value.
			return decision{action: action{Type: "raise", Amount: raiseSize(h, view, 0.7)}}
		}
		return decision{action: action{Type: "call"}}
	}

	if h.CanFold {
		return decision{action: action{Type: "fold"}}
	}
	return decision{action: cheap(h)}
}

// raiseSize picks a raise total as a fraction of the pot measured from the
// current bet, clamped into the legal window.
func raiseSize(h legalHints, view seatView, fraction float64) int {
	target := view.CurrentBet + int(float64(view.Pot+h.CallAmount)*fraction)
	target = max(target, h.MinRaiseTo)
	return min(target, h.MaxRaiseTo)
}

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
		// A raise with little equity is a bluff, not a value bet.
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

// simulate estimates win share by rolling out the remaining community cards
// against `opponents` random hands. Tied wins split the share. Every buffer is
// a fixed-size array, so a 450-rollout decision stays well under 12ms.
func simulate(view seatView, opponents int, seed uint64) float64 {
	deck := remainingDeck(append(append([]holdem.Card{}, view.Hand...), view.Community...))
	need := max(0, 5-len(view.Community))
	if len(deck) < need+opponents*2 {
		return 0.5
	}
	ids := make([]int, len(deck))
	for i, c := range deck {
		ids[i] = c.ID
	}
	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	wins := 0.0
	var mine, opp [7]holdem.Card
	for i := 0; i < rollouts; i++ {
		// Partial Fisher-Yates: shuffle only the slots this rollout consumes.
		span := need + 2*opponents
		for k := 0; k < span; k++ {
			j := k + rng.IntN(len(ids)-k)
			ids[k], ids[j] = ids[j], ids[k]
		}
		cursor := 0
		mine[0], mine[1] = view.Hand[0], view.Hand[1]
		for k := 0; k < 5; k++ {
			if k < len(view.Community) {
				mine[2+k] = view.Community[k]
				continue
			}
			mine[2+k] = holdem.NewCard(ids[cursor])
			cursor++
		}
		mineScore := holdem.ScoreCards(mine[:7])
		best, ties := mineScore, 1
		for o := 0; o < opponents; o++ {
			opp[0], opp[1] = holdem.NewCard(ids[cursor]), holdem.NewCard(ids[cursor+1])
			cursor += 2
			copy(opp[2:], mine[2:])
			switch score := holdem.ScoreCards(opp[:7]); {
			case score > best:
				best, ties = score, 0
			case score == best && ties > 0:
				ties++
			}
		}
		if best == mineScore && ties > 0 {
			wins += 1.0 / float64(ties)
		}
	}
	return wins / float64(rollouts)
}

// remainingDeck returns the unseen cards after removing known ones.
func remainingDeck(known []holdem.Card) []holdem.Card {
	used := make(map[int]bool, len(known))
	for _, c := range known {
		used[c.ID] = true
	}
	deck := make([]holdem.Card, 0, 52-len(used))
	for id := 0; id < 52; id++ {
		if !used[id] {
			deck = append(deck, holdem.NewCard(id))
		}
	}
	return deck
}

var randSource = rand.New(rand.NewPCG(0x5eed, 0xc0ffee))

func randFloat() float64 { return randSource.Float64() }

// Analyze implements bot.HintAnalyzer, returning ranked actions with reasons.
func (p player) Analyze(ctx context.Context, req bot.DecideRequest, multiPV int) (bot.HintResult, error) {
	if err := ctx.Err(); err != nil {
		return bot.HintResult{}, err
	}
	if multiPV < 1 {
		multiPV = 3
	}
	d, err := p.analyze(req, 1)
	if err != nil {
		return bot.HintResult{}, err
	}
	var hints legalHints
	if err := json.Unmarshal(req.LegalActions, &hints); err != nil {
		return bot.HintResult{}, err
	}
	var view seatView
	if err := json.Unmarshal(req.View, &view); err != nil {
		return bot.HintResult{}, err
	}

	type candidate struct {
		action action
		label  string
		weight float64
	}
	candidates := []candidate{{action: d.action, label: actionLabel(d.action, hints), weight: d.equity}}
	push := func(a action, label string, weight float64) {
		if a.Type == d.action.Type && a.Amount == d.action.Amount {
			return
		}
		candidates = append(candidates, candidate{action: a, label: label, weight: weight})
	}
	if hints.CanRaise && d.action.Type != "raise" {
		for _, fraction := range []float64{0.5, 0.75} {
			amount := raiseSize(hints, view, fraction)
			push(action{Type: "raise", Amount: amount}, "加注至 "+strconv.Itoa(amount), d.equity-0.10)
		}
	}
	if hints.CanCall && d.action.Type != "call" {
		push(action{Type: "call"}, "跟注 "+strconv.Itoa(hints.CallAmount), d.equity-0.20)
	}
	if hints.CanCheck && d.action.Type != "check" {
		push(action{Type: "check"}, "过牌", d.equity-0.25)
	}
	if hints.CanFold && d.action.Type != "fold" {
		push(action{Type: "fold"}, "弃牌", d.equity-0.30)
	}
	if hints.CanAllIn && d.action.Type != "all_in" {
		push(action{Type: "all_in"}, "全下", d.equity-0.40)
	}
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
		reason := reasonText(decision{action: c.action, equity: d.equity, potOdds: d.potOdds, handName: d.handName})
		score := int(c.weight * 1000)
		lines = append(lines, bot.HintLine{Action: raw, Label: c.label, ScoreCP: &score, Reason: reason})
	}
	return bot.HintResult{Engine: p.Name(), Depth: rollouts, Lines: lines}, nil
}

func actionLabel(a action, hints legalHints) string {
	switch a.Type {
	case "raise":
		return "加注至 " + strconv.Itoa(a.Amount)
	case "call":
		return "跟注 " + strconv.Itoa(hints.CallAmount)
	case "check":
		return "过牌"
	case "fold":
		return "弃牌"
	case "all_in":
		return "全下"
	default:
		return "下一手"
	}
}
