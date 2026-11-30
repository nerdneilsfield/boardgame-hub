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
			fmt.Println("uciok")
		case line == "isready":
			fmt.Println("readyok")
		case strings.HasPrefix(line, "setoption name MultiPV value "):
			multiPV, _ = strconv.Atoi(strings.TrimPrefix(line, "setoption name MultiPV value "))
		case strings.HasPrefix(line, "position "):
			position = line
		case strings.HasPrefix(line, "go movetime "):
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
	if strings.Count(log, "ucinewgame\n") != 2 || strings.Count(log, "isready\n") != 3 {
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
			waitForLog(t, path, "go movetime ")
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
	waitForLog(t, path, "go movetime ")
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
		"setoption name MultiPV value 1\n", "isready\n", "ucinewgame\n", "go movetime 50\n",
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
