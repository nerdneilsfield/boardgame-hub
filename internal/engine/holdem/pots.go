package holdem

import (
	"slices"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
)

// Pot is one settlement tier with its eligible seats.
type Pot struct {
	Amount   int             `json:"amount"`
	Eligible []engine.SeatID `json:"eligible"`
}

// PotResult is the outcome of resolving one pot.
type PotResult struct {
	Amount  int                   `json:"amount"`
	Winners []engine.SeatID       `json:"winners"`
	Shares  map[engine.SeatID]int `json:"shares"`
}

// Settlement is the full payout of a hand.
type Settlement struct {
	Pots   []PotResult
	Awards map[engine.SeatID]int
	Total  int
}

// handScores maps a seat to its showdown hand. Folded seats are ignored.
type handScores map[engine.SeatID]HandRank

// buildPots splits contributions into a main pot plus one side pot per
// contribution tier. Folded chips stay in the pot but that seat is never
// eligible to win it back.
func buildPots(order []engine.SeatID, contrib map[engine.SeatID]int, folded map[engine.SeatID]bool) []Pot {
	tiers := make([]int, 0, len(order))
	for _, seat := range order {
		if amount := contrib[seat]; amount > 0 {
			tiers = append(tiers, amount)
		}
	}
	slices.Sort(tiers)
	tiers = slices.Compact(tiers)

	var pots []Pot
	prev := 0
	for _, tier := range tiers {
		level := tier - prev
		pot := Pot{Amount: 0, Eligible: []engine.SeatID{}}
		for _, seat := range order {
			if contrib[seat] > prev {
				// Everyone who put money in at this level funds this pot.
				pot.Amount += level
				if !folded[seat] && contrib[seat] >= tier {
					pot.Eligible = append(pot.Eligible, seat)
				}
			}
		}
		if pot.Amount > 0 {
			pots = append(pots, pot)
		}
		prev = tier
	}
	return pots
}

// settlePots resolves every pot for the given order, contributions and scores.
// The dealerSeat only decides which winner receives a remainder chip, and the
// total awarded always equals the total contributed.
func settlePots(order []engine.SeatID, contributor map[engine.SeatID]int, folded map[engine.SeatID]bool, dealerSeat engine.SeatID, scores handScores) Settlement {
	pots := buildPots(order, contributor, folded)
	out := Settlement{Pots: make([]PotResult, 0, len(pots)), Awards: map[engine.SeatID]int{}}
	indexOf := func(seat engine.SeatID) int { return slices.Index(order, seat) }

	for _, pot := range pots {
		result := PotResult{Amount: pot.Amount, Winners: []engine.SeatID{}, Shares: map[engine.SeatID]int{}}
		best := HandRank{Score: -1}
		winners := make([]engine.SeatID, 0, len(pot.Eligible))
		for _, seat := range pot.Eligible {
			rank, ok := scores[seat]
			if !ok {
				continue
			}
			switch {
			case rank.Score > best.Score:
				best, winners = rank, winners[:0]
				winners = append(winners, seat)
			case rank.Score == best.Score:
				winners = append(winners, seat)
			}
		}
		if len(winners) == 0 {
			// Nobody could be scored: a preflop fold-out has fewer than five
			// cards per seat, so scores is empty. The seats eligible for this
			// tier are still the right payees, and paying them keeps a fold
			// winner from losing the pot to an unrelated seat.
			winners = append(winners, pot.Eligible...)
		}
		if len(winners) == 0 {
			// No seat was ever eligible for this tier; hand the chips to the
			// first non-folded seat in order so they never vanish.
			for _, seat := range order {
				if !folded[seat] {
					winners = append(winners, seat)
					break
				}
			}
		}
		share := pot.Amount / len(winners)
		remainder := pot.Amount % len(winners)
		// Order the winners by clockwise distance measured from the seat
		// immediately after the button, so a remainder chip lands on the first
		// winner to the dealer's left rather than on the dealer.
		start := indexOf(dealerSeat)
		if start < 0 {
			start = -1
		}
		dist := func(seat engine.SeatID) int {
			i := indexOf(seat)
			if i < 0 {
				return len(order)
			}
			return ((i-start-1)%len(order) + len(order)) % len(order)
		}
		slices.SortFunc(winners, func(a, b engine.SeatID) int {
			if da, db := dist(a), dist(b); da != db {
				return da - db
			}
			return indexOf(a) - indexOf(b)
		})
		for i, seat := range winners {
			got := share
			if i < remainder {
				got++
			}
			result.Shares[seat] = got
			result.Winners = append(result.Winners, seat)
			out.Awards[seat] += got
		}
		// Keep the winner list presentation-ordered even though payouts used
		// the clockwise order for the remainder.
		out.Pots = append(out.Pots, result)
	}
	for _, pot := range out.Pots {
		out.Total += pot.Amount
	}
	return out
}
