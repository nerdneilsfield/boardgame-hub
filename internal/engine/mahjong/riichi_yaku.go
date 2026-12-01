package mahjong

import (
	"fmt"
	"slices"
)

// EvaluateWin evaluates a Riichi hand across all valid decompositions (高点法),
// returning the highest-scoring legal yaku combination and whether the hand has >=1 yaku.
func (r riichiRules) EvaluateWin(s *state, ctx winContext) (WinScore, bool) {
	allTiles := slices.Clone(s.Hands[ctx.Seat])
	if !ctx.Tsumo {
		allTiles = append(allTiles, ctx.Tile)
	}
	counts := CountTiles(allTiles)
	decomps := DecomposeAll(counts, s.Melds[ctx.Seat], ctx.Tile.Kind, ctx.Tsumo, r.FormOpts(s, ctx.Seat))
	if len(decomps) == 0 {
		return WinScore{}, false
	}

	closed := r.isClosed(s, ctx.Seat)
	seatWind := KindEast + (ctx.Seat-s.DealerIdx+seatCount)%seatCount
	roundWind := KindEast + s.RoundWind%4

	// Count dora, red dora, and (if riichi) ura dora across hand + melds.
	fullTiles := slices.Clone(allTiles)
	for _, m := range s.Melds[ctx.Seat] {
		fullTiles = append(fullTiles, m.Tiles...)
	}
	doraCount := countDora(fullTiles, s.doraIndicators())
	redCount := 0
	for _, t := range fullTiles {
		if t.Red {
			redCount++
		}
	}
	uraCount := 0
	if s.Riichi[ctx.Seat] {
		uraCount = countDora(fullTiles, s.uraIndicators())
	}

	bestOK := false
	var best WinScore
	for _, d := range decomps {
		sc, ok := scoreRiichiDecomp(s, ctx, d, counts, closed, seatWind, roundWind, doraCount, redCount, uraCount)
		if !ok {
			continue
		}
		if !bestOK || betterRiichiScore(sc, best) {
			best = sc
			bestOK = true
		}
	}
	return best, bestOK
}

func countDora(tiles []Tile, indicators []Tile) int {
	total := 0
	for _, ind := range indicators {
		doraKind := NextDoraKind(ind.Kind)
		for _, t := range tiles {
			if t.Kind == doraKind {
				total++
			}
		}
	}
	return total
}

func betterRiichiScore(a, b WinScore) bool {
	if a.BasePoint != b.BasePoint {
		return a.BasePoint > b.BasePoint
	}
	if a.TotalFan != b.TotalFan {
		return a.TotalFan > b.TotalFan
	}
	return a.Fu > b.Fu
}

func scoreRiichiDecomp(
	s *state,
	ctx winContext,
	d HandDecomp,
	counts [BasicKindCount]int,
	closed bool,
	seatWind, roundWind int,
	dora, redDora, uraDora int,
) (WinScore, bool) {
	// 1. Check Yakuman first (yakuman ignores normal yaku and dora).
	yakumanItems := evalRiichiYakuman(s, ctx, d, counts, closed)
	if len(yakumanItems) > 0 {
		mult := len(yakumanItems)
		label := "役满"
		if mult == 2 {
			label = "双倍役满"
		} else if mult >= 3 {
			label = fmt.Sprintf("%d倍役满", mult)
		}
		return WinScore{
			Items:     yakumanItems,
			TotalFan:  13 * mult,
			Yakuman:   mult,
			BasePoint: 8000 * mult,
			Label:     label,
		}, true
	}

	// 2. Evaluate regular yaku.
	var items []FanItem
	add := func(name string, han int) {
		items = append(items, FanItem{Name: name, Fan: han})
	}

	if s.DoubleRiichi[ctx.Seat] {
		add("两立直", 2)
	} else if s.Riichi[ctx.Seat] {
		add("立直", 1)
	}
	if s.Ippatsu[ctx.Seat] && s.Riichi[ctx.Seat] {
		add("一发", 1)
	}
	if closed && ctx.Tsumo {
		add("门前清自摸和", 1)
	}
	if ctx.AfterKan && ctx.Tsumo {
		add("岭上开花", 1)
	}
	if ctx.RobbingKan {
		add("抢杠", 1)
	}
	if ctx.LastTile {
		if ctx.Tsumo {
			add("海底捞月", 1)
		} else {
			add("河底捞鱼", 1)
		}
	}

	// Collect full counts (concealed + melds) for tile-set predicates.
	fullCounts := counts
	for _, m := range s.Melds[ctx.Seat] {
		for _, t := range m.Tiles {
			if t.Kind < BasicKindCount {
				fullCounts[t.Kind]++
			}
		}
	}

	// Tanyao (断幺九).
	if (closed || s.Rules.Kuitan) && allTilesMatch(fullCounts, IsSimple) {
		add("断幺九", 1)
	}

	if d.Form == FormSevenPairs {
		add("七对子", 2)
		if allTilesMatch(fullCounts, IsTerminalOrHonor) {
			add("混老头", 2)
		}
		checkFlush(&items, fullCounts, closed)
	} else if d.Form == FormStandard {
		// Pinfu (平和).
		if closed && isRiichiPinfu(d, seatWind, roundWind) {
			add("平和", 1)
		}
		// Iipeikou / Ryanpeikou (一杯口 / 二杯口).
		if closed {
			switch countIdenticalSeqPairs(d.Groups) {
			case 2:
				add("二杯口", 3)
			case 1:
				add("一杯口", 1)
			}
		}
		// Yakuhai (役牌: dragons, seat wind, round wind).
		for _, g := range d.Groups {
			if g.Kind == GroupSeq {
				continue
			}
			switch g.Tile {
			case KindWhite:
				add("役牌·白", 1)
			case KindGreen:
				add("役牌·发", 1)
			case KindRed:
				add("役牌·中", 1)
			}
			if g.Tile == seatWind {
				add("自风", 1)
			}
			if g.Tile == roundWind {
				add("场风", 1)
			}
		}

		// Triplet & Quad counts.
		triplets, concealedTriplets, quads := 0, 0, 0
		for _, g := range d.Groups {
			if g.Kind == GroupTriplet || g.Kind == GroupQuad {
				triplets++
				if g.Concealed {
					concealedTriplets++
				}
			}
			if g.Quad {
				quads++
			}
		}
		if triplets == 4 {
			add("对对和", 2)
		}
		if concealedTriplets == 3 {
			add("三暗刻", 2)
		}
		if quads == 3 {
			add("三杠子", 2)
		}
		if hasSanshokuDoujun(d.Groups) {
			if closed {
				add("三色同顺", 2)
			} else {
				add("三色同顺", 1)
			}
		}
		if hasSanshokuDoukou(d.Groups) {
			add("三色同刻", 2)
		}
		if hasIttsuu(d.Groups) {
			if closed {
				add("一气通贯", 2)
			} else {
				add("一气通贯", 1)
			}
		}
		if isShousangen(d) {
			add("小三元", 2)
		}

		// Honroutou / Junchan / Chanta (混老头 / 纯全带幺九 / 混全带幺九).
		if allTilesMatch(fullCounts, IsTerminalOrHonor) {
			add("混老头", 2)
		} else if allGroupsHaveTerminal(d, false) {
			if closed {
				add("纯全带幺九", 3)
			} else {
				add("纯全带幺九", 2)
			}
		} else if allGroupsHaveTerminal(d, true) {
			if closed {
				add("混全带幺九", 2)
			} else {
				add("混全带幺九", 1)
			}
		}

		checkFlush(&items, fullCounts, closed)
	}

	// Must have at least 1 real yaku before adding dora.
	if len(items) == 0 {
		return WinScore{}, false
	}

	yakuHan := 0
	for _, it := range items {
		yakuHan += it.Fan
	}
	if dora > 0 {
		add("宝牌", dora)
	}
	if redDora > 0 {
		add("赤宝牌", redDora)
	}
	if uraDora > 0 {
		add("里宝牌", uraDora)
	}
	totalHan := yakuHan + dora + redDora + uraDora
	fu := computeRiichiFu(d, ctx.Tsumo, closed, seatWind, roundWind)
	basePoint, label := riichiBasePoints(totalHan, fu)

	return WinScore{
		Items:     items,
		TotalFan:  totalHan,
		Fu:        fu,
		Dora:      dora,
		RedDora:   redDora,
		UraDora:   uraDora,
		BasePoint: basePoint,
		Label:     label,
	}, true
}

func evalRiichiYakuman(s *state, ctx winContext, d HandDecomp, counts [BasicKindCount]int, closed bool) []FanItem {
	var items []FanItem
	add := func(name string) { items = append(items, FanItem{Name: name, Fan: 13}) }

	if ctx.FirstTurn && ctx.Tsumo {
		if ctx.Seat == s.DealerIdx {
			add("天和")
		} else {
			add("地和")
		}
	}
	if d.Form == FormThirteenOrphans {
		add("国士无双")
		return items
	}

	fullCounts := counts
	for _, m := range s.Melds[ctx.Seat] {
		for _, t := range m.Tiles {
			if t.Kind < BasicKindCount {
				fullCounts[t.Kind]++
			}
		}
	}

	if d.Form == FormStandard {
		concealedTriplets := 0
		quads := 0
		dragonTrips := 0
		windTrips := 0
		for _, g := range d.Groups {
			if g.Kind == GroupTriplet || g.Kind == GroupQuad {
				if g.Concealed {
					concealedTriplets++
				}
				if IsDragon(g.Tile) {
					dragonTrips++
				}
				if IsWind(g.Tile) {
					windTrips++
				}
			}
			if g.Quad {
				quads++
			}
		}
		if closed && concealedTriplets == 4 {
			add("四暗刻")
		}
		if dragonTrips == 3 {
			add("大三元")
		}
		if windTrips == 4 {
			add("大四喜")
		} else if windTrips == 3 && IsWind(d.Pair) {
			add("小四喜")
		}
		if quads == 4 {
			add("四杠子")
		}
		if allTilesMatch(fullCounts, IsTerminal) {
			add("清老头")
		}
		if closed && isChuurenPoutou(fullCounts) {
			add("九莲宝灯")
		}
	}
	if allTilesMatch(fullCounts, IsHonor) {
		add("字一色")
	}
	if allTilesMatch(fullCounts, IsGreen) {
		add("绿一色")
	}
	return items
}

func isChuurenPoutou(counts [BasicKindCount]int) bool {
	suit := -1
	for k, c := range counts {
		if c == 0 {
			continue
		}
		if !IsSuited(k) {
			return false
		}
		su := SuitOf(k)
		if suit < 0 {
			suit = su
		} else if su != suit {
			return false
		}
	}
	if suit < 0 {
		return false
	}
	base := suit * 9
	req := [9]int{3, 1, 1, 1, 1, 1, 1, 1, 3}
	extra := 0
	for i := range 9 {
		if counts[base+i] < req[i] {
			return false
		}
		extra += counts[base+i] - req[i]
	}
	return extra == 1
}

func allTilesMatch(counts [BasicKindCount]int, pred func(int) bool) bool {
	found := false
	for k, c := range counts {
		if c == 0 {
			continue
		}
		found = true
		if !pred(k) {
			return false
		}
	}
	return found
}

func checkFlush(items *[]FanItem, counts [BasicKindCount]int, closed bool) {
	var hasSuit [3]bool
	hasHonor := false
	for k, c := range counts {
		if c == 0 {
			continue
		}
		if IsHonor(k) {
			hasHonor = true
		} else {
			hasSuit[SuitOf(k)] = true
		}
	}
	suitCnt := 0
	for _, h := range hasSuit {
		if h {
			suitCnt++
		}
	}
	if suitCnt != 1 {
		return
	}
	if !hasHonor {
		if closed {
			*items = append(*items, FanItem{Name: "清一色", Fan: 6})
		} else {
			*items = append(*items, FanItem{Name: "清一色", Fan: 5})
		}
		return
	}
	if closed {
		*items = append(*items, FanItem{Name: "混一色", Fan: 3})
	} else {
		*items = append(*items, FanItem{Name: "混一色", Fan: 2})
	}
}

func isRiichiPinfu(d HandDecomp, seatWind, roundWind int) bool {
	if d.Form != FormStandard || d.WaitType != WaitRyanmen {
		return false
	}
	if IsDragon(d.Pair) || d.Pair == seatWind || d.Pair == roundWind {
		return false
	}
	for _, g := range d.Groups {
		if g.Kind != GroupSeq || g.Open {
			return false
		}
	}
	return true
}

func countIdenticalSeqPairs(groups []Group) int {
	freq := make(map[int]int)
	for _, g := range groups {
		if g.Kind == GroupSeq {
			freq[g.Tile]++
		}
	}
	pairs := 0
	for _, c := range freq {
		pairs += c / 2
	}
	return pairs
}

func hasSanshokuDoujun(groups []Group) bool {
	var seqs [3][7]bool
	for _, g := range groups {
		if g.Kind == GroupSeq && IsSuited(g.Tile) {
			seqs[SuitOf(g.Tile)][g.Tile%9] = true
		}
	}
	for pos := range 7 {
		if seqs[0][pos] && seqs[1][pos] && seqs[2][pos] {
			return true
		}
	}
	return false
}

func hasSanshokuDoukou(groups []Group) bool {
	var trips [3][9]bool
	for _, g := range groups {
		if (g.Kind == GroupTriplet || g.Kind == GroupQuad) && IsSuited(g.Tile) {
			trips[SuitOf(g.Tile)][g.Tile%9] = true
		}
	}
	for pos := range 9 {
		if trips[0][pos] && trips[1][pos] && trips[2][pos] {
			return true
		}
	}
	return false
}

func hasIttsuu(groups []Group) bool {
	var has [3][3]bool // suit -> {123, 456, 789}
	for _, g := range groups {
		if g.Kind != GroupSeq || !IsSuited(g.Tile) {
			continue
		}
		su := SuitOf(g.Tile)
		switch g.Tile % 9 {
		case 0:
			has[su][0] = true
		case 3:
			has[su][1] = true
		case 6:
			has[su][2] = true
		}
	}
	for su := range 3 {
		if has[su][0] && has[su][1] && has[su][2] {
			return true
		}
	}
	return false
}

func isShousangen(d HandDecomp) bool {
	if !IsDragon(d.Pair) {
		return false
	}
	trips := 0
	for _, g := range d.Groups {
		if (g.Kind == GroupTriplet || g.Kind == GroupQuad) && IsDragon(g.Tile) {
			trips++
		}
	}
	return trips == 2
}

func allGroupsHaveTerminal(d HandDecomp, allowHonors bool) bool {
	hasSeq := false
	checkKind := IsTerminal
	if allowHonors {
		checkKind = IsTerminalOrHonor
	}
	if !checkKind(d.Pair) {
		return false
	}
	for _, g := range d.Groups {
		if g.Kind == GroupSeq {
			hasSeq = true
			pos := g.Tile % 9
			if pos != 0 && pos != 6 {
				return false
			}
		} else if !checkKind(g.Tile) {
			return false
		}
	}
	return hasSeq
}

func computeRiichiFu(d HandDecomp, isTsumo, closed bool, seatWind, roundWind int) int {
	if d.Form == FormSevenPairs {
		return 25
	}
	if closed && isRiichiPinfu(d, seatWind, roundWind) {
		if isTsumo {
			return 20
		}
		return 30
	}
	fu := 20
	if closed && !isTsumo {
		fu += 10
	} else if isTsumo {
		fu += 2
	}
	// Pair fu.
	if IsDragon(d.Pair) {
		fu += 2
	}
	if d.Pair == seatWind {
		fu += 2
	}
	if d.Pair == roundWind {
		fu += 2
	}
	// Wait fu.
	if d.WaitType == WaitKanchan || d.WaitType == WaitPenchan || d.WaitType == WaitTanki {
		fu += 2
	}
	// Meld fu.
	for _, g := range d.Groups {
		if g.Kind == GroupSeq {
			continue
		}
		base := 2
		if IsTerminalOrHonor(g.Tile) {
			base = 4
		}
		if g.Concealed {
			base *= 2
		}
		if g.Quad {
			base *= 4
		}
		fu += base
	}
	// Open pinfu ron gets minimum 30 fu.
	if !closed && fu == 20 {
		return 30
	}
	if fu%10 != 0 {
		fu = (fu/10 + 1) * 10
	}
	return fu
}

func riichiBasePoints(han, fu int) (int, string) {
	switch {
	case han >= 13:
		return 8000, "累计役满"
	case han >= 11:
		return 6000, "三倍满"
	case han >= 8:
		return 4000, "倍满"
	case han >= 6:
		return 3000, "跳满"
	case han == 5:
		return 2000, "满贯"
	}
	base := fu * (1 << (han + 2))
	if base >= 2000 {
		return 2000, "满贯"
	}
	return base, fmt.Sprintf("%d番%d符", han, fu)
}
