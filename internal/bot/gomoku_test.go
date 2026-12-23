package bot

import (
	"encoding/json"
	"testing"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine/gomoku"
)

func TestGomokuTactics(t *testing.T) {
	for _, tc := range []struct {
		moves []int
		want  int
	}{{nil, 112}, {[]int{0, 90, 1, 91, 2, 92, 3}, 4}, {[]int{0, 90, 1, 91, 2, 92, 3, 93}, 4}} {
		view, _ := json.Marshal(gomoku.View{Moves: tc.moves})
		for level := 1; level <= 5; level++ {
			raw, err := (Gomoku{}).Decide(t.Context(), DecideRequest{View: view, Level: level})
			var move struct{ Point int }
			if err != nil || json.Unmarshal(raw, &move) != nil || move.Point != tc.want {
				t.Fatalf("level %d: %s %v", level, raw, err)
			}
		}
	}
}

func TestGomokuSelfPlay(t *testing.T) {
	r := gomoku.New()
	g, err := r.Init(nil, []engine.SeatID{"b", "w"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < gomoku.Points; i++ {
		seat := g.ActivePlayers()[0]
		view, _ := r.Project(g, seat)
		raw, err := (Gomoku{}).Decide(t.Context(), DecideRequest{View: view, Level: 5})
		if err != nil {
			t.Fatal(err)
		}
		g, _, err = r.Apply(g, seat, raw)
		if err != nil {
			t.Fatal(err)
		}
		if r.CheckResult(g) != nil {
			return
		}
	}
	t.Fatal("no result")
}
