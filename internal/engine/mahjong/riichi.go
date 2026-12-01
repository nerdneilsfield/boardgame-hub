package mahjong

import (
	"slices"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
)

type riichiRules struct{}

func (riichiRules) ID() string { return VariantRiichi }

func (riichiRules) DeckSpec(cfg RulesView) deckSpec {
	return deckSpec{
		includeHonors:  true,
		includeFlowers: false,
		redFives:       cfg.RedDora,
		deadWallSize:   14,
	}
}

func (riichiRules) InitHand(_ *state) {}

func (riichiRules) FormOpts(_ *state, _ int) FormOpts {
	return FormOpts{
		AllowSevenPairs:      true,
		AllowFourAsTwoPairs:  false,
		AllowThirteenOrphans: true,
		AllowKnitted:         false,
		VoidSuit:             -1,
	}
}

func (riichiRules) ShantenOpts(_ *state, _ int) ShantenOpts {
	return ShantenOpts{
		AllowSevenPairs:      true,
		AllowFourAsTwoPairs:  false,
		AllowThirteenOrphans: true,
		AllowKnitted:         false,
		VoidSuit:             -1,
	}
}

func (riichiRules) isClosed(s *state, seat int) bool {
	for _, m := range s.Melds[seat] {
		if m.Open {
			return false
		}
	}
	return true
}

func (r riichiRules) CanDiscard(s *state, seat int, tile Tile) bool {
	if s.Riichi[seat] {
		// Once in Riichi, only tsumogiri (the tile just drawn) may be discarded.
		return s.JustDrew && tile.ID == s.LastDrawnID
	}
	return !slices.Contains(s.KuikaeForbidden, tile.Kind)
}

func (r riichiRules) RiichiDiscardIDs(s *state, seat int) []int {
	if !s.JustDrew || s.Riichi[seat] || !r.isClosed(s, seat) || s.Scores[seat] < 1000 || len(s.Wall) < 4 {
		return nil
	}
	opts := r.FormOpts(s, seat)
	var out []int
	seenKind := make(map[int]bool)
	counts := CountTiles(s.Hands[seat])
	for _, t := range s.Hands[seat] {
		if valid, ok := seenKind[t.Kind]; ok {
			if valid {
				out = append(out, t.ID)
			}
			continue
		}
		counts[t.Kind]--
		waits := WaitingKinds(counts, s.Melds[seat], opts)
		counts[t.Kind]++
		ok := len(waits) > 0
		seenKind[t.Kind] = ok
		if ok {
			out = append(out, t.ID)
		}
	}
	return out
}

func (r riichiRules) CanAnkan(s *state, seat int) [][]int {
	if len(s.Wall) == 0 || s.TotalKans >= 4 {
		return nil
	}
	byKind := make(map[int][]int)
	for _, t := range s.Hands[seat] {
		byKind[t.Kind] = append(byKind[t.Kind], t.ID)
	}
	var groups [][]int
	for kind, ids := range byKind {
		if len(ids) != 4 {
			continue
		}
		if s.Riichi[seat] {
			// Riichi concealed kan strict check (WRC):
			// 1. Must involve the just-drawn tile.
			// 2. Waiting kinds must be identical before & after kan.
			// 3. In every standard decomposition of the pre-kan tenpai hand (for every wait),
			//    the 3 pre-existing tiles of `kind` must strictly form a triplet (no structure change).
			if !slices.Contains(ids, s.LastDrawnID) {
				continue
			}
			if !r.riichiAnkanAllowed(s, seat, kind) {
				continue
			}
		}
		slices.Sort(ids)
		groups = append(groups, ids)
	}
	slices.SortFunc(groups, func(a, b []int) int { return a[0] - b[0] })
	return groups
}

func (r riichiRules) riichiAnkanAllowed(s *state, seat, kind int) bool {
	opts := r.FormOpts(s, seat)
	// Pre-kan 13-tile counts (hand minus just-drawn tile, which has kind == `kind`).
	before := CountTiles(s.Hands[seat])
	before[kind]--
	waitsBefore := WaitingKinds(before, s.Melds[seat], opts)
	if len(waitsBefore) == 0 {
		return false
	}
	// Post-kan 10-tile counts (hand minus all 4 copies of `kind`) + 1 additional angang meld.
	after := CountTiles(s.Hands[seat])
	after[kind] = 0
	meldsAfter := append(slices.Clone(s.Melds[seat]), Meld{
		Type:  "angang",
		Tiles: []Tile{{Kind: kind}, {Kind: kind}, {Kind: kind}, {Kind: kind}},
		Open:  false,
	})
	waitsAfter := WaitingKinds(after, meldsAfter, opts)
	if !slices.Equal(waitsBefore, waitsAfter) {
		return false
	}
	// WRC structure checks also include theoretical shapes requiring a fifth copy.
	fixed := meldsToGroups(s.Melds[seat])
	locked := LockedCounts(s.Melds[seat])
	for w := range BasicKindCount {
		before[w]++
		var decomps []HandDecomp
		if before[w]+locked[w] <= 4 {
			decomps = DecomposeAll(before, s.Melds[seat], w, true, opts)
		} else {
			decomps = decomposeStandard(before, fixed, 4-len(fixed), w, true)
		}
		before[w]--
		for _, d := range decomps {
			if d.Form != FormStandard {
				return false
			}
			hasTriplet := false
			for _, g := range d.Groups {
				if !g.Fixed && g.Kind == GroupTriplet && g.Tile == kind {
					hasTriplet = true
					break
				}
			}
			if !hasTriplet {
				return false
			}
		}
	}
	return true
}

func (riichiRules) CanKakan(s *state, seat int) []int {
	if s.Riichi[seat] || len(s.Wall) == 0 || s.TotalKans >= 4 {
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

func (riichiRules) CanKyushu(s *state, seat int) bool {
	if !s.FirstTurnOK || s.TurnCounts[seat] != 0 || !s.JustDrew {
		return false
	}
	seen := make(map[int]bool)
	for _, t := range s.Hands[seat] {
		if IsTerminalOrHonor(t.Kind) {
			seen[t.Kind] = true
		}
	}
	return len(seen) >= 9
}

func (r riichiRules) isFuriten(s *state, seat int) bool {
	if s.TempFuriten[seat] || s.RiichiFuriten[seat] {
		return true
	}
	counts := CountTiles(s.Hands[seat])
	waits := WaitingKinds(counts, s.Melds[seat], r.FormOpts(s, seat))
	if len(waits) == 0 {
		return false
	}
	// Discard furiten persists even if a previously discarded tile was claimed by someone else.
	for _, d := range s.Discards[seat] {
		if slices.Contains(waits, d.Tile.Kind) {
			return true
		}
	}
	return false
}

func (r riichiRules) AllowedClaims(s *state, seat, fromSeat int, tile Tile, isRobbingKan bool) ClaimOptions {
	var opts ClaimOptions
	if !r.isFuriten(s, seat) {
		if _, ok := r.EvaluateWin(s, s.ronCtx(seat, fromSeat, tile, isRobbingKan)); ok {
			opts.CanRon = true
		}
	}
	if isRobbingKan || s.Riichi[seat] || len(s.Wall) == 0 || s.fourKansAbortPending() {
		return opts
	}

	// Pon & Minggang options (distinguish red five combinations cleanly).
	var matching []Tile
	for _, t := range s.Hands[seat] {
		if t.Kind == tile.Kind {
			matching = append(matching, t)
		}
	}
	if len(matching) >= 2 {
		if slices.ContainsFunc(s.Hands[seat], func(t Tile) bool { return t.Kind != tile.Kind }) {
			opts.CanPon = true
			opts.PonTiles = uniquePairCombos(matching)
		}
	}
	if len(matching) >= 3 && s.TotalKans < 4 {
		opts.CanMinggang = true
		opts.MinggangTiles = []int{matching[0].ID, matching[1].ID, matching[2].ID}
	}

	// Chi is only available to the seat immediately after fromSeat on suited tiles.
	if (fromSeat+1)%seatCount == seat && IsSuited(tile.Kind) {
		opts.ChiOptions = riichiChiOptions(s.Hands[seat], tile.Kind)
	}
	return opts
}

func (r riichiRules) completesHand(s *state, seat int, tile Tile) bool {
	counts := CountTiles(s.Hands[seat])
	if counts[tile.Kind]+LockedCounts(s.Melds[seat])[tile.Kind] >= 4 {
		return false
	}
	counts[tile.Kind]++
	return CanWin(counts, s.Melds[seat], r.FormOpts(s, seat))
}

func (s *state) markMissedRiichiRon(seat int) {
	s.TempFuriten[seat] = true
	if s.Riichi[seat] {
		s.RiichiFuriten[seat] = true
	}
}

func uniquePairCombos(tiles []Tile) [][]int {
	var out [][]int
	seenKey := make(map[[2]bool]bool)
	for i := range len(tiles) {
		for j := i + 1; j < len(tiles); j++ {
			k := [2]bool{tiles[i].Red, tiles[j].Red}
			if seenKey[k] {
				continue
			}
			seenKey[k] = true
			out = append(out, []int{tiles[i].ID, tiles[j].ID})
		}
	}
	return out
}

func riichiChiOptions(hand []Tile, target int) [][]int {
	suitBase := (target / 9) * 9
	pos := target % 9
	findReps := func(kind int) []Tile {
		var reps []Tile
		var seenRed, seenNorm bool
		for _, t := range hand {
			if t.Kind != kind {
				continue
			}
			if t.Red && !seenRed {
				seenRed = true
				reps = append(reps, t)
			} else if !t.Red && !seenNorm {
				seenNorm = true
				reps = append(reps, t)
			}
		}
		return reps
	}
	var out [][]int
	patterns := [][2]int{{pos - 2, pos - 1}, {pos - 1, pos + 1}, {pos + 1, pos + 2}}
	for _, p := range patterns {
		if p[0] < 0 || p[1] > 8 {
			continue
		}
		aReps := findReps(suitBase + p[0])
		bReps := findReps(suitBase + p[1])
		for _, a := range aReps {
			for _, b := range bReps {
				// Prevent kuikae deadlock: caller must have at least one legal discard left.
				forbidden := computeKuikae("chi", target, []int{a.Kind, b.Kind})
				hasOther := false
				for _, t := range hand {
					if t.ID != a.ID && t.ID != b.ID && !slices.Contains(forbidden, t.Kind) {
						hasOther = true
						break
					}
				}
				if hasOther {
					out = append(out, []int{a.ID, b.ID})
				}
			}
		}
	}
	return out
}

func (riichiRules) OnKanSettled(s *state, _ int, _ string, _ int, _ string) {
	if s.DoraCount < 5 {
		s.DoraCount++
	}
}

func (r riichiRules) OnWins(s *state, wins []winContext, scores []WinScore) bool {
	var transfers []Transfer
	var records []WinRecord
	dealerWon := false
	anyRiichiWinner := false

	for i, ctx := range wins {
		sc := scores[i]
		if ctx.Seat == s.DealerIdx {
			dealerWon = true
		}
		if s.Riichi[ctx.Seat] {
			anyRiichiWinner = true
		}
		isDealer := ctx.Seat == s.DealerIdx
		var winTransfers []Transfer
		netGain := 0

		if ctx.Tsumo {
			if isDealer {
				each := ceil100(sc.BasePoint*2) + s.Honba*100
				for other := range seatCount {
					if other == ctx.Seat {
						continue
					}
					winTransfers = append(winTransfers, Transfer{
						From: s.Seats[other], To: s.Seats[ctx.Seat], Amount: each, Cause: "tsumo",
					})
					netGain += each
				}
			} else {
				dealerPay := ceil100(sc.BasePoint*2) + s.Honba*100
				nonDealerPay := ceil100(sc.BasePoint) + s.Honba*100
				for other := range seatCount {
					if other == ctx.Seat {
						continue
					}
					amt := nonDealerPay
					if other == s.DealerIdx {
						amt = dealerPay
					}
					winTransfers = append(winTransfers, Transfer{
						From: s.Seats[other], To: s.Seats[ctx.Seat], Amount: amt, Cause: "tsumo",
					})
					netGain += amt
				}
			}
		} else {
			mult := 4
			if isDealer {
				mult = 6
			}
			// Only the closest winner in turn order (i == 0) collects honba & pot in multi-ron.
			honbaBonus := 0
			if i == 0 {
				honbaBonus = s.Honba * 300
			}
			pay := ceil100(sc.BasePoint*mult) + honbaBonus
			winTransfers = append(winTransfers, Transfer{
				From: s.Seats[ctx.FromSeat], To: s.Seats[ctx.Seat], Amount: pay, Cause: "ron",
			})
			netGain += pay
		}

		// Pot sticks go to the first winner (head-bump order).
		if i == 0 && s.Pot > 0 {
			winTransfers = append(winTransfers, Transfer{
				From: PotAccount, To: s.Seats[ctx.Seat], Amount: s.Pot, Cause: "riichi_pot",
			})
			netGain += s.Pot
		}

		transfers = append(transfers, winTransfers...)
		handSnap := slices.Clone(s.Hands[ctx.Seat])
		if !ctx.Tsumo {
			handSnap = append(handSnap, ctx.Tile)
		}
		SortTiles(handSnap)
		var fromID engine.SeatID
		if ctx.FromSeat >= 0 {
			fromID = s.Seats[ctx.FromSeat]
		}
		records = append(records, WinRecord{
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
	}

	applyTransfers(&s.Scores, &s.Pot, s.Seats, transfers)
	s.HandTransfers = append(s.HandTransfers, transfers...)
	s.HandWins = append(s.HandWins, records...)

	deltas := make(map[engine.SeatID]int, seatCount)
	after := make(map[engine.SeatID]int, seatCount)
	revealed := make(map[engine.SeatID][]Tile, seatCount)
	for i := range seatCount {
		seat := s.Seats[i]
		deltas[seat] = s.Scores[i] - s.HandStartScr[i]
		after[seat] = s.Scores[i]
	}
	for _, rec := range records {
		revealed[rec.Seat] = rec.Hand
	}
	reason := "ron"
	if len(wins) == 1 && wins[0].Tsumo {
		reason = "tsumo"
	}
	var ura []Tile
	if anyRiichiWinner {
		ura = s.uraIndicators()
	}
	s.NextRenchan = dealerWon
	s.LastResult = &HandResult{
		HandNumber:    s.HandNumber,
		RoundWind:     s.RoundWind,
		DealerIdx:     s.DealerIdx,
		Honba:         s.Honba,
		Reason:        reason,
		Wins:          records,
		UraIndicators: ura,
		Transfers:     slices.Clone(s.HandTransfers),
		ScoreDeltas:   deltas,
		ScoresAfter:   after,
		RevealedHands: revealed,
		Renchan:       dealerWon,
	}
	s.Phase = PhaseHandResult
	if s.Rules.MatchLength == LengthSingle {
		s.finishMatch()
	}
	return true
}

func (r riichiRules) OnExhaustiveDraw(s *state) {
	// Check Nagashi Mangan (流局满贯) first: all own discards are terminals/honors and none were claimed.
	var transfers []Transfer
	nagashiTriggered := false
	dealerNagashi := false
	for seat := range seatCount {
		if len(s.Discards[seat]) == 0 {
			continue
		}
		allYao := true
		for _, d := range s.Discards[seat] {
			if d.Claimed || !IsTerminalOrHonor(d.Tile.Kind) {
				allYao = false
				break
			}
		}
		if !allYao {
			continue
		}
		nagashiTriggered = true
		dealerNagashi = dealerNagashi || seat == s.DealerIdx
		for other := range seatCount {
			if other == seat {
				continue
			}
			amt := 2000
			if seat == s.DealerIdx || other == s.DealerIdx {
				amt = 4000
			}
			amt += s.Honba * 100
			transfers = append(transfers, Transfer{
				From: s.Seats[other], To: s.Seats[seat], Amount: amt, Cause: "nagashi_mangan",
			})
		}
	}
	if nagashiTriggered {
		s.finishDraw("nagashi_mangan", nil, nil, transfers, dealerNagashi)
		return
	}

	opts := r.FormOpts(s, 0)
	var tenpai []engine.SeatID
	var noten []engine.SeatID
	dealerTenpai := false
	for seat := range seatCount {
		counts := CountTiles(s.Hands[seat])
		waits := WaitingKinds(counts, s.Melds[seat], opts)
		if len(waits) > 0 {
			tenpai = append(tenpai, s.Seats[seat])
			if seat == s.DealerIdx {
				dealerTenpai = true
			}
		} else {
			noten = append(noten, s.Seats[seat])
		}
	}
	// Standard 3000-point noten penalty if Nagashi Mangan did not trigger.
	if len(tenpai) > 0 && len(noten) > 0 {
		perPair := 3000 / (len(noten) * len(tenpai))
		for _, payer := range noten {
			for _, receiver := range tenpai {
				transfers = append(transfers, Transfer{
					From: payer, To: receiver, Amount: perPair, Cause: "noten_penalty",
				})
			}
		}
	}
	s.finishDraw("exhaustive_draw", tenpai, nil, transfers, dealerTenpai)
}

func (riichiRules) AdvanceNextHand(s *state) bool {
	if s.Rules.MatchLength == LengthSingle {
		return true
	}
	// Bust check (tobi): any seat below 0 ends the match immediately.
	for i := range seatCount {
		if s.Scores[i] < 0 {
			return true
		}
	}
	maxRoundWind := 0
	if s.Rules.MatchLength == LengthSouth {
		maxRoundWind = 1
	}
	wasDraw := s.LastResult != nil && (s.LastResult.Reason == "exhaustive_draw" || s.LastResult.Reason == "kyushu" || s.LastResult.Reason == "four_kans")
	if s.NextRenchan {
		s.Honba++
		return false
	}
	if wasDraw {
		s.Honba++
	} else {
		s.Honba = 0
	}
	if s.DealerIdx == seatCount-1 {
		if s.RoundWind >= maxRoundWind {
			return true
		}
		s.RoundWind++
		s.DealerIdx = 0
	} else {
		s.DealerIdx++
	}
	return false
}

func ceil100(v int) int {
	if v%100 == 0 {
		return v
	}
	return (v/100 + 1) * 100
}
