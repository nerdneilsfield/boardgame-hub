package mahjong

import (
	"fmt"
	"slices"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
)

const sichuanBase = 10

type sichuanRules struct{}

func (sichuanRules) ID() string { return VariantSichuan }

func (sichuanRules) DeckSpec(_ RulesView) deckSpec {
	return deckSpec{
		includeHonors:  false,
		includeFlowers: false,
		redFives:       false,
		deadWallSize:   0,
	}
}

func (sichuanRules) InitHand(s *state) {
	if s.Rules.SwapThree {
		s.Phase = PhaseSwapThree
		s.SwapChoices = make(map[int][]int, seatCount)
	} else {
		s.Phase = PhaseChooseVoid
	}
}

func (sichuanRules) FormOpts(s *state, seat int) FormOpts {
	return FormOpts{
		AllowSevenPairs:      true,
		AllowFourAsTwoPairs:  true,
		AllowThirteenOrphans: false,
		AllowKnitted:         false,
		VoidSuit:             s.VoidSuits[seat],
	}
}

func (sichuanRules) ShantenOpts(s *state, seat int) ShantenOpts {
	return ShantenOpts{
		AllowSevenPairs:      true,
		AllowFourAsTwoPairs:  true,
		AllowThirteenOrphans: false,
		AllowKnitted:         false,
		VoidSuit:             s.VoidSuits[seat],
	}
}

func (sichuanRules) CanDiscard(s *state, seat int, tile Tile) bool {
	voidSuit := s.VoidSuits[seat]
	if voidSuit < 0 {
		return true
	}
	// If the seat still holds any void-suit tile, it must discard a void-suit tile first.
	hasVoid := false
	for _, t := range s.Hands[seat] {
		if SuitOf(t.Kind) == voidSuit {
			hasVoid = true
			break
		}
	}
	if hasVoid {
		return SuitOf(tile.Kind) == voidSuit
	}
	return true
}

func (sichuanRules) RiichiDiscardIDs(_ *state, _ int) []int { return nil }
func (sichuanRules) CanKyushu(_ *state, _ int) bool         { return false }

func (sichuanRules) CanAnkan(s *state, seat int) [][]int {
	if len(s.Wall) == 0 {
		return nil
	}
	voidSuit := s.VoidSuits[seat]
	byKind := make(map[int][]int)
	for _, t := range s.Hands[seat] {
		if SuitOf(t.Kind) == voidSuit {
			continue
		}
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

func (sichuanRules) CanKakan(s *state, seat int) []int {
	if len(s.Wall) == 0 {
		return nil
	}
	voidSuit := s.VoidSuits[seat]
	var ids []int
	for _, t := range s.Hands[seat] {
		if SuitOf(t.Kind) == voidSuit {
			continue
		}
		for _, m := range s.Melds[seat] {
			if m.Type == "pon" && len(m.Tiles) > 0 && m.Tiles[0].Kind == t.Kind {
				ids = append(ids, t.ID)
				break
			}
		}
	}
	return ids
}

func (r sichuanRules) AllowedClaims(s *state, seat, fromSeat int, tile Tile, isRobbingKan bool) ClaimOptions {
	var opts ClaimOptions
	if s.WonSeats[seat] || SuitOf(tile.Kind) == s.VoidSuits[seat] {
		return opts
	}
	if sc, ok := r.EvaluateWin(s, s.ronCtx(seat, fromSeat, tile, isRobbingKan)); ok {
		// Passed-hand protection: after passing a ron, cannot ron on <= passed fan until next draw/meld.
		if s.MissedRonFan[seat] < 0 || sc.TotalFan > s.MissedRonFan[seat] {
			opts.CanRon = true
		}
	}
	if isRobbingKan || len(s.Wall) == 0 {
		return opts
	}
	// Sichuan forbids chi; only pon and minggang are allowed (and never on void suit).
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
	return opts
}

func (sichuanRules) OnKanSettled(s *state, seat int, kind string, fromSeat int, kanID string) {
	var transfers []Transfer
	switch kind {
	case "minggang":
		if fromSeat >= 0 && !s.WonSeats[fromSeat] {
			transfers = append(transfers, Transfer{
				From: s.Seats[fromSeat], To: s.Seats[seat], Amount: 2 * sichuanBase, Cause: "minggang", Ref: kanID,
			})
		}
	case "angang":
		for other := range seatCount {
			if other == seat || s.WonSeats[other] {
				continue
			}
			transfers = append(transfers, Transfer{
				From: s.Seats[other], To: s.Seats[seat], Amount: 2 * sichuanBase, Cause: "angang", Ref: kanID,
			})
		}
	case "kagang":
		for other := range seatCount {
			if other == seat || s.WonSeats[other] {
				continue
			}
			transfers = append(transfers, Transfer{
				From: s.Seats[other], To: s.Seats[seat], Amount: sichuanBase, Cause: "kagang", Ref: kanID,
			})
		}
	}
	if len(transfers) == 0 {
		return
	}
	applyTransfers(&s.Scores, &s.Pot, s.Seats, transfers)
	s.HandTransfers = append(s.HandTransfers, transfers...)
	s.KanCharges = append(s.KanCharges, KanCharge{
		KanID:     kanID,
		Gainer:    seat,
		Kind:      kind,
		Transfers: transfers,
	})
}

func (r sichuanRules) OnWins(s *state, wins []winContext, scores []WinScore) bool {
	var transfers []Transfer
	lastWinnerSeat := -1
	// An immediate kong discard that deals in returns that kong's income to
	// the original payers, regardless of the number of winners.
	if ctx := wins[0]; ctx.GangPao && len(s.KanCharges) > 0 {
		charge := &s.KanCharges[len(s.KanCharges)-1]
		if charge.Gainer == ctx.FromSeat {
			transfers = append(transfers, charge.refund()...)
		}
	}

	for i, ctx := range wins {
		sc := scores[i]
		payEach := sichuanPayout(sc.TotalFan, s.Rules.MaxFan, ctx.Tsumo, s.Rules.SelfDrawBonus)
		netGain := 0
		if ctx.Tsumo {
			for other := range seatCount {
				if other == ctx.Seat || s.WonSeats[other] {
					continue
				}
				transfers = append(transfers, Transfer{
					From: s.Seats[other], To: s.Seats[ctx.Seat], Amount: payEach, Cause: "tsumo",
				})
				netGain += payEach
			}
		} else {
			transfers = append(transfers, Transfer{
				From: s.Seats[ctx.FromSeat], To: s.Seats[ctx.Seat], Amount: payEach, Cause: "ron",
			})
			netGain += payEach
		}

		handSnap := slices.Clone(s.Hands[ctx.Seat])
		if !ctx.Tsumo {
			handSnap = append(handSnap, ctx.Tile)
		}
		SortTiles(handSnap)
		var fromID engine.SeatID
		if ctx.FromSeat >= 0 {
			fromID = s.Seats[ctx.FromSeat]
		}
		s.HandWins = append(s.HandWins, WinRecord{
			Seat:       s.Seats[ctx.Seat],
			FromSeat:   fromID,
			Tsumo:      ctx.Tsumo,
			RobbingKan: ctx.RobbingKan,
			WinTile:    ctx.Tile,
			Hand:       handSnap,
			Melds:      slices.Clone(s.Melds[ctx.Seat]),
			Score:      sc,
			Points:     netGain,
		})
		s.WonSeats[ctx.Seat] = true
		s.WinOrder = append(s.WinOrder, ctx.Seat)
		lastWinnerSeat = ctx.Seat
	}

	applyTransfers(&s.Scores, &s.Pot, s.Seats, transfers)
	s.HandTransfers = append(s.HandTransfers, transfers...)

	// Three winners end the blood battle. A wall which ran out earlier still
	// needs draw settlement for the remaining non-winners.
	if s.aliveCount() <= 1 {
		s.finishSichuanHand("blood_battle_end", nil, nil, nil)
		return true
	}
	if len(s.Wall) == 0 {
		r.OnExhaustiveDraw(s)
		return true
	}

	// Continue blood battle: next alive seat after the last winner (in turn order).
	next := s.nextAliveSeat(lastWinnerSeat)
	if next < 0 {
		s.finishSichuanHand("blood_battle_end", nil, nil, nil)
		return true
	}
	s.drawFor(next, false)
	return false
}

func (r sichuanRules) OnExhaustiveDraw(s *state) {
	// Identify alive seats: flower pigs (holding void suit), tenpai seats, and non-tenpai seats.
	var flowerPigs []int
	var tenpai []int
	var noten []int
	tenpaiMaxFan := make(map[int]int)

	for seat := range seatCount {
		if s.WonSeats[seat] {
			continue
		}
		if hasVoidTile(CountTiles(s.Hands[seat]), s.Melds[seat], s.VoidSuits[seat]) {
			flowerPigs = append(flowerPigs, seat)
			continue
		}
		maxFan, ok := r.maxTenpaiFan(s, seat)
		if ok {
			tenpai = append(tenpai, seat)
			tenpaiMaxFan[seat] = maxFan
		} else {
			noten = append(noten, seat)
		}
	}

	var transfers []Transfer
	capPay := sichuanBase * (1 << s.Rules.MaxFan)

	// 1. Cha Hua Zhu (查花猪): each flower pig pays capPay to every non-flower-pig alive seat.
	for _, pig := range flowerPigs {
		for seat := range seatCount {
			if s.WonSeats[seat] || slices.Contains(flowerPigs, seat) {
				continue
			}
			transfers = append(transfers, Transfer{
				From: s.Seats[pig], To: s.Seats[seat], Amount: capPay, Cause: "flower_pig",
			})
		}
	}

	// 2. Cha Da Jiao (查大叫): each non-tenpai non-pig seat pays each tenpai seat their max theoretical fan.
	for _, nt := range noten {
		for _, tp := range tenpai {
			pay := sichuanPayout(tenpaiMaxFan[tp], s.Rules.MaxFan, false, s.Rules.SelfDrawBonus)
			transfers = append(transfers, Transfer{
				From: s.Seats[nt], To: s.Seats[tp], Amount: pay, Cause: "cha_dajiao",
			})
		}
	}

	// 3. Tui Shui (退税): non-tenpai alive seats (noten + flower pigs) refund unrefunded kan income.
	for i := range s.KanCharges {
		kc := &s.KanCharges[i]
		if s.WonSeats[kc.Gainer] || slices.Contains(tenpai, kc.Gainer) {
			continue
		}
		transfers = append(transfers, kc.refund()...)
	}

	tenpaiIDs := make([]engine.SeatID, 0, len(tenpai))
	for _, seat := range tenpai {
		tenpaiIDs = append(tenpaiIDs, s.Seats[seat])
	}
	pigIDs := make([]engine.SeatID, 0, len(flowerPigs))
	for _, seat := range flowerPigs {
		pigIDs = append(pigIDs, s.Seats[seat])
	}
	s.finishSichuanHand("exhaustive_draw", tenpaiIDs, pigIDs, transfers)
}

func (s *state) finishSichuanHand(reason string, tenpai, flowerPigs []engine.SeatID, extraTransfers []Transfer) {
	applyTransfers(&s.Scores, &s.Pot, s.Seats, extraTransfers)
	s.HandTransfers = append(s.HandTransfers, extraTransfers...)

	deltas := make(map[engine.SeatID]int, seatCount)
	after := make(map[engine.SeatID]int, seatCount)
	revealed := make(map[engine.SeatID][]Tile, seatCount)
	for i := range seatCount {
		seat := s.Seats[i]
		deltas[seat] = s.Scores[i] - s.HandStartScr[i]
		after[seat] = s.Scores[i]
		revealed[seat] = slices.Clone(s.Hands[i])
	}
	s.LastResult = &HandResult{
		HandNumber:     s.HandNumber,
		RoundWind:      s.RoundWind,
		DealerIdx:      s.DealerIdx,
		Honba:          0,
		Reason:         reason,
		Wins:           slices.Clone(s.HandWins),
		TenpaiSeats:    tenpai,
		FlowerPigSeats: flowerPigs,
		Transfers:      slices.Clone(s.HandTransfers),
		ScoreDeltas:    deltas,
		ScoresAfter:    after,
		RevealedHands:  revealed,
	}
	s.Phase = PhaseHandResult
	if s.Rules.MatchLength == LengthSingle {
		s.finishMatch()
	}
}

func (r sichuanRules) maxTenpaiFan(s *state, seat int) (int, bool) {
	counts := CountTiles(s.Hands[seat])
	waits := WaitingKinds(counts, s.Melds[seat], r.FormOpts(s, seat))
	if len(waits) == 0 {
		return 0, false
	}
	bestFan := -1
	for _, wk := range waits {
		syn := Tile{ID: -200 - wk, Kind: wk}
		sc, ok := r.EvaluateWin(s, winContext{Seat: seat, FromSeat: (seat + 1) % seatCount, Tile: syn, Tsumo: false})
		if ok && sc.TotalFan > bestFan {
			bestFan = sc.TotalFan
		}
	}
	return bestFan, bestFan >= 0
}

func (sichuanRules) AdvanceNextHand(s *state) bool {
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
	// In Sichuan Blood Battle, the first winner becomes the next dealer (or next seat on draw).
	if len(s.WinOrder) > 0 {
		s.DealerIdx = s.WinOrder[0]
	} else {
		s.DealerIdx = (s.DealerIdx + 1) % seatCount
	}
	s.RoundWind = (s.HandNumber / 4) % 4
	return false
}

func sichuanPayout(fan, maxFan int, tsumo bool, selfDrawBonus string) int {
	extra := 0
	if tsumo && selfDrawBonus == "add_base" {
		extra = sichuanBase
	}
	return sichuanBase*(1<<min(fan, maxFan)) + extra
}

func sichuanFanLabel(fan int, items []FanItem) string {
	if len(items) > 0 {
		return fmt.Sprintf("%s（%d番）", items[0].Name, fan)
	}
	return fmt.Sprintf("平胡（%d番）", fan)
}
