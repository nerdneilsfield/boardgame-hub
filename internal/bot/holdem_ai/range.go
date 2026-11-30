package holdem_ai

import (
	"math"
	"slices"
	"strconv"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine/holdem"
)

// opponentRange is the posterior belief about one opponent's hole cards.
type opponentRange struct {
	seat string
	// weights[class] is the relative posterior mass of each preflop class.
	weights [numClasses]float64
	// aggression and calls count actions per street; the ratio drives both
	// fold equity and how strongly postflop samples favour connected hands.
	aggression map[string]int
	calls      map[string]int
	// rangeScore is the mean class strength under the posterior.
	rangeScore float64
	// opened and threeBet record preflop initiative.
	opened   bool
	threeBet bool
}

// rangeTracker holds one range per live opponent.
type rangeTracker map[string]*opponentRange

// newOpponentRange starts every class at its natural combo frequency.
func newOpponentRange(seat string) *opponentRange {
	r := &opponentRange{seat: seat, aggression: map[string]int{}, calls: map[string]int{}}
	for c := range r.weights {
		r.weights[c] = float64(classCombos(c))
	}
	r.normalize()
	return r
}

// normalize rescales the weights to sum to one and refreshes rangeScore.
func (r *opponentRange) normalize() {
	total := 0.0
	for _, w := range r.weights {
		total += w
	}
	if total <= 0 {
		for c := range r.weights {
			r.weights[c] = float64(classCombos(c)) / 1326
		}
		total = 1
	}
	score := 0.0
	for c, w := range r.weights {
		r.weights[c] = w / total
		score += r.weights[c] * classStrength(c)
	}
	r.rangeScore = score
}

// sharpen multiplies every class by (strength/50)^power: positive power moves
// mass toward the top of the range, negative toward the bottom.
func (r *opponentRange) sharpen(power float64) {
	if power == 0 {
		return
	}
	for c, w := range r.weights {
		if w <= 0 {
			continue
		}
		s := math.Max(classStrength(c)/50, 0.3)
		r.weights[c] = w * math.Pow(s, power)
	}
	r.normalize()
}

// capMonsters scales down the strongest classes, modelling an opponent who
// would usually have reraised with them instead of the line actually taken.
func (r *opponentRange) capMonsters(from float64, keep float64) {
	for c, w := range r.weights {
		if classStrength(c) >= from {
			r.weights[c] = w * keep
		}
	}
	r.normalize()
}

// dropTrash zeroes the classes too weak to have reached this node.
func (r *opponentRange) dropTrash(below float64) {
	for c := range r.weights {
		if classStrength(c) < below {
			r.weights[c] = 0
		}
	}
	r.normalize()
}

// totalAggression sums raises across every street.
func (r *opponentRange) totalAggression() int {
	n := 0
	for _, v := range r.aggression {
		n += v
	}
	return n
}

// buildRanges replays view.HandActions in order and returns a tracker with one
// entry per live opponent. Only public information is used. postflop scales
// how much later-street actions narrow the ranges: 0 reads preflop only, 0.4
// is the middle tier's light postflop read, and 1 is the full-street Bayesian
// model used by the top tiers.
//
// Heads-up is handled by the per-action softening inside the appliers: a
// two-player raise is a much weaker signal than a full-ring one.
func buildRanges(view seatView, hero string, postflop float64) rangeTracker {
	tracker := rangeTracker{}
	for _, seat := range liveOpponents(view, hero) {
		tracker[seat] = newOpponentRange(seat)
	}
	for _, act := range view.HandActions {
		r, ok := tracker[act.Seat]
		if !ok {
			continue
		}
		if act.Street == "preflop" {
			applyPreflopAction(r, act, view)
		} else if postflop > 0 {
			applyPostflopAction(r, act, view, postflop)
		}
	}
	return tracker
}

// liveOpponents lists the seats still in the hand against the hero.
func liveOpponents(view seatView, hero string) []string {
	live := make([]string, 0, len(view.Seats))
	for _, seat := range view.Seats {
		if seat == hero {
			continue
		}
		info, ok := view.Players[seat]
		if !ok || info.Eliminated || info.Folded {
			continue
		}
		live = append(live, seat)
	}
	return live
}

// applyPreflopAction narrows the range on preflop raises, calls and limps.
//
// Heads-up needs far gentler narrowing than a full table: every two cards can
// be opened from the button, so a raise says much less about the hand, and
// dropping "trash" would remove most of a real heads-up range.
func applyPreflopAction(r *opponentRange, act handAction, view seatView) {
	active := append(liveOpponents(view, act.Seat), act.Seat)
	pos := positionOf(view, act.Seat, active)
	short := effectiveStackBB(view, act.Seat) <= 14
	headsUp := len(active) <= 2
	switch act.Type {
	case "raise", "all_in":
		if !r.opened {
			// Open-raise: BTN/CO/SB open wide, UTG/MP open tight; short
			// stacks open looser because they are closer to push/fold.
			r.opened = true
			power := openPower(pos)
			if headsUp {
				power *= 0.12
			}
			if short {
				power *= 0.8
			}
			r.sharpen(power)
			if !headsUp {
				r.dropTrash(openTrashFloor(pos, len(active), short))
			}
		} else {
			// 3-bet and beyond: only the top of the range continues.
			r.threeBet = true
			power := 8.0
			if headsUp {
				power = 2.0
			}
			r.sharpen(power)
			if !headsUp {
				r.dropTrash(62)
			}
		}
		r.aggression["preflop"]++
	case "call", "check":
		// Limp or flat call: cap monsters (they would have raised) while
		// removing the bottom trash that would not have entered. Heads-up
		// callers trap with big pairs often enough that the cap is skipped.
		if !headsUp {
			r.capMonsters(88, 0.35)
			r.dropTrash(limpTrashFloor(pos, len(active), short))
		}
		r.calls["preflop"]++
	}
}

// applyPostflopAction records per-street aggression and tilts the range toward
// hands that connect with a board on which an opponent chose to be aggressive.
func applyPostflopAction(r *opponentRange, act handAction, view seatView, scale float64) {
	texture := classifyBoard(view.Community)
	switch act.Type {
	case "raise", "all_in", "bet":
		r.aggression[act.Street]++
		switch {
		case texture.paired:
			// Raising into a paired board needs a real hand.
			r.sharpen(3.5 * scale)
		case texture.wet:
			// Wet boards let draws and made hands both raise; narrow less.
			r.sharpen(1.6 * scale)
		default:
			r.sharpen(2.8 * scale)
		}
	case "call":
		r.calls[act.Street]++
		// A call keeps medium-strength hands; it does not roar into the top.
		r.capMonsters(90, 1-0.3*scale)
	case "check":
		if !texture.wet {
			r.capMonsters(92, 1-0.2*scale)
		}
	}
}

// openPower is how sharply an open-raise from each position narrows a range.
func openPower(pos Position) float64 {
	switch pos {
	case PosBTN:
		return 3.0
	case PosCO:
		return 3.6
	case PosSB:
		return 2.8
	case PosBB:
		return 4.2
	case PosMP:
		return 4.6
	default:
		return 5.4
	}
}

// openTrashFloor is how weak a class can be and still open-raise.
func openTrashFloor(pos Position, players int, short bool) float64 {
	floor := 55.0
	switch pos {
	case PosBTN:
		floor = 38
	case PosCO:
		floor = 44
	case PosSB:
		floor = 36
	case PosBB:
		floor = 50
	case PosMP:
		floor = 52
	case PosUTG:
		floor = 58
	}
	if players <= 2 {
		floor -= 10
	}
	if short {
		floor -= 4
	}
	return floor
}

// limpTrashFloor is how weak a class can be and still limp or flat call.
func limpTrashFloor(pos Position, players int, short bool) float64 {
	floor := 50.0
	switch pos {
	case PosBTN:
		floor = 42
	case PosSB:
		floor = 40
	case PosBB:
		floor = 30
	}
	if players <= 2 {
		floor -= 8
	}
	if short {
		floor -= 4
	}
	return floor
}

// effectiveStackBB is the smaller of a seat's remaining chips and the largest
// opposing stack, in big blinds.
func effectiveStackBB(view seatView, seat string) float64 {
	info, ok := view.Players[seat]
	if !ok || view.BigBlind <= 0 {
		return 100
	}
	stack := info.Stack + info.StreetBet
	largest := 0
	for other, o := range view.Players {
		if other != seat && !o.Eliminated && o.Stack > largest {
			largest = o.Stack
		}
	}
	if largest > 0 {
		stack = min(stack, largest)
	}
	return float64(stack) / float64(view.BigBlind)
}

// boardTexture summarises how the community cards connect.
type boardTexture struct {
	wet    bool
	paired bool
	// maxSuit is the number of board cards sharing the most common suit.
	maxSuit int
}

// classifyBoard classifies the board for range weighting and draw detection.
func classifyBoard(board []holdem.Card) boardTexture {
	if len(board) == 0 {
		return boardTexture{}
	}
	var t boardTexture
	suits := map[string]int{}
	seen := map[int]int{}
	ranks := make([]int, 0, len(board))
	for _, c := range board {
		suits[c.Suit]++
		seen[c.Rank]++
		ranks = append(ranks, c.Rank)
	}
	for _, n := range suits {
		t.maxSuit = max(t.maxSuit, n)
	}
	for _, n := range seen {
		if n >= 2 {
			t.paired = true
		}
	}
	slices.Sort(ranks)
	// Connected: the spread of ranks is small enough that straights matter.
	t.wet = t.maxSuit >= 2 || (len(ranks) >= 3 && ranks[len(ranks)-1]-ranks[0] <= 4)
	return t
}

// describe renders the range in Chinese for the tactical-assist reason text.
func (r *opponentRange) describe() string {
	label := "中等"
	switch {
	case r.rangeScore >= 70:
		label = "偏强"
	case r.rangeScore < 45:
		label = "偏弱"
	}
	return "对手范围" + label + "（强度 " + strconv.Itoa(int(r.rangeScore+0.5)) + "）"
}
