package bot

import (
	"context"
	"testing"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine/duel"
)

func TestDuelLevels(t *testing.T) {
	for _, r := range []engine.GameEngine{duel.NewJungle(), duel.NewReversi()} {
		g, err := r.Init(nil, []engine.SeatID{"a", "b"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 10; i++ {
			seat := g.ActivePlayers()[0]
			view, _ := r.Project(g, seat)
			req := DecideRequest{GameID: r.ID(), SeatID: seat, View: view, Level: 1 + i/2, TimeLeftMs: 1000}
			b := Duel{}
			analysis, err := b.Analyze(t.Context(), req, 3)
			if err != nil || analysis.Depth < 1 || len(analysis.Lines) == 0 {
				t.Fatal(analysis, err)
			}
			for _, line := range analysis.Lines {
				if r.Validate(g, seat, line.Action) != nil || line.Reason == "" {
					t.Fatal(line)
				}
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if _, err = b.Decide(ctx, req); err == nil {
				t.Fatal("ignored cancellation")
			}
			move, err := b.Decide(t.Context(), req)
			if err != nil {
				t.Fatal(err)
			}
			g, _, err = r.Apply(g, seat, move)
			if err != nil {
				t.Fatal(err)
			}
		}
	}
}
