package mahjong_ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/nerdneilsfield/boardgame-hub/internal/bot"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine/mahjong"
)

var seats = []engine.SeatID{"s0", "s1", "s2", "s3"}

func TestAllThreeVariantsFullBotSelfPlayAndLatency(t *testing.T) {
	eng := mahjong.New()
	ai := New()
	// Exclude cold table construction from the decision measurements.
	var empty [mahjong.BasicKindCount]int
	mahjong.Shanten(empty, 0, empty, mahjong.ShantenOpts{VoidSuit: -1})
	// Guard against pathological slowdowns while tolerating shared 2-vCPU CI contention & GC pauses.
	budgets := [5]time.Duration{25 * time.Millisecond, 40 * time.Millisecond, 80 * time.Millisecond, 150 * time.Millisecond, 300 * time.Millisecond}

	for _, variant := range []string{mahjong.VariantRiichi, mahjong.VariantSichuan, mahjong.VariantMCR} {
		t.Run(variant, func(t *testing.T) {
			cfg, _ := json.Marshal(mahjong.RuleConfig{Variant: variant, MatchLength: mahjong.LengthEast})
			cur, err := eng.Init(cfg, seats, []byte("selfplay-"+variant))
			if err != nil {
				t.Fatal(err)
			}
			var timings [5][]time.Duration
			steps := 0
			for steps < 1800 {
				active := cur.ActivePlayers()
				if len(active) == 0 {
					res := eng.CheckResult(cur)
					if !res.Finished || len(res.Winners) == 0 {
						t.Fatalf("match ended without winners: %+v", res)
					}
					t.Logf("%s full match finished in %d steps, winners=%v", variant, steps, res.Winners)
					for i, times := range timings {
						slices.Sort(times)
						p95 := times[(len(times)*95-1)/100]
						t.Logf("L%d n=%d p50=%v p95=%v max=%v", i+1, len(times), times[len(times)/2], p95, times[len(times)-1])
						if p95 > budgets[i] {
							t.Errorf("L%d p95=%s exceeds %s", i+1, p95, budgets[i])
						}
					}
					return
				}
				seat := active[0]
				view, err := eng.Project(cur, seat)
				if err != nil {
					t.Fatal(err)
				}
				legal, err := eng.LegalActions(cur, seat)
				if err != nil {
					t.Fatal(err)
				}
				// Mix all 5 difficulty tiers across the 4 seats.
				level := (steps % 5) + 1
				start := time.Now()
				act, err := ai.Decide(context.Background(), bot.DecideRequest{
					GameID: "mahjong", SeatID: seat, View: view, LegalActions: legal, Level: level,
				})
				timings[level-1] = append(timings[level-1], time.Since(start))
				if err != nil {
					t.Fatalf("step %d level %d decide failed: %v", steps, level, err)
				}
				cur, _, err = eng.Apply(cur, seat, act)
				if err != nil {
					t.Fatalf("step %d (%s %s) illegal: %v", steps, seat, act, err)
				}
				steps++
			}
			t.Fatalf("%s did not finish within 1800 actions", variant)
		})
	}
}

func TestAnalyzeMultiPVAndPublicViewDeterminism(t *testing.T) {
	eng := mahjong.New()
	ai := New()
	cfg, _ := json.Marshal(mahjong.RuleConfig{Variant: mahjong.VariantRiichi, MatchLength: mahjong.LengthSingle})
	cur, err := eng.Init(cfg, seats, []byte("analyze-determinism"))
	if err != nil {
		t.Fatal(err)
	}
	seat := cur.ActivePlayers()[0]
	view, _ := eng.Project(cur, seat)
	legal, _ := eng.LegalActions(cur, seat)
	req := bot.DecideRequest{GameID: "mahjong", SeatID: seat, View: view, LegalActions: legal, Level: 5}

	res1, err := ai.Analyze(context.Background(), req, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(res1.Lines) != 3 {
		t.Fatalf("Analyze lines = %d, want 3", len(res1.Lines))
	}
	for i, line := range res1.Lines {
		if line.Label == "" || line.Reason == "" {
			t.Fatalf("line %d missing label/reason: %+v", i, line)
		}
		if valErr := eng.Validate(cur, seat, line.Action); valErr != nil {
			t.Fatalf("line %d illegal action %s: %v", i, line.Action, valErr)
		}
	}
	// Identical public request must yield byte-identical decision & hint lines (privacy & determinism).
	res2, err := ai.Analyze(context.Background(), req, 3)
	if err != nil {
		t.Fatal(err)
	}
	b1, _ := json.Marshal(res1)
	b2, _ := json.Marshal(res2)
	if string(b1) != string(b2) {
		t.Fatalf("non-deterministic Analyze output:\n%s\nvs\n%s", b1, b2)
	}
}

func TestDecideAndAnalyzeIgnoreSwappedHiddenTiles(t *testing.T) {
	eng := mahjong.New()
	ai := New()
	for _, variant := range []string{mahjong.VariantRiichi, mahjong.VariantSichuan, mahjong.VariantMCR} {
		t.Run(variant, func(t *testing.T) {
			swap := false
			cfg, _ := json.Marshal(mahjong.RuleConfig{Variant: variant, MatchLength: mahjong.LengthSingle, SwapThree: &swap})
			cur, err := eng.Init(cfg, seats, []byte("private-"+variant))
			if err != nil {
				t.Fatal(err)
			}
			if variant == mahjong.VariantSichuan {
				for _, seat := range seats {
					cur, _, err = eng.Apply(cur, seat, json.RawMessage(`{"type":"choose_void","suit":0}`))
					if err != nil {
						t.Fatal(err)
					}
				}
			}
			raw, err := eng.MarshalState(cur)
			if err != nil {
				t.Fatal(err)
			}
			var snapshot map[string]json.RawMessage
			if err = json.Unmarshal(raw, &snapshot); err != nil {
				t.Fatal(err)
			}
			var hands [4][]mahjong.Tile
			if err = json.Unmarshal(snapshot["hands"], &hands); err != nil {
				t.Fatal(err)
			}
			i := slices.IndexFunc(hands[2], func(tile mahjong.Tile) bool { return tile.Kind != hands[1][0].Kind })
			if i < 0 {
				t.Fatal("failed to select distinct hidden tiles")
			}
			hands[1][0], hands[2][i] = hands[2][i], hands[1][0]
			mahjong.SortTiles(hands[1])
			mahjong.SortTiles(hands[2])
			snapshot["hands"], _ = json.Marshal(hands)
			swappedRaw, _ := json.Marshal(snapshot)
			swapped, err := eng.UnmarshalState(swappedRaw)
			if err != nil {
				t.Fatal(err)
			}
			request := func(current engine.GameState) bot.DecideRequest {
				view, projErr := eng.Project(current, seats[0])
				if projErr != nil {
					t.Fatal(projErr)
				}
				legal, legErr := eng.LegalActions(current, seats[0])
				if legErr != nil {
					t.Fatal(legErr)
				}
				return bot.DecideRequest{GameID: "mahjong", SeatID: seats[0], View: view, LegalActions: legal}
			}
			a, b := request(cur), request(swapped)
			if !bytes.Equal(a.View, b.View) || !bytes.Equal(a.LegalActions, b.LegalActions) {
				t.Fatal("public projection changed after swapping two opponents' hidden tiles")
			}
			for level := 1; level <= 5; level++ {
				a.Level, b.Level = level, level
				left, leftErr := ai.Decide(context.Background(), a)
				if leftErr != nil {
					t.Fatal(leftErr)
				}
				right, rightErr := ai.Decide(context.Background(), b)
				if rightErr != nil || !bytes.Equal(left, right) {
					t.Fatalf("L%d: decision changed after hidden swap: %s vs %s (%v)", level, left, right, rightErr)
				}
			}
			left, err := ai.Analyze(context.Background(), a, 3)
			if err != nil {
				t.Fatal(err)
			}
			right, err := ai.Analyze(context.Background(), b, 3)
			if err != nil {
				t.Fatal(err)
			}
			l, _ := json.Marshal(left)
			r, _ := json.Marshal(right)
			if !bytes.Equal(l, r) {
				t.Fatal("MultiPV changed after hidden swap")
			}
		})
	}
}

func TestDifficultyCalibrationAcrossVariants(t *testing.T) {
	eng := mahjong.New()
	ai := New()
	const deals = 12
	for _, variant := range []string{mahjong.VariantRiichi, mahjong.VariantSichuan, mahjong.VariantMCR} {
		t.Run(variant, func(t *testing.T) {
			cfg, _ := json.Marshal(mahjong.RuleConfig{Variant: variant, MatchLength: mahjong.LengthSingle})
			for level := 1; level <= 5; level++ {
				net, wins, dealIns := 0, 0, 0
				for i := range deals {
					cur, err := eng.Init(cfg, seats, []byte(fmt.Sprintf("calib-%d", i)))
					if err != nil {
						t.Fatal(err)
					}
					focal := seats[i%len(seats)]
					for step := 0; len(cur.ActivePlayers()) > 0; step++ {
						if step == 500 {
							t.Fatalf("L%d deal %d did not finish", level, i)
						}
						seat := cur.ActivePlayers()[0]
						view, _ := eng.Project(cur, seat)
						legal, _ := eng.LegalActions(cur, seat)
						lv := 1
						if seat == focal {
							lv = level
						}
						action, err := ai.Decide(context.Background(), bot.DecideRequest{
							GameID: "mahjong", SeatID: seat, View: view, LegalActions: legal, Level: lv,
						})
						if err != nil {
							t.Fatal(err)
						}
						cur, _, err = eng.Apply(cur, seat, action)
						if err != nil {
							t.Fatalf("L%d deal %d, step %d: %v", level, i, step, err)
						}
					}
					var view mahjong.PlayerView
					raw, _ := eng.Project(cur, focal)
					if err := json.Unmarshal(raw, &view); err != nil {
						t.Fatal(err)
					}
					if view.LastResult == nil || !eng.CheckResult(cur).Finished {
						t.Fatal("completed hand has no settlement")
					}
					net += view.LastResult.ScoreDeltas[focal]
					for _, win := range view.LastResult.Wins {
						if win.Seat == focal {
							wins++
						}
						if !win.Tsumo && win.FromSeat == focal {
							dealIns++
						}
					}
				}
				t.Logf("L%d vs 3×L1, %d paired deals: Δ%+d, wins=%d, deal-ins=%d", level, deals, net, wins, dealIns)
			}
		})
	}
}
