package mahjong

import (
	"slices"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
)

const mcrBaseScore = 8

type mcrRules struct{}

func (mcrRules) ID() string { return VariantMCR }

func (mcrRules) DeckSpec(cfg RulesView) deckSpec {
	return deckSpec{
		includeHonors:  true,
		includeFlowers: cfg.FlowersEnabled,
		redFives:       false,
		deadWallSize:   0,
	}
}

func (mcrRules) InitHand(s *state) {
	if !s.Rules.FlowersEnabled {
		return
	}
	for offset := range seatCount {
		seat := (s.DealerIdx + offset) % seatCount
		s.replaceFlowers(seat)
	}
}

func (mcrRules) FormOpts(_ *state, _ int) FormOpts {
	return FormOpts{
		AllowSevenPairs:      true,
		AllowFourAsTwoPairs:  true,
		AllowThirteenOrphans: true,
		AllowKnitted:         true,
		VoidSuit:             -1,
	}
}

func (mcrRules) ShantenOpts(_ *state, _ int) ShantenOpts {
	return ShantenOpts{
		AllowSevenPairs:      true,
		AllowFourAsTwoPairs:  true,
		AllowThirteenOrphans: true,
		AllowKnitted:         true,
		VoidSuit:             -1,
	}
}

func (mcrRules) CanDiscard(_ *state, _ int, _ Tile) bool { return true }
func (mcrRules) RiichiDiscardIDs(_ *state, _ int) []int  { return nil }
func (mcrRules) CanKyushu(_ *state, _ int) bool          { return false }

func (mcrRules) CanAnkan(s *state, seat int) [][]int {
	if len(s.Wall) == 0 {
		return nil
	}
	byKind := make(map[int][]int)
	for _, t := range s.Hands[seat] {
		byKind[t.Kind] = append(byKind[t.Kind], t.ID)
	}
	var groups [][]int
	for _, ids := range byKind {
		if len(ids) == 4 {
			slices.Sort(ids)
			groups = append(groups, ids)
		}
	}
	slices.SortFunc(groups, func(a, b []int) int { return a[0] - b[0] })
	return groups
}

func (mcrRules) CanKakan(s *state, seat int) []int {
	if len(s.Wall) == 0 {
		return nil
	}
	var ids []int
	for _, t := range s.Hands[seat] {
		for _, m := range s.Melds[seat] {
			if m.Type == "pon" && len(m.Tiles) > 0 && m.Tiles[0].Kind == t.Kind {
				ids = append(ids, t.ID)
				break
			}
		}
	}
	return ids
}

func (r mcrRules) AllowedClaims(s *state, seat, fromSeat int, tile Tile, isRobbingKan bool) ClaimOptions {
	var opts ClaimOptions
	if _, ok := r.EvaluateWin(s, s.ronCtx(seat, fromSeat, tile, isRobbingKan)); ok {
		opts.CanRon = true
	}
	if isRobbingKan || len(s.Wall) == 0 {
		return opts
	}
	var matching []Tile
	for _, t := range s.Hands[seat] {
		if t.Kind == tile.Kind {
			matching = append(matching, t)
		}
	}
	if len(matching) >= 2 {
		opts.CanPon = true
		opts.PonTiles = [][]int{{matching[0].ID, matching[1].ID}}
	}
	if len(matching) >= 3 {
		opts.CanMinggang = true
		opts.MinggangTiles = []int{matching[0].ID, matching[1].ID, matching[2].ID}
	}
	if (fromSeat+1)%seatCount == seat && IsSuited(tile.Kind) {
		opts.ChiOptions = mcrChiOptions(s.Hands[seat], tile.Kind)
	}
	return opts
}

func mcrChiOptions(hand []Tile, target int) [][]int {
	suitBase := (target / 9) * 9
	pos := target % 9
	findOne := func(kind int) (int, bool) {
		for _, t := range hand {
			if t.Kind == kind {
				return t.ID, true
			}
		}
		return 0, false
	}
	var out [][]int
	for _, p := range [][2]int{{pos - 2, pos - 1}, {pos - 1, pos + 1}, {pos + 1, pos + 2}} {
		if p[0] < 0 || p[1] > 8 {
			continue
		}
		a, okA := findOne(suitBase + p[0])
		b, okB := findOne(suitBase + p[1])
		if okA && okB {
			out = append(out, []int{a, b})
		}
	}
	return out
}

func (mcrRules) OnKanSettled(_ *state, _ int, _ string, _ int, _ string) {}

func (mcrRules) OnWins(s *state, wins []winContext, scores []WinScore) bool {
	// MCR uses head-bump (first winner counter-clockwise from discarder).
	ctx := wins[0]
	sc := scores[0]
	var transfers []Transfer
	netGain := 0

	if ctx.Tsumo {
		each := mcrBaseScore + sc.TotalFan
		for other := range seatCount {
			if other == ctx.Seat {
				continue
			}
			transfers = append(transfers, Transfer{
				From: s.Seats[other], To: s.Seats[ctx.Seat], Amount: each, Cause: "tsumo",
			})
			netGain += each
		}
	} else {
		for other := range seatCount {
			if other == ctx.Seat {
				continue
			}
			amt := mcrBaseScore
			if other == ctx.FromSeat {
				amt = mcrBaseScore + sc.TotalFan
			}
			transfers = append(transfers, Transfer{
				From: s.Seats[other], To: s.Seats[ctx.Seat], Amount: amt, Cause: "ron",
			})
			netGain += amt
		}
	}

	applyTransfers(&s.Scores, &s.Pot, s.Seats, transfers)
	s.HandTransfers = append(s.HandTransfers, transfers...)

	handSnap := slices.Clone(s.Hands[ctx.Seat])
	if !ctx.Tsumo {
		handSnap = append(handSnap, ctx.Tile)
	}
	SortTiles(handSnap)
	var fromID engine.SeatID
	if ctx.FromSeat >= 0 {
		fromID = s.Seats[ctx.FromSeat]
	}
	rec := WinRecord{
		Seat:       s.Seats[ctx.Seat],
		FromSeat:   fromID,
		Tsumo:      ctx.Tsumo,
		RobbingKan: ctx.RobbingKan,
		WinTile:    ctx.Tile,
		Hand:       handSnap,
		Melds:      slices.Clone(s.Melds[ctx.Seat]),
		Flowers:    slices.Clone(s.Flowers[ctx.Seat]),
		Score:      sc,
		Points:     netGain,
	}
	s.HandWins = append(s.HandWins, rec)

	deltas := make(map[engine.SeatID]int, seatCount)
	after := make(map[engine.SeatID]int, seatCount)
	for i := range seatCount {
		seat := s.Seats[i]
		deltas[seat] = s.Scores[i] - s.HandStartScr[i]
		after[seat] = s.Scores[i]
	}
	reason := "ron"
	if ctx.Tsumo {
		reason = "tsumo"
	}
	s.LastResult = &HandResult{
		HandNumber:    s.HandNumber,
		RoundWind:     s.RoundWind,
		DealerIdx:     s.DealerIdx,
		Reason:        reason,
		Wins:          []WinRecord{rec},
		Transfers:     slices.Clone(s.HandTransfers),
		ScoreDeltas:   deltas,
		ScoresAfter:   after,
		RevealedHands: map[engine.SeatID][]Tile{rec.Seat: rec.Hand},
	}
	s.Phase = PhaseHandResult
	if s.Rules.MatchLength == LengthSingle {
		s.finishMatch()
	}
	return true
}

func (mcrRules) OnExhaustiveDraw(s *state) {
	// MCR exhaustive draw incurs no point transfers.
	s.finishDraw("exhaustive_draw", nil, nil, nil, false)
}

func (mcrRules) AdvanceNextHand(s *state) bool {
	maxHands := 1
	switch s.Rules.MatchLength {
	case LengthEast:
		maxHands = 4
	case LengthSouth:
		maxHands = 8
	}
	if s.HandNumber >= maxHands {
		return true
	}
	// MCR always rotates dealer every hand (no renchan).
	if s.DealerIdx == seatCount-1 {
		s.DealerIdx = 0
		s.RoundWind = (s.RoundWind + 1) % 4
	} else {
		s.DealerIdx++
	}
	return false
}
