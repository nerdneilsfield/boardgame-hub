package chess

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
)

func TestChessRules(t *testing.T) {
	cases := []struct {
		name, line, reason string
		winner             engine.SeatID
		board              string
	}{
		{"fools mate", "f2f3 e7e5 g2g4 d8h4", "checkmate", "s1", ""},
		{"threefold", "g1f3 g8f6 f3g1 f6g8 g1f3 g8f6 f3g1 f6g8", "threefold_repetition", "", ""},
		{"threefold after a double pawn move", "e2e4 g8f6 g1f3 f6g8 f3g1 g8f6 g1f3 f6g8 f3g1", "threefold_repetition", "", ""},
		{"castling", "e2e4 e7e5 g1f3 b8c6 f1c4 g8f6 e1g1", "", "", "/RNBQ1RK1 b"},
		{"en passant", "e2e4 a7a6 e4e5 d7d5 e5d6", "", "", "rnbqkbnr/1pp1pppp/p2P4/8"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rules := New()
			state, err := rules.Init(nil, []engine.SeatID{"s0", "s1"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, move := range strings.Fields(tc.line) {
				seat := state.ActivePlayers()[0]
				legal, legalErr := rules.LegalActions(state, seat)
				var moves []string
				if legalErr != nil || json.Unmarshal(legal, &moves) != nil || !slices.Contains(moves, move) {
					t.Fatalf("move %s missing in %s (%v)", move, legal, legalErr)
				}
				before, marshalErr := rules.MarshalState(state)
				if marshalErr != nil {
					t.Fatal(marshalErr)
				}
				action, _ := json.Marshal(map[string]string{"uci": move})
				next, _, applyErr := rules.Apply(state, seat, action)
				if applyErr != nil {
					t.Fatalf("%s: %v", move, applyErr)
				}
				after, marshalErr := rules.MarshalState(state)
				if marshalErr != nil || string(before) != string(after) {
					t.Fatalf("Apply mutated old state: %s -> %s (%v)", before, after, marshalErr)
				}
				state = next
			}
			data, err := rules.MarshalState(state)
			if err != nil {
				t.Fatal(err)
			}
			restored, err := rules.UnmarshalState(data)
			if err != nil {
				t.Fatal(err)
			}
			want, err := rules.Project(state, "")
			if err != nil {
				t.Fatal(err)
			}
			got, err := rules.Project(restored, "")
			if err != nil || string(got) != string(want) {
				t.Fatalf("restored view %s, want %s (%v)", got, want, err)
			}
			var position struct{ FEN string }
			if err = json.Unmarshal(got, &position); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(position.FEN, tc.board) {
				t.Fatalf("unexpected FEN: %s", position.FEN)
			}
			result := rules.CheckResult(restored)
			if result.Reason != tc.reason || result.Finished != (tc.reason != "") {
				t.Fatalf("result %+v, want %q", result, tc.reason)
			}
			expectedWinners := []engine.SeatID{}
			if tc.winner != "" {
				expectedWinners = append(expectedWinners, tc.winner)
			}
			if !slices.Equal(result.Winners, expectedWinners) {
				t.Fatalf("winners %v, want %v", result.Winners, expectedWinners)
			}
			if result.Finished && len(restored.ActivePlayers()) != 0 {
				t.Fatal("finished game has active players")
			}
		})
	}
}
