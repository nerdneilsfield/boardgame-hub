package holdem_ai

import (
	"slices"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine/holdem"
)

// Preflop hand classes: 13 pocket pairs, 78 suited, 78 offsuit = 169.
const (
	numClasses  = 169
	numRanks    = 13
	minRank     = 2
	maxRank     = 14
	suitedOff   = 13
	offsuitOff  = 91
	minBigBlind = 1
)

// classIndex maps (hi, lo, suited) onto the canonical 169-class index:
//
//	 0..12  pairs   AA..22    (hi == lo)
//	13..90  suited  AKs..32s  (hi > lo, same suit)
//	91..168 offsuit AKo..32o  (hi > lo, different suits)
//
// Rows are ordered by the high card descending: the ace row holds AK..A2, the
// king row KQ..K2, and so on down to the deuce row, which is empty.
func classIndex(hi, lo int, suited bool) int {
	hi -= minRank
	lo -= minRank
	switch {
	case hi == lo:
		return numRanks - 1 - hi
	case suited:
		return suitedOff + rowOffset(hi) + (hi - 1 - lo)
	default:
		return offsuitOff + rowOffset(hi) + (hi - 1 - lo)
	}
}

// rowOffset is the index of the first class whose high card is hi: the sum of
// the widths (12, 11, ...) of every taller row.
func rowOffset(hi int) int { return 78 - hi*(hi+1)/2 }

// classOf reduces a two-card hand to its canonical class index.
func classOf(a, b holdem.Card) int {
	hi, lo := max(a.Rank, b.Rank), min(a.Rank, b.Rank)
	return classIndex(hi, lo, a.Suit == b.Suit)
}

// classShape reports whether a class is a pocket pair and its two ranks.
func classShape(idx int) (pair bool, hi int, lo int) {
	switch {
	case idx < numRanks:
		r := maxRank - idx
		return true, r, r
	case idx < offsuitOff:
		hi, lo := shapeOf(idx - suitedOff)
		return false, hi + minRank, lo + minRank
	default:
		hi, lo := shapeOf(idx - offsuitOff)
		return false, hi + minRank, lo + minRank
	}
}

// shapeOf inverts the triangular row layout into 0-based (high, low) cards.
func shapeOf(idx int) (int, int) {
	for h := numRanks - 1; h >= 1; h-- {
		if idx < h {
			return h, h - 1 - idx
		}
		idx -= h
	}
	return numRanks - 1, numRanks - 2
}

// className renders a class index as e.g. "AA", "AKs" or "72o".
func className(idx int) string {
	pair, hi, lo := classShape(idx)
	if pair {
		return holdem.RankName(hi) + holdem.RankName(hi)
	}
	tag := "o"
	if idx < offsuitOff {
		tag = "s"
	}
	return holdem.RankName(hi) + holdem.RankName(lo) + tag
}

// classStrength is the base 0..100 preflop strength of every class, fitted to
// real heads-up all-in equity with a playability tilt. Pocket pairs run almost
// linearly from 22 (≈50%) to AA (≈85%); non-pairs are built from the high
// card, the low card, connectedness and suitedness, so AKs lands just above
// the mid pairs (it plays better postflop) and junk offsuit hands sit near 30.
func classStrength(idx int) float64 {
	pair, hi, lo := classShape(idx)
	if pair {
		t := float64(hi-minRank) / float64(numRanks-1)
		return 50 + 35*t
	}
	big := float64(hi-minRank) / float64(numRanks-1)
	small := float64(lo-minRank) / float64(numRanks-1)
	equity := 30 + 20*big + 10*small
	switch hi - lo {
	case 1:
		equity += 5
	case 2:
		equity += 2.5
	case 3:
		equity++
	}
	if idx < offsuitOff {
		equity += 6
	}
	// AKs gets a small playability nudge so it ranks above 88, matching how
	// the hand is actually valued beyond raw equity.
	if hi == maxRank && lo == maxRank-1 && idx < offsuitOff {
		equity += 2
	}
	return min(100, equity)
}

// classCombos counts the concrete hole-card combinations in a class.
func classCombos(idx int) int {
	switch {
	case idx < numRanks:
		return 6
	case idx < offsuitOff:
		return 4
	default:
		return 12
	}
}

// Position relative to the dealer button among seats that can still act.
type Position int

// Positions in postflop action order, from the button backwards.
const (
	// PosBTN is the button (acts last postflop).
	PosBTN Position = iota
	PosCO
	PosMP
	PosUTG
	PosSB
	PosBB
)

// String renders the position in poker shorthand.
func (p Position) String() string {
	return [...]string{"BTN", "CO", "MP", "UTG", "SB", "BB"}[p]
}

// seatOrder lists the seats clockwise from the cutoff (right of the dealer)
// back around to the button, which is the order in which postflop action
// proceeds: cutoff, middle position, ..., big blind, small blind, button.
func seatOrder(view seatView) []string {
	order := make([]string, 0, len(view.Seats))
	d := slices.Index(view.Seats, view.DealerSeat)
	if d < 0 {
		return append(order, view.Seats...)
	}
	n := len(view.Seats)
	for step := 1; step <= n; step++ {
		order = append(order, view.Seats[(d-step+n)%n])
	}
	return order
}

// positionOf resolves a seat's position from the view's seating and the seats
// still able to act. Heads-up is the dealer-small-blind case, so the button IS
// the small blind and reports as BTN; the other seat is the big blind.
func positionOf(view seatView, seat string, active []string) Position {
	switch {
	case seat == view.BigBlindSeat:
		return PosBB
	case len(active) <= 2:
		if seat == view.DealerSeat {
			return PosBTN
		}
		return PosBB
	case seat == view.DealerSeat:
		return PosBTN
	case seat == view.SmallBlindSeat:
		return PosSB
	}
	// order lists the seats clockwise starting left of the dealer, so the
	// first entry after the button is the cutoff and each further index is
	// one seat earlier; the dealer itself is the last entry.
	order := seatOrder(view)
	steps := slices.Index(order, seat) + 1
	switch steps {
	case 1:
		return PosCO
	case 2:
		return PosMP
	default:
		return PosUTG
	}
}

// preflopPrior scales a class's strength by position, player count and stack
// depth. widen above 1 widens the playable range, below 1 tightens it.
type preflopPrior struct {
	widen    float64
	pushFold bool
}

// computePrior derives the position × players × effective-stack prior.
func computePrior(pos Position, players int, effBB float64) preflopPrior {
	widen := 1.0
	switch pos {
	case PosBTN:
		widen += 0.18
	case PosCO:
		widen += 0.10
	case PosMP:
		widen += 0.02
	case PosUTG:
		widen -= 0.08
	case PosSB:
		widen += 0.04
	case PosBB:
		widen += 0.12
	}
	switch {
	case players <= 2:
		widen += 0.30
	case players <= 4:
		widen += 0.12
	}
	if effBB <= 14 {
		// Short stacks favour shovable shapes over suited connectors.
		widen -= 0.05
	}
	return preflopPrior{widen: widen, pushFold: effBB <= 14}
}

// shoveThreshold is the minimum class strength worth shoving in push/fold.
func (p preflopPrior) shoveThreshold() float64 {
	if !p.pushFold {
		return 0
	}
	return 52
}
