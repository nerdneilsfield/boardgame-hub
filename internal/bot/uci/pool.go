// Package uci shares Stockfish- and Pikafish-compatible UCI subprocesses.
package uci

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nerdneilsfield/boardgame-hub/internal/bot"
)

// Config controls subprocess count, resource limits, and per-request deadlines.
type Config struct {
	BinaryPath  string
	PoolSize    int
	Threads     int
	HashMB      int
	EvalFile    string
	MoveTimeout time.Duration
}

// Pool lends each subprocess to one UCI request at a time.
type Pool struct {
	config  Config
	command func(string) *exec.Cmd
	slots   chan *process
	ctx     context.Context
	cancel  context.CancelFunc
	mu      sync.Mutex
	closed  bool
	once    sync.Once
	active  sync.WaitGroup
}

// NewPool resolves the binary and starts processes lazily as slots are borrowed.
func NewPool(cfg Config) (*Pool, error) {
	path, err := exec.LookPath(cfg.BinaryPath)
	if err != nil {
		return nil, err
	}
	if strings.ContainsAny(cfg.EvalFile, "\r\n") {
		return nil, errors.New("invalid UCI EvalFile")
	}
	cfg.BinaryPath = path
	if cfg.PoolSize <= 0 {
		cfg.PoolSize = 2
	}
	if cfg.Threads <= 0 {
		cfg.Threads = 1
	}
	if cfg.HashMB <= 0 {
		cfg.HashMB = 64
	}
	if cfg.MoveTimeout <= 0 {
		cfg.MoveTimeout = 3 * time.Second
	}
	ctx, cancel := context.WithCancel(context.Background())
	p := &Pool{
		config: cfg, ctx: ctx, cancel: cancel,
		command: func(path string) *exec.Cmd { return exec.Command(path) },
		slots:   make(chan *process, cfg.PoolSize),
	}
	for range cfg.PoolSize {
		p.slots <- nil
	}
	return p, nil
}

// Name identifies the configured engine binary.
func (p *Pool) Name() string { return p.config.BinaryPath }

// Close cancels outstanding requests and reaps all processes in the pool.
func (p *Pool) Close() error {
	p.once.Do(func() {
		p.mu.Lock()
		p.closed = true
		p.cancel()
		p.mu.Unlock()
		p.active.Wait()
		for range cap(p.slots) {
			if proc := <-p.slots; proc != nil {
				proc.close()
			}
		}
	})
	return nil
}

// Decide searches from complete projected move history and returns a UCI action.
func (p *Pool) Decide(ctx context.Context, req bot.DecideRequest) (json.RawMessage, error) {
	position, err := positionCommand(req)
	if err != nil {
		return nil, err
	}
	legal, err := legalMoves(req)
	if err != nil {
		return nil, err
	}
	var best []string
	err = p.withProcess(ctx, func(ctx context.Context, proc *process) (bool, error) {
		var reusable bool
		var searchErr error
		best, reusable, searchErr = p.search(ctx, proc, position, moveTime(req), nil)
		return reusable, searchErr
	})
	if err != nil {
		return nil, err
	}
	move := best[1]
	if !validMove(move) || (len(req.LegalActions) > 0 && !slices.Contains(legal, move)) {
		return nil, fmt.Errorf("engine returned no legal move: %q", move)
	}
	return moveAction(move), nil
}

// Analyze searches one position, collecting the engine's ranked principal variations.
func (p *Pool) Analyze(ctx context.Context, req bot.DecideRequest, multiPV int) (bot.HintResult, error) {
	position, err := positionCommand(req)
	if err != nil {
		return bot.HintResult{}, err
	}
	legal, err := legalMoves(req)
	if err != nil {
		return bot.HintResult{}, err
	}
	multiPV = max(1, min(3, multiPV))
	if len(legal) > 0 {
		multiPV = min(multiPV, len(legal))
	}
	moveMS := int64(650)
	if req.TimeLeftMs > 0 {
		moveMS = min(moveMS, max(150, req.TimeLeftMs/4))
	}
	entries := make([]variation, multiPV)
	var best []string
	err = p.withProcess(ctx, func(ctx context.Context, proc *process) (bool, error) {
		if sendErr := proc.send(ctx, fmt.Sprintf("setoption name MultiPV value %d", multiPV)); sendErr != nil {
			return false, sendErr
		}
		fields, clean, searchErr := p.search(ctx, proc, position, moveMS, func(info []string) {
			index, entry := parseVariation(info)
			if index >= 1 && index <= multiPV && len(entry.moves) > 0 && entry.depth >= entries[index-1].depth {
				entries[index-1] = entry
			}
		})
		best = fields
		if !clean {
			return false, searchErr
		}
		// A drained search may have expired, but the next borrower still needs
		// a single-PV engine. Only return the process after readyok.
		resetCtx, cancel := context.WithTimeout(p.ctx, 500*time.Millisecond)
		defer cancel()
		resetErr := proc.send(resetCtx, "setoption name MultiPV value 1")
		if resetErr == nil {
			resetErr = proc.ready(resetCtx)
		}
		return resetErr == nil, errors.Join(searchErr, resetErr)
	})
	if err != nil {
		return bot.HintResult{}, err
	}

	if err := ctx.Err(); err != nil {
		return bot.HintResult{}, err
	}
	allowed := func(m string) bool {
		return validMove(m) && (len(legal) == 0 || slices.Contains(legal, m))
	}
	result := bot.HintResult{Engine: displayName(p.Name()), Lines: make([]bot.HintLine, 0, multiPV)}
	for _, entry := range entries {
		if len(entry.moves) == 0 || !allowed(entry.moves[0]) ||
			slices.ContainsFunc(result.Lines, func(line bot.HintLine) bool { return line.UCI == entry.moves[0] }) {
			continue
		}
		result.Depth = max(result.Depth, entry.depth)
		result.Lines = append(result.Lines, entry.hint())
	}
	if len(result.Lines) == 0 && allowed(best[1]) {
		moves := []string{best[1]}
		if len(best) >= 4 && best[2] == "ponder" && validMove(best[3]) {
			moves = append(moves, best[3])
		}
		result.Lines = append(result.Lines, (variation{moves: moves}).hint())
	}
	if len(result.Lines) == 0 {
		return bot.HintResult{}, fmt.Errorf("engine returned no legal hint: %q", best[1])
	}
	return result, nil
}

func (p *Pool) withProcess(ctx context.Context, use func(context.Context, *process) (bool, error)) error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return errors.New("UCI pool closed")
	}
	p.active.Add(1)
	p.mu.Unlock()
	defer p.active.Done()

	budget, cancel := context.WithTimeout(ctx, p.config.MoveTimeout)
	defer cancel()
	stop := context.AfterFunc(p.ctx, cancel)
	defer stop()

	var proc *process
	select {
	case <-budget.Done():
		return budget.Err()
	case proc = <-p.slots:
	}
	reusable := false
	defer func() {
		if !reusable && proc != nil {
			proc.close()
			proc = nil
		}
		p.slots <- proc
	}()
	if err := budget.Err(); err != nil {
		reusable = true
		return err
	}
	var err error
	if proc == nil {
		proc, err = p.start(budget)
		if err != nil {
			return err
		}
	}
	reusable, err = use(budget, proc)
	return err
}

func legalMoves(req bot.DecideRequest) ([]string, error) {
	var legal []string
	if len(req.LegalActions) > 0 {
		if err := json.Unmarshal(req.LegalActions, &legal); err != nil {
			return nil, fmt.Errorf("decode legal UCI moves: %w", err)
		}
	}
	return legal, nil
}

func moveAction(move string) json.RawMessage {
	// The caller has already checked the UCI alphabet with validMove.
	return json.RawMessage(`{"uci":"` + move + `"}`)
}

func displayName(path string) string {
	name := filepath.Base(path)
	switch lower := strings.ToLower(name); {
	case strings.Contains(lower, "stockfish"):
		return "Stockfish"
	case strings.Contains(lower, "pikafish"):
		return "Pikafish"
	default:
		return name
	}
}

type variation struct {
	depth    int
	moves    []string
	cp, mate *int
}

func parseVariation(fields []string) (int, variation) {
	index := 1
	var entry variation
	for i := 1; i < len(fields)-1; i++ {
		switch fields[i] {
		case "string":
			return index, entry
		case "depth", "multipv":
			n, err := strconv.Atoi(fields[i+1])
			if err == nil && fields[i] == "depth" {
				entry.depth = n
			} else if err == nil {
				index = n
			}
			i++
		case "score":
			if i+2 < len(fields) {
				if n, err := strconv.Atoi(fields[i+2]); err == nil {
					switch fields[i+1] {
					case "cp":
						entry.cp = &n
					case "mate":
						entry.mate = &n
					}
				}
				i += 2
			}
		case "pv":
			for _, move := range fields[i+1 : min(i+7, len(fields))] {
				if !validMove(move) {
					break
				}
				entry.moves = append(entry.moves, move)
			}
			return index, entry
		}
	}
	return index, entry
}

func (v variation) hint() bot.HintLine {
	move := v.moves[0]
	line := bot.HintLine{UCI: move, Action: moveAction(move), PV: v.moves, ScoreCP: v.cp, MateIn: v.mate}
	line.Label = move[:2] + "→" + move[2:4]
	if len(move) == 5 {
		line.Label += "=" + strings.ToUpper(move[4:])
	}
	if len(v.moves) >= 2 {
		line.Ponder = v.moves[1]
	}
	switch {
	case v.mate != nil && *v.mate > 0:
		line.Reason = fmt.Sprintf("%d步将杀 · d%d", *v.mate, v.depth)
	case v.mate != nil && *v.mate < 0:
		line.Reason = fmt.Sprintf("防%d步被杀 · d%d", -*v.mate, v.depth)
	case v.cp != nil:
		line.Reason = fmt.Sprintf("%+.2f · d%d", float64(*v.cp)/100, v.depth)
	}
	return line
}

func positionCommand(req bot.DecideRequest) (string, error) {
	var view struct {
		Moves []string `json:"moves"`
	}
	if err := json.Unmarshal(req.View, &view); err != nil {
		return "", fmt.Errorf("decode UCI position: %w", err)
	}
	if len(view.Moves) == 0 {
		return "position startpos", nil
	}
	for _, move := range view.Moves {
		if !validMove(move) {
			return "", errors.New("invalid move in UCI history")
		}
	}
	return "position startpos moves " + strings.Join(view.Moves, " "), nil
}

func validMove(move string) bool {
	if len(move) != 4 && (len(move) != 5 || !strings.ContainsRune("qrbn", rune(move[4]))) {
		return false
	}
	return move[0] >= 'a' && move[0] <= 'i' && move[1] >= '0' && move[1] <= '9' &&
		move[2] >= 'a' && move[2] <= 'i' && move[3] >= '0' && move[3] <= '9'
}

func moveTime(req bot.DecideRequest) int64 {
	level := max(1, min(10, req.Level))
	ms := int64(50 + (level-1)*750/9)
	if req.TimeLeftMs > 0 {
		ms = min(ms, req.TimeLeftMs)
	}
	return ms
}

func (p *Pool) start(ctx context.Context) (*process, error) {
	proc, err := startProcess(p.command(p.config.BinaryPath))
	if err != nil {
		return nil, err
	}
	if err = p.handshake(ctx, proc); err != nil {
		proc.close()
		return nil, fmt.Errorf("UCI handshake: %w", err)
	}
	return proc, nil
}

func (p *Pool) handshake(ctx context.Context, proc *process) error {
	if err := proc.send(ctx, "uci"); err != nil {
		return err
	}
	if _, err := proc.read(ctx, "uciok"); err != nil {
		return err
	}
	for _, option := range []string{
		fmt.Sprintf("setoption name Threads value %d", p.config.Threads),
		fmt.Sprintf("setoption name Hash value %d", p.config.HashMB),
	} {
		if err := proc.send(ctx, option); err != nil {
			return err
		}
	}
	if p.config.EvalFile != "" {
		if err := proc.send(ctx, "setoption name EvalFile value "+p.config.EvalFile); err != nil {
			return err
		}
	}
	return proc.ready(ctx)
}

func (p *Pool) search(ctx context.Context, proc *process, position string, moveMS int64, onInfo func([]string)) ([]string, bool, error) {
	if err := proc.send(ctx, "ucinewgame"); err != nil {
		return nil, false, err
	}
	if err := proc.ready(ctx); err != nil {
		return nil, false, err
	}
	if err := proc.send(ctx, position); err != nil {
		return nil, false, err
	}
	if err := proc.send(ctx, fmt.Sprintf("go movetime %d", moveMS)); err != nil {
		return nil, false, err
	}
	fields, err := proc.read(ctx, "bestmove", onInfo)
	if err != nil {
		if ctx.Err() == nil {
			return nil, false, err
		}
		// The borrower owns the slot until this search ends or the process is killed.
		drain, cancel := context.WithTimeout(p.ctx, 500*time.Millisecond)
		defer cancel()
		if stopErr := proc.send(drain, "stop"); stopErr != nil {
			return nil, false, err
		}
		_, stopErr := proc.read(drain, "bestmove")
		return nil, stopErr == nil, err
	}
	if abort := ctx.Err(); abort != nil {
		return nil, true, abort
	}
	if len(fields) < 2 {
		return nil, true, errors.New("missing UCI bestmove")
	}
	return fields, true, nil
}

type process struct {
	cmd   *exec.Cmd
	in    *os.File
	out   *os.File
	lines chan string
	done  chan struct{}
}

func startProcess(cmd *exec.Cmd) (*process, error) {
	inReader, inWriter, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer func() { _ = inReader.Close() }()
	outReader, outWriter, err := os.Pipe()
	if err != nil {
		_ = inWriter.Close()
		return nil, err
	}
	defer func() { _ = outWriter.Close() }()
	cmd.Stdin, cmd.Stdout = inReader, outWriter
	if err = cmd.Start(); err != nil {
		_ = inWriter.Close()
		_ = outReader.Close()
		return nil, err
	}
	p := &process{cmd: cmd, in: inWriter, out: outReader, lines: make(chan string, 32), done: make(chan struct{})}
	go p.scan()
	return p, nil
}

func (p *process) scan() {
	defer close(p.lines)
	scanner := bufio.NewScanner(p.out)
	scanner.Buffer(make([]byte, 4096), 1024*1024)
	for scanner.Scan() {
		select {
		case <-p.done:
			return
		case p.lines <- scanner.Text():
		}
	}
}

func (p *process) send(ctx context.Context, command string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	deadline, _ := ctx.Deadline()
	if err := p.in.SetWriteDeadline(deadline); err != nil {
		return err
	}
	interrupted := make(chan struct{})
	interrupt := context.AfterFunc(ctx, func() {
		_ = p.in.SetWriteDeadline(time.Now())
		close(interrupted)
	})
	_, err := io.WriteString(p.in, command+"\n")
	if !interrupt() {
		<-interrupted
	}
	// A successful write is still a sent command when cancellation races it.
	return err
}

func (p *process) read(ctx context.Context, want string, onInfo ...func([]string)) ([]string, error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case line, ok := <-p.lines:
			if !ok {
				return nil, fmt.Errorf("UCI output closed while waiting for %s", want)
			}
			fields := strings.Fields(line)
			if len(fields) > 0 && fields[0] == want {
				return fields, nil
			}
			if len(fields) > 0 && fields[0] == "info" && len(onInfo) > 0 && onInfo[0] != nil {
				onInfo[0](fields)
			}
		}
	}
}

func (p *process) ready(ctx context.Context) error {
	if err := p.send(ctx, "isready"); err != nil {
		return err
	}
	_, err := p.read(ctx, "readyok")
	return err
}

func (p *process) close() {
	close(p.done)
	_ = p.in.Close()
	_ = p.out.Close()
	_ = p.cmd.Process.Kill()
	_ = p.cmd.Wait()
}
