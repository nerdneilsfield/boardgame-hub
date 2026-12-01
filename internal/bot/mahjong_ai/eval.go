// Package mahjong_ai implements a pure-Go, public-information-only 5-tier AI
// and MultiPV tactical hint analyzer for Riichi, Sichuan, and MCR Mahjong.
package mahjong_ai

import (
	"fmt"
	"math"
	"slices"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine/mahjong"
)

type profile struct {
	level        int
	twoStepTopK  int
	defenseScale float64
	goalScale    float64
	temp         float64 // softmax temperature over top candidates (0 = deterministic argmax)
	topSample    int     // number of top candidates eligible for soft sampling
}

func profileFor(level int) profile {
	switch {
	case level <= 1:
		return profile{level: 1, defenseScale: 0.05, goalScale: 0.25, temp: 5.0, topSample: 4}
	case level == 2:
		return profile{level: 2, twoStepTopK: 0, defenseScale: 0.35, goalScale: 0.65, temp: 0.9, topSample: 2}
	case level == 3:
		return profile{level: 3, twoStepTopK: 3, defenseScale: 0.75, goalScale: 0.95, topSample: 1}
	case level == 4:
		return profile{level: 4, twoStepTopK: 5, defenseScale: 1.05, goalScale: 1.15, topSample: 1}
	default:
		return profile{level: 5, twoStepTopK: 7, defenseScale: 1.40, goalScale: 1.30, topSample: 1}
	}
}

type scoredCandidate struct {
	action mahjong.Action
	score  float64
	label  string
	reason string
}

type evalContext struct {
	view     mahjong.PlayerView
	seat     engine.SeatID
	seatIdx  int
	melds    []mahjong.Meld
	locked   [mahjong.BasicKindCount]int
	visible  [mahjong.BasicKindCount]int
	danger   [mahjong.BasicKindCount]float64
	shOpts   mahjong.ShantenOpts
	doraSet  [mahjong.BasicKindCount]int
	seatWind int
	rndWind  int
	prof     profile
}

func newEvalContext(view mahjong.PlayerView, seat engine.SeatID, prof profile) evalContext {
	seatIdx := slices.Index(view.Seats[:], seat)
	if seatIdx < 0 {
		seatIdx = 0
	}
	dealerIdx := slices.Index(view.Seats[:], view.DealerSeat)
	if dealerIdx < 0 {
		dealerIdx = 0
	}
	melds := view.Melds[seat]
	locked := mahjong.LockedCounts(melds)
	visible := collectVisibleCounts(view, seat)

	voidSuit := -1
	if view.Rules.Variant == mahjong.VariantSichuan {
		if vs, ok := view.VoidSuits[seat]; ok {
			voidSuit = vs
		}
	}
	var shOpts mahjong.ShantenOpts
	switch view.Rules.Variant {
	case mahjong.VariantRiichi:
		shOpts = mahjong.ShantenOpts{AllowSevenPairs: true, AllowThirteenOrphans: true, VoidSuit: -1}
	case mahjong.VariantSichuan:
		shOpts = mahjong.ShantenOpts{AllowSevenPairs: true, AllowFourAsTwoPairs: true, VoidSuit: voidSuit}
	default:
		shOpts = mahjong.ShantenOpts{AllowSevenPairs: true, AllowFourAsTwoPairs: true, AllowThirteenOrphans: true, AllowKnitted: true, VoidSuit: -1}
	}

	var doraSet [mahjong.BasicKindCount]int
	for _, ind := range view.DoraIndicators {
		dk := mahjong.NextDoraKind(ind.Kind)
		if dk >= 0 && dk < mahjong.BasicKindCount {
			doraSet[dk]++
		}
	}

	ec := evalContext{
		view:     view,
		seat:     seat,
		seatIdx:  seatIdx,
		melds:    melds,
		locked:   locked,
		visible:  visible,
		shOpts:   shOpts,
		doraSet:  doraSet,
		seatWind: mahjong.KindEast + (seatIdx-dealerIdx+4)%4,
		rndWind:  mahjong.KindEast + view.RoundWind%4,
		prof:     prof,
	}
	ec.danger = computeDangerTable(view, seat, visible)
	return ec
}

func collectVisibleCounts(view mahjong.PlayerView, self engine.SeatID) [mahjong.BasicKindCount]int {
	var counts [mahjong.BasicKindCount]int
	for _, t := range view.Hand {
		if t.Kind < mahjong.BasicKindCount {
			counts[t.Kind]++
		}
	}
	for _, t := range view.DoraIndicators {
		if t.Kind < mahjong.BasicKindCount {
			counts[t.Kind]++
		}
	}
	for _, seat := range view.Seats {
		for _, d := range view.Discards[seat] {
			if !d.Claimed && d.Tile.Kind < mahjong.BasicKindCount {
				counts[d.Tile.Kind]++
			}
		}
		for _, m := range view.Melds[seat] {
			for _, t := range m.Tiles {
				if t.Kind < mahjong.BasicKindCount {
					counts[t.Kind]++
				}
			}
		}
	}
	var robbed [mahjong.BasicKindCount]bool
	for _, win := range view.HandWins {
		if win.RobbingKan && !robbed[win.WinTile.Kind] {
			counts[win.WinTile.Kind]++
			robbed[win.WinTile.Kind] = true
		}
		if win.Seat == self {
			continue
		}
		for _, t := range win.Hand {
			if t.Kind < mahjong.BasicKindCount && (win.Tsumo || t.ID != win.WinTile.ID) {
				counts[t.Kind]++
			}
		}
	}
	return counts
}

// computeDangerTable estimates per-tile deal-in risk [0, 1] strictly from public table info.
func computeDangerTable(view mahjong.PlayerView, self engine.SeatID, visible [mahjong.BasicKindCount]int) [mahjong.BasicKindCount]float64 {
	var total [mahjong.BasicKindCount]float64
	lateFactor := 1.0 - float64(min(view.WallRemaining, 70))/70.0 // 0 early -> 1 late

	for _, opp := range view.Seats {
		if opp == self || view.WonSeats[opp] {
			continue
		}
		oppRiichi := view.Riichi[opp]
		oppMelds := len(view.Melds[opp])
		threat := 0.15 + 0.35*lateFactor
		if oppRiichi {
			threat = 1.0
		} else if oppMelds >= 3 {
			threat = 0.85
		} else if oppMelds == 2 {
			threat = 0.55 + 0.25*lateFactor
		} else if oppMelds == 1 {
			threat = 0.30 + 0.25*lateFactor
		}
		if opp == view.DealerSeat && view.Rules.Variant == mahjong.VariantRiichi {
			threat *= 1.15
		}

		// Track opponent discards for Genbutsu (现物) and Suji (筋).
		var genbutsu [mahjong.BasicKindCount]bool
		for _, d := range view.Discards[opp] {
			if d.Tile.Kind < mahjong.BasicKindCount {
				genbutsu[d.Tile.Kind] = true
			}
		}
		// Detect Sichuan / MCR single-suit concentration in opponent's open melds.
		oppVoid := -1
		if view.Rules.Variant == mahjong.VariantSichuan {
			if vs, ok := view.VoidSuits[opp]; ok {
				oppVoid = vs
			}
		}
		var oppMeldSuitCount [3]int
		for _, m := range view.Melds[opp] {
			if len(m.Tiles) > 0 && mahjong.IsSuited(m.Tiles[0].Kind) {
				oppMeldSuitCount[mahjong.SuitOf(m.Tiles[0].Kind)]++
			}
		}

		for k := range mahjong.BasicKindCount {
			if view.Rules.Variant == mahjong.VariantSichuan && mahjong.IsHonor(k) {
				continue
			}
			// Riichi genbutsu: discarded by that opponent -> 0 risk against them.
			if view.Rules.Variant == mahjong.VariantRiichi && genbutsu[k] {
				continue
			}
			// Sichuan: opponent's void suit cannot win against them.
			if oppVoid >= 0 && mahjong.SuitOf(k) == oppVoid {
				continue
			}

			var baseRisk float64
			if mahjong.IsSuited(k) {
				pos := k % 9 // 0..8
				su := mahjong.SuitOf(k)
				switch pos {
				case 0, 8:
					baseRisk = 0.24
				case 1, 7:
					baseRisk = 0.36
				case 2, 6:
					baseRisk = 0.48
				default:
					baseRisk = 0.58 // 4-5-6 middle tiles
				}
				// Riichi Suji reduction (4-5-6 against 1/7, 2/8, 3/9).
				if view.Rules.Variant == mahjong.VariantRiichi {
					base := su * 9
					sujiLeft := pos >= 3 && genbutsu[base+pos-3]
					sujiRight := pos <= 5 && genbutsu[base+pos+3]
					if (pos <= 2 && sujiRight) || (pos >= 6 && sujiLeft) || (pos >= 3 && pos <= 5 && sujiLeft && sujiRight) {
						baseRisk *= 0.45
					} else if sujiLeft || sujiRight {
						baseRisk *= 0.72
					}
					// Count feasible sequence supports using only the unseen copy limits.
					// A dead sequence does not eliminate tanki or shanpon.
					support := 0.0
					for lo := max(0, pos-2); lo <= min(pos, 6); lo++ {
						ways := 1.0
						for p := lo; p < lo+3; p++ {
							if p != pos {
								ways *= float64(max(0, 4-visible[base+p])) / 4
							}
						}
						support = max(support, ways)
					}
					baseRisk *= 0.30 + 0.70*support
				}
				// Flush warning when opponent has 2+ melds in one suit.
				if oppMeldSuitCount[su] >= 2 {
					baseRisk *= 1.45
				}
			} else {
				// Honors: safer when 2-3 copies are already visible; dangerous when unseen.
				switch visible[k] {
				case 4:
					baseRisk = 0.0
				case 3:
					baseRisk = 0.08
				case 2:
					baseRisk = 0.18
				case 1:
					baseRisk = 0.32
				default:
					baseRisk = 0.46
				}
			}

			total[k] += threat * baseRisk
		}
	}
	for k := range total {
		if total[k] > 1.2 {
			total[k] = 1.2
		}
	}
	return total
}

func (ec *evalContext) dangerTag(kind int) string {
	d := ec.danger[kind]
	switch {
	case d <= 0.05:
		return "安全/现物"
	case d <= 0.28:
		return "较安全"
	case d <= 0.58:
		return "中危"
	default:
		return "高危"
	}
}

// evaluateDiscards ranks every legal discard (and Riichi discard option) by
// shanten + ukeire (+ 2-step lookahead for L3+) + rule-specific goal EV - defense risk.
func (ec *evalContext) evaluateDiscards(hints mahjong.ActionHints) []scoredCandidate {
	baseCounts := mahjong.CountTiles(ec.view.Hand)
	meldCount := len(ec.melds)

	type rawDiscard struct {
		tile      mahjong.Tile
		shanten   int
		ukeire    int
		validWait int
		goalBonus float64
		risk      float64
		prelim    float64
	}

	seenKey := make(map[[2]int]bool) // dedup identical (kind, red) except keeping first tile ID
	var raw []rawDiscard
	for _, id := range hints.CanDiscardIDs {
		idx := slices.IndexFunc(ec.view.Hand, func(t mahjong.Tile) bool { return t.ID == id })
		if idx < 0 {
			continue
		}
		tl := ec.view.Hand[idx]
		redKey := 0
		if tl.Red {
			redKey = 1
		}
		key := [2]int{tl.Kind, redKey}
		if seenKey[key] {
			continue
		}
		seenKey[key] = true

		counts := baseCounts
		counts[tl.Kind]--
		sh, uke, _ := mahjong.Ukeire(counts, meldCount, ec.locked, ec.visible, ec.shOpts)

		// If tenpai, count valid (scoring-eligible) remaining waits from TenpaiHints.
		validWaits := 0
		if previews, ok := ec.view.TenpaiHints[tl.ID]; ok {
			for _, wp := range previews {
				if wp.Valid {
					validWaits += wp.Remain
				}
			}
		}

		goal := ec.ruleGoalBonus(counts, tl)
		risk := ec.danger[tl.Kind]

		// Penalize discarding red dora or dora unless clearly better for shanten.
		doraPenalty := 0.0
		if ec.view.Rules.Variant == mahjong.VariantRiichi {
			if tl.Red {
				doraPenalty += 2.2
			}
			doraPenalty += float64(ec.doraSet[tl.Kind]) * 1.8
		}

		// Defense weight increases when our own hand is far from tenpai and opponent is threatening.
		defMult := ec.prof.defenseScale * (3.5 + float64(max(0, sh))*3.2)
		if sh == 0 && validWaits > 0 {
			defMult *= 0.55
		}
		if ec.view.WallRemaining < 16 && sh >= 2 {
			defMult *= 1.6 // fold late when still far from tenpai
		}

		// Base score: heavily prioritize lower shanten, then ukeire, then rule goal & defense.
		score := -float64(sh)*22.0 + float64(uke)*0.95 + float64(validWaits)*1.4 +
			ec.prof.goalScale*goal - defMult*risk - doraPenalty

		if ec.prof.level >= 4 && ec.view.Rules.Variant == mahjong.VariantSichuan {
			// Early wins exit the blood battle and collect from more players.
			// Put extra weight on speed when there is still time to complete.
			if ec.view.WallRemaining >= 12 {
				score += -float64(sh)*12 + float64(uke)*0.25
			} else if sh == 0 {
				// A structural wait avoids 查大叫 even if all copies are visible.
				score += float64(12-ec.view.WallRemaining) * (0.75 + 0.35*float64(len(ec.melds)))
			}
		}

		// Missing the scoring threshold makes even a wide structural wait worthless.
		if sh == 0 && len(ec.view.TenpaiHints[tl.ID]) > 0 && validWaits == 0 && !slices.Contains(hints.RiichiDiscardIDs, tl.ID) {
			score -= 9.5
			if ec.prof.level >= 4 && ec.view.Rules.Variant == mahjong.VariantMCR {
				score -= 13 + float64(uke)*0.95
			}
		}

		raw = append(raw, rawDiscard{
			tile:      tl,
			shanten:   sh,
			ukeire:    uke,
			validWait: validWaits,
			goalBonus: goal,
			risk:      risk,
			prelim:    score,
		})
	}

	slices.SortFunc(raw, func(a, b rawDiscard) int {
		if a.prelim != b.prelim {
			if a.prelim > b.prelim {
				return -1
			}
			return 1
		}
		return a.tile.ID - b.tile.ID
	})

	// Two-step ukeire lookahead for top-K candidates on L3–L5 when shanten is 1 or 2.
	topK := min(ec.prof.twoStepTopK, len(raw))
	for i := range topK {
		if raw[i].shanten == 1 || raw[i].shanten == 2 {
			counts := baseCounts
			counts[raw[i].tile.Kind]--
			twoStep := ec.twoStepExpectedWidth(counts)
			scale := 0.45
			if ec.view.Rules.Variant == mahjong.VariantSichuan {
				scale = 0.25
			}
			raw[i].prelim += twoStep * scale
		}
	}

	var cands []scoredCandidate
	for _, r := range raw {
		id := r.tile.ID
		name := mahjong.TileName(r.tile.Kind, r.tile.Red)
		reason := ec.formatDiscardReason(r.shanten, r.ukeire, r.validWait, r.tile.Kind)
		cands = append(cands, scoredCandidate{
			action: mahjong.Action{Type: "discard", Tile: &id},
			score:  r.prelim,
			label:  "切 " + name,
			reason: reason,
		})

		// If Riichi is legal with this discard, evaluate Riichi vs Damaten.
		if slices.Contains(hints.RiichiDiscardIDs, r.tile.ID) {
			riichiBoost := 8.5 + float64(r.ukeire)*0.45
			if ec.prof.level >= 4 {
				// Discount the deposit and loss of flexibility when few draws or waits remain.
				riichiBoost -= 5 + float64(max(0, 5-r.ukeire))*2 + 6*r.risk
			}
			if r.validWait == 0 {
				// Hand currently has no yaku without Riichi -> Riichi is essential!
				riichiBoost += 14.0
			}
			if ec.view.WallRemaining < 12 {
				riichiBoost -= 5.0
			}
			if r.risk > 0.7 {
				riichiBoost -= 3.5 * ec.prof.defenseScale
			}
			if ec.prof.level >= 4 && r.ukeire == 0 {
				riichiBoost = -20
			}
			cands = append(cands, scoredCandidate{
				action: mahjong.Action{Type: "riichi", Tile: &id},
				score:  r.prelim + riichiBoost,
				label:  "立直切 " + name,
				reason: fmt.Sprintf("听牌立直 · 未见待牌 %d 枚 · 附加立直/一发/里宝期望 · %s", r.ukeire, ec.dangerTag(r.tile.Kind)),
			})
		}
	}

	// Evaluate concealed / added kans (L2+ avoids breaking good tenpai shapes blindly).
	for _, grp := range hints.AnkanGroups {
		if len(grp) != 4 {
			continue
		}
		idx := slices.IndexFunc(ec.view.Hand, func(t mahjong.Tile) bool { return t.ID == grp[0] })
		if idx < 0 {
			continue
		}
		kind := ec.view.Hand[idx].Kind
		kanScore := ec.scoreSelfKan(baseCounts, kind, false)
		cands = append(cands, scoredCandidate{
			action: mahjong.Action{Type: "angang", Tiles: slices.Clone(grp)},
			score:  kanScore,
			label:  "暗杠 " + mahjong.TileName(kind, false),
			reason: "暗杠补牌并增加番/杠收益",
		})
	}
	for _, id := range hints.KakanIDs {
		idx := slices.IndexFunc(ec.view.Hand, func(t mahjong.Tile) bool { return t.ID == id })
		if idx < 0 {
			continue
		}
		kind := ec.view.Hand[idx].Kind
		kanScore := ec.scoreSelfKan(baseCounts, kind, true)
		tileID := id
		cands = append(cands, scoredCandidate{
			action: mahjong.Action{Type: "kagang", Tile: &tileID},
			score:  kanScore,
			label:  "加杠 " + mahjong.TileName(kind, false),
			reason: "加杠补牌并增加杠分",
		})
	}
	if hints.CanKyushu {
		sh := mahjong.Shanten(baseCounts, meldCount, ec.locked, ec.shOpts)
		kyushuScore := -100.0
		if sh >= 4 {
			kyushuScore = 5.0 // Abort terrible starting hands unless chasing Kokushi
		}
		cands = append(cands, scoredCandidate{
			action: mahjong.Action{Type: "kyushu"},
			score:  kyushuScore,
			label:  "九种九牌流局",
			reason: "首巡手牌散乱，可申请途中流局",
		})
	}

	slices.SortFunc(cands, func(a, b scoredCandidate) int {
		if a.score != b.score {
			if a.score > b.score {
				return -1
			}
			return 1
		}
		return 0
	})
	return cands
}

func (ec *evalContext) twoStepExpectedWidth(counts13 [mahjong.BasicKindCount]int) float64 {
	sh1, total1, kinds1 := mahjong.Ukeire(counts13, len(ec.melds), ec.locked, ec.visible, ec.shOpts)
	if total1 == 0 || sh1 <= 0 {
		return 0
	}
	// Spend the search budget on the most available improvement draws.
	slices.SortStableFunc(kinds1, func(a, b int) int { return ec.visible[a] - ec.visible[b] })
	drawLimit := min(len(kinds1), ec.prof.twoStepTopK+1)
	weightedSum := 0.0
	weight := 0
	for _, drawK := range kinds1[:drawLimit] {
		rem := 4 - ec.visible[drawK]
		if rem <= 0 {
			continue
		}
		c14 := counts13
		c14[drawK]++
		visNext := ec.visible
		visNext[drawK]++
		bestNextUke := 0
		branches := 0
		for discK := range mahjong.BasicKindCount {
			if c14[discK] == 0 {
				continue
			}
			c14[discK]--
			if sh1 == 1 {
				width := 0
				for _, k := range mahjong.WaitingKinds(c14, ec.melds, mahjong.FormOpts(ec.shOpts)) {
					width += max(0, 4-visNext[k])
				}
				bestNextUke = max(bestNextUke, width)
			} else if branches < ec.prof.level-2 && mahjong.Shanten(c14, len(ec.melds), ec.locked, ec.shOpts) < sh1 {
				_, uke2, _ := mahjong.Ukeire(c14, len(ec.melds), ec.locked, visNext, ec.shOpts)
				bestNextUke = max(bestNextUke, uke2)
				branches++
			}
			c14[discK]++
		}
		weightedSum += float64(rem) * float64(bestNextUke)
		weight += rem
	}
	return weightedSum / float64(weight)
}

func (ec *evalContext) scoreSelfKan(counts14 [mahjong.BasicKindCount]int, kind int, isKakan bool) float64 {
	// Baseline best discard shanten without kan.
	bestDiscSh := 8
	for k := range mahjong.BasicKindCount {
		if counts14[k] == 0 {
			continue
		}
		counts14[k]--
		sh := mahjong.Shanten(counts14, len(ec.melds), ec.locked, ec.shOpts)
		counts14[k]++
		if sh < bestDiscSh {
			bestDiscSh = sh
		}
	}
	// Estimate shanten after committing the kan (approximate with 10-tile / 7-tile remainder).
	after := counts14
	locked := ec.locked
	meldCount := len(ec.melds)
	if isKakan {
		after[kind]--
		locked[kind]++
	} else {
		after[kind] -= 4
		locked[kind] += 4
		meldCount++
	}
	shAfter := mahjong.Shanten(after, meldCount, locked, ec.shOpts)
	if shAfter > bestDiscSh+1 {
		return -999.0 // Never break hand structure severely for a kan
	}
	base := -float64(shAfter)*22.0 + 12.0
	switch ec.view.Rules.Variant {
	case mahjong.VariantSichuan:
		// Sichuan wind/rain pays immediate points from all alive opponents.
		base += 16.0
		if isKakan && ec.danger[kind] > 0.65 {
			base -= 14.0 // Avoid getting robbed on kakan late
		}
	case mahjong.VariantRiichi:
		// In Riichi, avoid opening extra dora when opponents are already in Riichi unless tenpai.
		anyOppRiichi := false
		for _, s := range ec.view.Seats {
			if s != ec.seat && ec.view.Riichi[s] {
				anyOppRiichi = true
			}
		}
		if anyOppRiichi && bestDiscSh > 0 {
			base -= 18.0
		}
	}
	return base
}

// ruleGoalBonus encodes rule-specific scoring/yaku/8-fan-goal potential for a 13-tile hand.
func (ec *evalContext) ruleGoalBonus(counts [mahjong.BasicKindCount]int, discarded mahjong.Tile) float64 {
	full := counts
	for _, m := range ec.melds {
		for _, t := range m.Tiles {
			if t.Kind < mahjong.BasicKindCount {
				full[t.Kind]++
			}
		}
	}
	switch ec.view.Rules.Variant {
	case mahjong.VariantRiichi:
		return ec.riichiGoalBonus(counts, full, discarded)
	case mahjong.VariantSichuan:
		return ec.sichuanGoalBonus(counts, full)
	default:
		return ec.mcrGoalBonus(counts, full)
	}
}

func (ec *evalContext) riichiGoalBonus(counts, full [mahjong.BasicKindCount]int, _ mahjong.Tile) float64 {
	bonus := 0.0
	// Value dora & yakuhai pairs/triplets.
	for k := range mahjong.BasicKindCount {
		c := full[k]
		if c == 0 {
			continue
		}
		bonus += float64(ec.doraSet[k]*c) * 1.4
		if mahjong.IsDragon(k) || k == ec.seatWind || k == ec.rndWind {
			if c >= 3 {
				bonus += 4.5
			} else if c == 2 {
				bonus += 2.0
			}
		}
	}
	// Tanyao (all simples) potential.
	nonSimple := 0
	for k := range mahjong.BasicKindCount {
		if full[k] > 0 && !mahjong.IsSimple(k) {
			nonSimple += full[k]
		}
	}
	switch nonSimple {
	case 0:
		bonus += 3.5
	case 1:
		bonus += 1.2
	}
	// Flush (Honitsu/Chinitsu) potential.
	var suitCnt [3]int
	honorCnt := 0
	for k := range mahjong.BasicKindCount {
		if mahjong.IsSuited(k) {
			suitCnt[mahjong.SuitOf(k)] += full[k]
		} else {
			honorCnt += full[k]
		}
	}
	maxSuit := max(suitCnt[0], max(suitCnt[1], suitCnt[2]))
	if maxSuit >= 10 {
		bonus += float64(maxSuit-9) * 2.2
	} else if maxSuit+honorCnt >= 11 {
		bonus += float64(maxSuit+honorCnt-10) * 1.4
	}
	// Middle tiles connectivity bonus when discarding isolates.
	for k := range 27 {
		if counts[k] > 0 {
			pos := k % 9
			if pos >= 2 && pos <= 6 {
				bonus += 0.15 * float64(counts[k])
			}
		}
	}
	return bonus
}

func (ec *evalContext) sichuanGoalBonus(counts, full [mahjong.BasicKindCount]int) float64 {
	bonus := 0.0
	var suitCnt [3]int
	pairs, trips, roots := 0, 0, 0
	for k := range 27 {
		c := full[k]
		if c == 0 {
			continue
		}
		suitCnt[mahjong.SuitOf(k)] += c
		if c == 4 {
			roots++
		}
		if c >= 3 {
			trips++
		} else if c == 2 {
			pairs++
		}
	}
	// Pure Flush (清一色 +2 fan) incentive.
	maxSuit := max(suitCnt[0], max(suitCnt[1], suitCnt[2]))
	if maxSuit >= 9 {
		bonus += float64(maxSuit-8) * 2.4
	}
	// Roots (根 +1 fan each) and All Pungs / Seven Pairs potential.
	bonus += float64(roots) * 3.2
	if pairs+trips >= 5 {
		bonus += float64(pairs+trips-4) * 1.3
	}
	// Encourage keeping connected shapes in the two non-void suits.
	for k := range 27 {
		if counts[k] > 0 && mahjong.SuitOf(k) != ec.shOpts.VoidSuit {
			pos := k % 9
			if pos >= 2 && pos <= 6 {
				bonus += 0.12 * float64(counts[k])
			}
		}
	}
	return bonus
}

// mcrGoalBonus implements backward goal planning toward MCR >=8-fan paths so
// the bot actively steers away from dead <8-fan hands.
func (ec *evalContext) mcrGoalBonus(counts, full [mahjong.BasicKindCount]int) float64 {
	var suitCnt [3]int
	honorCnt, dragonTrips, windTrips := 0, 0, 0
	pairs, trips := 0, 0
	simpleCnt := 0

	for k := range mahjong.BasicKindCount {
		c := full[k]
		if c == 0 {
			continue
		}
		if mahjong.IsSuited(k) {
			suitCnt[mahjong.SuitOf(k)] += c
			if mahjong.IsSimple(k) {
				simpleCnt += c
			}
		} else {
			honorCnt += c
			if mahjong.IsDragon(k) && c >= 3 {
				dragonTrips++
			}
			if mahjong.IsWind(k) && c >= 3 {
				windTrips++
			}
		}
		if c >= 3 {
			trips++
		} else if c == 2 {
			pairs++
		}
	}

	var goals []float64
	// Goal 1: Pure Flush (24) / Half Flush (6 + 2).
	maxSuit := max(suitCnt[0], max(suitCnt[1], suitCnt[2]))
	if maxSuit >= 8 {
		goals = append(goals, float64(maxSuit-7)*2.6)
	}
	if maxSuit+honorCnt >= 9 && honorCnt >= 2 {
		goals = append(goals, float64(maxSuit+honorCnt-8)*1.7)
	}
	// Goal 2: Seven Pairs (24).
	if len(ec.melds) == 0 && pairs >= 4 {
		goals = append(goals, float64(pairs-3)*3.0)
	}
	// Goal 3: All Pungs (6) + Dragon/Wind/Simples (>=8).
	if trips+pairs >= 4 {
		g := float64(trips)*2.4 + float64(pairs)*1.1 + float64(dragonTrips+windTrips)*2.5
		goals = append(goals, g)
	}
	// Goal 4: Pure Straight (清龙 16) — 1..9 in one suit.
	for su := range 3 {
		have := 0
		for pos := range 9 {
			if full[su*9+pos] > 0 {
				have++
			}
		}
		if have >= 6 {
			goals = append(goals, float64(have-5)*2.4)
		}
	}
	// Goal 5: Mixed Straight (花龙 8) — 123 / 456 / 789 across 3 suits.
	perms := [6][3]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}}
	bestHualong := 0
	for _, p := range perms {
		have := 0
		for seg := range 3 {
			su := p[seg]
			for off := range 3 {
				if full[su*9+seg*3+off] > 0 {
					have++
				}
			}
		}
		if have > bestHualong {
			bestHualong = have
		}
	}
	if bestHualong >= 6 {
		goals = append(goals, float64(bestHualong-5)*2.2)
	}
	// Goal 6: Mixed Triple Chow (三色三同顺 8) — same sequence in 3 suits.
	bestSanshoku := 0
	for pos := 0; pos <= 6; pos++ {
		have := 0
		for su := range 3 {
			for off := range 3 {
				if full[su*9+pos+off] > 0 {
					have++
				}
			}
		}
		if have > bestSanshoku {
			bestSanshoku = have
		}
	}
	if bestSanshoku >= 6 {
		goals = append(goals, float64(bestSanshoku-5)*2.0)
	}
	// Goal 7: All Types (五门齐 6) + 2 fan.
	typesHave := 0
	for su := range 3 {
		if suitCnt[su] > 0 {
			typesHave++
		}
	}
	hasW, hasD := false, false
	for k := 27; k < 31; k++ {
		if full[k] > 0 {
			hasW = true
		}
	}
	for k := 31; k < 34; k++ {
		if full[k] > 0 {
			hasD = true
		}
	}
	if hasW {
		typesHave++
	}
	if hasD {
		typesHave++
	}
	if typesHave == 5 {
		goals = append(goals, 4.0)
	}
	// Goal 8: All Simples / Upper/Lower Four.
	if simpleCnt >= 11 {
		goals = append(goals, float64(simpleCnt-10)*1.2)
	}

	if len(goals) == 0 {
		return 0
	}
	slices.SortFunc(goals, func(a, b float64) int {
		if a > b {
			return -1
		}
		if a < b {
			return 1
		}
		return 0
	})
	// Combine top 2 compatible goal tracks.
	out := goals[0]
	if len(goals) > 1 {
		out += 0.35 * goals[1]
	}
	// Reward keeping concealed hand when close to Fully Concealed / Concealed Hand.
	if len(ec.melds) == 0 {
		out += 0.8
	}
	if ec.prof.level >= 4 {
		out = 0.55*out + ec.mcrChowRoute(counts)
	}
	return out
}

// mcrChowRoute measures complete 8+ fan paths using three concrete chows.
// Tiles locked into incompatible melds cannot fill the recipe's missing chows.
func (ec *evalContext) mcrChowRoute(counts [mahjong.BasicKindCount]int) float64 {
	best := 0.0
	score := func(starts [3]int, fan int) {
		var used [3]bool
		leftovers := 0
		for _, m := range ec.melds {
			matched := false
			if m.Type == "chi" {
				for i, start := range starts {
					if !used[i] && m.Tiles[0].Kind == start {
						used[i], matched = true, true
						break
					}
				}
			}
			if !matched {
				leftovers++
				if leftovers > 1 {
					return
				}
			}
		}
		var required [27]int
		for i, start := range starts {
			if !used[i] {
				for k := start; k < start+3; k++ {
					required[k]++
				}
			}
		}
		missing := 0
		drawQuality := 0.0
		for k, need := range required {
			deficit := need - counts[k]
			if deficit <= 0 {
				continue
			}
			unseen := 4 - ec.visible[k]
			if deficit > unseen {
				return
			}
			missing += deficit
			drawQuality += float64(unseen-deficit) * 0.2
		}
		if missing <= 3 {
			best = max(best, float64(4-missing)*(2.3+float64(fan)/16)+drawQuality)
		}
	}
	for suit := range 3 {
		score([3]int{suit * 9, suit*9 + 3, suit*9 + 6}, 16)
	}
	for _, p := range [][3]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}} {
		score([3]int{p[0] * 9, p[1]*9 + 3, p[2]*9 + 6}, 8)
	}
	for start := range 7 {
		score([3]int{start, 9 + start, 18 + start}, 8)
	}
	return best
}

func (ec *evalContext) formatDiscardReason(shanten, ukeire, validWaits, kind int) string {
	shLabel := fmt.Sprintf("%d向听", shanten)
	if shanten == 0 {
		shLabel = "听牌"
	}
	parts := fmt.Sprintf("%s · 未见进张 %d 枚", shLabel, ukeire)
	if shanten == 0 {
		if validWaits > 0 {
			parts = fmt.Sprintf("听牌 · 可和未见 %d 枚", validWaits)
		} else {
			parts = "结构听牌（当前需自摸/补役/凑番）"
		}
	}
	return fmt.Sprintf("%s · %s", parts, ec.dangerTag(kind))
}

// evaluateClaims ranks pass vs pon/minggang/chi during a ClaimWindow.
// Ron is always ranked first when legal (all tiers take legal wins).
func (ec *evalContext) evaluateClaims(hints mahjong.ActionHints) []scoredCandidate {
	var cands []scoredCandidate
	if hints.CanRon {
		cands = append(cands, scoredCandidate{
			action: mahjong.Action{Type: "ron"},
			score:  1000.0,
			label:  "荣和",
			reason: "合法和牌，立即收割点数",
		})
	}

	// Baseline: pass.
	baseCounts := mahjong.CountTiles(ec.view.Hand)
	shPass, ukePass, _ := mahjong.Ukeire(baseCounts, len(ec.melds), ec.locked, ec.visible, ec.shOpts)
	passScore := -float64(shPass)*22.0 + float64(ukePass)*0.95 + ec.prof.goalScale*ec.ruleGoalBonus(baseCounts, mahjong.Tile{})
	cands = append(cands, scoredCandidate{
		action: mahjong.Action{Type: "pass"},
		score:  passScore,
		label:  "过",
		reason: fmt.Sprintf("保持当前%d向听（进张 %d 枚）", shPass, ukePass),
	})

	claimTile := ec.view.ClaimTile
	if claimTile == nil {
		return cands
	}
	isClosed := true
	for _, m := range ec.melds {
		if m.Open {
			isClosed = false
			break
		}
	}

	evalOpenMeld := func(meldType string, useIDs []int, label string) {
		afterCounts := baseCounts
		afterLocked := ec.locked
		afterMelds := len(ec.melds) + 1
		meldTiles := make([]mahjong.Tile, 0, len(useIDs)+1)
		for _, id := range useIDs {
			idx := slices.IndexFunc(ec.view.Hand, func(t mahjong.Tile) bool { return t.ID == id })
			if idx < 0 {
				return
			}
			k := ec.view.Hand[idx].Kind
			afterCounts[k]--
			afterLocked[k]++
			meldTiles = append(meldTiles, ec.view.Hand[idx])
		}
		afterLocked[claimTile.Kind]++
		meldTiles = append(meldTiles, *claimTile)
		mahjong.SortTiles(meldTiles)
		after := *ec
		after.melds = append(slices.Clone(ec.melds), mahjong.Meld{Type: meldType, Tiles: meldTiles, Open: true})
		after.locked = afterLocked

		// Find best post-meld discard (or immediate state for minggang).
		bestScore := -1e9
		bestSh := 8
		bestUke := 0
		if meldType == "minggang" {
			sh, uke, _ := mahjong.Ukeire(afterCounts, afterMelds, afterLocked, ec.visible, ec.shOpts)
			bestSh, bestUke = sh, uke
			bestScore = -float64(sh)*22.0 + float64(uke)*0.95 + 10.0
			if ec.view.Rules.Variant == mahjong.VariantSichuan {
				bestScore += 18.0 // Immediate minggang wind/rain payout!
			}
		} else {
			for k := range mahjong.BasicKindCount {
				if afterCounts[k] == 0 {
					continue
				}
				if ec.view.Rules.Variant == mahjong.VariantRiichi {
					claimedKind := claimTile.Kind
					if k == claimedKind || (meldType == "chi" && mahjong.SuitOf(k) == mahjong.SuitOf(claimedKind) &&
						((claimedKind == meldTiles[0].Kind && k == claimedKind+3) || (claimedKind == meldTiles[2].Kind && k == claimedKind-3))) {
						continue
					}
				}
				if ec.view.Rules.Variant == mahjong.VariantSichuan && mahjong.SuitOf(k) != ec.shOpts.VoidSuit {
					if slices.ContainsFunc(ec.view.Hand, func(t mahjong.Tile) bool { return mahjong.SuitOf(t.Kind) == ec.shOpts.VoidSuit }) {
						continue
					}
				}
				afterCounts[k]--
				sh, uke, _ := mahjong.Ukeire(afterCounts, afterMelds, afterLocked, ec.visible, ec.shOpts)
				goal := after.ruleGoalBonus(afterCounts, mahjong.Tile{Kind: k})
				sc := -float64(sh)*22.0 + float64(uke)*0.95 + ec.prof.goalScale*goal - ec.prof.defenseScale*ec.danger[k]*2.5
				afterCounts[k]++
				if sc > bestScore {
					bestScore = sc
					bestSh = sh
					bestUke = uke
				}
			}
		}

		// Apply rule-specific opening cost (opening hand in Riichi/MCR sacrifices closed yaku!).
		openPenalty := 0.0
		switch ec.view.Rules.Variant {
		case mahjong.VariantRiichi:
			// Opening in Riichi without guaranteed yakuhai / tanyao / flush is dangerous.
			hasGuaranteedYaku := false
			if meldType == "pon" || meldType == "minggang" {
				if mahjong.IsDragon(claimTile.Kind) || claimTile.Kind == ec.seatWind || claimTile.Kind == ec.rndWind {
					hasGuaranteedYaku = true
				}
			}
			if isClosed && !hasGuaranteedYaku {
				openPenalty = 16.0
				if ec.view.Rules.Kuitan && mahjong.IsSimple(claimTile.Kind) && bestSh <= 1 {
					openPenalty = 7.0
				}
			} else if hasGuaranteedYaku {
				openPenalty = -4.0 // Bonus for locking in Yakuhai!
			}
		case mahjong.VariantMCR:
			// Opening breaks Concealed Hand (2) / Fully Concealed (4) / Seven Pairs (24).
			if isClosed {
				openPenalty = 11.0
				if meldType == "pon" && (mahjong.IsDragon(claimTile.Kind) || claimTile.Kind == ec.seatWind || claimTile.Kind == ec.rndWind) {
					openPenalty = 3.0
				}
			}
		case mahjong.VariantSichuan:
			// Sichuan has no closed-hand bonus; pon/gang accelerates speed and adds root/all-pungs.
			openPenalty = 2.0
		}
		if bestSh >= shPass && meldType != "minggang" {
			openPenalty += 12.0 // Don't open if it doesn't even improve shanten
		}
		finalScore := bestScore - openPenalty
		cands = append(cands, scoredCandidate{
			action: mahjong.Action{Type: meldType, Tiles: slices.Clone(useIDs)},
			score:  finalScore,
			label:  label,
			reason: fmt.Sprintf("鸣牌后 %d向听（进张 %d 枚）", bestSh, bestUke),
		})
	}

	if hints.CanPon && len(hints.PonTiles) > 0 {
		evalOpenMeld("pon", hints.PonTiles[0], "碰 "+mahjong.TileName(claimTile.Kind, claimTile.Red))
	}
	if hints.CanMinggang && len(hints.MinggangTiles) == 3 {
		evalOpenMeld("minggang", hints.MinggangTiles, "明杠 "+mahjong.TileName(claimTile.Kind, claimTile.Red))
	}
	for _, opt := range hints.ChiOptions {
		if len(opt) != 2 {
			continue
		}
		aIdx := slices.IndexFunc(ec.view.Hand, func(t mahjong.Tile) bool { return t.ID == opt[0] })
		bIdx := slices.IndexFunc(ec.view.Hand, func(t mahjong.Tile) bool { return t.ID == opt[1] })
		if aIdx < 0 || bIdx < 0 {
			continue
		}
		lbl := fmt.Sprintf("吃 %s（用 %s%s）",
			mahjong.TileName(claimTile.Kind, claimTile.Red),
			mahjong.TileName(ec.view.Hand[aIdx].Kind, ec.view.Hand[aIdx].Red),
			mahjong.TileName(ec.view.Hand[bIdx].Kind, ec.view.Hand[bIdx].Red),
		)
		evalOpenMeld("chi", opt, lbl)
	}

	slices.SortFunc(cands, func(a, b scoredCandidate) int {
		if a.score != b.score {
			if a.score > b.score {
				return -1
			}
			return 1
		}
		return 0
	})
	return cands
}

// evaluateSwapThree chooses the 3 weakest same-suit tiles to pass away in Sichuan.
func (ec *evalContext) evaluateSwapThree(hints mahjong.ActionHints) []scoredCandidate {
	counts := mahjong.CountTiles(ec.view.Hand)
	var bySuit [3][]mahjong.Tile
	for _, t := range ec.view.Hand {
		if su := mahjong.SuitOf(t.Kind); su >= 0 && su < 3 {
			bySuit[su] = append(bySuit[su], t)
		}
	}

	var cands []scoredCandidate
	for _, su := range hints.SwapSuits {
		tiles := bySuit[su]
		if len(tiles) < 3 {
			continue
		}
		// Score each tile in this suit by isolation (prefer passing isolated terminals/edge tiles).
		scored := make([]struct {
			tile mahjong.Tile
			keep float64
		}, len(tiles))
		for i, t := range tiles {
			k := t.Kind
			pos := k % 9
			keep := 0.0
			if counts[k] >= 2 {
				keep += 3.0 * float64(counts[k]-1)
			}
			if pos > 0 && counts[k-1] > 0 {
				keep += 1.8
			}
			if pos < 8 && counts[k+1] > 0 {
				keep += 1.8
			}
			if pos > 1 && counts[k-2] > 0 {
				keep += 0.7
			}
			if pos < 7 && counts[k+2] > 0 {
				keep += 0.7
			}
			if pos >= 2 && pos <= 6 {
				keep += 0.6 // keep middle tiles
			}
			scored[i] = struct {
				tile mahjong.Tile
				keep float64
			}{t, keep}
		}
		slices.SortFunc(scored, func(a, b struct {
			tile mahjong.Tile
			keep float64
		},
		) int {
			if a.keep != b.keep {
				if a.keep < b.keep {
					return -1
				}
				return 1
			}
			return a.tile.ID - b.tile.ID
		})
		picked := []int{scored[0].tile.ID, scored[1].tile.ID, scored[2].tile.ID}
		keepLoss := scored[0].keep + scored[1].keep + scored[2].keep
		// Prefer swapping from the shortest suit (>=3 tiles) to help clear a void suit.
		suitScore := -float64(len(tiles))*1.8 - keepLoss
		cands = append(cands, scoredCandidate{
			action: mahjong.Action{Type: "swap_three", Tiles: picked},
			score:  suitScore,
			label:  fmt.Sprintf("换出 3 张%s", mahjong.SuitName(su)),
			reason: fmt.Sprintf("该花色共 %d 张，换出最孤立的 3 张利于后续定缺", len(tiles)),
		})
	}
	slices.SortFunc(cands, func(a, b scoredCandidate) int {
		if a.score > b.score {
			return -1
		}
		if a.score < b.score {
			return 1
		}
		return 0
	})
	return cands
}

// evaluateChooseVoid ranks the 3 numbered suits for Sichuan void-suit selection.
func (ec *evalContext) evaluateChooseVoid(hints mahjong.ActionHints) []scoredCandidate {
	counts := mahjong.CountTiles(ec.view.Hand)
	var suitTileCount [3]int
	var suitStructure [3]float64
	for k := range 27 {
		c := counts[k]
		if c == 0 {
			continue
		}
		su := mahjong.SuitOf(k)
		pos := k % 9
		suitTileCount[su] += c
		suitStructure[su] += float64(c)
		if c >= 2 {
			suitStructure[su] += 1.6 * float64(c-1)
		}
		if pos < 8 && counts[k+1] > 0 {
			suitStructure[su] += 1.2
		}
	}

	var cands []scoredCandidate
	for _, su := range hints.VoidSuits {
		// Lower tile count and weaker structure => better choice as void suit.
		sCopy := su
		score := -float64(suitTileCount[su])*3.0 - suitStructure[su]
		// Also measure exact two-suit shanten if we void this suit.
		sh := mahjong.Shanten(counts, 0, ec.locked, mahjong.ShantenOpts{
			AllowSevenPairs:     true,
			AllowFourAsTwoPairs: true,
			VoidSuit:            su,
		})
		score -= float64(sh) * 4.0
		cands = append(cands, scoredCandidate{
			action: mahjong.Action{Type: "choose_void", Suit: &sCopy},
			score:  score,
			label:  "定缺 " + mahjong.SuitName(su),
			reason: fmt.Sprintf("手牌仅 %d 张%s · 保留其余两门 %d向听", suitTileCount[su], mahjong.SuitName(su), sh),
		})
	}
	slices.SortFunc(cands, func(a, b scoredCandidate) int {
		if a.score > b.score {
			return -1
		}
		if a.score < b.score {
			return 1
		}
		return 0
	})
	return cands
}

func softmaxPick(cands []scoredCandidate, temp float64, topN int, seed uint64) scoredCandidate {
	if len(cands) == 1 || temp <= 0 || topN <= 1 {
		return cands[0]
	}
	n := min(topN, len(cands))
	// Never sample a terrible blunder (> 8 points below best, e.g. dropping shanten unnecessarily).
	limit := 1
	for limit < n && cands[0].score-cands[limit].score <= 8.0 {
		limit++
	}
	if limit == 1 {
		return cands[0]
	}
	weights := make([]float64, limit)
	sum := 0.0
	for i := range limit {
		w := math.Exp((cands[i].score - cands[0].score) / temp)
		weights[i] = w
		sum += w
	}
	// Deterministic unit draw in [0, 1) from public-view hash.
	u := float64(seed%1000003) / 1000003.0
	acc := 0.0
	for i := range limit {
		acc += weights[i] / sum
		if u <= acc {
			return cands[i]
		}
	}
	return cands[0]
}
