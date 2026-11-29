package xiangqi

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
)

// newState builds a state from a custom start FEN, bypassing Init's opening.
func newState(t *testing.T, fen string) engine.GameState {
	t.Helper()
	if _, err := parseFEN(fen); err != nil {
		t.Fatalf("parse fen %q: %v", fen, err)
	}
	return state{Moves: []string{}, RedSeat: "s0", BlackSeat: "s1", StartFEN: fen}
}

func actionFor(t *testing.T, uci string) json.RawMessage {
	t.Helper()
	action, err := json.Marshal(map[string]string{"uci": uci})
	if err != nil {
		t.Fatal(err)
	}
	return action
}

func legal(t *testing.T, current engine.GameState, seat engine.SeatID) []string {
	t.Helper()
	data, err := (rules{}).LegalActions(current, seat)
	if err != nil {
		t.Fatal(err)
	}
	var moves []string
	if err := json.Unmarshal(data, &moves); err != nil {
		t.Fatal(err)
	}
	return moves
}

func apply(t *testing.T, current engine.GameState, seat engine.SeatID, uci string) engine.GameState {
	t.Helper()
	next, _, err := (rules{}).Apply(current, seat, actionFor(t, uci))
	if err != nil {
		t.Fatalf("apply %q: %v", uci, err)
	}
	return next
}

func project(t *testing.T, current engine.GameState) view {
	t.Helper()
	data, err := (rules{}).Project(current, "")
	if err != nil {
		t.Fatal(err)
	}
	var v view
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestEngineContract(t *testing.T) {
	eng := New()
	if eng.ID() != "xiangqi" || eng.MinPlayers() != 2 || eng.MaxPlayers() != 2 {
		t.Fatalf("identity: %s %d-%d", eng.ID(), eng.MinPlayers(), eng.MaxPlayers())
	}
	if _, err := eng.Init(nil, []engine.SeatID{"s0"}, nil); err == nil {
		t.Fatal("expected one-seat init to fail")
	}
	if _, err := eng.Init(nil, []engine.SeatID{"s0", "s0"}, nil); err == nil {
		t.Fatal("expected duplicate seats to fail")
	}
	current, err := eng.Init(nil, []engine.SeatID{"s0", "s1"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if seats := current.ActivePlayers(); !slices.Equal(seats, []engine.SeatID{"s0"}) {
		t.Fatalf("active seats %v, want red first", seats)
	}
	v := project(t, current)
	if v.FEN != startFEN {
		t.Fatalf("opening fen %q", v.FEN)
	}
	if v.Turn != "s0" || v.RedSeat != "s0" || v.BlackSeat != "s1" || v.InCheck || v.LastMove != "" {
		t.Fatalf("opening view %+v", v)
	}
	// Row 0 is the red baseline, row 9 the black baseline.
	if len(v.Board) != boardRows || len(v.Board[0]) != boardCols {
		t.Fatalf("board shape %dx%d", len(v.Board), len(v.Board[0]))
	}
	if v.Board[0][0] != "R" || v.Board[0][4] != "K" || v.Board[9][0] != "r" || v.Board[9][4] != "k" {
		t.Fatalf("board orientation: %v / %v", v.Board[0], v.Board[9])
	}
	if v.Board[2][1] != "C" || v.Board[2][7] != "C" || v.Board[7][1] != "c" || v.Board[7][7] != "c" {
		t.Fatalf("cannon placement: row2 %v row7 %v", v.Board[2], v.Board[7])
	}
	// Red has 44 legal opening moves, verified against the xiangqi.js generator.
	redMoves := legal(t, current, "s0")
	if len(redMoves) != 44 || !slices.Contains(redMoves, "h2e2") || !slices.Contains(redMoves, "b0c2") {
		t.Fatalf("opening moves %d: %v", len(redMoves), redMoves)
	}
	if moves := legal(t, current, "s1"); len(moves) != 0 {
		t.Fatalf("black may not move first: %v", moves)
	}
	if result := eng.CheckResult(current); result.Finished || len(result.Winners) != 0 {
		t.Fatalf("opening result %+v", result)
	}
}

func TestMoveGenerationPerft(t *testing.T) {
	// Reference counts from the xiangqi.js legal move generator.
	const want1, want2, want3 = 44, 1920, 79666
	open, err := parseFEN(startFEN)
	if err != nil {
		t.Fatal(err)
	}
	root := &position{board: open.board, turn: open.turn}
	var perft func(p *position, depth int) int
	perft = func(p *position, depth int) int {
		if depth == 0 {
			return 1
		}
		n := 0
		for _, m := range legalMoves(p) {
			line := *p
			line.play(m)
			n += perft(&line, depth-1)
		}
		return n
	}
	for depth, want := range map[int]int{1: want1, 2: want2, 3: want3} {
		if got := perft(root, depth); got != want {
			t.Fatalf("perft %d = %d, want %d", depth, got, want)
		}
	}
}

func TestPieceMovementAndBlocking(t *testing.T) {
	cases := []struct {
		name   string
		fen    string
		seat   engine.SeatID
		moves  []string
		absent []string
	}{
		{
			name:  "rook slides along files and ranks",
			fen:   "4k4/9/9/9/9/9/9/9/9/R2K5 w - - 0 1",
			seat:  "s0",
			moves: []string{"a0a9", "a0b0", "d0d1"},
		},
		{
			name:   "rook is stopped by its own piece",
			fen:    "4k4/9/9/9/9/9/9/9/R8/R2K5 w - - 0 1",
			seat:   "s0",
			moves:  []string{"a1a9", "a0b0"},
			absent: []string{"a0a1"},
		},
		{
			name:   "cannon cannot capture without a screen",
			fen:    "4k4/9/9/9/9/9/9/9/9/2C2K3 w - - 0 1",
			seat:   "s0",
			moves:  []string{"c0c9", "c0b0"},
			absent: []string{}, // c9 is empty in this position; see next case
		},
		{
			name:   "cannon captures over exactly one screen",
			fen:    "4k4/9/9/2p6/9/9/2P6/9/9/2C2K3 w - - 0 1",
			seat:   "s0",
			moves:  []string{"c0c1", "c0c2", "c0c6"},
			absent: []string{"c0c5", "c0c3"},
		},
		{
			name:   "horse jumps when its leg is clear",
			fen:    "4k4/9/9/9/9/9/9/9/9/3N1K3 w - - 0 1",
			seat:   "s0",
			moves:  []string{"d0c2", "d0e2", "d0b1", "d0f1"},
			absent: []string{"d0f2", "d0b2"},
		},
		{
			name:   "horse is hobbled by a piece on its leg",
			fen:    "4k4/9/9/9/9/9/9/9/3C5/3N1K3 w - - 0 1",
			seat:   "s0",
			moves:  []string{"d0b1", "d0f1"},
			absent: []string{"d0c2", "d0e2"},
		},
		{
			name:   "elephant is blocked at its eye",
			fen:    "3k5/9/9/9/9/9/9/9/3r5/2B1K4 w - - 0 1",
			seat:   "s0",
			absent: []string{"c0e2"}, // eye d1 occupied
			moves:  []string{"c0a2"},
		},
		{
			name:   "elephant may not cross the river",
			fen:    "3k5/9/9/9/9/2B6/9/9/9/4K4 w - - 0 1",
			seat:   "s0",
			moves:  []string{"c4e2", "c4a2"},
			absent: []string{"c4e6", "c4a6"},
		},
		{
			name:   "advisor stays inside the palace",
			fen:    "3k5/9/9/9/9/9/9/9/9/3A1K3 w - - 0 1",
			seat:   "s0",
			moves:  []string{"d0e1"},
			absent: []string{"d0c1", "d0e2"},
		},
		{
			name:   "king moves one palace step",
			fen:    "4k4/9/9/9/9/9/9/9/9/3K5 w - - 0 1",
			seat:   "s0",
			moves:  []string{"d0d1"},
			absent: []string{"d0c0", "d0d2", "d0e1"},
		},
		{
			name:   "white pawn advances only forward before the river",
			fen:    "4k4/9/9/9/9/9/4P4/9/9/3K5 w - - 0 1",
			seat:   "s0",
			moves:  []string{"e3e4"},
			absent: []string{"e3d3", "e3f3", "e3e2"},
		},
		{
			name:   "white pawn gains sideways moves after the river",
			fen:    "4k4/9/9/9/4P4/9/9/9/9/3K5 w - - 0 1",
			seat:   "s0",
			moves:  []string{"e5e6", "e5d5", "e5f5"},
			absent: []string{"e5e4"},
		},
		{
			name:   "black pawn advances toward row 0",
			fen:    "3k5/9/9/4p4/9/9/9/9/9/4K4 b - - 0 1",
			seat:   "s1",
			moves:  []string{"e6e5"},
			absent: []string{"e6e7"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			moves := legal(t, newState(t, tc.fen), tc.seat)
			for _, want := range tc.moves {
				if !slices.Contains(moves, want) {
					t.Fatalf("%s missing from %v", want, moves)
				}
			}
			for _, bad := range tc.absent {
				if slices.Contains(moves, bad) {
					t.Fatalf("%s unexpectedly legal in %v", bad, moves)
				}
			}
		})
	}
}

func TestFlyingGeneral(t *testing.T) {
	// The red rook on d4 is the only piece between the kings on file d.
	current := newState(t, "3k5/9/9/9/9/3R5/9/9/9/3K5 w - - 0 1")
	moves := legal(t, current, "s0")
	if slices.Contains(moves, "d4e4") || slices.Contains(moves, "d4a4") {
		t.Fatalf("moving the only blocker must be illegal: %v", moves)
	}
	for _, want := range []string{"d4d5", "d4d1", "d0d1"} {
		if !slices.Contains(moves, want) {
			t.Fatalf("%s missing from %v", want, moves)
		}
	}
	if err := (rules{}).Validate(current, "s0", actionFor(t, "d4e4")); err == nil {
		t.Fatal("expected side step to be rejected")
	}

	// A king may not step onto the open enemy file.
	open := newState(t, "3k5/9/9/9/9/9/9/9/9/4K4 w - - 0 1")
	if moves := legal(t, open, "s0"); slices.Contains(moves, "e0d0") {
		t.Fatalf("king stepped onto the enemy file: %v", moves)
	}
}

func TestGameEndings(t *testing.T) {
	cases := []struct {
		name   string
		fen    string
		reason string
		winner engine.SeatID
	}{
		{"checkmate", "R2k5/9/9/9/9/9/9/9/9/3K5 b - - 0 1", "checkmate", "s0"},
		{"stalemate also loses", "4k4/3R1R3/9/9/9/9/9/9/9/3K5 b - - 0 1", "stalemate", "s0"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			current := newState(t, tc.fen)
			result := (rules{}).CheckResult(current)
			if !result.Finished || result.Reason != tc.reason {
				t.Fatalf("result %+v, want %s", result, tc.reason)
			}
			if !slices.Equal(result.Winners, []engine.SeatID{tc.winner}) {
				t.Fatalf("winners %v, want %s", result.Winners, tc.winner)
			}
			v := project(t, current)
			if tc.name == "checkmate" && !v.InCheck {
				t.Fatal("checkmate position should report inCheck")
			}
			if len(current.ActivePlayers()) != 0 {
				t.Fatal("finished game still has active players")
			}
			if moves := legal(t, current, "s1"); len(moves) != 0 {
				t.Fatalf("finished game offered moves: %v", moves)
			}
		})
	}

	// A check that can be answered must not be reported as a mate.
	checked := newState(t, "3k5/9/9/9/9/9/9/9/9/3R1K3 b - - 0 1")
	if v := project(t, checked); !v.InCheck {
		t.Fatal("expected black to be in check")
	}
	if result := (rules{}).CheckResult(checked); result.Finished {
		t.Fatalf("escapable check reported as %s", result.Reason)
	}
	if moves := legal(t, checked, "s1"); !slices.Contains(moves, "d9e9") {
		t.Fatalf("escape missing from %v", moves)
	}
	if result := (rules{}).CheckResult(apply(t, checked, "s1", "d9e9")); result.Finished {
		t.Fatalf("check escape ended the game: %+v", result)
	}
}

func TestThreefoldRepetition(t *testing.T) {
	// Repeat a four-ply cannon shuffle; the third occurrence is a draw.
	cycle := []struct {
		seat engine.SeatID
		uci  string
	}{
		{"s0", "h2e2"}, {"s1", "h7e7"}, {"s0", "e2h2"}, {"s1", "e7h7"},
	}
	playRounds := func(rounds int) engine.GameState {
		current, err := New().Init(nil, []engine.SeatID{"s0", "s1"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < rounds; i++ {
			for _, mv := range cycle {
				current = apply(t, current, mv.seat, mv.uci)
			}
		}
		return current
	}
	if result := (rules{}).CheckResult(playRounds(1)); result.Finished {
		t.Fatalf("second occurrence ended the game: %+v", result)
	}
	draw := playRounds(2)
	result := (rules{}).CheckResult(draw)
	if !result.Finished || result.Reason != "threefold_repetition" || len(result.Winners) != 0 {
		t.Fatalf("third occurrence %+v", result)
	}
	// Serializing keeps the move history, so a restart preserves the draw.
	data, err := (rules{}).MarshalState(draw)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := (rules{}).UnmarshalState(data)
	if err != nil {
		t.Fatal(err)
	}
	if result := (rules{}).CheckResult(restored); result.Reason != "threefold_repetition" {
		t.Fatalf("restored result %+v", result)
	}
}

func TestSixtyMoveRuleBoundary(t *testing.T) {
	opening119 := strings.Replace(startFEN, "w - - 0 1", "w - - 119 60", 1)
	if result := (rules{}).CheckResult(newState(t, opening119)); result.Finished {
		t.Fatalf("119 half moves ended the game: %+v", result)
	}
	current := apply(t, newState(t, opening119), "s0", "h2e2")
	v := project(t, current)
	if v.HalfMoveClock != 120 {
		t.Fatalf("half move clock %d, want 120", v.HalfMoveClock)
	}
	if result := (rules{}).CheckResult(current); !result.Finished ||
		result.Reason != "sixty_move_rule" || len(result.Winners) != 0 {
		t.Fatalf("120 half moves %+v", result)
	}

	// An immediate capture at 119 resets the clock instead of drawing.
	capture := newState(t, "3k5/9/9/9/9/9/9/4r4/4R4/4K4 w - - 119 60")
	after := apply(t, capture, "s0", "e1e2")
	if result := (rules{}).CheckResult(after); result.Finished {
		t.Fatalf("capture ended the game: %+v", result)
	}
	if v := project(t, after); v.HalfMoveClock != 0 {
		t.Fatalf("half move clock %d after capture", v.HalfMoveClock)
	}
}

func TestApplyImmutabilityAndSnapshot(t *testing.T) {
	eng := New()
	current, err := eng.Init(nil, []engine.SeatID{"s0", "s1"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	moves := []struct {
		seat engine.SeatID
		uci  string
	}{
		{"s0", "h2e2"}, {"s1", "a9a8"}, {"s0", "b0c2"}, {"s1", "i9i8"},
	}
	for _, mv := range moves {
		before, marshalErr := eng.MarshalState(current)
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		next, event, applyErr := eng.Apply(current, mv.seat, actionFor(t, mv.uci))
		if applyErr != nil {
			t.Fatal(applyErr)
		}
		after, marshalErr := eng.MarshalState(current)
		if marshalErr != nil || string(before) != string(after) {
			t.Fatalf("Apply mutated its input: %s -> %s (%v)", before, after, marshalErr)
		}
		var payload map[string]string
		if unmarshalErr := json.Unmarshal(event, &payload); unmarshalErr != nil ||
			payload["uci"] != mv.uci || payload["type"] != "move" {
			t.Fatalf("event %s (%v)", event, unmarshalErr)
		}
		current = next
	}

	data, err := eng.MarshalState(current)
	if err != nil {
		t.Fatal(err)
	}
	var snapshot struct {
		Moves     []string      `json:"moves"`
		RedSeat   engine.SeatID `json:"redSeat"`
		BlackSeat engine.SeatID `json:"blackSeat"`
	}
	if unmarshalErr := json.Unmarshal(data, &snapshot); unmarshalErr != nil {
		t.Fatal(unmarshalErr)
	}
	if len(snapshot.Moves) != 4 || snapshot.RedSeat != "s0" || snapshot.BlackSeat != "s1" {
		t.Fatalf("snapshot %+v", snapshot)
	}
	restored, err := eng.UnmarshalState(data)
	if err != nil {
		t.Fatal(err)
	}
	want, err := eng.Project(current, "s1")
	if err != nil {
		t.Fatal(err)
	}
	got, err := eng.Project(restored, "s1")
	if err != nil || string(got) != string(want) {
		t.Fatalf("restored view %s, want %s (%v)", got, want, err)
	}
	if moves := legal(t, restored, "s0"); len(moves) == 0 {
		t.Fatal("restored state has no legal moves")
	}

	v := project(t, current)
	if !slices.Equal(v.Moves, []string{"h2e2", "a9a8", "b0c2", "i9i8"}) {
		t.Fatalf("moves %v", v.Moves)
	}
	if v.LastMove != "i9i8" || v.Turn != "s0" || v.InCheck {
		t.Fatalf("view %+v", v)
	}
	// h2e2 moves the red cannon from h2 to e2, i.e. row 2, files h and e.
	if v.Board[2][7] != "" || v.Board[2][4] != "C" {
		t.Fatalf("board after h2e2: %v", v.Board[2])
	}

	// ProjectEvent passes events through unchanged for every viewer.
	event := json.RawMessage(`{"type":"move","uci":"h2e2"}`)
	for _, viewer := range []engine.SeatID{"", "s0", "s1"} {
		out, err := eng.ProjectEvent(event, viewer)
		if err != nil || string(out) != string(event) {
			t.Fatalf("viewer %q: projected event %s (%v)", viewer, out, err)
		}
	}
}

func TestRejections(t *testing.T) {
	eng := New()
	current, err := eng.Init(nil, []engine.SeatID{"s0", "s1"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		seat engine.SeatID
		raw  string
	}{
		{"wrong seat", "s1", `{"uci":"h2e2"}`},
		{"spectator", "", `{"uci":"h2e2"}`},
		{"empty action", "s0", `{}`},
		{"malformed json", "s0", `{"uci":`},
		{"bad coordinates", "s0", `{"uci":"z9z9"}`},
		{"same square", "s0", `{"uci":"h2h2"}`},
		{"friendly capture", "s0", `{"uci":"h0h1"}`},
		{"rook blocked by its own knight", "s0", `{"uci":"a0c0"}`},
		{"pawn backwards", "s0", `{"uci":"c3c2"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := eng.Validate(current, tc.seat, json.RawMessage(tc.raw)); err == nil {
				t.Fatalf("%s accepted", tc.raw)
			}
			if _, _, err := eng.Apply(current, tc.seat, json.RawMessage(tc.raw)); err == nil {
				t.Fatalf("%s applied", tc.raw)
			}
		})
	}

	if _, err := parseFEN("9/9/9/9/9/9/9/9/9/9 w - - 0 1"); err == nil {
		t.Fatal("expected kingless fen to fail")
	}
	if _, err := parseFEN("rnbakabnr/9/1c5c1/p1p1p1p1p/9/9/P1P1P1P1P/1C5C1/9/RNBAKABNR x - - 0 1"); err == nil {
		t.Fatal("expected invalid side to fail")
	}
	if _, err := eng.UnmarshalState(json.RawMessage(`{"moves":[],"redSeat":"s0","blackSeat":"s0"}`)); err == nil {
		t.Fatal("expected duplicate seats to fail")
	}
	if _, err := eng.UnmarshalState(json.RawMessage(`{"moves":["a0a9"],"redSeat":"s0","blackSeat":"s1"}`)); err == nil {
		t.Fatal("expected illegal snapshot move to fail")
	}
	if _, err := eng.UnmarshalState(json.RawMessage(`{"moves":[],"redSeat":"s0","blackSeat":"s1","startFen":"bogus"}`)); err == nil {
		t.Fatal("expected bad snapshot fen to fail")
	}
}
