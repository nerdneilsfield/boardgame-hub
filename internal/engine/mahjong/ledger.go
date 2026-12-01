package mahjong

import (
	"slices"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
)

// PotAccount is the explicit ledger account for Riichi riichi-stick deposits.
const PotAccount engine.SeatID = "pot"

// Transfer records a single zero-sum point transfer between two seats (or the pot).
type Transfer struct {
	From   engine.SeatID `json:"from"`
	To     engine.SeatID `json:"to"`
	Amount int           `json:"amount"`
	Cause  string        `json:"cause"`
	Ref    string        `json:"ref,omitempty"`
}

// KanCharge records the original payers so a kong payout can be refunded once.
type KanCharge struct {
	KanID     string     `json:"kanId"`
	Gainer    int        `json:"gainer"`
	Kind      string     `json:"kind"` // minggang, angang, kagang
	Transfers []Transfer `json:"transfers"`
	Refunded  bool       `json:"refunded,omitempty"`
}

func (kc *KanCharge) refund() []Transfer {
	if kc.Refunded {
		return nil
	}
	kc.Refunded = true
	out := make([]Transfer, 0, len(kc.Transfers))
	for _, orig := range kc.Transfers {
		out = append(out, Transfer{
			From: orig.To, To: orig.From, Amount: orig.Amount, Cause: "kan_refund", Ref: kc.KanID,
		})
	}
	return out
}

// applyTransfers applies transfers to scores and pot, returning per-seat net deltas.
func applyTransfers(scores *[seatCount]int, pot *int, seats [seatCount]engine.SeatID, transfers []Transfer) [seatCount]int {
	var deltas [seatCount]int
	for _, tr := range transfers {
		if tr.Amount <= 0 || tr.From == tr.To {
			continue
		}
		if tr.From == PotAccount {
			*pot -= tr.Amount
		} else if idx := slices.Index(seats[:], tr.From); idx >= 0 {
			scores[idx] -= tr.Amount
			deltas[idx] -= tr.Amount
		}
		if tr.To == PotAccount {
			*pot += tr.Amount
		} else if idx := slices.Index(seats[:], tr.To); idx >= 0 {
			scores[idx] += tr.Amount
			deltas[idx] += tr.Amount
		}
	}
	return deltas
}

// TotalPoints returns the sum of all seat scores plus pot (invariant across every hand).
func TotalPoints(scores [seatCount]int, pot int) int {
	total := pot
	for _, sc := range scores {
		total += sc
	}
	return total
}
