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
	"slices"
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
	var legal []string
	if len(req.LegalActions) > 0 {
		if err = json.Unmarshal(req.LegalActions, &legal); err != nil {
			return nil, fmt.Errorf("decode legal UCI moves: %w", err)
		}
	}

	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil, errors.New("UCI pool closed")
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
		return nil, budget.Err()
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
	if err = budget.Err(); err != nil {
		reusable = true
		return nil, err
	}
	if proc == nil {
		proc, err = p.start(budget)
		if err != nil {
			return nil, err
		}
	}

	move, reusable, err := p.search(budget, proc, position, moveTime(req))
	if err != nil {
		return nil, err
	}
	if !validMove(move) || (len(req.LegalActions) > 0 && !slices.Contains(legal, move)) {
		return nil, fmt.Errorf("engine returned no legal move: %q", move)
	}
	return json.Marshal(struct {
		UCI string `json:"uci"`
	}{move})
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

func (p *Pool) search(ctx context.Context, proc *process, position string, moveMS int64) (string, bool, error) {
	if err := proc.send(ctx, "ucinewgame"); err != nil {
		return "", false, err
	}
	if err := proc.ready(ctx); err != nil {
		return "", false, err
	}
	if err := proc.send(ctx, position); err != nil {
		return "", false, err
	}
	if err := proc.send(ctx, fmt.Sprintf("go movetime %d", moveMS)); err != nil {
		return "", false, err
	}
	fields, err := proc.read(ctx, "bestmove")
	if err != nil {
		if ctx.Err() == nil {
			return "", false, err
		}
		// The borrower owns the slot until this search ends or the process is killed.
		drain, cancel := context.WithTimeout(p.ctx, 500*time.Millisecond)
		defer cancel()
		if stopErr := proc.send(drain, "stop"); stopErr != nil {
			return "", false, err
		}
		_, stopErr := proc.read(drain, "bestmove")
		return "", stopErr == nil, err
	}
	if abort := ctx.Err(); abort != nil {
		return "", true, abort
	}
	if len(fields) < 2 {
		return "", true, errors.New("missing UCI bestmove")
	}
	return fields[1], true, nil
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

func (p *process) read(ctx context.Context, want string) ([]string, error) {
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
