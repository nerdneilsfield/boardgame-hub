package holdem_ai

import (
	"math/rand/v2"
	"slices"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine/holdem"
)

// comboTable expands every class into its concrete two-card combos so the
// sampler can draw a class by weight and then a combo by blocker availability.
type comboTable struct {
	// combos[c] lists the card-id pairs belonging to class c.
	combos [numClasses][12][2]int
	count  [numClasses]int
}

var globalCombos = buildComboTable()

// buildComboTable enumerates all 1326 hole-card combinations once.
func buildComboTable() *comboTable {
	t := &comboTable{}
	for a := 0; a < 52; a++ {
		for b := a + 1; b < 52; b++ {
			c := classOf(holdem.NewCard(a), holdem.NewCard(b))
			t.combos[c][t.count[c]] = [2]int{a, b}
			t.count[c]++
		}
	}
	return t
}

// sampler holds the per-decision scratch state so the rollout loop never
// allocates: a 64-bit blocker mask, an O(1) swap-remove deck, and one
// cumulative weight table per live opponent.
type sampler struct {
	rng     *rand.Rand
	used    uint64
	deck    [52]int
	deckLen int
	// ranges[o] is opponent o's cumulative class table (nil = uniform).
	ranges [][numClasses]float64
	totals []float64
	// board and boardLen let the sampler test whether a drawn hand connects
	// with the current board.
	board    [5]holdem.Card
	boardLen int
	// connectBias[o] is how strongly opponent o's postflop aggression forces
	// its sampled hands to connect with the board (0 = no filtering).
	connectBias []float64
}

// newSampler builds the sampler from the hero's known cards and prepares one
// cumulative table per opponent. Class weights are renormalised against the
// blocked combos here, once, instead of inside the rollout loop.
func newSampler(rng *rand.Rand, known, board []holdem.Card, opponents []string, ranges rangeTracker, weighted bool) *sampler {
	s := &sampler{rng: rng, boardLen: len(board)}
	copy(s.board[:], board)
	for _, c := range known {
		s.used |= 1 << uint(c.ID)
	}
	for id := 0; id < 52; id++ {
		if !s.usedCard(id) {
			s.deck[s.deckLen] = id
			s.deckLen++
		}
	}
	s.ranges = make([][numClasses]float64, len(opponents))
	s.totals = make([]float64, len(opponents))
	s.connectBias = make([]float64, len(opponents))
	for o, seat := range opponents {
		r := ranges[seat]
		if r != nil && len(board) >= 3 {
			// An opponent who raised or bet on a street is more likely to
			// hold a hand that connects with the board.
			aggression := r.aggression["flop"] + r.aggression["turn"] + r.aggression["river"]
			s.connectBias[o] = min(0.4, 0.15*float64(aggression))
		}
		if !weighted || r == nil {
			continue
		}
		total := 0.0
		for c := range s.ranges[o] {
			w := r.weights[c]
			if w > 0 && s.classBlocked(c) {
				w = 0
			}
			total += w
			s.ranges[o][c] = total
		}
		if total <= 0 {
			// Every combo blocked: fall back to the unblocked natural mix.
			s.ranges[o] = [numClasses]float64{}
			total = 0
			for c := range s.ranges[o] {
				w := 0.0
				if !s.classBlocked(c) {
					w = float64(classCombos(c))
				}
				total += w
				s.ranges[o][c] = total
			}
		}
		s.totals[o] = total
	}
	return s
}

// classBlocked reports whether every combo of a class collides with a used card.
func (s *sampler) classBlocked(c int) bool {
	for i := range globalCombos.count[c] {
		pair := globalCombos.combos[c][i]
		if !s.usedCard(pair[0]) && !s.usedCard(pair[1]) {
			return false
		}
	}
	return true
}

func (s *sampler) usedCard(id int) bool { return s.used&(1<<uint(id)) != 0 }

// mark reserves a card and removes it from the live deck in O(1).
func (s *sampler) mark(id int) {
	s.used |= 1 << uint(id)
	for i := 0; i < s.deckLen; i++ {
		if s.deck[i] == id {
			s.deck[i] = s.deck[s.deckLen-1]
			s.deckLen--
			return
		}
	}
}

// unmark releases a card back into the live deck.
func (s *sampler) unmark(id int) {
	s.used &^= 1 << uint(id)
	s.deck[s.deckLen] = id
	s.deckLen++
}

// drawClass picks a class for opponent o by cumulative weight, or uniformly.
func (s *sampler) drawClass(o int) int {
	total := s.totals[o]
	if total > 0 {
		x := s.rng.Float64() * total
		lo, hi := 0, numClasses-1
		for lo < hi {
			mid := (lo + hi) / 2
			if s.ranges[o][mid] < x {
				lo = mid + 1
			} else {
				hi = mid
			}
		}
		return lo
	}
	return s.rng.IntN(numClasses)
}

// drawHand samples a two-card combo for opponent o, respecting the cards already
// dealt in this rollout (blockers). When the opponent has been aggressive
// postflop, the draw is biased toward hands that connect with the board. It
// returns false only if the deck is dry.
func (s *sampler) drawHand(o int) ([2]int, bool) {
	bias := s.connectBias[o]
	for attempt := 0; attempt < 32; attempt++ {
		c := s.drawClass(o)
		n := globalCombos.count[c]
		start := s.rng.IntN(n)
		for k := 0; k < n; k++ {
			pair := globalCombos.combos[c][(start+k)%n]
			if s.usedCard(pair[0]) || s.usedCard(pair[1]) {
				continue
			}
			// Aggressive lines are biased toward made hands; the draw is
			// retried (bounded by the attempt budget) when it misses.
			if bias > 0 && s.rng.Float64() < bias && !s.connects(pair) {
				continue
			}
			s.mark(pair[0])
			s.mark(pair[1])
			return pair, true
		}
	}
	if s.deckLen < 2 {
		return [2]int{}, false
	}
	// Fallback: deal two unseen cards regardless of class.
	a := s.deck[s.rng.IntN(s.deckLen)]
	s.mark(a)
	b := s.deck[s.rng.IntN(s.deckLen)]
	s.mark(b)
	return [2]int{a, b}, true
}

// connects reports whether a sampled hand makes at least a pair with the board.
// ScoreCards is allocation free, so this stays inside the hot loop.
func (s *sampler) connects(pair [2]int) bool {
	var cards [7]holdem.Card
	cards[0], cards[1] = holdem.NewCard(pair[0]), holdem.NewCard(pair[1])
	copy(cards[2:], s.board[:s.boardLen])
	// The packed score keeps the category in the high bits: 0 is high card.
	return holdem.ScoreCards(cards[:2+s.boardLen])>>20 >= 1
}

// release returns a sampled hand's cards to the pool.
func (s *sampler) release(pair [2]int) {
	s.unmark(pair[1])
	s.unmark(pair[0])
}

// equityResult summarises one Monte Carlo run.
type equityResult struct {
	// equity is the hero's expected chip share of every pot it can contest,
	// as a fraction of the total chips in those pots.
	equity float64
	// winRate is the probability the hero holds at least a tie for best.
	winRate float64
	// foldEquity is the expected share of opponents who fold to a potsized bet.
	foldEquity float64
	// potTotal is the chips in play across all layers.
	potTotal int
	// opponents is the number of live opponents the equity was computed against.
	opponents int
	// phase is the street the equity belongs to (preflop/flop/turn/river).
	phase string
	// draws describes the hero's draw potential on flop or turn.
	draws drawPotential
}

// drawPotential flags the hero's live draws for implied-odds valuation.
type drawPotential struct {
	flushDraw    bool
	straightDraw bool
	// outs is the estimated number of clean outs for the strongest draw.
	outs int
}

// potShare is one pot layer the hero may compete for in a rollout.
type potShare struct {
	amount   int
	eligible []string
}

// estimateEquity rolls the hand out against every live opponent and returns the
// hero's expected share across the real main and side pots. All buffers are
// allocated once per call; the rollout loop itself is allocation free.
func estimateEquity(view seatView, hero string, ranges rangeTracker, opponents []string, weighted bool, rollouts int, rng *rand.Rand) equityResult {
	if len(view.Hand) != 2 || len(opponents) == 0 || rollouts <= 0 {
		return equityResult{equity: 1}
	}
	known := make([]holdem.Card, 0, 7)
	known = append(known, view.Hand...)
	known = append(known, view.Community...)
	need := 5 - len(view.Community)
	s := newSampler(rng, known, view.Community, opponents, ranges, weighted)
	draws := detectDraws(view.Hand, view.Community)
	pots := buildPotShares(view, hero, opponents)
	potTotal := 0
	for _, p := range pots {
		potTotal += p.amount
	}
	if s.deckLen < need+2*len(opponents) || potTotal <= 0 {
		return equityResult{equity: 1 / float64(len(opponents)+1), potTotal: potTotal, draws: draws, opponents: len(opponents), phase: view.Phase}
	}
	potFactor := 1 / float64(potTotal*rollouts)
	foldEquity := estimateFoldEquity(ranges, opponents)

	var mine, opp [7]holdem.Card
	var board [5]holdem.Card
	var scores [6]int64
	hands := make([][2]int, len(opponents))
	share, wins := 0.0, 0.0
	copy(board[:], view.Community)
	mine[0], mine[1] = view.Hand[0], view.Hand[1]
	copy(mine[2:], board[:])
	copy(opp[2:], board[:])

	for i := 0; i < rollouts; i++ {
		for o := range opponents {
			pair, ok := s.drawHand(o)
			if !ok {
				for k := o - 1; k >= 0; k-- {
					s.release(hands[k])
				}
				return equityResult{equity: 1 / float64(len(opponents)+1), potTotal: potTotal, draws: draws, opponents: len(opponents), phase: view.Phase}
			}
			hands[o] = pair
		}
		// Roll out the remaining board from the live deck.
		for k := 0; k < need; k++ {
			id := s.deck[s.rng.IntN(s.deckLen)]
			s.mark(id)
			board[len(view.Community)+k] = holdem.NewCard(id)
		}
		copy(mine[2:], board[:])
		copy(opp[2:], board[:])
		heroScore := holdem.ScoreCards(mine[:7])
		best, ties := heroScore, 1
		for o, pair := range hands {
			opp[0], opp[1] = holdem.NewCard(pair[0]), holdem.NewCard(pair[1])
			scores[o] = holdem.ScoreCards(opp[:7])
			switch score := scores[o]; {
			case score > best:
				best, ties = score, 0
			case score == best && ties > 0:
				ties++
			}
		}
		if best == heroScore {
			wins += 1 / float64(ties)
		}
		for _, pot := range pots {
			share += pot.split(hero, heroScore, opponents, scores[:])
		}
		for k := need - 1; k >= 0; k-- {
			s.unmark(board[len(view.Community)+k].ID)
		}
		for o := len(opponents) - 1; o >= 0; o-- {
			s.release(hands[o])
		}
	}
	return equityResult{
		equity:     share * potFactor,
		winRate:    wins / float64(rollouts),
		foldEquity: foldEquity,
		potTotal:   potTotal,
		opponents:  len(opponents),
		phase:      view.Phase,
		draws:      draws,
	}
}

// buildPotShares converts view.Pots (with eligibility) into rollout shares,
// falling back to the single view.Pot when no layer breakdown is published.
func buildPotShares(view seatView, hero string, opponents []string) []potShare {
	live := make([]string, 0, len(opponents)+1)
	live = append(live, opponents...)
	if !slices.Contains(live, hero) {
		live = append(live, hero)
	}
	pots := make([]potShare, 0, len(view.Pots))
	for _, p := range view.Pots {
		if p.Amount <= 0 {
			continue
		}
		eligible := p.Eligible
		if len(eligible) == 0 {
			// A layer nobody is eligible for goes to the live seats so the
			// chips never vanish from the model.
			eligible = live
		}
		pots = append(pots, potShare{amount: p.Amount, eligible: eligible})
	}
	if len(pots) == 0 {
		pots = append(pots, potShare{amount: view.Pot, eligible: live})
	}
	return pots
}

// split pays one pot layer to the best eligible hand, splitting ties evenly.
func (p potShare) split(hero string, heroScore int64, opponents []string, scores []int64) float64 {
	if !slices.Contains(p.eligible, hero) {
		return 0
	}
	best, ties := heroScore, 1
	for o, seat := range opponents {
		if !slices.Contains(p.eligible, seat) {
			continue
		}
		switch score := scores[o]; {
		case score > best:
			best, ties = score, 0
		case score == best:
			ties++
		}
	}
	if best != heroScore {
		return 0
	}
	return float64(p.amount) / float64(ties)
}

// estimateFoldEquity approximates the expected share of opponents who fold to
// a potsized bet: more opponents and more aggressive ranges fold less.
func estimateFoldEquity(ranges rangeTracker, opponents []string) float64 {
	if len(opponents) == 0 {
		return 0
	}
	fold := 0.0
	for _, seat := range opponents {
		r := ranges[seat]
		if r == nil {
			fold += 0.38
			continue
		}
		// Strong ranges (three-bet pots) barely fold; weak ranges fold a lot.
		base := 0.5 - (r.rangeScore-50)/120
		base -= 0.08 * float64(r.totalAggression())
		fold += max(0.08, min(0.7, base))
	}
	return fold / float64(len(opponents))
}

// detectDraws finds flush and open-ended straight draws for the hero.
func detectDraws(hand, board []holdem.Card) drawPotential {
	if len(board) < 3 || len(board) > 4 || len(hand) != 2 {
		return drawPotential{}
	}
	var d drawPotential
	suits := map[string]int{}
	var ranks [15]bool
	for _, c := range hand {
		suits[c.Suit]++
		ranks[c.Rank] = true
	}
	for _, c := range board {
		suits[c.Suit]++
		ranks[c.Rank] = true
	}
	for _, n := range suits {
		if n == 4 {
			d.flushDraw = true
			d.outs = 9
		}
	}
	// Open-ended: four consecutive ranks that can extend on both sides.
	run, bestRun, high := 0, 0, 0
	for r := 2; r <= 14; r++ {
		if ranks[r] {
			run++
			if run > bestRun {
				bestRun, high = run, r
			}
		} else {
			run = 0
		}
	}
	if bestRun == 4 && high < 14 && high-4 >= 2 {
		d.straightDraw = true
		d.outs = max(d.outs, 8)
	}
	return d
}

// impliedOddsBonus converts a draw into extra equity credit on flop or turn.
func impliedOddsBonus(d drawPotential, street string) float64 {
	if street == "river" || d.outs == 0 {
		return 0
	}
	streets := 2.0
	if street == "turn" {
		streets = 1
	}
	return float64(d.outs) * 0.022 * streets
}
