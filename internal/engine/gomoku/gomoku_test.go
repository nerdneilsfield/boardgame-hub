package gomoku

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
)

func play(t *testing.T, moves []int) engine.GameState {
	t.Helper()
	r := New()
	g, err := r.Init(nil, []engine.SeatID{"b", "w"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i, p := range moves {
		if r.CheckResult(g) != nil {
			t.Fatalf("premature finish at %d", i)
		}
		seat := []engine.SeatID{"b", "w"}[i%2]
		raw, _ := json.Marshal(map[string]int{"point": p})
		before, _ := r.MarshalState(g)
		next, _, applyErr := r.Apply(g, seat, raw)
		if applyErr != nil {
			t.Fatalf("move %d: %v", i, applyErr)
		}
		after, _ := r.MarshalState(g)
		if !bytes.Equal(before, after) {
			t.Fatal("mutated input")
		}
		g = next
	}
	snapshot, _ := r.MarshalState(g)
	restored, err := r.UnmarshalState(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	again, _ := r.Project(restored, "")
	if !bytes.Equal(snapshot, again) {
		t.Fatal("snapshot round trip")
	}
	return restored
}

func TestLines(t *testing.T) {
	for _, moves := range [][]int{{0, 90, 1, 91, 2, 92, 3, 93, 4}, {0, 90, 15, 91, 30, 92, 45, 93, 60}, {0, 90, 16, 91, 32, 92, 48, 93, 64}, {14, 90, 28, 91, 42, 92, 56, 93, 70}, {0, 90, 1, 92, 2, 94, 4, 96, 5, 98, 3}, {90, 0, 92, 1, 94, 2, 96, 3, 98, 4}} {
		g := play(t, moves)
		r := New()
		result := r.CheckResult(g)
		if result == nil || result.Winners[0] != []engine.SeatID{"w", "b"}[len(moves)%2] || len(g.ActivePlayers()) != 0 {
			t.Fatalf("bad result %v", result)
		}
		if r.Validate(g, "w", json.RawMessage(`{"point":224}`)) == nil {
			t.Fatal("move after win")
		}
	}
}

func TestBoundaries(t *testing.T) {
	g := play(t, []int{12, 90, 13, 91, 14, 92, 15, 93, 16})
	r := New()
	if r.CheckResult(g) != nil {
		t.Fatal("wrapped across rows")
	}
	for _, raw := range []string{`{}`, `{"point":null}`, `{"point":12}`, `{"point":-1}`, `{"point":225}`, `{"point":1.5}`} {
		if r.Validate(g, "w", json.RawMessage(raw)) == nil {
			t.Fatal(raw)
		}
	}
	if r.Validate(g, "b", json.RawMessage(`{"point":0}`)) == nil {
		t.Fatal("wrong turn")
	}
	if _, err := r.UnmarshalState(json.RawMessage(`{"seats":["b","w"],"moves":[0,0]}`)); err == nil {
		t.Fatal("duplicate point")
	}
}

func TestFullBoard(t *testing.T) {
	var groups [2][]int
	for p := 0; p < Points; p++ {
		i := (p%Size/2 + p/Size) % 2
		groups[i] = append(groups[i], p)
	}
	var moves []int
	for i := range Points {
		moves = append(moves, groups[i%2][i/2])
	}
	g := play(t, moves)
	if res := New().CheckResult(g); res == nil || res.Reason != "board_full" || len(res.Winners) != 0 {
		t.Fatal(res)
	}
}
