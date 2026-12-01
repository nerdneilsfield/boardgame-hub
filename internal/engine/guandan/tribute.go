package guandan

import "slices"

type exchange struct {
	From       int   `json:"from"`
	To         int   `json:"to"`
	Tribute    *Card `json:"tribute"`
	ReturnCard *Card `json:"returnCard"`
}

func (s state) exchangeCards(seat int, giving bool) []int {
	return bestExchangeCards(s.Hands[seat], s.LevelRank, giving, s.Rules.WildcardEnabled, s.Rules.ReturnMaxRank)
}

func (s *state) beginTribute(order []int) {
	head, last := order[0], order[3]
	double := order[1] == teammate(head)
	donors := []int{last}
	if double {
		donors = order[2:]
	}

	s.Turn, s.OpeningSeat = head, head
	var bigJokers int
	for _, donor := range donors {
		for _, id := range s.Hands[donor] {
			if ParseCard(id).Rank == bigJoker {
				bigJokers++
			}
		}
	}
	if bigJokers == 2 {
		s.Resisted = true
		return
	}

	s.Phase = phaseTribute
	for _, donor := range donors {
		s.Exchanges = append(s.Exchanges, exchange{From: donor, To: -1})
	}
	if !double {
		s.Exchanges[0].To = head
	}
}

// bestExchangeCards returns all tied maxima for tribute, all ordinary
// return choices, or all tied minima when no ordinary return is possible.
func bestExchangeCards(hand []int, level int, giving, wildcardEnabled bool, returnMaxRank int) []int {
	var candidates []int
	if !giving {
		for _, id := range hand {
			c := ParseCard(id)
			if wildcardEnabled && wildcard(c, level) {
				continue
			}
			// 标准还贡（≤10）不含任何级牌（级牌牌力 15 > 10）；放宽到 ≤A 时按自然点数放行非王牌。
			allowed := c.Rank <= returnMaxRank
			if returnMaxRank <= 10 {
				allowed = rankStrength(c.Rank, level) <= returnMaxRank
			}
			if allowed {
				candidates = append(candidates, id)
			}
		}
		if len(candidates) != 0 {
			return candidates
		}
	}

	best := -1
	for _, id := range hand {
		card := ParseCard(id)
		if wildcardEnabled && wildcard(card, level) {
			continue
		}
		strength := rankStrength(card.Rank, level)
		if !giving {
			strength = bigJoker + 1 - strength
		}
		if strength > best {
			best = strength
			candidates = candidates[:0]
		}
		if strength == best {
			candidates = append(candidates, id)
		}
	}
	return candidates
}

func (s state) pendingExchange(seat int, giving bool) int {
	for i, x := range s.Exchanges {
		if (giving && x.From == seat && x.Tribute == nil) ||
			(!giving && x.To == seat && x.ReturnCard == nil) {
			return i
		}
	}
	return -1
}

func (s *state) giveTribute(index int, card Card) {
	s.Exchanges[index].Tribute = &card
	for _, x := range s.Exchanges {
		if x.Tribute == nil {
			return
		}
	}

	first := 0
	if len(s.Exchanges) == 2 {
		a, b := s.Exchanges[0], s.Exchanges[1]
		strengthA, strengthB := rankStrength(a.Tribute.Rank, s.LevelRank), rankStrength(b.Tribute.Rank, s.LevelRank)
		if strengthB > strengthA || (strengthA == strengthB && b.From == nextSeat(s.Turn)) {
			first = 1
		}
		s.Exchanges[1-first].To = teammate(s.Turn)
	}
	s.Exchanges[first].To = s.Turn
	s.Turn, s.OpeningSeat = s.Exchanges[first].From, s.Exchanges[first].From
	for _, x := range s.Exchanges {
		s.transfer(x.From, x.To, x.Tribute.ID)
	}
	s.Phase = phaseReturn
}

func (s *state) returnTribute(index int, card Card) {
	x := &s.Exchanges[index]
	x.ReturnCard = &card
	s.transfer(x.To, x.From, card.ID)
	for _, e := range s.Exchanges {
		if e.ReturnCard == nil {
			return
		}
	}
	s.Phase = phasePlaying
}

func (s *state) transfer(from, to, id int) {
	index := slices.Index(s.Hands[from], id)
	s.Hands[from] = slices.Delete(s.Hands[from], index, index+1)
	s.Hands[to] = append(s.Hands[to], id)
}
