package mahjong

import (
	"encoding/json"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
)

var testSeats = []engine.SeatID{"s0", "s1", "s2", "s3"}

func makeTiles(kinds ...int) []Tile {
	out := make([]Tile, len(kinds))
	for i, k := range kinds {
		out[i] = Tile{ID: i, Kind: k}
	}
	return out
}

func makeState(variant string, cfg RuleConfig) state {
	cfg.Variant = variant
	raw, _ := json.Marshal(cfg)
	st, err := New().Init(raw, testSeats, []byte("test-seed-"+variant))
	if err != nil {
		panic(err)
	}
	return st.(state)
}

func TestShantenLookupMatchesBoundedDPAndEdgeCases(t *testing.T) {
	// 1. Complete winning hand -> shanten -1.
	win := CountTiles(makeTiles(
		Kind1m, Kind1m+1, Kind1m+2,
		Kind1p+3, Kind1p+4, Kind1p+5,
		Kind1s+6, Kind1s+7, Kind1s+8,
		KindEast, KindEast, KindEast,
		KindWhite, KindWhite,
	))
	var zero [BasicKindCount]int
	if got := ShantenStandard(win, 0, zero, -1); got != -1 {
		t.Fatalf("complete hand shanten = %d, want -1", got)
	}

	// 2. Differential check: random hands vs bounded DP across 500 hands.
	rng := rand.New(rand.NewPCG(42, 99))
	for range 500 {
		var counts [BasicKindCount]int
		total := 13
		for total > 0 {
			k := rng.IntN(BasicKindCount)
			if counts[k] < 4 {
				counts[k]++
				total--
			}
		}
		gotTable := ShantenStandard(counts, 0, zero, -1)
		// Force bounded DP path by merging boundedSuitCost + boundedHonorCost directly.
		var dp [10]uint8
		for i := range dp {
			dp[i] = infCost
		}
		dp[0] = 0
		for su := range 3 {
			dp = mergeBlocks(dp, boundedSuitCost(counts, zero, su*9, 4), 4)
		}
		dp = mergeBlocks(dp, boundedHonorCost(counts, zero), 4)
		gotDP := int(dp[4+5]) - 1
		if gotTable != gotDP {
			t.Fatalf("table shanten %d != bounded DP %d for %v", gotTable, gotDP, counts)
		}
	}

	// 3. Locked-meld 4-copy cap: holding 1m×4 as angang + single 1m in hand cannot ask for a 5th 1m.
	var hand [BasicKindCount]int
	hand[Kind1m+1], hand[Kind1m+2] = 1, 1 // 2m 3m
	hand[Kind1p], hand[Kind1p+1], hand[Kind1p+2] = 1, 1, 1
	hand[Kind1s], hand[Kind1s+1], hand[Kind1s+2] = 1, 1, 1
	hand[KindEast] = 2
	var locked [BasicKindCount]int
	locked[Kind1m] = 4 // all four 1m are locked in an angang!
	// Waiting only on 4m (cannot draw 1m).
	melds := []Meld{{Type: "angang", Tiles: makeTiles(Kind1m, Kind1m, Kind1m, Kind1m)}}
	waits := WaitingKinds(hand, melds, FormOpts{VoidSuit: -1})
	if !slices.Equal(waits, []int{Kind1m + 3}) {
		t.Fatalf("waits with locked 1m×4 = %v, want [%d] (4m only)", waits, Kind1m+3)
	}
	if sh := ShantenStandard(hand, 1, locked, -1); sh != 0 {
		t.Fatalf("locked-cap tenpai shanten = %d, want 0", sh)
	}

	// 4. Seven pairs: Riichi forbids 4-of-a-kind as 2 pairs, Sichuan allows it.
	var fourPair [BasicKindCount]int
	fourPair[Kind1m] = 4
	fourPair[Kind1m+2] = 2
	fourPair[Kind1p] = 2
	fourPair[Kind1p+3] = 2
	fourPair[Kind1s] = 2
	fourPair[Kind1s+4] = 2
	if CanWin(fourPair, nil, FormOpts{AllowSevenPairs: true, AllowFourAsTwoPairs: false, VoidSuit: -1}) {
		t.Fatal("Riichi should reject 4-of-a-kind as two pairs")
	}
	if !CanWin(fourPair, nil, FormOpts{AllowSevenPairs: true, AllowFourAsTwoPairs: true, VoidSuit: -1}) {
		t.Fatal("Sichuan/MCR should accept 4-of-a-kind as two pairs (龙七对)")
	}
}

func TestRiichiYakuHighPointFuritenKuikaeAndAnkan(t *testing.T) {
	s := makeState(VariantRiichi, RuleConfig{MatchLength: LengthEast})
	r := riichiRules{}

	// 1. Pinfu + Tanyao + Iipeikou + Menzen Tsumo (高点法).
	s.DealerIdx = 1 // seat 0 is South (non-dealer)
	s.RoundWind = 0 // East round
	s.DoraCount = 1
	s.DeadWall[0] = Tile{ID: 200, Kind: KindNorth} // dora = East (not in hand)
	s.Hands[0] = makeTiles(
		Kind1m+1, Kind1m+2, Kind1m+3, // 234m
		Kind1m+1, Kind1m+2, Kind1m+3, // 234m (一杯口)
		Kind1p+2, Kind1p+3, Kind1p+4, // 345p
		Kind1s+4, Kind1s+5, Kind1s+6, // 567s (win on 7s -> ryanmen)
		Kind1p+6, Kind1p+6, // 77p pair
	)
	sc, ok := r.EvaluateWin(&s, winContext{Seat: 0, FromSeat: -1, Tile: s.Hands[0][11], Tsumo: true})
	if !ok {
		t.Fatal("expected valid Riichi tsumo")
	}
	if sc.TotalFan != 4 || sc.Fu != 20 {
		t.Fatalf("pinfu+tanyao+iipeikou+tsumo = %d han %d fu (%+v), want 4 han 20 fu", sc.TotalFan, sc.Fu, sc.Items)
	}

	// 2. Dora alone without yaku cannot win!
	s.DeadWall[0] = Tile{ID: 200, Kind: Kind1m} // dora = 2m
	s.Melds[0] = []Meld{{Type: "chi", Open: true, Tiles: makeTiles(Kind1m, Kind1m+1, Kind1m+2)}}
	s.Hands[0] = makeTiles(
		Kind1m+1, Kind1m+2, Kind1m+3,
		Kind1p, Kind1p+1, Kind1p+2,
		Kind1s+6, Kind1s+7, Kind1s+8,
		KindNorth, KindNorth,
	)
	if _, doraOnlyOK := r.EvaluateWin(&s, winContext{Seat: 0, FromSeat: 1, Tile: Tile{ID: 99, Kind: Kind1s + 8}, Tsumo: false}); doraOnlyOK {
		t.Fatal("dora-only hand with no yaku must be rejected")
	}

	// 3. Kokushi Musou (国士无双) yakuman.
	s.Melds[0] = nil
	s.Hands[0] = makeTiles(
		Kind1m, Kind9m, Kind1p, Kind9p, Kind1s, Kind9s,
		KindEast, KindSouth, KindWest, KindNorth, KindWhite, KindGreen, KindRed, KindRed,
	)
	sc, ok = r.EvaluateWin(&s, winContext{Seat: 0, FromSeat: -1, Tile: s.Hands[0][13], Tsumo: true})
	if !ok || sc.Yakuman != 1 || sc.BasePoint != 8000 {
		t.Fatalf("kokushi score = %+v (ok=%v), want 1x yakuman", sc, ok)
	}

	// 4. Furiten check: discarding a wait tile blocks ron (even if claimed) while allowing tsumo.
	s.Hands[0] = makeTiles(
		Kind1m+1, Kind1m+2, Kind1m+3,
		Kind1p+1, Kind1p+2, Kind1p+3,
		Kind1s+1, Kind1s+2, Kind1s+3,
		Kind1m+4, Kind1m+5, // waiting on 4m or 7m
		Kind1p+6, Kind1p+6,
	)
	s.Discards[0] = []Discard{{Tile: Tile{ID: 500, Kind: Kind1m + 3}, Claimed: true}} // discarded 4m earlier
	if !r.isFuriten(&s, 0) {
		t.Fatal("expected discard furiten even when discarded wait was claimed")
	}
	opts := r.AllowedClaims(&s, 0, 1, Tile{ID: 501, Kind: Kind1m + 6}, false) // 7m discarded
	if opts.CanRon {
		t.Fatal("furiten seat must not be allowed to ron on 7m")
	}

	// 5. Kuikae check: calling 4m with 56m forbids discarding 4m or 7m.
	forb := computeKuikae("chi", Kind1m+3, []int{Kind1m + 4, Kind1m + 5})
	if !slices.Contains(forb, Kind1m+3) || !slices.Contains(forb, Kind1m+6) {
		t.Fatalf("kuikae(4m with 56m) = %v, want 4m and 7m", forb)
	}

	// 6. Strict Riichi ankan: 11123m waiting on 14m cannot kan 1m because 1m participates in 123m.
	s.Riichi[0] = true
	s.JustDrew = true
	s.Hands[0] = makeTiles(
		Kind1m, Kind1m, Kind1m, Kind1m, Kind1m+1, Kind1m+2,
		Kind1p+3, Kind1p+4, Kind1p+5,
		Kind1s+3, Kind1s+4, Kind1s+5,
		KindEast, KindEast,
	)
	s.LastDrawnID = s.Hands[0][3].ID
	if groups := r.CanAnkan(&s, 0); len(groups) != 0 {
		t.Fatalf("riichi ankan changing wait/structure should be forbidden, got %v", groups)
	}
}

func TestSichuanSwapVoidBloodBattleAndTaxRefund(t *testing.T) {
	s := makeState(VariantSichuan, RuleConfig{MatchLength: LengthSingle})
	if s.Phase != PhaseSwapThree {
		t.Fatalf("initial Sichuan phase = %q, want swap_three", s.Phase)
	}
	if len(s.Wall)+4*13+1 != 108 {
		t.Fatalf("Sichuan deck size = %d, want 108", len(s.Wall)+4*13+1)
	}

	// All 4 seats submit 3 same-suit tiles.
	eng := New()
	var cur engine.GameState = s
	for i := range seatCount {
		st := cur.(state)
		hints := st.legalHintsFor(i)
		suit := hints.SwapSuits[0]
		var picked []int
		for _, tl := range st.Hands[i] {
			if SuitOf(tl.Kind) == suit {
				picked = append(picked, tl.ID)
				if len(picked) == 3 {
					break
				}
			}
		}
		raw, _ := json.Marshal(Action{Type: "swap_three", Tiles: picked})
		var err error
		cur, _, err = eng.Apply(cur, testSeats[i], raw)
		if err != nil {
			t.Fatalf("swap_three seat %d: %v", i, err)
		}
	}
	if cur.(state).Phase != PhaseChooseVoid {
		t.Fatalf("phase after swap_three = %q, want choose_void", cur.(state).Phase)
	}

	// All 4 seats choose void suit.
	for i := range seatCount {
		suit := i % 3
		raw, _ := json.Marshal(Action{Type: "choose_void", Suit: &suit})
		var err error
		cur, _, err = eng.Apply(cur, testSeats[i], raw)
		if err != nil {
			t.Fatalf("choose_void seat %d: %v", i, err)
		}
	}
	st := cur.(state)
	if st.Phase != PhasePlaying {
		t.Fatalf("phase after choose_void = %q, want playing", st.Phase)
	}

	// Verify Sichuan exhaustive draw: Cha Hua Zhu + Cha Da Jiao + Tax Refund conservation!
	st.Scores = [4]int{0, 0, 0, 0}
	st.HandStartScr = st.Scores
	st.VoidSuits = [4]int{SuitMan, SuitPin, SuitSou, SuitMan}
	// Seat 0: tenpai (clear of Man, waiting on 1p/4p).
	st.Hands[0] = makeTiles(
		Kind1p+1, Kind1p+2,
		Kind1p+4, Kind1p+5, Kind1p+6,
		Kind1s, Kind1s+1, Kind1s+2,
		Kind1s+3, Kind1s+4, Kind1s+5,
		Kind1s+7, Kind1s+7,
	)
	// Seat 1: noten (clear of Pin), received an angang charge earlier -> must refund tax!
	st.Hands[1] = makeTiles(
		Kind1m, Kind1m+3, Kind1m+6, Kind1m+8,
		Kind1s, Kind1s+2, Kind1s+4, Kind1s+6, Kind1s+8,
		Kind1m+1, Kind1m+5, Kind1s+1, Kind1s+7,
	)
	// Seat 2: flower pig (still holds a Sou tile despite VoidSuit=Sou).
	st.Hands[2] = makeTiles(
		Kind1s, // void tile!
		Kind1m, Kind1m+1, Kind1m+2, Kind1m+3, Kind1m+4, Kind1m+5,
		Kind1p, Kind1p+1, Kind1p+2, Kind1p+3, Kind1p+4, Kind1p+5,
	)
	// Seat 3: already won earlier in Blood Battle.
	st.WonSeats[3] = true
	st.Hands[3] = nil

	// Record an angang paid to seat 1 from seats 0 & 2.
	sichuanRules{}.OnKanSettled(&st, 1, "angang", -1, "k1")
	sichuanRules{}.OnExhaustiveDraw(&st)

	if TotalPoints(st.Scores, st.Pot) != 0 {
		t.Fatalf("Sichuan score conservation violated: scores=%v total=%d", st.Scores, TotalPoints(st.Scores, st.Pot))
	}
	if !st.KanCharges[0].Refunded {
		t.Fatal("non-tenpai seat 1 must refund kan tax on exhaustive draw")
	}
	if !slices.Contains(st.LastResult.FlowerPigSeats, "s2") {
		t.Fatalf("expected s2 in FlowerPigSeats, got %v", st.LastResult.FlowerPigSeats)
	}
	if !slices.Contains(st.LastResult.TenpaiSeats, "s0") {
		t.Fatalf("expected s0 in TenpaiSeats, got %v", st.LastResult.TenpaiSeats)
	}
}

func TestMCR81FanPrinciplesAndFlowerThreshold(t *testing.T) {
	s := makeState(VariantMCR, RuleConfig{MatchLength: LengthEast})
	r := mcrRules{}
	s.DealerIdx = 0
	s.RoundWind = 0

	// 1. Chicken Hand (无番和 = 8 fan): open hand, Ron, all 3 suits + honor pair (non-dragon/wind? wind pair!),
	//    no pure/mixed double chow, no short straight, no terminal pung, ryanmen wait, non-tsumo.
	s.Melds[1] = []Meld{
		{Type: "chi", Open: true, Tiles: makeTiles(Kind1m+1, Kind1m+2, Kind1m+3)}, // 234m
		{Type: "chi", Open: true, Tiles: makeTiles(Kind1p+2, Kind1p+3, Kind1p+4)}, // 345p
		{Type: "pon", Open: true, Tiles: makeTiles(Kind1s+4, Kind1s+4, Kind1s+4)}, // 555s
	}
	s.Hands[1] = makeTiles(
		Kind1s+5, Kind1s+6, // 67s + ron 8s -> 678s (ryanmen!)
		KindNorth, KindNorth, // honor pair so NoHonors & AllChows don't trigger, no AllTypes (missing dragon)
	)
	sc, ok := r.EvaluateWin(&s, winContext{Seat: 1, FromSeat: 0, Tile: Tile{ID: 99, Kind: Kind1s + 7}, Tsumo: false})
	if !ok || sc.BaseFan != 8 || len(sc.Items) != 1 || sc.Items[0].Name != "无番和" {
		t.Fatalf("Chicken Hand = %+v (ok=%v), want 无番和 8 fan", sc, ok)
	}

	// 2. Flower tiles do NOT count toward the 8-fan minimum threshold!
	//    123m 456m 345p 678p 22p (Ron 8p): 门前清(2) + 平和(2) + 缺一门(1) + 连六×2(2) = 7 non-flower fan < 8!
	//    Even with 6 flower tiles, it must still be rejected.
	s.Melds[0] = nil
	s.Flowers[0] = makeTiles(KindFlowerBase, KindFlowerBase+1, KindFlowerBase+2, KindFlowerBase+3, KindFlowerBase+4, KindFlowerBase+5)
	s.Hands[0] = makeTiles(
		Kind1m, Kind1m+1, Kind1m+2, // 123m (breaks All Simples)
		Kind1m+3, Kind1m+4, Kind1m+5, // 456m
		Kind1p+2, Kind1p+3, Kind1p+4, // 345p
		Kind1p+5, Kind1p+6, // 67p + ron 8p (ryanmen)
		Kind1p+1, Kind1p+1, // 22p
	)
	if sc2, ok2 := r.EvaluateWin(&s, winContext{Seat: 0, FromSeat: 1, Tile: Tile{ID: 99, Kind: Kind1p + 7}, Tsumo: false}); ok2 {
		t.Fatalf("hand with <8 non-flower fan must fail even with 6 flowers, got %+v", sc2)
	}

	// 3. Once-Per-Combine (套算一次): 234m + 234m + 234p + 555s + 88s (open) ->
	//    一般高(1) + 喜相逢(1) = 2 (NOT 2x 喜相逢!).
	s.Flowers[0] = nil
	s.Melds[0] = []Meld{
		{Type: "chi", Open: true, Tiles: makeTiles(Kind1m+1, Kind1m+2, Kind1m+3)},
		{Type: "chi", Open: true, Tiles: makeTiles(Kind1m+1, Kind1m+2, Kind1m+3)},
		{Type: "chi", Open: true, Tiles: makeTiles(Kind1p+1, Kind1p+2, Kind1p+3)},
	}
	s.Hands[0] = makeTiles(Kind1s+4, Kind1s+4, Kind1s+4, Kind1s+7, Kind1s+7)
	decomps := DecomposeAll(CountTiles(s.Hands[0]), s.Melds[0], Kind1s+7, false, r.FormOpts(&s, 0))
	if len(decomps) == 0 {
		t.Fatal("expected valid decomposition")
	}
	full := CountTiles(s.Hands[0])
	for _, m := range s.Melds[0] {
		for _, tl := range m.Tiles {
			full[tl.Kind]++
		}
	}
	chowHits := make(map[mcrFanID]int)
	evalMCRChowCombos(decomps[0], []int{0, 1, 2}, chowHits)
	if chowHits[fanPureDoubleChow] != 1 || chowHits[fanMixedDoubleChow] != 1 {
		t.Fatalf("Once-Per-Combine chowHits = %v, want PureDoubleChow=1 and MixedDoubleChow=1", chowHits)
	}

	// 4. Pure Flush (清一色 24) + Flowers (+2) -> BaseFan >= 24, TotalFan = BaseFan + 2.
	s.Melds[0] = nil
	s.Flowers[0] = makeTiles(KindFlowerBase, KindFlowerBase+1)
	s.Hands[0] = makeTiles(
		Kind1m, Kind1m+1, Kind1m+2,
		Kind1m+3, Kind1m+4, Kind1m+5,
		Kind1m+6, Kind1m+7, Kind1m+8,
		Kind1m+2, Kind1m+2, Kind1m+2,
		Kind1m+4, Kind1m+4,
	)
	sc3, ok3 := r.EvaluateWin(&s, winContext{Seat: 0, FromSeat: -1, Tile: s.Hands[0][13], Tsumo: true})
	if !ok3 || sc3.BaseFan < 24 || sc3.TotalFan != sc3.BaseFan+2 {
		t.Fatalf("Pure Flush + 2 flowers = %+v (ok=%v)", sc3, ok3)
	}
}

func TestAllThreeVariantsDeterministicReplayAndConservation(t *testing.T) {
	eng := New()
	for _, variant := range []string{VariantRiichi, VariantSichuan, VariantMCR} {
		t.Run(variant, func(t *testing.T) {
			cfg, _ := json.Marshal(RuleConfig{Variant: variant, MatchLength: LengthSingle})
			cur, err := eng.Init(cfg, testSeats, []byte("e2e-"+variant))
			if err != nil {
				t.Fatal(err)
			}
			initTotal := TotalPoints(cur.(state).Scores, cur.(state).Pot)

			// Snapshot roundtrip check.
			snap, err := eng.MarshalState(cur)
			if err != nil {
				t.Fatal(err)
			}
			restored, err := eng.UnmarshalState(snap)
			if err != nil {
				t.Fatal(err)
			}

			for step := range 400 {
				active := cur.ActivePlayers()
				if len(active) == 0 {
					res := eng.CheckResult(cur)
					if !res.Finished || len(res.Winners) == 0 {
						t.Fatalf("ended without winners: %+v", res)
					}
					if got := TotalPoints(cur.(state).Scores, cur.(state).Pot); got != initTotal {
						t.Fatalf("point conservation failed: got %d want %d", got, initTotal)
					}
					return
				}
				seat := active[0]
				legalRaw, err := eng.LegalActions(cur, seat)
				if err != nil {
					t.Fatal(err)
				}
				var hints ActionHints
				if err = json.Unmarshal(legalRaw, &hints); err != nil {
					t.Fatal(err)
				}
				act := pickSimpleAction(cur.(state), seat, hints)
				actRaw, _ := json.Marshal(act)
				cur, _, err = eng.Apply(cur, seat, actRaw)
				if err != nil {
					t.Fatalf("step %d (%s %s): %v", step, seat, actRaw, err)
				}
				restored, _, err = eng.Apply(restored, seat, actRaw)
				if err != nil {
					t.Fatalf("restored step %d: %v", step, err)
				}
				if got := TotalPoints(cur.(state).Scores, cur.(state).Pot); got != initTotal {
					t.Fatalf("step %d conservation failed: got %d want %d", step, got, initTotal)
				}
			}
			t.Fatalf("%s did not finish within 400 actions", variant)
		})
	}
}

func pickSimpleAction(s state, seat engine.SeatID, h ActionHints) Action {
	idx := s.seatIndex(seat)
	switch h.Phase {
	case PhaseSwapThree:
		su := h.SwapSuits[0]
		var ids []int
		for _, tl := range s.Hands[idx] {
			if SuitOf(tl.Kind) == su {
				ids = append(ids, tl.ID)
				if len(ids) == 3 {
					break
				}
			}
		}
		return Action{Type: "swap_three", Tiles: ids}
	case PhaseChooseVoid:
		su := h.VoidSuits[0]
		return Action{Type: "choose_void", Suit: &su}
	case PhasePlaying:
		if h.CanTsumo {
			return Action{Type: "tsumo"}
		}
		id := h.CanDiscardIDs[0]
		return Action{Type: "discard", Tile: &id}
	case PhaseClaim:
		if h.CanRon {
			return Action{Type: "ron"}
		}
		return Action{Type: "pass"}
	default:
		return Action{Type: "next_hand"}
	}
}
