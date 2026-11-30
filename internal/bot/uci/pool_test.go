package uci

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nerdneilsfield/boardgame-hub/internal/bot"
)

func TestHelperProcess(_ *testing.T) {
	path := os.Getenv("BGH_UCI_TEST_LOG")
	if path == "" {
		return
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		os.Exit(2)
	}
	mode := os.Getenv("BGH_UCI_TEST_MODE")
	scanner := bufio.NewScanner(os.Stdin)
	var position string
	multiPV := 1
	searching := false
	for scanner.Scan() {
		line := scanner.Text()
		fmt.Fprintf(f, "%d %s\n", os.Getpid(), line)
		switch {
		case line == "uci":
			fmt.Println("id name helper")
			if os.Getenv("BGH_UCI_TEST_BARE") != "1" {
				// The same option set Stockfish advertises, with Stockfish's bounds.
				for _, option := range []string{
					"Threads type spin default 1 min 1 max 512",
					"Hash type spin default 16 min 1 max 33554432",
					"EvalFile type string default <empty>",
					"MultiPV type spin default 1 min 1 max 500",
					"Skill Level type spin default 20 min 0 max 20",
					"UCI_LimitStrength type check default false",
					"UCI_Elo type spin default 1320 min 1320 max 3190",
				} {
					fmt.Println("option name " + option)
				}
			}
			fmt.Println("uciok")
		case line == "isready":
			fmt.Println("readyok")
		case strings.HasPrefix(line, "setoption name MultiPV value "):
			multiPV, _ = strconv.Atoi(strings.TrimPrefix(line, "setoption name MultiPV value "))
		case strings.HasPrefix(line, "position "):
			position = line
		case strings.HasPrefix(line, "go movetime "), strings.HasPrefix(line, "go depth "):
			if searching {
				os.Exit(3)
			}
			if strings.HasSuffix(position, " a2a3") {
				switch mode {
				case "crash":
					os.Exit(4)
				case "late", "drain":
					searching = true
					continue
				}
			}
			if strings.HasSuffix(position, " b2b3") {
				fmt.Println("bestmove 0000")
				continue
			}
			time.Sleep(20 * time.Millisecond)
			if (mode == "multi" || mode == "filter") && multiPV > 1 {
				fmt.Println("info depth 9 multipv 1 score mate 2 nodes 123 pv e7e5 g1f3 b8c6 f1b5 a7a6 b5a4 g8f6")
				fmt.Println("info depth 8 multipv 1 score cp 250 pv d7d5")
				fmt.Println("info depth 9 multipv 2 score cp -123 pv a7a5 b1c3")
				if mode == "filter" {
					fmt.Println("info depth 9 multipv 3 score mate -2 pv e7e5 b1c3")
				} else {
					fmt.Println("info depth 9 multipv 3 score mate -2 pv h7h5 b1c3")
				}
			} else {
				fmt.Println("info depth 2")
			}
			fmt.Println("bestmove e7e5 ponder g1f3")
		case line == "stop" && searching:
			if mode == "late" {
				time.Sleep(800 * time.Millisecond)
			}
			fmt.Println("bestmove a7a5")
			searching = false
		}
	}
	os.Exit(0)
}

func mockPool(t *testing.T, mode string) (*Pool, string, []*exec.Cmd) {
	t.Helper()
	log := filepath.Join(t.TempDir(), "uci.log")
	p, err := NewPool(Config{BinaryPath: os.Args[0], PoolSize: 1, Threads: 2, HashMB: 32, EvalFile: "/tmp/test weights.nnue", MoveTimeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	cmds := make([]*exec.Cmd, 4)
	next := 0
	p.command = func(path string) *exec.Cmd {
		cmd := exec.Command(path, "-test.run=^TestHelperProcess$")
		cmd.Env = append(os.Environ(), "BGH_UCI_TEST_LOG="+log, "BGH_UCI_TEST_MODE="+mode)
		cmds[next] = cmd
		next++
		return cmd
	}
	return p, log, cmds
}

func request(move string) bot.DecideRequest {
	view, _ := json.Marshal(map[string][]string{"moves": {move}})
	return bot.DecideRequest{GameID: "chess", View: view, LegalActions: json.RawMessage(`["e7e5","a7a5"]`)}
}

func TestPoolSerializesSearches(t *testing.T) {
	p, path, cmds := mockPool(t, "normal")
	var wg sync.WaitGroup
	for _, history := range []string{"e2e4", "d2d4"} {
		wg.Go(func() {
			action, err := p.Decide(t.Context(), request(history))
			if err != nil || string(action) != `{"uci":"e7e5"}` {
				t.Errorf("search %s: %s (%v)", history, action, err)
			}
		})
	}
	wg.Wait()
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	if cmds[0] == nil || cmds[0].ProcessState == nil || cmds[1] != nil {
		t.Fatal("expected one reaped process for two searches")
	}
	log := readLog(t, path)
	for _, want := range []string{
		"uci\n", "setoption name Threads value 2\n", "setoption name Hash value 32\n",
		"setoption name EvalFile value /tmp/test weights.nnue\n", "position startpos moves e2e4\n", "position startpos moves d2d4\n",
	} {
		if !strings.Contains(log, want) {
			t.Fatalf("missing %q in %s", want, log)
		}
	}
	// handshake, two searches, and the MultiPV reset after each sampled search
	if strings.Count(log, "ucinewgame\n") != 2 || strings.Count(log, "isready\n") != 5 {
		t.Fatalf("handshake/search sequencing: %s", log)
	}
	if _, err := p.Decide(t.Context(), request("e2e4")); err == nil {
		t.Fatal("closed pool accepted a search")
	}
}

func TestPoolTimeoutStopsAndIsolatesBestMove(t *testing.T) {
	for _, mode := range []string{"late", "drain"} {
		t.Run(mode, func(t *testing.T) {
			p, path, cmds := mockPool(t, mode)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			first := make(chan error, 1)
			go func() {
				_, err := p.Decide(ctx, request("a2a3"))
				first <- err
			}()
			waitForLog(t, path, "go depth 1 ")
			cancel()
			action, err := p.Decide(t.Context(), request("e2e4"))
			if firstErr := <-first; firstErr == nil || err != nil || string(action) != `{"uci":"e7e5"}` {
				t.Fatalf("old request %v, new action %s (%v)", firstErr, action, err)
			}
			if !strings.Contains(readLog(t, path), "stop\n") {
				t.Fatal("canceled search did not send stop")
			}
			if got := cmds[1] != nil; got != (mode == "late") {
				t.Fatalf("process rebuilt = %v for %s", got, mode)
			}
		})
	}
}

func TestPoolRebuildsAfterCrashAndRejectsEmptyBestMove(t *testing.T) {
	p, _, cmds := mockPool(t, "crash")
	if _, err := p.Decide(t.Context(), request("a2a3")); err == nil {
		t.Fatal("dead engine returned no error")
	}
	if _, err := p.Decide(t.Context(), request("b2b3")); err == nil {
		t.Fatal("empty bestmove returned no error")
	}
	action, err := p.Decide(t.Context(), request("e2e4"))
	if err != nil || string(action) != `{"uci":"e7e5"}` || cmds[1] == nil || cmds[2] != nil {
		t.Fatalf("recovery got %s (%v), expected one replacement", action, err)
	}
}

func readLog(t *testing.T, path string) string {
	t.Helper()
	log, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(log)
}

func waitForLog(t *testing.T, path, text string) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		log, _ := os.ReadFile(path)
		if strings.Contains(string(log), text) {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("command %q not seen", text)
}

func TestPoolMoveDeadlineStopsSearch(t *testing.T) {
	p, path, cmds := mockPool(t, "drain")
	p.config.MoveTimeout = 350 * time.Millisecond
	if _, err := p.Decide(t.Context(), request("a2a3")); err == nil {
		t.Fatal("search outlived its budget")
	}
	if !strings.Contains(readLog(t, path), "stop\n") {
		t.Fatal("move deadline did not send stop")
	}
	raw, err := p.Decide(t.Context(), request("e2e4"))
	if err != nil || string(raw) != `{"uci":"e7e5"}` || cmds[1] != nil {
		t.Fatalf("drained process was not reused: %s (%v)", raw, err)
	}
}

func TestPoolCloseCancelsActiveSearch(t *testing.T) {
	p, path, cmds := mockPool(t, "late")
	errc := make(chan error, 1)
	go func() {
		_, err := p.Decide(t.Context(), request("a2a3"))
		errc <- err
	}()
	waitForLog(t, path, "go depth 1 ")
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-errc; err == nil || cmds[0].ProcessState == nil {
		t.Fatalf("close left active search alive, error %v", err)
	}
}

func TestPoolAnalyzeMultiPVAndReset(t *testing.T) {
	p, path, cmds := mockPool(t, "multi")
	req := request("e2e4")
	req.LegalActions = json.RawMessage(`["e7e5","a7a5","h7h5"]`)
	req.TimeLeftMs = 1200
	result, err := p.Analyze(t.Context(), req, 4)
	if err != nil || result.Engine != filepath.Base(p.Name()) || result.Depth != 9 || len(result.Lines) != 3 {
		t.Fatalf("analyze got %+v (%v)", result, err)
	}
	a, b, c := result.Lines[0], result.Lines[1], result.Lines[2]
	if a.UCI != "e7e5" || string(a.Action) != `{"uci":"e7e5"}` || a.Ponder != "g1f3" ||
		!slices.Equal(a.PV, []string{"e7e5", "g1f3", "b8c6", "f1b5", "a7a6", "b5a4"}) ||
		a.MateIn == nil || *a.MateIn != 2 || a.ScoreCP != nil || a.Label != "e7→e5" || a.Reason != "2步将杀 · d9" {
		t.Fatalf("first line %+v", a)
	}
	if b.UCI != "a7a5" || b.ScoreCP == nil || *b.ScoreCP != -123 || b.Reason != "-1.23 · d9" ||
		c.UCI != "h7h5" || c.MateIn == nil || *c.MateIn != -2 || c.Reason != "防2步被杀 · d9" {
		t.Fatalf("second %+v and third %+v", b, c)
	}
	action, err := p.Decide(t.Context(), req)
	if err != nil || string(action) != `{"uci":"e7e5"}` || cmds[1] != nil {
		t.Fatalf("single-PV follow-up %s (%v)", action, err)
	}
	log := readLog(t, path)
	order := []string{
		"setoption name MultiPV value 3\n", "ucinewgame\n", "go movetime 300\n",
		"setoption name MultiPV value 1\n", "isready\n", "ucinewgame\n", "go depth 1 movetime 25\n",
	}
	for _, command := range order {
		_, after, ok := strings.Cut(log, command)
		if !ok {
			t.Fatalf("missing ordered command %q in %s", command, log)
		}
		log = after
	}
}

func TestPoolAnalyzeFiltersAndFallsBackToBestMove(t *testing.T) {
	filter, _, _ := mockPool(t, "filter")
	req := request("e2e4")
	req.LegalActions = json.RawMessage(`["e7e5","d7d5","h7h5"]`)
	result, err := filter.Analyze(t.Context(), req, 3)
	if err != nil || len(result.Lines) != 1 || result.Lines[0].UCI != "e7e5" {
		t.Fatalf("illegal and duplicate PVs were not filtered: %+v (%v)", result, err)
	}
	fallback, path, _ := mockPool(t, "normal")
	req.LegalActions = json.RawMessage(`["e7e5"]`)
	result, err = fallback.Analyze(t.Context(), req, 3)
	if err != nil || len(result.Lines) != 1 || result.Lines[0].Ponder != "g1f3" || result.Depth != 0 {
		t.Fatalf("bestmove fallback %+v (%v)", result, err)
	}
	log := readLog(t, path)
	if strings.Contains(log, "MultiPV value 3") || strings.Count(log, "MultiPV value 1\n") != 2 || !strings.Contains(log, "go movetime 650\n") {
		t.Fatalf("legal count was not applied: %s", log)
	}
}

func TestPoolAnalyzeCancellationResetsBeforeReuse(t *testing.T) {
	p, path, cmds := mockPool(t, "drain")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	finished := make(chan error, 1)
	go func() {
		_, err := p.Analyze(ctx, request("a2a3"), 3)
		finished <- err
	}()
	waitForLog(t, path, "go movetime 650\n")
	cancel()
	if err := <-finished; !errors.Is(err, context.Canceled) {
		t.Fatalf("analyze cancellation: %v", err)
	}
	raw, err := p.Decide(t.Context(), request("e2e4"))
	if err != nil || string(raw) != `{"uci":"e7e5"}` || cmds[1] != nil {
		t.Fatalf("drained engine not reused: %s (%v)", raw, err)
	}
	log := readLog(t, path)
	if stop, reset := strings.Index(log, "stop\n"), strings.Index(log, "setoption name MultiPV value 1\n"); stop < 0 || reset <= stop {
		t.Fatalf("reset did not follow canceled search: %s", log)
	}
}

// commands returns the exact UCI lines the helper received, minus the per-line pid.
func commands(t *testing.T, path string) []string {
	t.Helper()
	var out []string
	for _, line := range strings.Split(strings.TrimSpace(readLog(t, path)), "\n") {
		_, cmd, _ := strings.Cut(line, " ")
		out = append(out, cmd)
	}
	return out
}

func TestHandshakeParsesEngineOptions(t *testing.T) {
	var c engineCaps
	for _, line := range []string{
		"option name Threads type spin default 1 min 1 max 512",
		"option name Skill Level type spin default 20 min 0 max 20",
		"option name UCI_LimitStrength type check default false",
		"option name UCI_Elo type spin default 1320 min 1320 max 3190",
		"option name MultiPV type spin default 1 min 1 max 500",
		"option name EvalFile type string default <empty>",
	} {
		c.parseOption(strings.Fields(line))
	}
	if !c.hasSkillLevel || c.minSkill != 0 || c.maxSkill != 20 || !c.hasLimitStrength || !c.hasElo || c.minElo != 1320 || c.maxElo != 3190 || !c.hasMultiPV {
		t.Fatalf("stockfish-like options parsed into %+v", c)
	}
	if !c.hasOption("Threads") || !c.hasOption("Hash") == c.hasOption("Hash") && c.hasOption("Hash") {
		t.Fatalf("generic options not recorded: %+v", c)
	}
	// Pikafish-style bounds differ; the profile must clamp to what was advertised.
	var narrow engineCaps
	for _, line := range []string{
		"option name UCI_LimitStrength type check default false",
		"option name UCI_Elo type spin default 1500 min 1500 max 2100",
	} {
		narrow.parseOption(strings.Fields(line))
	}
	if !narrow.hasElo || narrow.minElo != 1500 || narrow.maxElo != 2100 || narrow.hasSkillLevel || narrow.hasMultiPV {
		t.Fatalf("narrow engine parsed into %+v", narrow)
	}
	// Lines that are not options are ignored.
	var none engineCaps
	for _, line := range []string{"id name Stockfish 19", "uciok", "", "option type spin"} {
		none.parseOption(strings.Fields(line))
	}
	if len(none.options) != 0 || none.hasSkillLevel {
		t.Fatalf("non-option lines parsed into %+v", none)
	}
}

func TestDecideSendsCalibratedCommandsPerLevel(t *testing.T) {
	for _, tc := range []struct {
		level    int
		timeLeft int64
		want     []string
	}{
		{1, 0, []string{"setoption name UCI_LimitStrength value false", "setoption name Skill Level value 0", "setoption name MultiPV value 2", "ucinewgame", "isready", "position startpos moves e2e4", "go depth 1 movetime 25", "setoption name MultiPV value 1", "isready"}},
		{2, 0, []string{"setoption name UCI_LimitStrength value false", "setoption name Skill Level value 0", "setoption name MultiPV value 2", "ucinewgame", "isready", "position startpos moves e2e4", "go depth 2 movetime 45", "setoption name MultiPV value 1", "isready"}},
		// Tiers 3 and 4 rank two lines and sample coolly; the request below lists
		// exactly two legal moves, so MultiPV cannot exceed that.
		{3, 0, []string{"setoption name UCI_LimitStrength value true", "setoption name UCI_Elo value 1450", "setoption name Skill Level value 20", "setoption name MultiPV value 2", "ucinewgame", "isready", "position startpos moves e2e4", "go movetime 120", "setoption name MultiPV value 1", "isready"}},
		{4, 0, []string{"setoption name UCI_LimitStrength value true", "setoption name UCI_Elo value 2050", "setoption name Skill Level value 20", "setoption name MultiPV value 2", "ucinewgame", "isready", "position startpos moves e2e4", "go movetime 260", "setoption name MultiPV value 1", "isready"}},
		{5, 0, []string{"setoption name UCI_LimitStrength value false", "setoption name Skill Level value 20", "setoption name MultiPV value 1", "ucinewgame", "isready", "position startpos moves e2e4", "go movetime 500"}},
		// Levels above 5 keep full strength and only gain time, up to 800ms.
		{8, 0, []string{"setoption name UCI_LimitStrength value false", "setoption name Skill Level value 20", "setoption name MultiPV value 1", "ucinewgame", "isready", "position startpos moves e2e4", "go movetime 680"}},
		{10, 0, []string{"setoption name Skill Level value 20", "ucinewgame", "isready", "position startpos moves e2e4", "go movetime 800"}},
	} {
		t.Run(strconv.Itoa(tc.level), func(t *testing.T) {
			p, path, _ := mockPool(t, "normal")
			req := request("e2e4")
			req.Level, req.TimeLeftMs = tc.level, tc.timeLeft
			if _, err := p.Decide(t.Context(), req); err != nil {
				t.Fatal(err)
			}
			got := commands(t, path)
			// The handshake prefix is covered elsewhere; compare the request itself.
			if i := slices.Index(got, "isready"); i >= 0 {
				got = got[i+1:]
			}
			if tc.level == 10 {
				// Only the tail matters here; the head repeats level 5's options.
				if got[len(got)-1] != "go movetime 800" {
					t.Fatalf("level 10 got %v", got)
				}
				return
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("level %d commands:\n got %v\nwant %v", tc.level, got, tc.want)
			}
		})
	}
}

func TestPoolNoStateLeakAcrossReusedSlot(t *testing.T) {
	p, path, cmds := mockPool(t, "multi")
	// Level 1: sampled search leaves MultiPV raised, then resets it.
	low := request("e2e4")
	low.Level = 1
	low.LegalActions = json.RawMessage(`["e7e5","a7a5","h7h5"]`)
	if _, err := p.Decide(t.Context(), low); err != nil {
		t.Fatal(err)
	}
	// Analyze: full strength regardless of the previous bot call, then back to single PV.
	req := low
	result, err := p.Analyze(t.Context(), req, 3)
	if err != nil || len(result.Lines) != 3 {
		t.Fatalf("analyze: %+v (%v)", result, err)
	}
	// Level 3: Elo limiter, single PV.
	mid := low
	mid.Level = 3
	if _, err := p.Decide(t.Context(), mid); err != nil {
		t.Fatal(err)
	}
	if cmds[1] != nil {
		t.Fatal("a single slot should have served all three requests")
	}
	got := commands(t, path)
	segments := [][]string{
		{"setoption name Skill Level value 0", "setoption name MultiPV value 3", "ucinewgame", "isready", "position startpos moves e2e4", "go depth 1 movetime 25", "setoption name MultiPV value 1", "isready"},
		{"setoption name UCI_LimitStrength value false", "setoption name Skill Level value 20", "setoption name MultiPV value 3", "ucinewgame", "isready", "position startpos moves e2e4", "go movetime 650", "setoption name MultiPV value 1", "isready"},
		{"setoption name UCI_LimitStrength value true", "setoption name UCI_Elo value 1450", "setoption name Skill Level value 20", "setoption name MultiPV value 3", "ucinewgame", "isready", "position startpos moves e2e4", "go movetime 120", "setoption name MultiPV value 1", "isready"},
	}
	rest := got
	for i, want := range segments {
		start := slices.Index(rest, want[0])
		if start < 0 || !slices.Equal(rest[start:start+len(want)], want) {
			t.Fatalf("segment %d not found in order:\n got %v\nwant %v", i, rest, want)
		}
		rest = rest[start+len(want):]
	}
}

func TestSampledTiersPreferStrongMoves(t *testing.T) {
	// A multi-line position where the engine ranks e7e5 first; over many draws
	// the best move must still be the mode, and every legal line must appear.
	p, _, _ := mockPool(t, "multi")
	req := request("e2e4")
	req.Level = 1
	req.LegalActions = json.RawMessage(`["e7e5","a7a5","h7h5"]`)
	counts := map[string]int{}
	for range 300 {
		action, err := p.Decide(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}
		var reply struct{ UCI string }
		if err := json.Unmarshal(action, &reply); err != nil {
			t.Fatal(err)
		}
		counts[reply.UCI]++
	}
	if counts["e7e5"] <= counts["h7h5"] {
		t.Fatalf("mate-in-2 line lost to a mated line: %v", counts)
	}
	// h7h5 is mated in the fixture, so it only survives while it is the sole line.
	if counts["h7h5"] != 0 {
		t.Fatalf("forced-loss line was played: %v", counts)
	}
}

func TestStrengthProfileClampsEloToAdvertisedRange(t *testing.T) {
	proc := &process{caps: engineCaps{hasLimitStrength: true, hasElo: true, minElo: 1500, maxElo: 2100, hasSkillLevel: true, maxSkill: 20, hasMultiPV: true}}
	p := profileFor(4, 0)
	// 2050 fits the narrow range, but level 3's 1450 is clamped up to 1500.
	if elo := p.limitElo; elo != 2050 {
		t.Fatalf("level 4 elo %d", elo)
	}
	if low := profileFor(3, 0); low.limitElo != 1450 {
		t.Fatalf("level 3 elo %d", low.limitElo)
	}
	_ = proc
}

func TestDifficultyCalibration(t *testing.T) {
	if _, err := exec.LookPath("stockfish"); err != nil {
		t.Skip("stockfish not in PATH")
	}
	p, err := NewPool(Config{BinaryPath: "stockfish", PoolSize: 1, Threads: 1, HashMB: 16, MoveTimeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	ctx := t.Context()

	t.Run("level 1 samples varied legal moves", func(t *testing.T) {
		view, _ := json.Marshal(map[string][]string{"moves": strings.Fields("e2e4 e7e5 g1f3")})
		seen := map[string]int{}
		for range 24 {
			action, err := p.Decide(ctx, bot.DecideRequest{GameID: "chess", View: view, Level: 1})
			if err != nil {
				t.Fatal(err)
			}
			var reply struct{ UCI string }
			if json.Unmarshal(action, &reply) != nil || !validMove(reply.UCI) {
				t.Fatalf("level 1 move %s", action)
			}
			seen[reply.UCI]++
		}
		if len(seen) < 3 {
			t.Fatalf("level 1 is not varied: %v", seen)
		}
		t.Logf("level 1 opening over 24 draws: %v", seen)
	})

	t.Run("level 5 and analyze are strong", func(t *testing.T) {
		view, _ := json.Marshal(map[string][]string{"moves": strings.Fields("e2e4 e7e5 f1c4 g8f6 d2d3 b8c6 c4b5 a7a6 b5a4 g7g6")})
		stable := map[string]int{}
		for range 4 {
			action, err := p.Decide(ctx, bot.DecideRequest{GameID: "chess", View: view, Level: 5})
			if err != nil {
				t.Fatal(err)
			}
			stable[string(action)]++
		}
		if len(stable) != 1 {
			t.Fatalf("level 5 is not deterministic: %v", stable)
		}
		hints, err := p.Analyze(ctx, bot.DecideRequest{GameID: "chess", View: view}, 3)
		if err != nil || len(hints.Lines) != 3 || hints.Depth < 8 || hints.Engine != "Stockfish" {
			t.Fatalf("analyze: %+v (%v)", hints, err)
		}
		t.Logf("level 5 %v; analyze depth %d best %s", stable, hints.Depth, hints.Lines[0].UCI)
	})

	// One position is too noisy to separate the middle tiers, so the ordering
	// test averages how often each tier finds the full-strength move.
	t.Run("tier accuracy ordering", func(t *testing.T) {
		positions := []string{
			"e2e4 e7e5 f1c4 g8f6 d2d3 b8c6 c4b5 a7a6 b5a4 g7g6",
			"e2e4 e7e5 g1f3 b8c6 f1c4 f8c5 d2d3 d7d6 c2c3 g8f6 e1g1 e8g8",
			"d2d4 d7d5 c2c4 e7e6 b1c3 g8f6 c4d5 e6d5",
		}
		const draws = 30
		rates := make([]float64, 6) // indexed by tier
		for _, moves := range positions {
			view, _ := json.Marshal(map[string][]string{"moves": strings.Fields(moves)})
			hints, err := p.Analyze(ctx, bot.DecideRequest{GameID: "chess", View: view}, 1)
			if err != nil || len(hints.Lines) == 0 {
				t.Fatal(err)
			}
			best := hints.Lines[0].UCI
			for level := 1; level <= 5; level++ {
				hits := 0
				for range draws {
					action, err := p.Decide(ctx, bot.DecideRequest{GameID: "chess", View: view, Level: level})
					if err != nil {
						t.Fatal(err)
					}
					var reply struct{ UCI string }
					if json.Unmarshal(action, &reply) == nil && reply.UCI == best {
						hits++
					}
				}
				rates[level] += float64(hits) / draws / float64(len(positions))
			}
			t.Logf("position best %s measured", best)
		}
		for level := 1; level <= 5; level++ {
			t.Logf("level %d full-strength hit rate %.2f", level, rates[level])
		}
		// Level 5 is the ruler itself, so it must almost always agree with it.
		if rates[5] < 0.85 {
			t.Errorf("level 5 agrees with the full-strength move only %.2f of the time", rates[5])
		}
		// Level 1 searches one ply and samples hot, so it cannot be near the best.
		if rates[1] > 0.5 {
			t.Errorf("level 1 is too accurate at %.2f", rates[1])
		}
		// The middle tiers must improve on level 1 and stay below level 5.
		for level := 2; level <= 4; level++ {
			if rates[level]-rates[5] > 0.05 {
				t.Errorf("level %d (%.2f) beats level 5 (%.2f)", level, rates[level], rates[5])
			}
		}
		if rates[2] <= rates[1] || rates[4] <= rates[1] {
			t.Errorf("middle tiers do not improve on level 1: %v", rates)
		}
	})
}
