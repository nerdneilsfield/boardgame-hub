package duel

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
)

func initial(t *testing.T, r engine.GameEngine) Position {
	t.Helper()
	g, err := r.Init(nil, []engine.SeatID{"a", "b"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return g.(Position)
}

func TestReversiOpening(t *testing.T) {
	r := NewReversi()
	p := initial(t, r)
	if !slices.Equal(p.Moves(), []Move{{-1, 19}, {-1, 26}, {-1, 37}, {-1, 44}}) {
		t.Fatal(p.Moves())
	}
	for _, a := range []string{`{}`, `{"to":null}`, `{"to":27}`, `{"to":64}`, `{"to":0}`, `{"to":-1}`} {
		if r.Validate(p, "a", json.RawMessage(a)) == nil {
			t.Fatal(a)
		}
	}
	next, _, err := r.Apply(p, "a", json.RawMessage(`{"to":19}`))
	if err != nil {
		t.Fatal(err)
	}
	q := next.(Position)
	if q.Board[27] != 1 || p.Board[27] != -1 || q.Side != -1 || !slices.Equal(q.Last.Flips, []int{27}) {
		t.Fatal(q)
	}
}

func TestReversiEightRays(t *testing.T) {
	p := Position{Kind: Reversi, Side: 1}
	for _, d := range []int{-9, -8, -7, -1, 1, 7, 8, 9} {
		p.Board[27+d] = -1
		p.Board[27+2*d] = 1
	}
	q := p.Play(Move{-1, 27})
	if len(q.Last.Flips) != 8 || q.End != "disc_count" || q.Winner != 1 {
		t.Fatal(q)
	}
	p = Position{Kind: Reversi, Side: 1}
	p.Board[7] = -1
	p.Board[6] = 1
	if len(p.Moves()) != 0 {
		t.Fatal("ray wrapped across row")
	}
}

func TestPassAndDraw(t *testing.T) {
	p := Position{Kind: Reversi, Side: 1}
	for i := range p.Board {
		p.Board[i] = 1
	}
	p.Board[0], p.Board[1], p.Board[62], p.Board[63] = 0, -1, -1, 0
	q := p.Play(Move{-1, 0})
	if !q.Last.Passed || q.Side != 1 || q.End != "" {
		t.Fatal(q)
	}
	for i := range 32 {
		p.Board[i] = -1
	}
	p.Board[63] = 0
	p.Board[62] = -1
	q = p.Play(Move{-1, 63})
	if q.Winner != 0 || q.End != "disc_count" || len(q.ActivePlayers()) != 0 {
		t.Fatal(q)
	}
}

func TestJungleMoves(t *testing.T) {
	cases := []struct {
		name                   string
		from, to, rank, target int
		ok                     bool
	}{
		{"mouse eats elephant", 28, 21, 1, -8, true},
		{"elephant cannot eat mouse", 28, 21, 8, -1, false},
		{"equal", 28, 21, 4, -4, true},
		{"bigger victim", 28, 21, 4, -5, false},
		{"defend trap", 51, 52, 2, -8, true},
		{"own den", 52, 59, 1, 0, false},
		{"enemy den", 10, 3, 1, 0, true},
		{"swim", 21, 22, 1, 0, true},
		{"no swimming cat", 21, 22, 2, 0, false},
		{"water to land", 22, 21, 1, -8, false},
		{"land to water", 21, 22, 1, -1, false},
		{"water capture", 22, 23, 1, -1, true},
		{"tiger jump", 21, 24, 6, -2, true},
		{"lion jump", 15, 43, 7, 0, true},
		{"no wrap", 20, 21, 1, 0, false},
		{"friendly", 28, 21, 6, 1, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := Position{Kind: Jungle, Side: 1}
			p.Board[tc.from] = tc.rank
			p.Board[tc.to] = tc.target
			if slices.Contains(p.Moves(), Move{tc.from, tc.to}) != tc.ok {
				t.Fatal(p.Moves())
			}
		})
	}
	for _, mouse := range []int{-1, 1} {
		p := Position{Kind: Jungle, Side: 1}
		p.Board[21], p.Board[23] = 6, mouse
		if slices.Contains(p.Moves(), Move{21, 24}) {
			t.Fatal("jumped a rat")
		}
	}
}

func TestJungleEnd(t *testing.T) {
	p := Position{Kind: Jungle, Side: 1, Quiet: 99}
	p.Board[10], p.Board[6] = 2, -7
	if q := p.Play(Move{10, 3}); q.End != "den_taken" || q.Winner != 1 {
		t.Fatal(q)
	}
	if q := p.Play(Move{10, 11}); q.End != "quiet_draw" || q.Winner != 0 {
		t.Fatal(q)
	}
	p.Board[6], p.Board[11] = 0, -1
	if q := p.Play(Move{10, 11}); q.End != "no_moves" || q.Last.Captured != -1 || q.Quiet != 0 {
		t.Fatal(q)
	}
}

func TestReplayAndRestore(t *testing.T) {
	for _, r := range []engine.GameEngine{NewReversi(), NewJungle()} {
		p := initial(t, r)
		start := p
		var history []json.RawMessage
		for r.CheckResult(p) == nil {
			if len(history) > 1600 {
				t.Fatal("unbounded game")
			}
			moves := p.Moves()
			seat := p.ActivePlayers()[0]
			raw, _ := json.Marshal(moves[p.Ply%len(moves)])
			if r.Validate(p, p.seat(-p.Side), raw) == nil {
				t.Fatal("accepted wrong player")
			}
			history = append(history, raw)
			next, _, err := r.Apply(p, seat, raw)
			if err != nil {
				t.Fatal(err)
			}
			snapshot, _ := r.MarshalState(next)
			restored, err := r.UnmarshalState(snapshot)
			if err != nil {
				t.Fatal(err)
			}
			p = restored.(Position)
		}
		for _, raw := range history {
			next, _, err := r.Apply(start, start.ActivePlayers()[0], raw)
			if err != nil {
				t.Fatal(err)
			}
			start = next.(Position)
		}
		want, _ := r.Project(p, "")
		got, _ := r.Project(start, "a")
		if !bytes.Equal(want, got) {
			t.Fatal("replay diverged")
		}
	}
}
