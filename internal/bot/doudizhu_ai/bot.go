// Package doudizhu_ai implements heuristic and neural play for classic Dou Dizhu.
package doudizhu_ai

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"

	"github.com/nerdneilsfield/boardgame-hub/internal/bot"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine/doudizhu"
)

const (
	engineName = "斗地主引擎"
	// aceStrength is Dou Dizhu's A; anything at or above it counts as a strong
	// trick for the teammate courtesy pass.
	aceStrength = 14
	// threatCount is the hand size below which an opponent counts as dangerous.
	threatCount = 4
)

type player struct{}

// New returns a stateless Dou Dizhu bot.
func New() bot.Bot { return player{} }

// Name identifies the bot in logs.
func (player) Name() string { return "Dou Dizhu AI" }

type lastPlay struct {
	Seat    engine.SeatID    `json:"seat"`
	Cards   []doudizhu.Card  `json:"cards"`
	Pattern doudizhu.Pattern `json:"pattern"`
}

type seatView struct {
	Phase       string                `json:"phase"`
	Seats       []engine.SeatID       `json:"seats"`
	Hand        []doudizhu.Card       `json:"hand"`
	Kitty       []doudizhu.Card       `json:"kitty"`
	HandCounts  map[engine.SeatID]int `json:"handCounts"`
	Landlord    engine.SeatID         `json:"landlord"`
	LastPlay    *lastPlay             `json:"lastPlay"`
	PassCount   int                   `json:"passCount"`
	PlayHistory []lastPlay            `json:"playHistory"`
}

type legalHints struct {
	Phase       string `json:"phase"`
	AllowedBids []int  `json:"allowedBids"`
	MustLead    bool   `json:"mustLead"`
	CanPass     bool   `json:"canPass"`
}

type bidAction struct {
	Type  string `json:"type"`
	Score int    `json:"score"`
}

type playAction struct {
	Type  string `json:"type"`
	Cards []int  `json:"cards,omitempty"`
}

// Decide returns one legal action for the seat's projected view.
func (player) Decide(ctx context.Context, req bot.DecideRequest) (json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	hints, view, err := parseRequest(req)
	if err != nil {
		return nil, err
	}
	level := min(req.Level, 5)
	if level <= 0 {
		level = 3
	}
	switch hints.Phase {
	case "bidding":
		var bid int
		switch {
		case level >= 4:
			strength, _ := advancedBidStrength(view.Hand)
			bid = allowedBid(hints.AllowedBids, bidTarget(strength, [3]int{5, 8, 11}))
		case level == 1:
			strength := handStrength(view.Hand) - decisionRNG(req.SeatID, view).IntN(4)
			bid = allowedBid(hints.AllowedBids, bidTarget(strength, [3]int{4, 7, 10}))
		default:
			bid = chooseBid(view.Hand, hints.AllowedBids)
		}
		return json.Marshal(bidAction{Type: "bid", Score: bid})
	case "playing":
		pick, err := decidePlay(ctx, req.SeatID, view, hints, level)
		if err != nil {
			return nil, err
		}
		return json.Marshal(actionFor(pick))
	}
	return nil, errors.New("doudizhu seat has nothing to decide")
}

func decidePlay(ctx context.Context, seat engine.SeatID, view seatView, hints legalHints, level int) (doudizhu.Candidate, error) {
	if level <= 2 {
		return casualPlay(seat, view, hints, level)
	}
	if level >= 4 {
		if pick, ok := finishPlay(view); ok {
			return pick, nil
		}
	}
	plays, err := scoreNeural(seat, view, hints)
	if canceled := ctx.Err(); canceled != nil {
		return doudizhu.Candidate{}, canceled
	}
	if err != nil {
		return choosePlay(seat, view, hints)
	}
	switch level {
	case 3:
		plays = plays[:min(4, len(plays))]
		for len(plays) > 1 && plays[0].score-plays[len(plays)-1].score > 8 {
			plays = plays[:len(plays)-1]
		}
		return samplePlay(plays, 1.1*neuralScoreUnit, decisionRNG(seat, view)), nil
	case 4:
		return samplePlay(plays[:min(2, len(plays))], 0.35*neuralScoreUnit, decisionRNG(seat, view)), nil
	default:
		return plays[0].Candidate, nil
	}
}

// A four-logit gap is one unit on the difficulty and hint scale.
const neuralScoreUnit = 4

func decisionRNG(seat engine.SeatID, view seatView) *rand.Rand {
	var hand uint64
	for _, card := range view.Hand {
		hand |= uint64(1) << uint(card.ID)
	}
	stream := uint64(len(view.PlayHistory)*3 + view.PassCount)
	return rand.New(rand.NewPCG(hand, stream*3+uint64(slices.Index(view.Seats, seat)+1)))
}

func samplePlay(plays []scoredPlay, temperature float64, rng *rand.Rand) doudizhu.Candidate {
	if len(plays) == 1 {
		return plays[0].Candidate
	}
	var weights [4]float64
	var total float64
	for i, play := range plays {
		weights[i] = math.Exp((play.score - plays[0].score) / temperature)
		total += weights[i]
	}
	pick := rng.Float64() * total
	for i, weight := range weights[:len(plays)] {
		pick -= weight
		if pick < 0 {
			return plays[i].Candidate
		}
	}
	return plays[len(plays)-1].Candidate
}

func actionFor(pick doudizhu.Candidate) playAction {
	if pick.Pattern.Type == "" {
		return playAction{Type: "pass"}
	}
	return playAction{Type: "play", Cards: pick.Cards}
}

func parseRequest(req bot.DecideRequest) (legalHints, seatView, error) {
	var hints legalHints
	if err := json.Unmarshal(req.LegalActions, &hints); err != nil {
		return hints, seatView{}, err
	}
	var view seatView
	if err := json.Unmarshal(req.View, &view); err != nil {
		return hints, view, err
	}
	if len(view.Hand) == 0 || len(view.Hand) > 20 {
		return hints, view, errors.New("invalid Dou Dizhu hand view")
	}
	return hints, view, nil
}

// handStrength follows the classic bid heuristic: jokers and twos dominate,
// bombs add a full tier and aces add garnish.
func handStrength(hand []doudizhu.Card) int {
	var counts [17]int
	score := 0
	for _, card := range hand {
		counts[card.Rank]++
		switch card.Rank {
		case 16:
			score += 4
		case 15:
			score += 3
		case 2:
			score += 2
		case 14:
			score++
		}
	}
	for rank := 2; rank <= 14; rank++ {
		if counts[rank] == 4 {
			score += 5
		}
	}
	return score
}

// chooseBid maps hand strength onto the strongest bid the table still allows.
func chooseBid(hand []doudizhu.Card, allowed []int) int {
	return allowedBid(allowed, bidTarget(handStrength(hand), [3]int{4, 7, 10}))
}

func bidTarget(strength int, thresholds [3]int) int {
	switch {
	case strength >= thresholds[2]:
		return 3
	case strength >= thresholds[1]:
		return 2
	case strength >= thresholds[0]:
		return 1
	}
	return 0
}

func allowedBid(allowed []int, want int) int {
	best := -1
	for _, bid := range allowed {
		if bid <= want && bid > best {
			best = bid
		}
	}
	if best >= 0 {
		return best
	}
	if len(allowed) != 0 {
		return allowed[0]
	}
	return 0
}

func casualPlay(seat engine.SeatID, view seatView, hints legalHints, level int) (doudizhu.Candidate, error) {
	if level == 2 && hints.CanPass && courteousPass(seat, view) {
		return doudizhu.Candidate{}, nil
	}
	cands := doudizhu.Candidates(view.Hand, previousPattern(view))
	plays := make([]scoredPlay, 0, len(cands))
	for _, c := range cands {
		if c.Pattern.BombTier > 0 {
			continue
		}
		cost := c.Pattern.MainRank + breakage(c, view.Hand)
		if hints.MustLead {
			cost = leadCost(c, view.Hand)
		}
		plays = append(plays, scoredPlay{Candidate: c, score: -float64(cost)})
	}
	if len(plays) == 0 {
		if hints.CanPass && (len(cands) == 0 || !opponentUrgent(seat, view)) {
			return doudizhu.Candidate{}, nil
		}
		if len(cands) == 0 {
			return doudizhu.Candidate{}, errors.New("no legal Dou Dizhu play")
		}
		return cands[0], nil
	}
	slices.SortStableFunc(plays, func(a, b scoredPlay) int { return cmp.Compare(b.score, a.score) })
	if level == 1 {
		return samplePlay(plays[:min(4, len(plays))], 55, decisionRNG(seat, view)), nil
	}
	return samplePlay(plays[:min(2, len(plays))], 6, decisionRNG(seat, view)), nil
}

func previousPattern(view seatView) doudizhu.Pattern {
	if view.LastPlay != nil {
		return view.LastPlay.Pattern
	}
	return doudizhu.Pattern{}
}

func finishPlay(view seatView) (doudizhu.Candidate, bool) {
	pattern, ok := doudizhu.EvalPattern(view.Hand)
	if !ok || !doudizhu.CanBeat(previousPattern(view), pattern) {
		return doudizhu.Candidate{}, false
	}
	ids := make([]int, len(view.Hand))
	for i, card := range view.Hand {
		ids[i] = card.ID
	}
	slices.Sort(ids)
	return doudizhu.Candidate{Cards: ids, Pattern: pattern}, true
}

// choosePlay returns the best candidate, or an empty pattern meaning pass.
func choosePlay(seat engine.SeatID, view seatView, hints legalHints) (doudizhu.Candidate, error) {
	cands := doudizhu.Candidates(view.Hand, previousPattern(view))
	if len(cands) == 0 {
		if hints.CanPass {
			return doudizhu.Candidate{}, nil
		}
		return doudizhu.Candidate{}, errors.New("no legal Dou Dizhu play")
	}
	// Emptying the hand always wins the race, bomb or not.
	if winning, ok := finisher(cands, len(view.Hand)); ok {
		return winning, nil
	}
	if hints.MustLead {
		return bestLead(cands, view.Hand), nil
	}
	if hints.CanPass && courteousPass(seat, view) {
		return doudizhu.Candidate{}, nil
	}
	if pick, ok := cheapestFollow(cands); ok {
		return pick, nil
	}
	if hints.CanPass && !opponentUrgent(seat, view) {
		return doudizhu.Candidate{}, nil
	}
	// Only bombs are left and the opponent is running away, so spend the
	// cheapest one rather than idle.
	best := cands[0]
	for _, c := range cands[1:] {
		if lessPlay(c, best) {
			best = c
		}
	}
	return best, nil
}

func finisher(cands []doudizhu.Candidate, handSize int) (doudizhu.Candidate, bool) {
	for _, c := range cands {
		if len(c.Cards) == handSize {
			return c, true
		}
	}
	return doudizhu.Candidate{}, false
}

// bestLead sheds a multi-card structure while keeping bombs, twos and jokers.
func bestLead(cands []doudizhu.Candidate, hand []doudizhu.Card) doudizhu.Candidate {
	best := cands[0]
	bestCost := leadCost(best, hand)
	for _, c := range cands[1:] {
		if cost := leadCost(c, hand); cost < bestCost {
			best, bestCost = c, cost
		}
	}
	return best
}

func leadCost(c doudizhu.Candidate, hand []doudizhu.Card) int {
	cost := (len(hand) - len(c.Cards)) * 12
	cost += breakage(c, hand)
	if c.Pattern.BombTier > 0 {
		cost += 260
	}
	return cost
}

// cheapestFollow picks the lowest-ranked non-bomb answer.
func cheapestFollow(cands []doudizhu.Candidate) (doudizhu.Candidate, bool) {
	var best doudizhu.Candidate
	found := false
	for _, c := range cands {
		if c.Pattern.BombTier > 0 {
			continue
		}
		if !found || lessPlay(c, best) {
			best, found = c, true
		}
	}
	return best, found
}

func lessPlay(a, b doudizhu.Candidate) bool {
	if a.Pattern.MainRank != b.Pattern.MainRank {
		return a.Pattern.MainRank < b.Pattern.MainRank
	}
	return len(a.Cards) < len(b.Cards)
}

// breakage penalises spending jokers, twos or shattering four-of-a-kind sets.
func breakage(c doudizhu.Candidate, hand []doudizhu.Card) int {
	var handCount [17]int
	for _, card := range hand {
		handCount[card.Rank]++
	}
	var used [17]int
	penalty := 0
	for _, id := range c.Cards {
		rank := doudizhu.ParseCard(id).Rank
		used[rank]++
		switch {
		case rank >= 15:
			penalty += 14
		case rank == 2:
			penalty += 6
		}
	}
	for rank := 2; rank <= 14; rank++ {
		if handCount[rank] == 4 && used[rank] > 0 && used[rank] < 4 {
			penalty += 26
		}
	}
	return penalty
}

// courteousPass yields the trick when a peasant teammate is already running
// away with it, or when the teammate holds a strong, short hand.
func courteousPass(seat engine.SeatID, view seatView) bool {
	if view.LastPlay == nil || view.Landlord == "" {
		return false
	}
	if seat == view.Landlord || view.LastPlay.Seat == view.Landlord {
		return false
	}
	if view.LastPlay.Seat == seat {
		return false
	}
	total := view.HandCounts[view.LastPlay.Seat]
	strong := view.LastPlay.Pattern.BombTier > 0 || view.LastPlay.Pattern.MainRank >= aceStrength
	return total <= threatCount || strong
}

// opponentUrgent reports whether someone on the other side is about to finish.
func opponentUrgent(seat engine.SeatID, view seatView) bool {
	for _, opponent := range view.Seats {
		if opponent == seat || sameSide(seat, opponent, view.Landlord) {
			continue
		}
		if view.HandCounts[opponent] <= threatCount {
			return true
		}
	}
	return false
}

func sameSide(a, b, landlord engine.SeatID) bool {
	if a == landlord || b == landlord {
		return a == b
	}
	return true
}

// Analyze ranks the best few options with Chinese labels for the hint panel.
func (player) Analyze(ctx context.Context, req bot.DecideRequest, multiPV int) (bot.HintResult, error) {
	if err := ctx.Err(); err != nil {
		return bot.HintResult{}, err
	}
	hints, view, err := parseRequest(req)
	if err != nil {
		return bot.HintResult{}, err
	}
	if multiPV <= 0 {
		multiPV = 3
	}
	multiPV = min(multiPV, 3)
	result := bot.HintResult{Engine: engineName, Depth: 1}
	switch hints.Phase {
	case "bidding":
		result.Lines = bidLines(view.Hand, hints.AllowedBids, multiPV)
	case "playing":
		plays, err := scoreNeural(req.SeatID, view, hints)
		if canceled := ctx.Err(); canceled != nil {
			return bot.HintResult{}, canceled
		}
		if err != nil {
			result.Lines = playLines(req.SeatID, view, hints, multiPV)
		} else {
			result.Lines = neuralLines(req.SeatID, view, plays, multiPV)
		}
	default:
		return result, nil
	}
	return result, nil
}

func bidLines(hand []doudizhu.Card, allowed []int, multiPV int) []bot.HintLine {
	strength, steps := advancedBidStrength(hand)
	target := bidTarget(strength, [3]int{5, 8, 11})
	best := allowedBid(allowed, target)
	reason := "约 " + strconv.Itoa(steps) + " 手走完，综合大小王、2 和炸弹评估叫分"
	bids := slices.Clone(allowed)
	slices.SortFunc(bids, func(a, b int) int {
		if a == b {
			return 0
		}
		if a == best {
			return -1
		}
		if b == best {
			return 1
		}
		cost := func(bid int) int { return max(target-bid, 2*(bid-target)) }
		return cmp.Compare(cost(a), cost(b))
	})
	lines := make([]bot.HintLine, 0, min(multiPV, len(bids)))
	for _, bid := range bids[:min(multiPV, len(bids))] {
		label := "不叫"
		if bid > 0 {
			label = "叫 " + strconv.Itoa(bid) + " 分"
		}
		action, _ := json.Marshal(bidAction{Type: "bid", Score: bid})
		lines = append(lines, bot.HintLine{Action: action, Label: label, Reason: reason})
	}
	return lines
}

func neuralLines(seat engine.SeatID, view seatView, plays []scoredPlay, multiPV int) []bot.HintLine {
	lines := make([]bot.HintLine, 0, multiPV)
	finisher, wins := finishPlay(view)
	prev := previousPattern(view)
	if wins {
		action, _ := json.Marshal(actionFor(finisher))
		label, _ := describe(finisher, prev)
		score := 100
		lines = append(lines, bot.HintLine{Action: action, Label: label, Reason: "一手出完，直接取胜", ScoreCP: &score})
	}
	for _, play := range plays {
		if len(lines) == multiPV {
			break
		}
		if wins && slices.Equal(play.Cards, finisher.Cards) {
			continue
		}
		label := "不出"
		reason := "暂让出牌权，保留手中的组合"
		switch {
		case play.Pattern.Type == "" && courteousPass(seat, view):
			reason = "队友掌握牌权，让队友继续走牌"
		case play.Pattern.Type != "":
			label, reason = describe(play.Candidate, prev)
		}
		action, _ := json.Marshal(actionFor(play.Candidate))
		score := int(math.Round(100 * (play.score - plays[0].score) / neuralScoreUnit))
		lines = append(lines, bot.HintLine{Action: action, Label: label, Reason: reason, ScoreCP: &score})
	}
	return lines
}

func playLines(seat engine.SeatID, view seatView, hints legalHints, multiPV int) []bot.HintLine {
	var prev doudizhu.Pattern
	if view.LastPlay != nil {
		prev = view.LastPlay.Pattern
	}
	cands := doudizhu.Candidates(view.Hand, prev)
	lines := make([]bot.HintLine, 0, multiPV+1)
	for _, c := range rankCandidates(cands, view.Hand) {
		action, marshalErr := json.Marshal(playAction{Type: "play", Cards: c.Cards})
		if marshalErr != nil {
			continue
		}
		label, reason := describe(c, prev)
		lines = append(lines, bot.HintLine{Action: action, Label: label, Reason: reason, ScoreCP: hintScore(c)})
		if len(lines) == multiPV-1 && hints.CanPass {
			break
		}
		if len(lines) >= multiPV {
			break
		}
	}
	if hints.CanPass && len(lines) < multiPV {
		action, _ := json.Marshal(playAction{Type: "pass"})
		label, reason := "不出", passReason(seat, view)
		lines = append(lines, bot.HintLine{Action: action, Label: label, Reason: reason})
	}
	return lines
}

// rankCandidates orders plays by how cheaply they shed cards.
func rankCandidates(cands []doudizhu.Candidate, hand []doudizhu.Card) []doudizhu.Candidate {
	ranked := slices.Clone(cands)
	slices.SortFunc(ranked, func(a, b doudizhu.Candidate) int {
		if d := leadCost(a, hand) - leadCost(b, hand); d != 0 {
			return d
		}
		if lessPlay(a, b) {
			return -1
		}
		if lessPlay(b, a) {
			return 1
		}
		return 0
	})
	return ranked
}

func hintScore(c doudizhu.Candidate) *int {
	value := (len(c.Cards)*4 - c.Pattern.MainRank) * 10
	return &value
}

func passReason(seat engine.SeatID, view seatView) string {
	if courteousPass(seat, view) {
		return "队友领先且手牌已少，让队友尽快走完"
	}
	if opponentUrgent(seat, view) {
		return "对手已逼近出完，保留炸弹与高分牌"
	}
	return "压不过当前牌型，保留实力"
}

func describe(c doudizhu.Candidate, prev doudizhu.Pattern) (string, string) {
	label := typeName(c.Pattern.Type) + " " + cardText(c)
	reason := "顺出多张牌型，先走小牌"
	switch {
	case prev.Type != "" && c.Pattern.BombTier > 0:
		reason = "以炸弹强行反压，夺回出牌权"
	case c.Pattern.BombTier > 0:
		reason = "炸弹开路，双倍倍数"
	case prev.Type != "":
		reason = "以最小代价压过，保留炸弹与王"
	}
	return label, reason
}

func typeName(kind string) string {
	switch kind {
	case doudizhu.TypeSingle:
		return "单张"
	case doudizhu.TypePair:
		return "对子"
	case doudizhu.TypeTriple:
		return "三张"
	case doudizhu.TypeTripleSingle:
		return "三带一"
	case doudizhu.TypeTriplePair:
		return "三带对"
	case doudizhu.TypeStraight:
		return "顺子"
	case doudizhu.TypePairStraight:
		return "连对"
	case doudizhu.TypeAirplane:
		return "飞机"
	case doudizhu.TypeAirplaneSingles:
		return "飞机带单"
	case doudizhu.TypeAirplanePairs:
		return "飞机带对"
	case doudizhu.TypeFourTwoSingles:
		return "四带二"
	case doudizhu.TypeFourTwoPairs:
		return "四带二对"
	case doudizhu.TypeBomb:
		return "炸弹"
	case doudizhu.TypeRocket:
		return "王炸"
	}
	return kind
}

// cardText renders the ranks present, grouping repeats in x8 style.
func cardText(c doudizhu.Candidate) string {
	if text, ok := runText(c); ok {
		return text
	}
	var order []int
	var counts [17]int
	for _, id := range c.Cards {
		rank := doudizhu.ParseCard(id).Rank
		if counts[rank] == 0 {
			order = append(order, rank)
		}
		counts[rank]++
	}
	slices.SortFunc(order, func(a, b int) int {
		if counts[a] != counts[b] {
			return counts[b] - counts[a]
		}
		return a - b
	})
	parts := make([]string, 0, len(order))
	for _, rank := range order {
		parts = append(parts, strings.Repeat(face(rank), counts[rank]))
	}
	return strings.Join(parts, "+")
}

// runText formats sequence shapes as ranges so 顺子 reads "3-7".
func runText(c doudizhu.Candidate) (string, bool) {
	if len(c.Cards) == 0 {
		return "", false
	}
	var ranks []int
	for _, id := range c.Cards {
		rank := doudizhu.ParseCard(id).Rank
		if !slices.Contains(ranks, rank) {
			ranks = append(ranks, rank)
		}
	}
	slices.Sort(ranks)
	first, last := face(ranks[0]), face(ranks[len(ranks)-1])
	switch c.Pattern.Type {
	case doudizhu.TypeStraight:
		return first + "-" + last, true
	case doudizhu.TypePairStraight:
		return first + first + "-" + last + last, true
	case doudizhu.TypeAirplane:
		return strings.Repeat(first, 3) + "-" + strings.Repeat(last, 3), true
	case doudizhu.TypeRocket:
		return "大小王", true
	}
	return "", false
}

func face(rank int) string {
	switch rank {
	case 11:
		return "J"
	case 12:
		return "Q"
	case 13:
		return "K"
	case 14:
		return "A"
	case 15:
		return "小王"
	case 16:
		return "大王"
	}
	return strconv.Itoa(rank)
}
