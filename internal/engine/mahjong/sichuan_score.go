package mahjong

import "slices"

// EvaluateWin evaluates a Sichuan Blood Battle hand across all decompositions,
// returning the maximum fan breakdown and respecting the void-suit rule.
func (r sichuanRules) EvaluateWin(s *state, ctx winContext) (WinScore, bool) {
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

	// Count roots (根: any tile kind with all 4 copies across hand + melds).
	roots := 0
	for k := range 27 {
		if fullCounts[k] == 4 {
			roots++
		}
	}
	isFlush := isPureOneSuit(fullCounts)
	quads := 0
	for _, m := range s.Melds[ctx.Seat] {
		if m.Type == "angang" || m.Type == "minggang" || m.Type == "kagang" {
			quads++
		}
	}

	bestFan := -1
	var best WinScore

	for _, d := range decomps {
		sc := scoreSichuanDecomp(s, ctx, d, fullCounts, isFlush, roots, quads)
		if sc.TotalFan > bestFan || (sc.TotalFan == bestFan && len(sc.Items) > len(best.Items)) {
			bestFan = sc.TotalFan
			best = sc
		}
	}
	return best, bestFan >= 0
}

func scoreSichuanDecomp(
	s *state,
	ctx winContext,
	d HandDecomp,
	fullCounts [BasicKindCount]int,
	isFlush bool,
	roots, quads int,
) WinScore {
	var items []FanItem
	add := func(name string, fan int) {
		items = append(items, FanItem{Name: name, Fan: fan})
	}

	fan := 0
	// Extra roots counted outside龍七对 (龙七对 already embeds 1 root inside its 3-fan base).
	extraRoots := roots

	if d.Form == FormSevenPairs {
		if roots > 0 {
			if isFlush {
				add("清龙七对", 5)
				fan += 5
			} else {
				add("龙七对", 3)
				fan += 3
			}
			extraRoots = roots - 1
		} else {
			if isFlush {
				add("清七对", 4)
				fan += 4
			} else {
				add("暗七对", 2)
				fan += 2
			}
		}
	} else {
		isAllTriplets := true
		for _, g := range d.Groups {
			if g.Kind == GroupSeq {
				isAllTriplets = false
				break
			}
		}
		isAll258 := isAllTriplets && allTilesMatch(fullCounts, is258Tile)
		isYaojiu := allGroupsHaveTerminal(d, false)

		switch {
		case quads == 4:
			add("十八罗汉", 4)
			fan += 4
			if isFlush {
				add("清一色", 2)
				fan += 2
			}
			extraRoots = max(0, roots-4)
		case isAll258:
			add("将对", 3)
			fan += 3
			if isFlush {
				add("清一色", 2)
				fan += 2
			}
		case isFlush && isAllTriplets:
			add("清对", 3)
			fan += 3
		case isFlush && isYaojiu:
			add("清带幺", 4)
			fan += 4
		case isFlush:
			add("清一色", 2)
			fan += 2
		case isAllTriplets:
			add("对对胡", 1)
			fan++
		case isYaojiu:
			add("带幺九", 2)
			fan += 2
		default:
			add("平胡", 0)
		}

		// Jin Gou Diao (金钩钓): 4 melds open/declared, single tile wait on pair.
		if len(s.Melds[ctx.Seat]) == 4 && quads < 4 {
			add("金钩钓", 1)
			fan++
		}
	}

	if extraRoots > 0 {
		add("根", extraRoots)
		fan += extraRoots
	}

	// Situational bonuses.
	if ctx.FirstTurn && ctx.Tsumo {
		if ctx.Seat == s.DealerIdx {
			add("天胡", 3)
			fan += 3
		} else {
			add("地胡", 3)
			fan += 3
		}
	}
	if ctx.AfterKan && ctx.Tsumo {
		add("杠上花", 1)
		fan++
	}
	if ctx.GangPao && !ctx.Tsumo {
		add("杠上炮", 1)
		fan++
	}
	if ctx.RobbingKan {
		add("抢杠胡", 1)
		fan++
	}
	if ctx.LastTile {
		add("海底捞月", 1)
		fan++
	}
	if ctx.Tsumo && s.Rules.SelfDrawBonus == "add_fan" {
		add("自摸加番", 1)
		fan++
	}

	capped := min(fan, s.Rules.MaxFan)
	return WinScore{
		Items:     items,
		TotalFan:  fan,
		BasePoint: 1 << capped,
		Label:     sichuanFanLabel(fan, items),
	}
}

func isPureOneSuit(counts [BasicKindCount]int) bool {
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
	return suit >= 0
}

func is258Tile(kind int) bool {
	if !IsSuited(kind) {
		return false
	}
	n := kind%9 + 1
	return n == 2 || n == 5 || n == 8
}
