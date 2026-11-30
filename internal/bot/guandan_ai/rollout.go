package guandan_ai

import (
	"cmp"
	"context"
	"encoding/binary"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine/guandan"
)

// publicView is the slice of a seat projection the sampler and rollout need.
// It deliberately has no field for hidden hands: everything here is either the
// seat's own cards or already public to everyone at the table.
type publicView struct {
	Phase       string          `json:"phase"`
	LevelRank   int             `json:"levelRank"`
	Seats       []engine.SeatID `json:"seats"`
	Hand        []guandan.Card  `json:"hand"`
	HandCounts  map[string]int  `json:"handCounts"`
	FinishOrder []engine.SeatID `json:"finishOrder"`
	PlayHistory []publicPlay    `json:"playHistory"`
	LastPlay    *publicPlay     `json:"lastPlay"`
	PassCount   int             `json:"passCount"`
	TributeInfo *publicTribute  `json:"tributeInfo"`
	Rules       *struct {
		WildcardEnabled *bool `json:"wildcardEnabled"`
	} `json:"rules"`
}

type publicPlay struct {
	Seat    engine.SeatID    `json:"seat"`
	Cards   []guandan.Card   `json:"cards"`
	Pattern *guandan.Pattern `json:"pattern"`
}

type publicTribute struct {
	OpeningSeat engine.SeatID    `json:"openingSeat"`
	Resisted    bool             `json:"resisted"`
	Exchanges   []publicExchange `json:"exchanges"`
}

type publicExchange struct {
	FromSeat   engine.SeatID `json:"fromSeat"`
	ToSeat     engine.SeatID `json:"toSeat,omitempty"`
	Tribute    *guandan.Card `json:"tribute,omitempty"`
	ReturnCard *guandan.Card `json:"returnCard,omitempty"`
}

func (v publicView) wildcardEnabled() bool {
	return v.Rules == nil || v.Rules.WildcardEnabled == nil || *v.Rules.WildcardEnabled
}

// playedCards lists the cards already made public, de-duplicated by ID.
func (v publicView) playedCards() []guandan.Card {
	seen := make(map[int]bool, cardCount)
	out := make([]guandan.Card, 0, cardCount)
	for _, p := range v.PlayHistory {
		for _, c := range p.Cards {
			if c.ID < 0 || c.ID >= cardCount || seen[c.ID] {
				continue
			}
			seen[c.ID] = true
			out = append(out, c)
		}
	}
	return out
}

// unseenPool is the exact set of cards no public information explains.
func (v publicView) unseenPool() cardPool {
	return newCardPool(v.LevelRank, v.wildcardEnabled(), v.Hand, v.playedCards())
}

// wanted is how many hidden cards the seat must still hold: its public hand
// count, or zero once it has finished.
func (v publicView) wanted(seat int) int {
	if seat < 0 || seat >= len(v.Seats) {
		return 0
	}
	if slices.Contains(v.FinishOrder, v.Seats[seat]) {
		return 0
	}
	return max(0, v.HandCounts[string(v.Seats[seat])])
}

// visibleTransfer is a card a tribute exchange reveals as moved to one seat.
type visibleTransfer struct {
	card guandan.Card
	to   int
}

// visibleTransfers lists the cards the projection discloses for tribute
// exchanges, skipping any card already in the public play history.
func (v publicView) visibleTransfers() []visibleTransfer {
	if v.TributeInfo == nil {
		return nil
	}
	seen := make(map[int]bool, cardCount)
	for _, c := range v.playedCards() {
		seen[c.ID] = true
	}
	for _, c := range v.Hand {
		seen[c.ID] = true
	}
	var out []visibleTransfer
	for _, x := range v.TributeInfo.Exchanges {
		if x.Tribute != nil && x.Tribute.ID >= 0 && x.Tribute.ID < cardCount && !seen[x.Tribute.ID] {
			// The tribute card travelled to the recipient.
			out = append(out, visibleTransfer{*x.Tribute, slices.Index(v.Seats, x.ToSeat)})
			seen[x.Tribute.ID] = true
		}
		if x.ReturnCard != nil && x.ReturnCard.ID >= 0 && x.ReturnCard.ID < cardCount && !seen[x.ReturnCard.ID] {
			// The return card travelled back to the donor.
			out = append(out, visibleTransfer{*x.ReturnCard, slices.Index(v.Seats, x.FromSeat)})
			seen[x.ReturnCard.ID] = true
		}
	}
	return out
}

// heroSeat is the viewer's own index: the seat whose public hand count equals
// the number of cards in the projection's own hand.
func (v publicView) heroSeat() int {
	if len(v.Hand) == 0 {
		return -1
	}
	for seat := range v.Seats {
		if v.HandCounts[string(v.Seats[seat])] == len(v.Hand) {
			return seat
		}
	}
	return -1
}

// wanted counts only the seats the sampler must fill: every seat except the
// viewer, since the viewer's own hand is already known.
func (v publicView) wantedForSampling(seat int) int {
	if seat == v.heroSeat() {
		return 0
	}
	return v.wanted(seat)
}

// hiddenWorld is one plausible deal of the unseen cards to the other seats.
type hiddenWorld struct {
	hands [4][]guandan.Card
}

// sampledWorld is a hidden deal with each seat's play catalogue precomputed, so
// every candidate move is scored against the same cheap-to-reuse structures.
type sampledWorld struct {
	hiddenWorld
	plays [4][]candidate
}

func newSampledWorld(deal hiddenWorld, level int, wild bool) *sampledWorld {
	w := &sampledWorld{hiddenWorld: deal}
	for seat := range 4 {
		w.plays[seat] = buildPlays(deal.hands[seat], level, wild)
	}
	return w
}

// sampleWorld deals the unseen cards to the seats respecting their public hand
// counts, honouring known tribute transfers when they are consistent with those
// counts. The result never repeats an ID, never reuses the viewer's own or an
// already-played card, and always matches every seat's hand count exactly.
func (v publicView) sampleWorld(rng *rand.Rand) (hiddenWorld, bool) {
	var world hiddenWorld
	if len(v.Seats) != 4 {
		return world, false
	}

	seen := make(map[int]bool, cardCount)
	for _, c := range v.Hand {
		seen[c.ID] = true
	}
	for _, c := range v.playedCards() {
		seen[c.ID] = true
	}
	unseen := make([]guandan.Card, 0, cardCount-len(seen))
	for id := 0; id < cardCount; id++ {
		if !seen[id] {
			unseen = append(unseen, guandan.ParseCard(id))
		}
	}

	// Anchor known tribute cards first, dropping them when the recipient either
	// cannot hold them or has already filled up from history.
	remaining := unseen
	for _, x := range v.visibleTransfers() {
		if x.to < 0 || x.to >= 4 || len(world.hands[x.to]) >= v.wantedForSampling(x.to) {
			continue
		}
		index := slices.IndexFunc(remaining, func(c guandan.Card) bool { return c.ID == x.card.ID })
		if index < 0 {
			continue
		}
		remaining = slices.Delete(remaining, index, index+1)
		world.hands[x.to] = append(world.hands[x.to], x.card)
	}

	// A faithful projection leaves exactly as many unseen cards as the other
	// seats owe; a projection trimmed by history or tribute may leave a few
	// extra. Deal the required counts and leave any surplus undealt.
	needed := 0
	for seat := 0; seat < 4; seat++ {
		needed += max(0, v.wantedForSampling(seat)-len(world.hands[seat]))
	}
	if len(remaining) < needed {
		return hiddenWorld{}, false
	}
	rng.Shuffle(len(remaining), func(i, j int) { remaining[i], remaining[j] = remaining[j], remaining[i] })
	cursor := 0
	for seat := 0; seat < 4; seat++ {
		for len(world.hands[seat]) < v.wantedForSampling(seat) {
			world.hands[seat] = append(world.hands[seat], remaining[cursor])
			cursor++
		}
	}
	return world, true
}

// ---- 2v2 endgame rollout ----

// rolloutTuning is the search budget for one difficulty tier.
type rolloutTuning struct {
	worlds        int
	budgetMs      int64
	maxCandidates int
}

// rolloutScores is the 2v2 payoff table indexed by [our rank][partner rank].
var rolloutScores = [5][5]float64{
	{},
	{0, 0, 3.0, 2.0, 1.0},    // we are 1st
	{0, 3.0, 0, -1.0, -1.0},  // we are 2nd
	{0, 1.0, -1.0, 0, -3.0},  // we are 3rd
	{0, -1.0, -1.0, -3.0, 0}, // we are 4th
}

// rolloutResult summarises one candidate across the sampled worlds.
type rolloutResult struct {
	mask      uint32
	pattern   guandan.Pattern
	meanScore float64
	wins      int
	worlds    int
}

// shouldRollout decides whether an endgame search earns its cost. The search
// only pays off when hands are short: mid-game the greedy playout models the
// opponents too coarsely, and sampling there costs real time for worse moves.
func shouldRollout(tier botTier, view publicView) bool {
	if !tier.rollout {
		return false
	}
	if view.hiddenSeats() <= 0 {
		return false
	}
	if len(view.Hand) <= 14 {
		return true
	}
	// Someone is nearly out, so the finish order is nearly decided.
	for seat := range view.Seats {
		if want := view.wanted(seat); want > 0 && want <= 8 {
			return true
		}
	}
	return false
}

// hiddenSeats counts seats other than the viewer that still hold cards.
func (v publicView) hiddenSeats() int {
	n := 0
	for seat := range v.Seats {
		if v.wanted(seat) > 0 {
			n++
		}
	}
	return n - boolToInt(len(v.Hand) > 0)
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// playoutHand is one seat's simulated hand during a rollout. Its play catalogue
// is shared with the sampled world it came from, so a decision builds at most a
// handful of catalogues instead of one per evaluated candidate.
type playoutHand struct {
	seat  int
	cards []guandan.Card
	plays []candidate
	// lead is the pattern already played by this seat, when led is set.
	lead guandan.Pattern
	led  bool
}

func newPlayoutHand(seat int, cards []guandan.Card, plays []candidate) *playoutHand {
	return &playoutHand{seat: seat, cards: cards, plays: plays}
}

func (h *playoutHand) partner() int { return (h.seat + 2) % 4 }

func buildPlays(cards []guandan.Card, level int, wild bool) []candidate {
	if len(cards) == 0 {
		return nil
	}
	c := catalog{
		ctx: context.Background(), hand: cards, level: level, wildcardEnabled: wild,
		all: 1<<len(cards) - 1,
	}
	for i, card := range cards {
		mask := uint32(1) << i
		c.add(mask)
		if wild && card.Suit == "H" && card.Rank == level {
			c.wild |= mask
			continue
		}
		c.rank[card.Rank] |= mask
		if suit := suitIndex(card.Suit); suit >= 0 {
			c.suit[suit][card.Rank] |= mask
		}
	}
	c.add(c.all)
	c.add(c.rank[15] | c.rank[16])
	for rank := 2; rank <= 16; rank++ {
		for count := 2; count <= 10; count++ {
			mask := c.build(c.rank[:], []int{rank}, count, 0)
			if mask == 0 {
				break
			}
			c.add(mask)
		}
		if rank <= 14 {
			c.fullHouses(rank)
		}
	}
	c.sequences(5, 1)
	c.sequences(3, 2)
	c.sequences(2, 3)
	slices.SortFunc(c.plays, func(a, b candidate) int {
		if order := cmp.Compare(priority(b.pattern), priority(a.pattern)); order != 0 {
			return order
		}
		return cmp.Compare(a.mask, b.mask)
	})
	return c.plays
}

// turnsAfter is the count of catalogue plays still fully present after spending
// mask. It is a cheap upper bound on the remaining turns and avoids running a
// full decomposition inside the inner loop.
func (h *playoutHand) turnsAfter(mask uint32) int {
	remaining := uint32(1)<<len(h.cards) - 1
	remaining &^= mask
	turns := 0
	for _, p := range h.plays {
		if remaining == 0 {
			break
		}
		if remaining&p.mask != p.mask {
			continue
		}
		remaining &^= p.mask
		turns++
	}
	return turns
}

// greedyLead picks the lead that keeps the fewest plays remaining.
func (h *playoutHand) greedyLead() *candidate {
	var best *candidate
	bestScore := 0
	for i := range h.plays {
		c := &h.plays[i]
		if c.pattern.BombTier > 0 {
			continue
		}
		score := h.turnsAfter(c.mask)*10 + c.pattern.MainRank - c.pattern.Length*2
		if best == nil || score < bestScore {
			best, bestScore = c, score
		}
	}
	if best == nil && len(h.plays) > 0 {
		best = &h.plays[0]
	}
	return best
}

// greedyBeat picks the cheapest pattern that still beats prev.
func (h *playoutHand) greedyBeat(prev guandan.Pattern) *candidate {
	var best *candidate
	bestScore := 0
	for i := range h.plays {
		c := &h.plays[i]
		if !guandan.CanBeat(prev, c.pattern) {
			continue
		}
		score := c.pattern.MainRank + c.pattern.Length*3 + h.turnsAfter(c.mask)*8
		if c.pattern.BombTier > 0 {
			score += 200 + c.pattern.BombTier*10
		}
		if best == nil || score < bestScore {
			best, bestScore = c, score
		}
	}
	return best
}

// worldPlayout plays a sampled world forward with a fast greedy policy and
// returns each seat's finishing rank, 1st first. `heroPlay` is the move under
// evaluation: it is applied before the simulation starts, exactly as the engine
// would apply it.
func worldPlayout(ctx context.Context, view publicView, world *sampledWorld, hero int, heroHand *playoutHand) []int {
	var hands [4]*playoutHand
	for seat := 0; seat < 4; seat++ {
		if seat == hero {
			hands[seat] = heroHand
			continue
		}
		hands[seat] = newPlayoutHand(seat, world.hands[seat], world.plays[seat])
	}

	var finishes []int
	owner := -1
	var lead guandan.Pattern
	passes := 0
	turn := 0
	if hero >= 0 {
		// Apply the evaluated move first: it either leads or answers the last play.
		owner, lead = hero, heroHand.lead
		if len(hands[hero].cards) == 0 {
			finishes = append(finishes, hero)
			owner = -1
		}
	}

	var lastPlay guandan.Pattern
	if view.LastPlay != nil && view.LastPlay.Pattern != nil {
		lastPlay = *view.LastPlay.Pattern
		if view.LastPlay.Seat != "" && !heroHand.led && hero >= 0 {
			// The hero passed, so the previous play still stands.
			owner, lead = -1, guandan.Pattern{}
			if idx := slices.Index(view.Seats, view.LastPlay.Seat); idx >= 0 {
				owner, lead = idx, lastPlay
			}
			passes = 1
		}
	}

	hasLead := owner >= 0 && lead.Type != ""
	switch {
	case hero >= 0 && len(hands[hero].cards) == 0:
		// Jiefeng candidate: the hero's partner takes over.
		if partner := (hero + 2) % 4; len(hands[partner].cards) > 0 {
			owner, lead, hasLead, passes = -1, guandan.Pattern{}, false, 0
			turn = partner
		} else {
			turn = nextLive(hands, hero, finishes)
		}
	case hero >= 0 && heroHand.led:
		passes = 0
		turn = nextLive(hands, hero, finishes)
	default:
		turn = nextLive(hands, hero, finishes)
	}

	for steps := 0; steps < 400; steps++ {
		if ctx.Err() != nil || len(finishes) >= 3 || turn < 0 {
			break
		}
		live := 4 - len(finishes)
		if live <= 1 {
			break
		}
		if len(hands[turn].cards) == 0 {
			turn = nextLive(hands, turn, finishes)
			continue
		}
		var play *candidate
		switch {
		case !hasLead:
			play = hands[turn].greedyLead()
		case owner >= 0 && hands[turn].partner() == owner && lead.BombTier == 0:
			// Teammate courtesy: let the partner keep the lead.
			play = nil
		default:
			play = hands[turn].greedyBeat(lead)
		}
		if play == nil {
			passes++
			responders := live
			if owner >= 0 && len(hands[owner].cards) > 0 {
				responders--
			}
			if hasLead && passes >= max(responders, 1) {
				// The trick is dead: the lead returns to the owner, or to the
				// owner's partner when the owner has finished (Jiefeng).
				leadSeat := owner
				if leadSeat >= 0 && len(hands[leadSeat].cards) == 0 {
					leadSeat = (leadSeat + 2) % 4
				}
				hasLead, passes = false, 0
				turn = nextLive(hands, leadSeat-1, finishes)
				continue
			}
			turn = nextLive(hands, turn, finishes)
			continue
		}
		hands[turn].cards = removeMasked(hands[turn].cards, play.mask)
		owner, lead, hasLead, passes = turn, play.pattern, true, 0
		if len(hands[turn].cards) == 0 {
			finishes = append(finishes, turn)
			if partner := hands[turn].partner(); len(hands[partner].cards) > 0 {
				// Jiefeng: the teammate leads the next trick.
				owner, hasLead, passes = -1, false, 0
				turn = partner
				continue
			}
		}
		turn = nextLive(hands, turn, finishes)
	}
	// Seats that never finished rank behind the finishers in seat order.
	for seat := 0; seat < 4; seat++ {
		if !slices.Contains(finishes, seat) {
			finishes = append(finishes, seat)
		}
	}
	return finishes
}

func nextLive(hands [4]*playoutHand, after int, finishes []int) int {
	for step := 1; step <= 4; step++ {
		seat := (after + step) % 4
		if len(hands[seat].cards) > 0 && !slices.Contains(finishes, seat) {
			return seat
		}
	}
	return -1
}

func removeMasked(cards []guandan.Card, mask uint32) []guandan.Card {
	out := make([]guandan.Card, 0, len(cards))
	for i, c := range cards {
		if mask&(1<<i) == 0 {
			out = append(out, c)
		}
	}
	return out
}

// teamReward converts a finish order into the 2v2 payoff and whether it won.
func teamReward(finishes []int, hero int) (float64, bool) {
	if hero < 0 || hero > 3 {
		return 0, false
	}
	partner := (hero + 2) % 4
	myRank := slices.Index(finishes, hero) + 1
	partnerRank := slices.Index(finishes, partner) + 1
	if myRank < 1 || myRank > 4 || partnerRank < 1 || partnerRank > 4 {
		return 0, false
	}
	reward := rolloutScores[myRank][partnerRank]
	return reward, reward > 0
}

// evaluateWorlds samples `worlds` worlds once and scores every candidate
// against the same worlds, so the comparison stays fair.
func evaluateWorlds(ctx context.Context, rng *rand.Rand, view publicView, hero int, cands []candidate, tuning rolloutTuning) []rolloutResult {
	results := make([]rolloutResult, len(cands))
	for i, c := range cands {
		results[i].mask, results[i].pattern = c.mask, c.pattern
	}
	if len(cands) == 0 || tuning.worlds <= 0 {
		return results
	}
	// Each candidate needs only one hero hand: the post-move cards and their
	// catalogue never change between sampled worlds.
	heroHands := make([]*playoutHand, len(cands))
	if hero >= 0 {
		for i, c := range cands {
			after := removeMasked(view.Hand, c.mask)
			heroHands[i] = newPlayoutHand(hero, after, buildPlays(after, view.LevelRank, view.wildcardEnabled()))
			heroHands[i].lead, heroHands[i].led = c.pattern, c.mask != 0
		}
	}
	deadline := time.Now().Add(time.Duration(tuning.budgetMs) * time.Millisecond)
	for w := 0; w < tuning.worlds; w++ {
		if ctx.Err() != nil || !time.Now().Before(deadline) {
			break
		}
		deal, ok := view.sampleWorld(rng)
		if !ok {
			break
		}
		world := newSampledWorld(deal, view.LevelRank, view.wildcardEnabled())
		for i := range cands {
			if ctx.Err() != nil {
				break
			}
			reward, win := teamReward(worldPlayout(ctx, view, world, hero, heroHands[i]), hero)
			results[i].meanScore += reward
			if win {
				results[i].wins++
			}
			results[i].worlds++
		}
	}
	for i := range results {
		if n := results[i].worlds; n > 0 {
			results[i].meanScore /= float64(n)
		}
	}
	return results
}

// seedFrom mixes the request shape into a PRNG seed so two concurrent requests
// never share a stream, without touching any global generator.
func seedFrom(seat engine.SeatID, hand []guandan.Card, extra uint64) uint64 {
	h := extra ^ 0x9e3779b97f4a7c15
	for i := 0; i < len(seat); i++ {
		h = (h ^ uint64(seat[i])) * 0x100000001b3
	}
	for _, c := range hand {
		h = (h ^ uint64(c.ID)) * 0x100000001b3
	}
	var buf [8]byte
	binary.LittleEndian.PutUint64(buf[:], h)
	return rand.New(rand.NewPCG(binary.LittleEndian.Uint64(buf[:]), h^0xd1b54a32d192ed03)).Uint64()
}
