package mahjong

import (
	"bytes"
	"encoding/json"
	"math/rand/v2"
	"slices"
	"testing"
)

func applyTestAction(t *testing.T, s state, seat int, action Action) state {
	t.Helper()
	data, err := json.Marshal(action)
	if err != nil {
		t.Fatal(err)
	}
	next, _, err := New().Apply(s, s.Seats[seat], data)
	if err != nil {
		t.Fatalf("%s by seat %d: %v", data, seat, err)
	}
	return next.(state)
}

func TestSmallShapeCostMatchesBoundedDP(t *testing.T) {
	rng := rand.New(rand.NewPCG(5, 11))
	for range 500 {
		var counts, locked [BasicKindCount]int
		for i := range locked {
			locked[i] = rng.IntN(5)
			counts[i] = rng.IntN(5 - locked[i])
		}
		for melds := range 2 {
			dp := emptyBlockCost()
			for suit := range 3 {
				dp = mergeBlocks(dp, boundedSuitCost(counts, locked, suit*9, 4), melds)
			}
			dp = mergeBlocks(dp, boundedHonorCost(counts, locked), melds)
			if got, want := smallShapeCost(counts, locked, melds == 1), int(dp[melds+5]); got != want {
				t.Fatalf("%d melds: small shape=%d, bounded DP=%d; hand=%v, locked=%v", melds, got, want, counts, locked)
			}
		}
	}
}

func TestRiichiDeclarationCallsAndMultiRon(t *testing.T) {
	for _, test := range []struct {
		name     string
		multiRon bool
		pon      bool
		wantWins int
	}{
		{name: "pon establishes riichi", pon: true},
		{name: "head bump", wantWins: 1},
		{name: "multi ron", multiRon: true, wantWins: 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := makeState(VariantRiichi, RuleConfig{MultiRon: &test.multiRon})
			kinds := makeTiles(Kind1m, Kind1m+1, Kind1m+2, Kind1p+3, Kind1p+4, Kind1p+5,
				Kind1s, Kind1s+1, Kind1s+2, Kind1s+3, Kind1s+4, Kind1s+5, KindEast, KindEast)
			s.Hands = [4][]Tile{kinds}
			discard := s.Hands[0][13].ID
			s.Pot, s.Honba = 2000, 2
			total := TotalPoints(s.Scores, s.Pot)
			if test.pon {
				s.Hands[1] = makeTiles(KindEast, KindEast, KindNorth)
			} else {
				for i, dragon := range []int{KindWhite, KindGreen} {
					s.Hands[i+1] = makeTiles(dragon, dragon, dragon, KindEast,
						Kind1m+3+i*3, Kind1m+4+i*3, Kind1m+5+i*3,
						Kind1p+i*3, Kind1p+1+i*3, Kind1p+2+i*3,
						Kind1s+3+i*3, Kind1s+4+i*3, Kind1s+5+i*3)
				}
			}
			s = applyTestAction(t, s, 0, Action{Type: "riichi", Tile: &discard})
			if s.Phase != PhaseClaim || s.Pot != 2000 || s.Riichi[0] {
				t.Fatalf("riichi established before claims resolved: phase=%s, pot=%d", s.Phase, s.Pot)
			}
			if test.pon {
				s = applyTestAction(t, s, 1, Action{Type: "pon"})
				if !s.Riichi[0] || !s.DoubleRiichi[0] || s.Ippatsu[0] || s.Pot != 3000 || s.Scores[0] != 24000 {
					t.Fatalf("pon must establish deposit and cancel ippatsu: pot=%d scores=%v", s.Pot, s.Scores)
				}
				return
			}
			s = applyTestAction(t, s, 2, Action{Type: "ron"})
			s = applyTestAction(t, s, 1, Action{Type: "ron"})
			if s.Riichi[0] || s.Pot != 0 || len(s.LastResult.Wins) != test.wantWins || s.LastResult.Wins[0].Seat != s.Seats[1] {
				t.Fatalf("bad ron resolution: pot=%d result=%+v", s.Pot, s.LastResult)
			}
			potAwards := 0
			for _, tr := range s.LastResult.Transfers {
				if tr.Cause == "riichi_deposit" {
					t.Fatal("declarer's discard was won; no new deposit is due")
				}
				if tr.Cause == "riichi_pot" {
					potAwards++
					if tr.To != s.Seats[1] || tr.Amount != 2000 {
						t.Fatalf("wrong award: %+v", tr)
					}
				}
			}
			if potAwards != 1 || TotalPoints(s.Scores, s.Pot) != total {
				t.Fatalf("pot paid %d times or points changed: %v", potAwards, s.Scores)
			}
			for i, win := range s.LastResult.Wins {
				bonus := 0
				if i == 0 {
					bonus = 2600
				}
				if win.Points != ceil100(win.Score.BasePoint*4)+bonus {
					t.Fatalf("winner %s: wrong honba/pot split: %+v", win.Seat, win)
				}
			}
		})
	}
}

func TestRiichiFuritenCountersAndKanIndicators(t *testing.T) {
	s := makeState(VariantRiichi, RuleConfig{})
	s.Hands = [4][]Tile{nil, makeTiles(
		Kind1m+3, Kind1m+4, Kind1m+5, Kind1m+6, Kind1m+7, Kind1m+8,
		Kind1p+1, Kind1p+2, Kind1p+3, Kind1s+1, Kind1s+2, Kind1s+3, KindNorth,
	)}
	// Complete a hand with no yaku. It must earn temporary furiten without a visible claim prompt.
	noYaku := Tile{Kind: KindNorth, ID: 133}
	if s.openClaimWindow(0, noYaku, false, -1) || !s.TempFuriten[1] {
		t.Fatal("passing a structural no-yaku win must apply temporary furiten privately")
	}
	s.drawFor(1, false)
	if s.TempFuriten[1] {
		t.Fatal("own draw did not clear temporary furiten")
	}
	s.Hands[1] = makeTiles(Kind1m, Kind1m+1, Kind1m+2, Kind1p+3, Kind1p+4, Kind1p+5,
		Kind1s, Kind1s+1, Kind1s+2, KindWhite, KindWhite, KindWhite, KindNorth)
	s.Riichi[1] = true
	if !s.openClaimWindow(0, noYaku, false, -1) {
		t.Fatal("expected legal ron prompt")
	}
	s = applyTestAction(t, s, 1, Action{Type: "pass"})
	if s.TempFuriten[1] || !s.RiichiFuriten[1] {
		t.Fatal("drawing after riichi pass must clear temporary flag but preserve permanent furiten")
	}

	s = makeState(VariantRiichi, RuleConfig{})
	initialDead := slices.Clone(s.DeadWall)
	for k := 1; k <= 4; k++ {
		s.TotalKans = k
		riichiRules{}.OnKanSettled(&s, 0, "angang", -1, "")
		draw, ok := s.popWallBack()
		if !ok || draw != initialDead[14-k] {
			t.Fatalf("kan %d: wrong rinshan tile %v", k, draw)
		}
		for i := 0; i <= k; i++ {
			if s.doraIndicators()[i] != initialDead[2*i] || s.uraIndicators()[i] != initialDead[2*i+1] {
				t.Fatalf("kan %d moved indicator pair %d", k, i)
			}
		}
	}
}

func TestRiichiDrawSettlementAndSnapshotImmutability(t *testing.T) {
	s := makeState(VariantRiichi, RuleConfig{MatchLength: LengthEast})
	s.DealerIdx, s.Honba = 3, 2
	s.Pot = 1000
	s.Scores[0] -= 1000
	s.Discards[0] = []Discard{{Tile: Tile{Kind: KindNorth}}}
	riichiRules{}.OnExhaustiveDraw(&s)
	if s.LastResult.Reason != "nagashi_mangan" || s.NextRenchan || s.Pot != 1000 || s.LastResult.ScoreDeltas[s.Seats[0]] != 7600 {
		t.Fatalf("nagashi mangan settlement: %+v pot=%d", s.LastResult, s.Pot)
	}
	before, _ := New().MarshalState(s)
	next := applyTestAction(t, s, 0, Action{Type: "next_hand"})
	after, _ := New().MarshalState(s)
	if !bytes.Equal(before, after) || next.Phase != PhaseFinished || next.Pot != 0 || next.LastResult.ScoreDeltas[s.Seats[0]] != 8600 {
		t.Fatalf("final deposit did not settle immutably: before=%v after=%v", s.Scores, next.Scores)
	}
	if TotalPoints(next.Scores, next.Pot) != TotalPoints(s.Scores, s.Pot) {
		t.Fatal("end of match changed point sum")
	}

	s = makeState(VariantRiichi, RuleConfig{})
	s.Hands = [4][]Tile{makeTiles(
		Kind1m, Kind1m+1, Kind1m+2, Kind1p, Kind1p+1, Kind1p+2, Kind1s, Kind1s+1, Kind1s+2,
		KindWhite, KindWhite, KindWhite, KindNorth,
	)}
	riichiRules{}.OnExhaustiveDraw(&s)
	if !s.NextRenchan || len(s.LastResult.TenpaiSeats) != 1 || s.Scores != [4]int{28000, 24000, 24000, 24000} {
		t.Fatalf("noten penalty or renchan: %+v, scores=%v", s.LastResult, s.Scores)
	}
}

func TestSichuanSwapIsSimultaneousAndOrderIndependent(t *testing.T) {
	initial := makeState(VariantSichuan, RuleConfig{})
	initial.LastDrawnID = initial.Hands[initial.DealerIdx][0].ID
	var picks [4][]int
	for i, hand := range initial.Hands {
		suit := initial.legalHintsFor(i).SwapSuits[0]
		for _, tile := range hand {
			if SuitOf(tile.Kind) == suit && len(picks[i]) < 3 {
				picks[i] = append(picks[i], tile.ID)
			}
		}
	}
	for dir := 1; dir < 4; dir++ {
		initial.SwapDir = dir
		var snapshots [][]byte
		for _, order := range [][4]int{{0, 1, 2, 3}, {2, 0, 3, 1}} {
			s := initial
			for n, seat := range order {
				s = applyTestAction(t, s, seat, Action{Type: "swap_three", Tiles: picks[seat]})
				if n < 3 {
					for i, hand := range s.Hands {
						if !slices.Equal(hand, initial.Hands[i]) {
							t.Fatalf("direction %d: exchanged before all submitted", dir)
						}
					}
				}
			}
			for i, ids := range picks {
				dest := (i + dir) % 4
				for _, id := range ids {
					if !slices.ContainsFunc(s.Hands[dest], func(t Tile) bool { return t.ID == id }) {
						t.Fatalf("direction %d: seat %d did not receive tile %d", dir, dest, id)
					}
				}
			}
			raw, _ := New().MarshalState(s)
			snapshots = append(snapshots, raw)
		}
		if !bytes.Equal(snapshots[0], snapshots[1]) {
			t.Fatalf("direction %d depended on response order", dir)
		}
	}
}

func TestSichuanKanTransfersAndRobbingCancellation(t *testing.T) {
	for _, tc := range []struct {
		kind string
		want [4]int
	}{
		{"minggang", [4]int{20, -20, 0, 0}},
		{"angang", [4]int{40, -20, 0, -20}},
		{"kagang", [4]int{20, -10, 0, -10}},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			s := makeState(VariantSichuan, RuleConfig{})
			s.WonSeats[2] = true
			sichuanRules{}.OnKanSettled(&s, 0, tc.kind, 1, "k1")
			if s.Scores != tc.want || len(s.KanCharges) != 1 || TotalPoints(s.Scores, s.Pot) != 0 {
				t.Fatalf("unexpected immediate kan transfer: %v, %v", s.Scores, s.KanCharges)
			}
		})
	}

	s := makeState(VariantSichuan, RuleConfig{})
	s.Phase = PhasePlaying
	s.VoidSuits = [4]int{SuitSou, SuitSou, SuitSou, SuitSou}
	s.Melds[0] = []Meld{{Type: "pon", Open: true, Tiles: makeTiles(Kind9m, Kind9m, Kind9m)}}
	// Seat 1 waits on 6m/9m through 78m. All other 9m belong to the pon and promotion.
	s.Hands = [4][]Tile{
		makeTiles(Kind9m),
		makeTiles(Kind1m+6, Kind1m+7, Kind1m, Kind1m+1, Kind1m+2, Kind1p, Kind1p+1, Kind1p+2, Kind1p+3, Kind1p+4, Kind1p+5, Kind1p+7, Kind1p+7),
	}
	add := s.Hands[0][0].ID
	front, tail := s.Wall[0], s.Wall[len(s.Wall)-1]
	wallSize := len(s.Wall)
	s = applyTestAction(t, s, 0, Action{Type: "kagang", Tile: &add})
	if s.Phase != PhaseClaim || len(s.KanCharges) != 0 || len(s.Wall) != wallSize || s.Scores != [4]int{} {
		t.Fatal("added kan settled before its robbing window")
	}
	s = applyTestAction(t, s, 1, Action{Type: "ron"})
	if s.Melds[0][0].Type != "pon" || s.TotalKans != 0 || len(s.KanCharges) != 0 ||
		s.Turn != 2 || s.LastDrawnID != front.ID || s.Wall[len(s.Wall)-1] != tail || TotalPoints(s.Scores, s.Pot) != 0 {
		t.Fatalf("robbed added kan paid or drew replacement: turn=%d scores=%v", s.Turn, s.Scores)
	}
}

func TestSichuanLastTileMultiRonAndPassedFan(t *testing.T) {
	s := makeState(VariantSichuan, RuleConfig{})
	s.Phase = PhasePlaying
	s.Wall = nil
	s.VoidSuits = [4]int{SuitSou, SuitSou, SuitSou, SuitSou}
	s.Hands = [4][]Tile{
		makeTiles(Kind1s),
		makeTiles(Kind1m+1, Kind1m+2, Kind1m+3, Kind1m+4, Kind1m+5, Kind1m+6, Kind1m+7, Kind9m,
			Kind1p, Kind1p+1, Kind1p+2, Kind1p+4, Kind1p+4),
		makeTiles(Kind1m+1, Kind1m+2, Kind1p, Kind1p+1, Kind1p+2, Kind1p+3, Kind1p+4, Kind1p+5,
			Kind1p+6, Kind1p+7, Kind9p, Kind1m+7, Kind1m+7),
	}
	r := sichuanRules{}
	wait := Tile{ID: 200, Kind: Kind1m}
	score, ok := r.EvaluateWin(&s, s.ronCtx(1, 3, wait, false))
	if !ok {
		t.Fatal("invalid fan fixture")
	}
	s.MissedRonFan[1] = score.TotalFan
	if r.AllowedClaims(&s, 1, 3, wait, false).CanRon {
		t.Fatal("equal passed fan must be blocked")
	}
	s.LastKanDisc = true
	if !r.AllowedClaims(&s, 1, 3, wait, false).CanRon {
		t.Fatal("higher-fan ron must be allowed")
	}
	s.LastKanDisc = false
	s.MissedRonFan[1] = -1

	// Next after the last winner would remain on this table. With an empty wall,
	// the two non-winners must instead reach draw settlement.
	s.Claim = &ClaimWindow{FromSeat: 3, Tile: wait, Responses: map[int]ClaimResponse{
		1: {Seat: 1, Type: "ron"}, 2: {Seat: 2, Type: "ron"},
	}}
	if _, ok := r.EvaluateWin(&s, s.ronCtx(2, 3, wait, false)); !ok {
		t.Fatal("invalid second ron fixture")
	}
	continuation := s.clone()
	continuation.Wall = []Tile{{ID: 201, Kind: Kind1p}, {ID: 202, Kind: Kind1p}}
	continuation.resolveClaimWindow()
	if continuation.Phase != PhasePlaying || continuation.Turn != 3 || continuation.LastDrawnID != 201 {
		t.Fatalf("multi-ron must resume after last winner in discarder-relative order, got turn %d", continuation.Turn)
	}
	s.resolveClaimWindow()
	if s.Phase != PhaseHandResult || len(s.LastResult.Wins) != 2 || s.LastResult.Reason != "exhaustive_draw" ||
		!slices.Equal(s.WinOrder, []int{1, 2}) || !slices.Contains(s.LastResult.FlowerPigSeats, s.Seats[0]) ||
		TotalPoints(s.Scores, s.Pot) != 0 {
		t.Fatalf("last discard skipped tenpai/pig settlement or ron order: %+v", s.LastResult)
	}
}

func TestSichuanSelfDrawFanChargedOnce(t *testing.T) {
	s := makeState(VariantSichuan, RuleConfig{SelfDrawBonus: "add_fan"})
	s.VoidSuits[0] = SuitSou
	s.Hands[0] = makeTiles(Kind1m, Kind1m+1, Kind1m+2, Kind1m+3, Kind1m+4, Kind1m+5,
		Kind1p+1, Kind1p+2, Kind1p+3, Kind1p+4, Kind1p+5, Kind1p+6, Kind1p+7, Kind1p+7)
	ctx := winContext{Seat: 0, FromSeat: -1, Tile: s.Hands[0][13], Tsumo: true}
	r := sichuanRules{}
	score, ok := r.EvaluateWin(&s, ctx)
	if !ok || score.TotalFan != 1 {
		t.Fatalf("expected one self-draw fan, got %+v", score)
	}
	r.OnWins(&s, []winContext{ctx}, []WinScore{score})
	if s.Scores != [4]int{60, -20, -20, -20} {
		t.Fatalf("wrong self-draw payout: %v", s.Scores)
	}
}

func hasFan(score WinScore, name string, amount int) bool {
	return slices.ContainsFunc(score.Items, func(item FanItem) bool { return item.Name == name && item.Fan == amount })
}

func TestMCRIndependentTerminalPungsAndSpecialForms(t *testing.T) {
	knit := []int{Kind1m, Kind1m + 3, Kind1m + 6, Kind1p + 1, Kind1p + 4, Kind1p + 7, Kind1s + 2, Kind1s + 5, Kind1s + 8}
	for _, tc := range []struct {
		name string
		hand []int
		want []FanItem
	}{
		{"dragon and terminal", []int{
			KindWhite, KindWhite, KindWhite, Kind1m, Kind1m, Kind1m, Kind1p + 1, Kind1p + 2, Kind1p + 3,
			Kind1s + 2, Kind1s + 3, Kind1s + 4, KindEast, KindEast,
		}, []FanItem{{Name: "箭刻", Fan: 2}, {Name: "幺九刻", Fan: 1}}},
		{"three winds and terminal", []int{
			KindEast, KindEast, KindEast, KindSouth, KindSouth, KindSouth, KindNorth, KindNorth, KindNorth,
			Kind1m, Kind1m, Kind1m, Kind1p + 2, Kind1p + 2,
		}, []FanItem{{Name: "三风刻", Fan: 12}, {Name: "圈风刻", Fan: 2}, {Name: "门风刻", Fan: 2}, {Name: "幺九刻", Fan: 1}}},
		{
			"great honors and knitted", append(slices.Clone(knit[:7]), KindEast, KindSouth, KindWest, KindNorth, KindRed, KindWhite, KindGreen),
			[]FanItem{{Name: "七星不靠", Fan: 24}},
		},
		{
			"lesser honors with knitted", append(slices.Clone(knit), KindEast, KindSouth, KindWest, KindRed, KindWhite),
			[]FanItem{{Name: "全不靠", Fan: 12}, {Name: "组合龙", Fan: 12}},
		},
		{
			"knitted with chow", append(slices.Clone(knit), Kind1m, Kind1m+1, Kind1m+2, Kind5p, Kind5p),
			[]FanItem{{Name: "组合龙", Fan: 12}, {Name: "平和", Fan: 2}},
		},
		{
			"knitted with double wind", append(slices.Clone(knit), KindEast, KindEast, KindEast, KindRed, KindRed),
			[]FanItem{{Name: "组合龙", Fan: 12}, {Name: "门风刻", Fan: 2}, {Name: "圈风刻", Fan: 2}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := makeState(VariantMCR, RuleConfig{})
			s.Hands[0] = makeTiles(tc.hand[:13]...)
			score, ok := (mcrRules{}).EvaluateWin(&s, winContext{Seat: 0, FromSeat: 1, Tile: Tile{ID: 199, Kind: tc.hand[13]}, LastTile: true})
			if !ok {
				t.Fatal("expected legal winning hand")
			}
			for _, want := range tc.want {
				if !hasFan(score, want.Name, want.Fan) {
					t.Fatalf("missing %+v in %v", want, score.Items)
				}
			}
		})
	}
}

func TestMCRChowAllocationAndLastCopy(t *testing.T) {
	d := HandDecomp{Groups: []Group{
		{Kind: GroupSeq, Tile: Kind1m},
		{Kind: GroupSeq, Tile: Kind1p},
		{Kind: GroupSeq, Tile: Kind1s},
		{Kind: GroupSeq, Tile: Kind1s},
	}}
	hits := map[mcrFanID]int{}
	evalMCRChowCombos(d, []int{0, 1, 2, 3}, hits)
	if hits[fanMixedTripleChow] != 1 || hits[fanPureDoubleChow]+hits[fanMixedDoubleChow] != 1 {
		t.Fatalf("only one extra chow must be counted: %v", hits)
	}
	s := makeState(VariantMCR, RuleConfig{})
	s.Hands[0] = makeTiles(
		Kind1m, Kind1m+1, Kind1p+3, Kind1p+4, Kind1p+5, Kind1s+6, Kind1s+7, Kind1s+8,
		KindRed, KindRed, KindRed, KindNorth, KindNorth,
	)
	k := Kind1m + 2
	win := Tile{ID: 89, Kind: k}
	s.Discards[1] = []Discard{{Tile: win}, {Tile: Tile{ID: 90, Kind: k}, Claimed: true}}
	s.Melds[2] = []Meld{{Type: "pon", Open: true, Tiles: []Tile{{ID: 90, Kind: k}, {ID: 91, Kind: k}, {ID: 92, Kind: k}}}}
	r := mcrRules{}
	ctx := winContext{Seat: 0, FromSeat: 1, Tile: win}
	score, ok := r.EvaluateWin(&s, ctx)
	if !ok || !hasFan(score, "和绝张", 4) {
		t.Fatalf("expected three distinct public copies alongside winning discard: %+v", score)
	}
	ctx.RobbingKan = true
	score, ok = r.EvaluateWin(&s, ctx)
	if !ok || hasFan(score, "和绝张", 4) || !hasFan(score, "抢杠和", 8) {
		t.Fatalf("robbing a kong excludes last-copy fan: %+v", score)
	}
}

func TestMCRFinalFlowerDrawSettles(t *testing.T) {
	s := makeState(VariantMCR, RuleConfig{MatchLength: LengthSingle})
	flowers := len(s.Flowers[2])
	s.Wall = []Tile{{ID: 144, Kind: KindFlowerBase}}
	s.drawFor(2, false)
	if s.Phase != PhaseFinished || s.LastResult.Reason != "exhaustive_draw" || len(s.Flowers[2]) != flowers+1 || len(s.Hands[2]) != 13 {
		t.Fatalf("flower with no replacement must settle a draw, got phase=%s hand=%v", s.Phase, s.Hands[2])
	}
}

func TestRiichiHighPointChoosesRyanpeikouOverSevenPairs(t *testing.T) {
	s := makeState(VariantRiichi, RuleConfig{})
	s.DoraCount = 0
	s.Hands[0] = makeTiles(Kind1m, Kind1m, Kind1m+1, Kind1m+1, Kind1m+2, Kind1m+2,
		Kind1p+3, Kind1p+3, Kind1p+4, Kind1p+4, Kind1p+5, Kind1s+6, Kind1s+6)
	score, ok := (riichiRules{}).EvaluateWin(&s, winContext{Seat: 0, FromSeat: 1, Tile: Tile{ID: 133, Kind: Kind1p + 5}})
	if !ok || !hasFan(score, "二杯口", 3) || !hasFan(score, "平和", 1) || score.Fu != 30 || score.BasePoint != 1920 {
		t.Fatalf("ambiguous hand must use the higher-point decomposition: %+v", score)
	}
}

func TestRiichiRobbedKanKeepsIppatsu(t *testing.T) {
	s := makeState(VariantRiichi, RuleConfig{})
	s.Melds[0] = []Meld{{Type: "pon", Open: true, Tiles: makeTiles(Kind9m, Kind9m, Kind9m)}}
	s.Hands = [4][]Tile{
		makeTiles(Kind9m),
		makeTiles(Kind1m+6, Kind1m+7, Kind1m, Kind1m+1, Kind1m+2, Kind1p, Kind1p+1, Kind1p+2, Kind1p+3, Kind1p+4, Kind1p+5, Kind1p+7, Kind1p+7),
	}
	s.Riichi[1], s.Ippatsu[1] = true, true
	add := s.Hands[0][0].ID
	s = applyTestAction(t, s, 0, Action{Type: "kagang", Tile: &add})
	s = applyTestAction(t, s, 1, Action{Type: "ron"})
	if s.DoraCount != 1 || !hasFan(s.LastResult.Wins[0].Score, "抢杠", 1) ||
		!hasFan(s.LastResult.Wins[0].Score, "一发", 1) {
		t.Fatalf("a robbed kan must not cancel ippatsu or reveal dora: %+v", s.LastResult)
	}
}

func TestSichuanKanDiscardRefundsOnceAndDrawUsesMaxFan(t *testing.T) {
	s := makeState(VariantSichuan, RuleConfig{})
	s.VoidSuits = [4]int{SuitSou, SuitSou, SuitSou, SuitSou}
	s.Hands = [4][]Tile{
		makeTiles(Kind1p),
		makeTiles(Kind1m+1, Kind1m+2, Kind1m+3, Kind1m+4, Kind1m+5, Kind1m+6, Kind1m+7, Kind9m,
			Kind1p, Kind1p+1, Kind1p+2, Kind1p+4, Kind1p+4),
		// 111m 456m 789m 23m 11p: 1m makes a root, 4m does not.
		makeTiles(Kind1m, Kind1m, Kind1m, Kind1m+3, Kind1m+4, Kind1m+5, Kind1m+6, Kind1m+7, Kind9m,
			Kind1m+1, Kind1m+2, Kind1p, Kind1p),
	}
	r := sichuanRules{}
	r.OnKanSettled(&s, 0, "angang", -1, "last")
	s.Wall = nil
	ctx := winContext{Seat: 1, FromSeat: 0, Tile: Tile{ID: 500, Kind: Kind1m}, GangPao: true}
	sc, ok := r.EvaluateWin(&s, ctx)
	if !ok {
		t.Fatal("invalid ron fixture")
	}
	r.OnWins(&s, []winContext{ctx}, []WinScore{sc})
	refunds, dajiao := 0, 0
	for _, tr := range s.LastResult.Transfers {
		if tr.Cause == "kan_refund" {
			refunds++
		}
		if tr.Cause == "cha_dajiao" && tr.To == s.Seats[2] {
			dajiao += tr.Amount
		}
	}
	if !s.KanCharges[0].Refunded || refunds != 3 || dajiao != 40 || TotalPoints(s.Scores, s.Pot) != 0 {
		t.Fatalf("refunds=%d, total dajiao=%d, scores=%v, ledger=%+v", refunds, dajiao, s.Scores, s.LastResult.Transfers)
	}
}

func TestMCRHighPointMeldsAndWaitFan(t *testing.T) {
	for _, tc := range []struct {
		name string
		hand []int
		win  int
		want string
		fan  int
		deny string
	}{
		{"higher-value pung decomposition", []int{
			Kind1m, Kind1m, Kind1m, Kind1m + 1, Kind1m + 1, Kind1m + 1, Kind1m + 2,
			Kind1m + 2, Kind1m + 2, Kind1p + 3, Kind1p + 4, Kind5s, Kind5s,
		}, Kind1p + 5, "一色三节高", 24, "一色三同顺"},
		{"single closed wait", []int{
			Kind1m, Kind1m + 1, Kind1m + 2, Kind1m + 3, Kind1m + 4, Kind1m + 5, Kind1m + 6,
			Kind1m + 7, Kind9m, Kind1p + 3, Kind1p + 5, KindEast, KindEast,
		}, Kind5p, "嵌张", 1, "单钓将"},
		{"closed interpretation of multiple waits", []int{
			Kind1m, Kind1m, Kind1m, Kind1m + 2, Kind1p + 3, Kind1p + 4, Kind1p + 5,
			Kind1s + 6, Kind1s + 7, Kind9s, KindEast, KindEast, KindEast,
		}, Kind1m + 1, "海底捞月", 8, "嵌张"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := makeState(VariantMCR, RuleConfig{})
			s.Hands[0] = makeTiles(tc.hand...)
			sc, ok := (mcrRules{}).EvaluateWin(&s, winContext{Seat: 0, FromSeat: 1, Tile: Tile{ID: 200, Kind: tc.win}, LastTile: true})
			if !ok || !hasFan(sc, tc.want, tc.fan) || slices.ContainsFunc(sc.Items, func(i FanItem) bool { return i.Name == tc.deny }) {
				t.Fatalf("expected %s without %s, got %+v", tc.want, tc.deny, sc)
			}
		})
	}
}

func TestRiichiAnkanKeepsWaitAndFourthKanLetsPlayerDraw(t *testing.T) {
	s := makeState(VariantRiichi, RuleConfig{})
	s.Riichi[0] = true
	s.Hands = [4][]Tile{makeTiles(
		Kind1m, Kind1m, Kind1m, Kind1m, Kind1p+1, Kind1p+2, Kind1p+3, Kind1p+3, Kind1p+4, Kind1p+5,
		Kind1s+1, Kind1s+2, KindEast, KindEast,
	)}
	s.LastDrawnID = s.Hands[0][3].ID
	if groups := (riichiRules{}).CanAnkan(&s, 0); len(groups) != 1 {
		t.Fatalf("a fixed triplet with identical waits may be upgraded: %v", groups)
	}

	s.Riichi[0] = false
	s.TotalKans = 3
	s.DoraCount = 4
	for i := range 3 {
		kind := KindWhite + i
		s.Melds[1] = append(s.Melds[1], Meld{Type: "angang", Tiles: makeTiles(kind, kind, kind, kind)})
	}
	replacement := s.DeadWall[10]
	s = applyTestAction(t, s, 0, Action{Type: "angang", Tiles: []int{0, 1, 2, 3}})
	if s.Phase != PhasePlaying || !s.JustDrew || s.LastDrawnID != replacement.ID {
		t.Fatal("fourth kan must allow the replacement draw and possible tsumo")
	}
	s = applyTestAction(t, s, 0, Action{Type: "discard", Tile: &replacement.ID})
	if s.Phase != PhaseHandResult || s.LastResult.Reason != "four_kans" || !s.NextRenchan {
		t.Fatalf("fourth kan and unclaimed discard must abort with renchan: %+v", s.LastResult)
	}
}

func TestSichuanMustDiscardVoidAndThreeWinnersEndHand(t *testing.T) {
	s := makeState(VariantSichuan, RuleConfig{})
	s.Phase = PhasePlaying
	s.VoidSuits = [4]int{SuitMan, SuitSou, SuitSou, SuitSou}
	s.Hands[0] = makeTiles(Kind1m, Kind1s, Kind1p)
	hints := s.legalHintsFor(0)
	if !slices.Equal(hints.CanDiscardIDs, []int{s.Hands[0][0].ID}) {
		t.Fatalf("only void tiles may be discarded: %v", hints.CanDiscardIDs)
	}
	s.WonSeats[0], s.WonSeats[1] = true, true
	s.WinOrder = []int{0, 1}
	wall := len(s.Wall)
	sichuanRules{}.OnWins(&s, []winContext{{Seat: 2, FromSeat: -1, Tsumo: true}}, []WinScore{{TotalFan: 1}})
	if s.Phase != PhaseHandResult || len(s.Wall) != wall || s.LastResult.Reason != "blood_battle_end" ||
		!slices.Equal(s.WinOrder, []int{0, 1, 2}) || s.Scores != [4]int{0, 0, 30, -30} {
		t.Fatalf("third win must end the hand without charging retired seats: %+v", s.LastResult)
	}
}
