package mahjong

import (
	"fmt"
	"slices"
)

// MCR fan identifiers covering the complete WMO 81-fan system.
type mcrFanID int

const (
	// 88 fan
	fanBigFourWinds mcrFanID = iota
	fanBigThreeDragons
	fanAllGreen
	fanNineGates
	fanFourKongs
	fanSevenShiftedPairs
	fanThirteenOrphans
	// 64 fan
	fanAllTerminals
	fanLittleFourWinds
	fanLittleThreeDragons
	fanAllHonors
	fanFourConcealedPungs
	fanPureTerminalChows
	// 48 fan
	fanQuadrupleChow
	fanFourPureShiftedPungs
	// 32 fan
	fanFourShiftedChows
	fanThreeKongs
	fanAllTerminalsAndHonors
	// 24 fan
	fanSevenPairs
	fanGreaterHonorsKnitted
	fanAllEvenPungs
	fanFullFlush
	fanPureTripleChow
	fanPureShiftedPungs
	fanUpperTiles
	fanMiddleTiles
	fanLowerTiles
	// 16 fan
	fanPureStraight
	fanThreeSuitedTerminalChows
	fanPureShiftedChows
	fanAllFives
	fanTriplePung
	fanThreeConcealedPungs
	// 12 fan
	fanLesserHonorsKnitted
	fanKnittedStraight
	fanUpperFour
	fanLowerFour
	fanBigThreeWinds
	// 8 fan
	fanMixedStraight
	fanReversibleTiles
	fanMixedTripleChow
	fanMixedShiftedPungs
	fanChickenHand
	fanLastTileDraw
	fanLastTileClaim
	fanOutWithReplacement
	fanRobbingTheKong
	// 6 fan
	fanAllPungs
	fanHalfFlush
	fanMixedShiftedChows
	fanAllTypes
	fanMeldedHand
	fanTwoConcealedKongs
	fanTwoDragonPungs
	// 4 fan
	fanOutsideHand
	fanFullyConcealedHand
	fanTwoMeldedKongs
	fanLastTile
	// 2 fan
	fanDragonPung
	fanPrevalentWind
	fanSeatWind
	fanConcealedHand
	fanAllChows
	fanTileHog
	fanDoublePung
	fanTwoConcealedPungs
	fanConcealedKong
	fanAllSimples
	// 1 fan
	fanPureDoubleChow
	fanMixedDoubleChow
	fanShortStraight
	fanTwoTerminalChows
	fanPungOfTerminalsOrHonors
	fanMeldedKong
	fanOneVoidedSuit
	fanNoHonors
	fanEdgeWait
	fanClosedWait
	fanSingleWait
	fanSelfDrawn
	fanFlowerTiles
	fanMixedKongs // MIL clarification for one exposed and one concealed kong.
)

type mcrFanMeta struct {
	name    string
	fan     int
	implies []mcrFanID
}

// mcrTable lists the MCR fan values and exclusions, including the MIL mixed-kong clarification.
var mcrTable = map[mcrFanID]mcrFanMeta{
	fanBigFourWinds:             {"大四喜", 88, []mcrFanID{fanBigThreeWinds, fanAllPungs, fanPrevalentWind, fanSeatWind, fanPungOfTerminalsOrHonors}},
	fanBigThreeDragons:          {"大三元", 88, []mcrFanID{fanTwoDragonPungs, fanDragonPung}},
	fanAllGreen:                 {"绿一色", 88, []mcrFanID{fanHalfFlush, fanOneVoidedSuit}},
	fanNineGates:                {"九莲宝灯", 88, []mcrFanID{fanFullFlush, fanConcealedHand}},
	fanFourKongs:                {"四杠", 88, []mcrFanID{fanThreeKongs, fanAllPungs, fanTwoConcealedKongs, fanTwoMeldedKongs, fanConcealedKong, fanMeldedKong, fanSingleWait}},
	fanSevenShiftedPairs:        {"连七对", 88, []mcrFanID{fanSevenPairs, fanFullFlush, fanConcealedHand, fanSingleWait}},
	fanThirteenOrphans:          {"十三幺", 88, []mcrFanID{fanAllTypes, fanConcealedHand, fanSingleWait}},
	fanAllTerminals:             {"清幺九", 64, []mcrFanID{fanAllTerminalsAndHonors, fanAllPungs, fanOutsideHand, fanPungOfTerminalsOrHonors, fanNoHonors, fanDoublePung}},
	fanLittleFourWinds:          {"小四喜", 64, []mcrFanID{fanBigThreeWinds, fanPungOfTerminalsOrHonors}},
	fanLittleThreeDragons:       {"小三元", 64, []mcrFanID{fanTwoDragonPungs, fanDragonPung}},
	fanAllHonors:                {"字一色", 64, []mcrFanID{fanAllTerminalsAndHonors, fanAllPungs, fanOutsideHand, fanPungOfTerminalsOrHonors}},
	fanFourConcealedPungs:       {"四暗刻", 64, []mcrFanID{fanAllPungs, fanThreeConcealedPungs, fanTwoConcealedPungs, fanConcealedHand}},
	fanPureTerminalChows:        {"一色双龙会", 64, []mcrFanID{fanFullFlush, fanAllChows, fanPureDoubleChow, fanTwoTerminalChows, fanNoHonors}},
	fanQuadrupleChow:            {"一色四同顺", 48, []mcrFanID{fanPureTripleChow, fanPureShiftedPungs, fanTileHog, fanPureDoubleChow}},
	fanFourPureShiftedPungs:     {"一色四节高", 48, []mcrFanID{fanPureShiftedPungs, fanAllPungs}},
	fanFourShiftedChows:         {"一色四步高", 32, []mcrFanID{fanPureShiftedChows, fanShortStraight, fanTwoTerminalChows}},
	fanThreeKongs:               {"三杠", 32, []mcrFanID{fanTwoConcealedKongs, fanTwoMeldedKongs, fanConcealedKong, fanMeldedKong}},
	fanAllTerminalsAndHonors:    {"混幺九", 32, []mcrFanID{fanAllPungs, fanOutsideHand, fanPungOfTerminalsOrHonors}},
	fanSevenPairs:               {"七对", 24, []mcrFanID{fanConcealedHand, fanSingleWait}},
	fanGreaterHonorsKnitted:     {"七星不靠", 24, []mcrFanID{fanLesserHonorsKnitted, fanAllTypes, fanConcealedHand}},
	fanAllEvenPungs:             {"全双刻", 24, []mcrFanID{fanAllPungs, fanAllSimples, fanNoHonors}},
	fanFullFlush:                {"清一色", 24, []mcrFanID{fanOneVoidedSuit, fanNoHonors}},
	fanPureTripleChow:           {"一色三同顺", 24, nil},
	fanPureShiftedPungs:         {"一色三节高", 24, []mcrFanID{}},
	fanUpperTiles:               {"全大", 24, []mcrFanID{fanUpperFour, fanNoHonors}},
	fanMiddleTiles:              {"全中", 24, []mcrFanID{fanAllSimples, fanNoHonors}},
	fanLowerTiles:               {"全小", 24, []mcrFanID{fanLowerFour, fanNoHonors}},
	fanPureStraight:             {"清龙", 16, nil},
	fanThreeSuitedTerminalChows: {"三色双龙会", 16, []mcrFanID{fanAllChows, fanMixedDoubleChow, fanTwoTerminalChows, fanNoHonors}},
	fanPureShiftedChows:         {"一色三步高", 16, []mcrFanID{}},
	fanAllFives:                 {"全带五", 16, []mcrFanID{fanAllSimples, fanNoHonors}},
	fanTriplePung:               {"三同刻", 16, []mcrFanID{fanDoublePung}},
	fanThreeConcealedPungs:      {"三暗刻", 16, []mcrFanID{fanTwoConcealedPungs}},
	fanLesserHonorsKnitted:      {"全不靠", 12, []mcrFanID{fanAllTypes, fanConcealedHand}},
	fanKnittedStraight:          {"组合龙", 12, []mcrFanID{}},
	fanUpperFour:                {"大于五", 12, []mcrFanID{fanNoHonors}},
	fanLowerFour:                {"小于五", 12, []mcrFanID{fanNoHonors}},
	fanBigThreeWinds:            {"三风刻", 12, nil},
	fanMixedStraight:            {"花龙", 8, []mcrFanID{}},
	fanReversibleTiles:          {"推不倒", 8, []mcrFanID{fanOneVoidedSuit}},
	fanMixedTripleChow:          {"三色三同顺", 8, nil},
	fanMixedShiftedPungs:        {"三色三节高", 8, []mcrFanID{}},
	fanChickenHand:              {"无番和", 8, []mcrFanID{}},
	fanLastTileDraw:             {"妙手回春", 8, []mcrFanID{fanSelfDrawn}},
	fanLastTileClaim:            {"海底捞月", 8, []mcrFanID{}},
	fanOutWithReplacement:       {"杠上开花", 8, []mcrFanID{fanSelfDrawn}},
	fanRobbingTheKong:           {"抢杠和", 8, []mcrFanID{fanLastTile}},
	fanAllPungs:                 {"碰碰和", 6, []mcrFanID{}},
	fanHalfFlush:                {"混一色", 6, []mcrFanID{fanOneVoidedSuit}},
	fanMixedShiftedChows:        {"三色三步高", 6, []mcrFanID{}},
	fanAllTypes:                 {"五门齐", 6, []mcrFanID{}},
	fanMeldedHand:               {"全求人", 6, []mcrFanID{fanSingleWait}},
	fanTwoConcealedKongs:        {"双暗杠", 6, []mcrFanID{fanTwoConcealedPungs, fanConcealedKong}},
	fanTwoDragonPungs:           {"双箭刻", 6, []mcrFanID{fanDragonPung}},
	fanOutsideHand:              {"全带幺", 4, []mcrFanID{}},
	fanFullyConcealedHand:       {"不求人", 4, []mcrFanID{fanConcealedHand, fanSelfDrawn}},
	fanTwoMeldedKongs:           {"双明杠", 4, []mcrFanID{fanMeldedKong}},
	fanLastTile:                 {"和绝张", 4, []mcrFanID{}},
	fanDragonPung:               {"箭刻", 2, nil},
	fanPrevalentWind:            {"圈风刻", 2, nil},
	fanSeatWind:                 {"门风刻", 2, nil},
	fanConcealedHand:            {"门前清", 2, []mcrFanID{}},
	fanAllChows:                 {"平和", 2, []mcrFanID{fanNoHonors}},
	fanTileHog:                  {"四归一", 2, []mcrFanID{}},
	fanDoublePung:               {"双同刻", 2, []mcrFanID{}},
	fanTwoConcealedPungs:        {"双暗刻", 2, []mcrFanID{}},
	fanConcealedKong:            {"暗杠", 2, []mcrFanID{}},
	fanAllSimples:               {"断幺", 2, []mcrFanID{fanNoHonors}},
	fanPureDoubleChow:           {"一般高", 1, []mcrFanID{}},
	fanMixedDoubleChow:          {"喜相逢", 1, []mcrFanID{}},
	fanShortStraight:            {"连六", 1, []mcrFanID{}},
	fanTwoTerminalChows:         {"老少副", 1, []mcrFanID{}},
	fanPungOfTerminalsOrHonors:  {"幺九刻", 1, []mcrFanID{}},
	fanMeldedKong:               {"明杠", 1, []mcrFanID{}},
	fanOneVoidedSuit:            {"缺一门", 1, []mcrFanID{}},
	fanNoHonors:                 {"无字", 1, []mcrFanID{}},
	fanEdgeWait:                 {"边张", 1, []mcrFanID{}},
	fanClosedWait:               {"嵌张", 1, []mcrFanID{}},
	fanSingleWait:               {"单钓将", 1, []mcrFanID{}},
	fanSelfDrawn:                {"自摸", 1, []mcrFanID{}},
	fanFlowerTiles:              {"花牌", 1, []mcrFanID{}},
	fanMixedKongs:               {"明暗杠", 5, nil},
}

// EvaluateWin scores a Chinese Standard (MCR) hand across all valid decompositions
// and enforces the MinFan (default 8) threshold strictly excluding flower tiles.
func (r mcrRules) EvaluateWin(s *state, ctx winContext) (WinScore, bool) {
	allTiles := slices.Clone(s.Hands[ctx.Seat])
	if !ctx.Tsumo {
		allTiles = append(allTiles, ctx.Tile)
	}
	counts := CountTiles(allTiles)
	decomps := DecomposeAll(counts, s.Melds[ctx.Seat], ctx.Tile.Kind, ctx.Tsumo, r.FormOpts(s, ctx.Seat))
	if len(decomps) == 0 {
		return WinScore{}, false
	}

	fullCounts := counts
	for _, m := range s.Melds[ctx.Seat] {
		for _, t := range m.Tiles {
			if t.Kind < BasicKindCount {
				fullCounts[t.Kind]++
			}
		}
	}

	// Count public occurrences of winTile (discards + open melds) for Last Tile (和绝张 4 fan).
	publicCopies := 0
	for seat := range seatCount {
		for _, d := range s.Discards[seat] {
			if !d.Claimed && d.Tile.Kind == ctx.Tile.Kind && d.Tile.ID != ctx.Tile.ID {
				publicCopies++
			}
		}
		for _, m := range s.Melds[seat] {
			if !m.Open {
				continue
			}
			for _, t := range m.Tiles {
				if t.Kind == ctx.Tile.Kind && t.ID != ctx.Tile.ID {
					publicCopies++
				}
			}
		}
	}
	isLastTile := publicCopies == 3

	seatWind := KindEast + (ctx.Seat-s.DealerIdx+seatCount)%seatCount
	roundWind := KindEast + s.RoundWind%4
	flowerCount := len(s.Flowers[ctx.Seat])
	singleWait := true
	for kind := range BasicKindCount {
		if kind == ctx.Tile.Kind {
			continue
		}
		before := counts
		before[ctx.Tile.Kind]--
		before[kind]++
		// Wait fans use theoretical shapes, including otherwise complete
		// waits on a fifth copy already consumed by the hand.
		if canFormStandard(before, 4-len(s.Melds[ctx.Seat])) ||
			(len(s.Melds[ctx.Seat]) == 0 && isSevenPairs(before, true)) ||
			canFormKnittedStraight(before, len(s.Melds[ctx.Seat])) {
			singleWait = false
			break
		}
	}

	bestBase := -1
	var best WinScore

	for _, d := range decomps {
		if !singleWait || d.WinInKnit {
			d.WaitType = WaitSpecial
		}
		sc := scoreMCRDecomp(s, ctx, d, fullCounts, seatWind, roundWind, isLastTile, flowerCount)
		if sc.BaseFan >= s.Rules.MinFan && sc.BaseFan > bestBase {
			bestBase = sc.BaseFan
			best = sc
		}
	}
	return best, bestBase >= s.Rules.MinFan
}

func scoreMCRDecomp(
	s *state,
	ctx winContext,
	d HandDecomp,
	fullCounts [BasicKindCount]int,
	seatWind, roundWind int,
	isLastTile bool,
	flowerCount int,
) WinScore {
	closed := true
	openMelds := 0
	concealedKongs, meldedKongs := 0, 0
	for _, m := range s.Melds[ctx.Seat] {
		if m.Open {
			closed = false
			openMelds++
		}
		switch m.Type {
		case "angang":
			concealedKongs++
		case "minggang", "kagang":
			meldedKongs++
		}
	}
	totalKongs := concealedKongs + meldedKongs

	hits := make(map[mcrFanID]int)
	add := func(id mcrFanID, n int) {
		if n > 0 {
			hits[id] += n
		}
	}

	// ---- 1. Tile-set & suit properties ----
	var hasSuit [3]bool
	hasWind, hasDragon := false, false
	for k, c := range fullCounts {
		if c == 0 {
			continue
		}
		switch {
		case IsSuited(k):
			hasSuit[SuitOf(k)] = true
		case IsWind(k):
			hasWind = true
		case IsDragon(k):
			hasDragon = true
		}
	}
	suitCount := 0
	for _, h := range hasSuit {
		if h {
			suitCount++
		}
	}
	hasHonor := hasWind || hasDragon

	if allTilesMatch(fullCounts, IsGreen) {
		add(fanAllGreen, 1)
	}
	if allTilesMatch(fullCounts, IsHonor) {
		add(fanAllHonors, 1)
	} else if allTilesMatch(fullCounts, IsTerminal) {
		add(fanAllTerminals, 1)
	} else if allTilesMatch(fullCounts, IsTerminalOrHonor) {
		add(fanAllTerminalsAndHonors, 1)
	}
	if allTilesMatch(fullCounts, IsSimple) {
		add(fanAllSimples, 1)
	}
	if allTilesMatch(fullCounts, IsReversible) {
		add(fanReversibleTiles, 1)
	}
	if !hasHonor {
		add(fanNoHonors, 1)
		if allTilesMatch(fullCounts, func(k int) bool { return IsSuited(k) && NumOf(k) >= 7 }) {
			add(fanUpperTiles, 1)
		} else if allTilesMatch(fullCounts, func(k int) bool { return IsSuited(k) && NumOf(k) >= 4 && NumOf(k) <= 6 }) {
			add(fanMiddleTiles, 1)
		} else if allTilesMatch(fullCounts, func(k int) bool { return IsSuited(k) && NumOf(k) <= 3 }) {
			add(fanLowerTiles, 1)
		} else if allTilesMatch(fullCounts, func(k int) bool { return IsSuited(k) && NumOf(k) >= 6 }) {
			add(fanUpperFour, 1)
		} else if allTilesMatch(fullCounts, func(k int) bool { return IsSuited(k) && NumOf(k) <= 4 }) {
			add(fanLowerFour, 1)
		}
	}
	switch suitCount {
	case 1:
		if !hasHonor {
			add(fanFullFlush, 1)
		} else {
			add(fanHalfFlush, 1)
		}
	case 2:
		add(fanOneVoidedSuit, 1)
	}
	if suitCount == 3 && hasWind && hasDragon {
		add(fanAllTypes, 1)
	}

	// ---- 2. Special forms ----
	switch d.Form {
	case FormThirteenOrphans:
		add(fanThirteenOrphans, 1)
	case FormGreaterHonorsKnitted:
		add(fanGreaterHonorsKnitted, 1)
	case FormAllUnrelated:
		add(fanLesserHonorsKnitted, 1)
		numbered := 0
		for _, count := range fullCounts[:KindEast] {
			numbered += count
		}
		if numbered == 9 {
			add(fanKnittedStraight, 1)
		}
	case FormSevenPairs:
		if isSevenShiftedPairs(fullCounts) {
			add(fanSevenShiftedPairs, 1)
		} else {
			add(fanSevenPairs, 1)
		}
		// Tile Hog (四归一) applies to each 4-of-a-kind in MCR Seven Pairs.
		hogs := 0
		for k := range BasicKindCount {
			if fullCounts[k] == 4 {
				hogs++
			}
		}
		add(fanTileHog, hogs)
	case FormKnittedStraight:
		add(fanKnittedStraight, 1)
		add(fanTileHog, countTileHogs(d.Groups, fullCounts))
		if len(d.Groups) == 1 {
			g := d.Groups[0]
			if g.Kind == GroupSeq {
				if IsSuited(d.Pair) {
					add(fanAllChows, 1)
				}
			} else {
				if IsDragon(g.Tile) {
					add(fanDragonPung, 1)
				} else {
					if g.Tile == roundWind {
						add(fanPrevalentWind, 1)
					}
					if g.Tile == seatWind {
						add(fanSeatWind, 1)
					}
					if IsTerminalOrHonor(g.Tile) && g.Tile != roundWind && g.Tile != seatWind {
						add(fanPungOfTerminalsOrHonors, 1)
					}
				}
			}
		}
	case FormStandard:
		evalMCRStandard(d, fullCounts, closed, ctx.Tile.Kind, seatWind, roundWind, hits)
	}

	// ---- 3. Kongs, concealed/melded & situational events ----
	switch totalKongs {
	case 4:
		add(fanFourKongs, 1)
	case 3:
		add(fanThreeKongs, 1)
	case 2:
		if concealedKongs == 2 {
			add(fanTwoConcealedKongs, 1)
		} else if meldedKongs == 2 {
			add(fanTwoMeldedKongs, 1)
		} else {
			add(fanMixedKongs, 1)
		}
	case 1:
		if concealedKongs == 1 {
			add(fanConcealedKong, 1)
		} else {
			add(fanMeldedKong, 1)
		}
	}

	if closed {
		if ctx.Tsumo {
			// MIL: a form necessarily concealed already accounts for that
			// part of 不求人. Only the independent 自摸 can be added.
			if d.Form == FormStandard && hits[fanNineGates] == 0 && hits[fanFourConcealedPungs] == 0 ||
				d.Form == FormKnittedStraight {
				add(fanFullyConcealedHand, 1)
			}
		} else {
			add(fanConcealedHand, 1)
		}
	} else if openMelds == 4 && !ctx.Tsumo {
		add(fanMeldedHand, 1)
	}
	if ctx.Tsumo {
		add(fanSelfDrawn, 1)
	}
	if ctx.AfterKan && ctx.Tsumo {
		add(fanOutWithReplacement, 1)
	}
	if ctx.RobbingKan {
		add(fanRobbingTheKong, 1)
	}
	if ctx.LastTile {
		if ctx.Tsumo {
			add(fanLastTileDraw, 1)
		} else {
			add(fanLastTileClaim, 1)
		}
	}
	if isLastTile && !ctx.RobbingKan {
		add(fanLastTile, 1)
	}

	// Wait fans (1 fan): Edge / Closed / Single wait (when unique wait for this decomp).
	switch d.WaitType {
	case WaitPenchan:
		add(fanEdgeWait, 1)
	case WaitKanchan:
		add(fanClosedWait, 1)
	case WaitTanki:
		add(fanSingleWait, 1)
	}

	// ---- 4. Apply WMO Non-Repeat Principle (transitive implication closure) ----
	excluded := make(map[mcrFanID]bool)
	var markExcl func(id mcrFanID)
	markExcl = func(id mcrFanID) {
		for _, sub := range mcrTable[id].implies {
			if !excluded[sub] {
				excluded[sub] = true
				markExcl(sub)
			}
		}
	}
	for id := range hits {
		markExcl(id)
	}
	for id := range excluded {
		delete(hits, id)
	}

	// ---- 5. Chicken Hand (无番和 = 8 fan) when strictly 0 ordinary fans apply ----
	if len(hits) == 0 {
		hits[fanChickenHand] = 1
	}

	// Build sorted item list & sum non-flower base fan.
	type entry struct {
		id  mcrFanID
		cnt int
		fan int
	}
	var list []entry
	baseFan := 0
	for id, cnt := range hits {
		meta := mcrTable[id]
		f := meta.fan * cnt
		baseFan += f
		list = append(list, entry{id: id, cnt: cnt, fan: f})
	}
	slices.SortFunc(list, func(a, b entry) int {
		if a.fan != b.fan {
			return b.fan - a.fan
		}
		return int(a.id - b.id)
	})

	items := make([]FanItem, 0, len(list)+1)
	for _, e := range list {
		name := mcrTable[e.id].name
		if e.cnt > 1 {
			name = fmt.Sprintf("%s×%d", name, e.cnt)
		}
		items = append(items, FanItem{Name: name, Fan: e.fan})
	}

	totalFan := baseFan
	if flowerCount > 0 {
		items = append(items, FanItem{Name: fmt.Sprintf("花牌×%d", flowerCount), Fan: flowerCount})
		totalFan += flowerCount
	}

	label := fmt.Sprintf("%d番", totalFan)
	if len(items) > 0 {
		label = fmt.Sprintf("%s · %d番", items[0].Name, totalFan)
	}
	return WinScore{
		Items:    items,
		TotalFan: totalFan,
		BaseFan:  baseFan,
		Label:    label,
	}
}

func isSevenShiftedPairs(counts [BasicKindCount]int) bool {
	for suit := range 3 {
		base := suit * 9
		for start := 0; start <= 2; start++ {
			ok := true
			for k := range 7 {
				if counts[base+start+k] != 2 {
					ok = false
					break
				}
			}
			if ok {
				return true
			}
		}
	}
	return false
}

func evalMCRStandard(d HandDecomp, fullCounts [BasicKindCount]int, closed bool, winKind, seatWind, roundWind int, hits map[mcrFanID]int) {
	add := func(id mcrFanID, n int) {
		if n > 0 {
			hits[id] += n
		}
	}

	if closed && IsSuited(winKind) && !slices.ContainsFunc(d.Groups, func(g Group) bool { return g.Fixed }) && isChuurenPoutou(fullCounts) {
		required := 2
		if IsTerminal(winKind) {
			required = 4
		}
		if fullCounts[winKind] == required {
			add(fanNineGates, 1)
		}
	}

	// Count pungs, chows, winds, dragons, concealed pungs, tile hogs.
	pungs, concealedPungs, chows := 0, 0, 0
	windPungs, dragonPungs := 0, 0
	termHonorPungs := 0
	allEven := true
	allFives := IsSuited(d.Pair) && NumOf(d.Pair) == 5

	if !IsSuited(d.Pair) || NumOf(d.Pair)%2 != 0 {
		allEven = false
	}

	var seqGroups []int // indices into d.Groups
	var pungGroups []int

	for i, g := range d.Groups {
		if g.Kind == GroupSeq {
			chows++
			seqGroups = append(seqGroups, i)
			allEven = false
			num := NumOf(g.Tile)
			if num > 5 || num+2 < 5 {
				allFives = false
			}
		} else {
			pungs++
			pungGroups = append(pungGroups, i)
			if g.Concealed {
				concealedPungs++
			}
			if !IsSuited(g.Tile) || NumOf(g.Tile)%2 != 0 {
				allEven = false
			}
			if !IsSuited(g.Tile) || NumOf(g.Tile) != 5 {
				allFives = false
			}
			if IsWind(g.Tile) {
				windPungs++
				if g.Tile == roundWind {
					add(fanPrevalentWind, 1)
				}
				if g.Tile == seatWind {
					add(fanSeatWind, 1)
				}
				if g.Tile != roundWind && g.Tile != seatWind {
					termHonorPungs++
				}
			} else if IsDragon(g.Tile) {
				dragonPungs++
			} else if IsTerminal(g.Tile) {
				termHonorPungs++
			}
		}
	}

	// Wind & Dragon combinations.
	switch windPungs {
	case 4:
		add(fanBigFourWinds, 1)
	case 3:
		if IsWind(d.Pair) {
			add(fanLittleFourWinds, 1)
		} else {
			add(fanBigThreeWinds, 1)
		}
	}
	if hits[fanBigThreeWinds] > 0 || hits[fanLittleFourWinds] > 0 || hits[fanBigFourWinds] > 0 || hits[fanNineGates] > 0 {
		termHonorPungs = 0
		for _, g := range d.Groups {
			if g.Kind != GroupSeq && IsTerminal(g.Tile) {
				termHonorPungs++
			}
		}
		if hits[fanNineGates] > 0 {
			termHonorPungs = 0
			if NumOf(winKind)%3 == 2 {
				termHonorPungs = 1
			}
		}
	}
	switch dragonPungs {
	case 3:
		add(fanBigThreeDragons, 1)
	case 2:
		if IsDragon(d.Pair) {
			add(fanLittleThreeDragons, 1)
		} else {
			add(fanTwoDragonPungs, 1)
		}
	case 1:
		add(fanDragonPung, 1)
	}
	add(fanPungOfTerminalsOrHonors, termHonorPungs)

	// Pung & Chow structural fans.
	if pungs == 4 {
		add(fanAllPungs, 1)
		if allEven {
			add(fanAllEvenPungs, 1)
		}
	}
	switch concealedPungs {
	case 4:
		add(fanFourConcealedPungs, 1)
	case 3:
		add(fanThreeConcealedPungs, 1)
	case 2:
		add(fanTwoConcealedPungs, 1)
	}
	if chows == 4 && IsSuited(d.Pair) {
		add(fanAllChows, 1)
	}
	if allFives {
		add(fanAllFives, 1)
	}
	if allGroupsHaveTerminal(d, true) {
		add(fanOutsideHand, 1)
	}

	add(fanTileHog, countTileHogs(d.Groups, fullCounts))

	evalMCRPungCombos(d.Groups, pungGroups, hits)
	evalMCRChowCombos(d, seqGroups, hits)
}

func countTileHogs(groups []Group, counts [BasicKindCount]int) int {
	kongKinds := make(map[int]bool)
	for _, g := range groups {
		if g.Quad {
			kongKinds[g.Tile] = true
		}
	}
	hogs := 0
	for k, count := range counts {
		if count == 4 && !kongKinds[k] {
			hogs++
		}
	}

	return hogs
}

func evalMCRPungCombos(groups []Group, pungIdxs []int, hits map[mcrFanID]int) {
	if len(pungIdxs) < 2 {
		return
	}
	// Collect suited pungs by suit and by number.
	var bySuit [3][]int
	var byNum [9][]int
	for _, idx := range pungIdxs {
		t := groups[idx].Tile
		if !IsSuited(t) {
			continue
		}
		su, num := SuitOf(t), t%9
		bySuit[su] = append(bySuit[su], num)
		byNum[num] = append(byNum[num], su)
	}
	for su := range 3 {
		slices.Sort(bySuit[su])
	}

	// 4-pung: Four Pure Shifted Pungs (一色四节高 48).
	fourShifted := false
	for su := range 3 {
		nums := bySuit[su]
		if len(nums) == 4 && nums[1] == nums[0]+1 && nums[2] == nums[1]+1 && nums[3] == nums[2]+1 {
			hits[fanFourPureShiftedPungs] = 1
			fourShifted = true
		}
	}
	// 3-pung: Pure Shifted Pungs (一色三节高 24).
	if !fourShifted {
		for su := range 3 {
			nums := bySuit[su]
			for i := 0; i+2 < len(nums); i++ {
				if nums[i+1] == nums[i]+1 && nums[i+2] == nums[i+1]+1 {
					hits[fanPureShiftedPungs] = 1
				}
			}
		}
	}
	// Triple Pung (三同刻 16) / Double Pung (双同刻 2).
	hasTriple := false
	for num := range 9 {
		if len(byNum[num]) == 3 {
			hits[fanTriplePung] = 1
			hasTriple = true
		}
	}
	if !hasTriple {
		doubles := 0
		for num := range 9 {
			if len(byNum[num]) == 2 {
				doubles++
			}
		}
		if doubles > 0 {
			hits[fanDoublePung] += doubles
		}
	}
	// Mixed Shifted Pungs (三色三节高 8): 3 different suits with consecutive numbers.
	for start := 0; start <= 6; start++ {
		for _, perm := range [][3]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}} {
			if slices.Contains(bySuit[perm[0]], start) &&
				slices.Contains(bySuit[perm[1]], start+1) &&
				slices.Contains(bySuit[perm[2]], start+2) {
				hits[fanMixedShiftedPungs] = 1
				return
			}
		}
	}
}

func evalMCRChowCombos(d HandDecomp, seqIdxs []int, hits map[mcrFanID]int) {
	if len(seqIdxs) < 2 {
		return
	}
	n := len(seqIdxs)
	seqs := make([]struct{ suit, pos int }, n)
	for i, idx := range seqIdxs {
		t := d.Groups[idx].Tile
		seqs[i].suit = SuitOf(t)
		seqs[i].pos = t % 9 // 0..6 for 123..789
	}

	// ---- 4-chow high patterns ----
	if n == 4 {
		// Pure Terminal Chows (一色双龙会 64): same suit 123, 123, 789, 789 + pair 5 of same suit.
		if seqs[0].suit == seqs[1].suit && seqs[1].suit == seqs[2].suit && seqs[2].suit == seqs[3].suit &&
			IsSuited(d.Pair) && SuitOf(d.Pair) == seqs[0].suit && d.Pair%9 == 4 {
			c0, c6 := 0, 0
			for _, sq := range seqs {
				switch sq.pos {
				case 0:
					c0++
				case 6:
					c6++
				}
			}
			if c0 == 2 && c6 == 2 {
				hits[fanPureTerminalChows] = 1
				return
			}
		}
		// Quadruple Chow (一色四同顺 48).
		if seqs[0] == seqs[1] && seqs[1] == seqs[2] && seqs[2] == seqs[3] {
			hits[fanQuadrupleChow] = 1
			return
		}
		// Four Shifted Chows (一色四步高 32): same suit, step 1 or step 2.
		if seqs[0].suit == seqs[1].suit && seqs[1].suit == seqs[2].suit && seqs[2].suit == seqs[3].suit {
			ps := []int{seqs[0].pos, seqs[1].pos, seqs[2].pos, seqs[3].pos}
			slices.Sort(ps)
			if (ps[1]-ps[0] == 1 && ps[2]-ps[1] == 1 && ps[3]-ps[2] == 1) ||
				(ps[1]-ps[0] == 2 && ps[2]-ps[1] == 2 && ps[3]-ps[2] == 2) {
				hits[fanFourShiftedChows] = 1
				return
			}
		}
		// Three-Suited Terminal Chows (三色双龙会 16): two suits have (123+789), third suit has pair 5.
		if IsSuited(d.Pair) && d.Pair%9 == 4 {
			pairSuit := SuitOf(d.Pair)
			var low, high [3]int
			for _, sq := range seqs {
				switch sq.pos {
				case 0:
					low[sq.suit]++
				case 6:
					high[sq.suit]++
				}
			}
			ok := true
			for su := range 3 {
				if su == pairSuit {
					if low[su] != 0 || high[su] != 0 {
						ok = false
					}
				} else if low[su] != 1 || high[su] != 1 {
					ok = false
				}
			}
			if ok {
				hits[fanThreeSuitedTerminalChows] = 1
				return
			}
		}
	}

	// A fourth chow may combine once with a group in a three-chow pattern.
	type tripleCand struct {
		id   mcrFanID
		mask uint8
		fan  int
	}
	var triples []tripleCand
	if n >= 3 {
		for a := 0; a < n; a++ {
			for b := a + 1; b < n; b++ {
				for c := b + 1; c < n; c++ {
					mask := uint8((1 << a) | (1 << b) | (1 << c))
					sa, sb, sc := seqs[a], seqs[b], seqs[c]
					if sa.suit == sb.suit && sb.suit == sc.suit {
						ps := []int{sa.pos, sb.pos, sc.pos}
						slices.Sort(ps)
						if ps[0] == ps[1] && ps[1] == ps[2] {
							triples = append(triples, tripleCand{fanPureTripleChow, mask, 24})
						} else if ps[0] == 0 && ps[1] == 3 && ps[2] == 6 {
							triples = append(triples, tripleCand{fanPureStraight, mask, 16})
						} else if (ps[1]-ps[0] == 1 && ps[2]-ps[1] == 1) || (ps[1]-ps[0] == 2 && ps[2]-ps[1] == 2) {
							triples = append(triples, tripleCand{fanPureShiftedChows, mask, 16})
						}
					} else if sa.suit != sb.suit && sb.suit != sc.suit && sa.suit != sc.suit {
						ps := []int{sa.pos, sb.pos, sc.pos}
						slices.Sort(ps)
						if ps[0] == ps[1] && ps[1] == ps[2] {
							triples = append(triples, tripleCand{fanMixedTripleChow, mask, 8})
						} else if ps[0] == 0 && ps[1] == 3 && ps[2] == 6 {
							triples = append(triples, tripleCand{fanMixedStraight, mask, 8})
						} else if ps[1]-ps[0] == 1 && ps[2]-ps[1] == 1 {
							triples = append(triples, tripleCand{fanMixedShiftedChows, mask, 6})
						}
					}
				}
			}
		}
	}

	// ---- 2-chow pair candidates (each pair of chows emits at most 1 relation) ----
	type pairCand struct {
		id   mcrFanID
		i, j int
	}
	var pairs []pairCand
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			si, sj := seqs[i], seqs[j]
			if si.suit == sj.suit {
				if si.pos == sj.pos {
					pairs = append(pairs, pairCand{fanPureDoubleChow, i, j})
				} else if si.pos-sj.pos == 3 || sj.pos-si.pos == 3 {
					pairs = append(pairs, pairCand{fanShortStraight, i, j})
				} else if (si.pos == 0 && sj.pos == 6) || (si.pos == 6 && sj.pos == 0) {
					pairs = append(pairs, pairCand{fanTwoTerminalChows, i, j})
				}
			} else if si.pos == sj.pos {
				pairs = append(pairs, pairCand{fanMixedDoubleChow, i, j})
			}
		}
	}

	// Choose the best combination obeying WMO Principles:
	//   - Non-Identical (不得相同): each pair of chows counted once.
	//   - Once-Per-Combine (套算一次): once a set of groups is combined (e.g. a 3-chow or a 2-chow),
	//     an unused group may combine with AT MOST ONE already-combined group (never two).
	bestScore := 0
	var bestChoice map[mcrFanID]int

	evalPairPacking := func(baseTriple *tripleCand) {
		choice := make(map[mcrFanID]int)
		score := 0
		var usedMask uint8
		if baseTriple != nil {
			choice[baseTriple.id] = 1
			score += baseTriple.fan
			usedMask = baseTriple.mask
		}
		// Combine the groups without a cycle or reusing a chow for the
		// same fan. The three-chow pattern occupies one component.
		bestLocal := score
		bestMap := copyFanMap(choice)

		var initComp [4]uint8
		for i := range 4 {
			initComp[i] = uint8(i)
		}
		if baseTriple != nil {
			// All 3 chows in the base triple belong to one combined component.
			first := uint8(255)
			for i := range n {
				if (usedMask & (1 << i)) != 0 {
					if first == 255 {
						first = uint8(i)
					}
					initComp[i] = first
				}
			}
		}

		// Track which pair-fan types (0..3) each chow has already used to enforce
		// the WMO Non-Identical Principle (不得相同: one chow cannot form the SAME 2-chow fan twice).
		pairFanBit := func(id mcrFanID) uint8 {
			switch id {
			case fanPureDoubleChow:
				return 1 << 0
			case fanMixedDoubleChow:
				return 1 << 1
			case fanShortStraight:
				return 1 << 2
			case fanTwoTerminalChows:
				return 1 << 3
			default:
				return 0
			}
		}

		var bt func(idx int, curScore int, comp [4]uint8, usedType [4]uint8, cur map[mcrFanID]int)
		bt = func(idx int, curScore int, comp [4]uint8, usedType [4]uint8, cur map[mcrFanID]int) {
			if curScore > bestLocal {
				bestLocal = curScore
				bestMap = copyFanMap(cur)
			}
			if idx >= len(pairs) {
				return
			}
			bt(idx+1, curScore, comp, usedType, cur)

			p := pairs[idx]
			if comp[p.i] == comp[p.j] {
				// Both groups are already in the same combined component -> violates Once-Per-Combine.
				return
			}
			fbit := pairFanBit(p.id)
			if (usedType[p.i]&fbit) != 0 || (usedType[p.j]&fbit) != 0 {
				// Same chow participating in the same 2-chow fan twice -> violates Non-Identical.
				return
			}
			nextComp := comp
			oldID, newID := nextComp[p.j], nextComp[p.i]
			for k := range n {
				if nextComp[k] == oldID {
					nextComp[k] = newID
				}
			}
			nextUsed := usedType
			nextUsed[p.i] |= fbit
			nextUsed[p.j] |= fbit
			cur[p.id]++
			bt(idx+1, curScore+1, nextComp, nextUsed, cur)
			cur[p.id]--
			if cur[p.id] == 0 {
				delete(cur, p.id)
			}
		}
		var zeroUsed [4]uint8
		bt(0, score, initComp, zeroUsed, choice)
		if bestLocal > bestScore {
			bestScore = bestLocal
			bestChoice = bestMap
		}
	}

	// Evaluate without any 3-chow, and with each candidate 3-chow.
	evalPairPacking(nil)
	for i := range triples {
		evalPairPacking(&triples[i])
	}
	for id, cnt := range bestChoice {
		hits[id] += cnt
	}
}

func copyFanMap(m map[mcrFanID]int) map[mcrFanID]int {
	out := make(map[mcrFanID]int, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
