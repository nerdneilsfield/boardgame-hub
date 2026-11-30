// Package uci shares Stockfish- and Pikafish-compatible UCI subprocesses.
package uci

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"math"
	"math/rand/v2"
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
	profile := profileFor(req.Level, len(legal))
	var best []string
	picked := make([]candidate, 0, profile.multiPV)
	err = p.withProcess(ctx, func(ctx context.Context, proc *process) (bool, error) {
		best, picked = nil, nil
		if setErr := proc.applyStrength(ctx, profile); setErr != nil {
			return false, setErr
		}
		fields, clean, searchErr := p.search(ctx, proc, position, profile.goCommand(req), func(info []string) {
			_, entry := parseVariation(info)
			if len(entry.moves) > 0 {
				picked = append(picked, candidate{move: entry.moves[0], depth: entry.depth, cp: entry.cp, mate: entry.mate})
			}
		})
		best = fields
		if !clean {
			return false, searchErr
		}
		return proc.release(p.ctx, profile.multiPV > 1)
	})
	if err != nil {
		return nil, err
	}
	allowed := func(m string) bool {
		return validMove(m) && (len(req.LegalActions) == 0 || slices.Contains(legal, m))
	}
	if move := profile.pick(picked, best, allowed, position, req); move != "" {
		return moveAction(move), nil
	}
	got := "(none)"
	if len(best) >= 2 {
		got = strconv.Quote(best[1])
	}
	return nil, fmt.Errorf("engine returned no legal move: %s", got)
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
	// Tactical Assist is always full strength, whatever the previous bot call left behind.
	profile := profileFor(5, len(legal))
	profile.multiPV = multiPV
	entries := make([]variation, multiPV)
	var best []string
	err = p.withProcess(ctx, func(ctx context.Context, proc *process) (bool, error) {
		if setErr := proc.applyStrength(ctx, profile); setErr != nil {
			return false, setErr
		}
		fields, clean, searchErr := p.search(ctx, proc, position, "go movetime "+strconv.FormatInt(moveMS, 10), func(info []string) {
			index, entry := parseVariation(info)
			if index >= 1 && index <= multiPV && len(entry.moves) > 0 && entry.depth >= entries[index-1].depth {
				entries[index-1] = entry
			}
		})
		best = fields
		if !clean {
			return false, searchErr
		}
		// Whatever MultiPV this call needed, the slot goes back single-PV.
		return proc.release(p.ctx, proc.caps.hasMultiPV)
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

// strengthTier maps the room's bot level onto the five calibrated tiers.
// Levels above 5 keep full strength and only gain thinking time.
func strengthTier(level int) int {
	return max(1, min(5, level))
}

// strengthProfile is one calibrated tier. Levels 1 and 2 search a shallow,
// clean ordering on purpose and take their weakness from a temperature sample;
// levels 3 and 4 trust the engine's own Elo or skill limiter; level 5 is full strength.
type strengthProfile struct {
	tier        int
	multiPV     int
	limitElo    int // 0 leaves UCI_LimitStrength off
	skill       int // written only when the engine advertises Skill Level
	goDepth     int // 0 means no depth limit
	moveMS      int64
	topK        int     // candidates kept before sampling; 0 plays the best move
	windowCP    int     // drop candidates this much worse than the best line
	filterLoss  bool    // drop lines that walk into a forced loss when safer ones exist
	temperature float64 // softmax temperature in centipawns; 0 is greedy
}

// profileMS scales thinking time linearly from the tier's base at level 5 to
// 800ms at level 10.
func profileMS(tier int, level int) int64 {
	base := int64([]int{25, 45, 120, 260, 500}[tier-1])
	if tier < 5 || level <= 5 {
		return base
	}
	return base + (800-base)*int64(min(10, level)-5)/5
}

func profileFor(level, legalCount int) strengthProfile {
	tier := strengthTier(level)
	p := strengthProfile{tier: tier, multiPV: 1, moveMS: profileMS(tier, level)}
	switch tier {
	case 1:
		p.multiPV, p.goDepth, p.topK, p.temperature, p.filterLoss = 5, 1, 5, 260, true
	case 2:
		p.multiPV, p.goDepth, p.topK, p.windowCP, p.temperature = 3, 2, 3, 350, 140
	case 3:
		// Stockfish's Elo limiter only adds noise of this same size, so every
		// weak tier shares one ruler: a deeper clean ranking plus a cooler sample.
		p.skill, p.limitElo = 5, 1450
		p.multiPV, p.topK, p.windowCP, p.temperature = 3, 3, 100, 45
	case 4:
		p.skill, p.limitElo = 13, 2050
		p.multiPV, p.topK, p.windowCP, p.temperature = 2, 2, 70, 22
	case 5:
		p.skill = -1 // maxSkill
	}
	if legalCount > 0 {
		p.multiPV = min(p.multiPV, legalCount)
	}
	return p
}

// goCommand honours the caller's remaining clock, which always wins over the tier.
func (p strengthProfile) goCommand(req bot.DecideRequest) string {
	ms := p.moveMS
	if req.TimeLeftMs > 0 {
		ms = min(ms, req.TimeLeftMs)
	}
	if p.goDepth > 0 {
		return fmt.Sprintf("go depth %d movetime %d", p.goDepth, ms)
	}
	return "go movetime " + strconv.FormatInt(ms, 10)
}

// candidate is one MultiPV line as the engine reported it.
type candidate struct {
	move  string
	depth int
	cp    *int
	mate  *int
}

// pick chooses the move for tiers 1 and 2: drop forced losses while a safer
// line exists, drop gross blunders, then sample the survivors with a softmax.
// Tiers 3 to 5 play bestmove. When the engine published no usable line the
// bestmove is the answer.
func (p strengthProfile) pick(lines []candidate, best []string, allowed func(string) bool, position string, req bot.DecideRequest) string {
	fallback := ""
	if len(best) >= 2 && allowed(best[1]) {
		fallback = best[1]
	}
	if p.topK == 0 {
		return fallback
	}
	// The engine reprints the whole ranking once per depth; only the deepest
	// completed round is a usable ordering, and its lines arrive best first.
	deepest := 0
	for _, c := range lines {
		deepest = max(deepest, c.depth)
	}
	pool := make([]candidate, 0, p.topK)
	for _, c := range lines {
		if c.depth != deepest || !allowed(c.move) || slices.ContainsFunc(pool, func(o candidate) bool { return o.move == c.move }) {
			continue
		}
		pool = append(pool, c)
		if len(pool) == p.topK {
			break
		}
	}
	if len(pool) <= 1 {
		if len(pool) == 1 {
			return pool[0].move
		}
		return fallback
	}
	// MultiPV lines arrive best first, so the leading line sets the bar.
	if p.filterLoss && pool[0].mate != nil && *pool[0].mate < 0 {
		if safer := slices.DeleteFunc(slices.Clone(pool), func(c candidate) bool { return c.mate != nil && *c.mate < 0 }); len(safer) > 0 {
			pool = safer
		}
	}
	if p.windowCP > 0 && pool[0].cp != nil {
		bar := *pool[0].cp
		pool = slices.DeleteFunc(pool, func(c candidate) bool { return c.cp != nil && *c.cp < bar-p.windowCP })
	}
	if len(pool) <= 1 {
		return pool[0].move
	}
	return pool[sampleMove(pool, p.temperature, position, req)].move
}

// sampleMove draws from a softmax over centipawn scores with a per-request
// PRNG. A line without a cp score counts as the best line's score, so an
// unscored candidate is neither always nor never chosen.
func sampleMove(pool []candidate, temperature float64, position string, req bot.DecideRequest) int {
	if temperature <= 0 {
		return 0
	}
	score := func(c candidate) int {
		switch {
		case c.cp != nil:
			return *c.cp
		case c.mate != nil:
			return map[bool]int{true: 100000, false: -100000}[*c.mate > 0]
		}
		if pool[0].cp != nil {
			return *pool[0].cp
		}
		return 0
	}
	top := float64(score(pool[0]))
	weights := make([]float64, len(pool))
	total := 0.0
	for i, c := range pool {
		weights[i] = math.Exp((float64(score(c)) - top) / temperature)
		total += weights[i]
	}
	// Seeded from the position so equal scores still spread across a room, and
	// mixed with time entropy so the same position is not replayed identically.
	rng := rand.New(rand.NewPCG(requestSeed(position, req), uint64(time.Now().UnixNano())^uint64(os.Getpid())))
	draw := rng.Float64() * total
	for i, w := range weights {
		draw -= w
		if draw <= 0 {
			return i
		}
	}
	return len(pool) - 1
}

// requestSeed hashes the position and seat for the per-request PRNG.
func requestSeed(position string, req bot.DecideRequest) uint64 {
	h := fnv.New64a()
	for _, part := range []string{position, string(req.SeatID), string(req.View)} {
		_, _ = h.Write([]byte(part))
		_, _ = h.Write([]byte{0})
	}
	return h.Sum64()
}

// applyStrength sends only the knobs this engine advertised. UCI_Elo goes out
// last because Stockfish lets a later Skill Level override the Elo limiter.
func (p *process) applyStrength(ctx context.Context, cfg strengthProfile) error {
	c := &p.caps
	if c.hasLimitStrength {
		value := "false"
		if cfg.limitElo > 0 && c.hasElo {
			value = "true"
		}
		if err := p.send(ctx, "setoption name UCI_LimitStrength value "+value); err != nil {
			return err
		}
	}
	if c.hasElo && cfg.limitElo > 0 {
		elo := max(c.minElo, min(c.maxElo, cfg.limitElo))
		if err := p.send(ctx, fmt.Sprintf("setoption name UCI_Elo value %d", elo)); err != nil {
			return err
		}
	}
	if c.hasSkillLevel {
		skill := cfg.skill
		switch {
		case skill < 0:
			skill = c.maxSkill
		case cfg.limitElo > 0 && c.hasElo && c.hasLimitStrength:
			// Elo limiting is in charge; restore full skill so it is the limiter that weakens.
			skill = c.maxSkill
		default:
			skill = max(c.minSkill, min(c.maxSkill, skill))
		}
		if err := p.send(ctx, fmt.Sprintf("setoption name Skill Level value %d", skill)); err != nil {
			return err
		}
	}
	if c.hasMultiPV {
		if err := p.send(ctx, fmt.Sprintf("setoption name MultiPV value %d", cfg.multiPV)); err != nil {
			return err
		}
	}
	return nil
}

// release returns a borrowed slot with a single-PV engine: any search that
// raised MultiPV resets it and waits for readyok first.
func (p *process) release(poolCtx context.Context, resetMultiPV bool) (bool, error) {
	if !resetMultiPV || !p.caps.hasMultiPV {
		return true, nil
	}
	// A drained search may have expired, but the next borrower still needs a
	// single-PV engine. Only return the process after readyok.
	resetCtx, cancel := context.WithTimeout(poolCtx, 500*time.Millisecond)
	defer cancel()
	err := p.send(resetCtx, "setoption name MultiPV value 1")
	if err == nil {
		err = p.ready(resetCtx)
	}
	return err == nil, err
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
	// Every option line precedes uciok, so the capabilities are complete here.
	if _, err := proc.read(ctx, "uciok", func(fields []string) {
		if fields[0] == "option" {
			proc.caps.parseOption(fields)
		}
	}); err != nil {
		return err
	}
	for _, option := range []struct {
		name, line string
	}{
		{"Threads", fmt.Sprintf("setoption name Threads value %d", p.config.Threads)},
		{"Hash", fmt.Sprintf("setoption name Hash value %d", p.config.HashMB)},
		{"EvalFile", "setoption name EvalFile value " + p.config.EvalFile},
	} {
		// A minimal engine that lists no options gets no setoption lines at all.
		if !proc.caps.hasOption(option.name) {
			continue
		}
		if err := proc.send(ctx, option.line); err != nil {
			return err
		}
	}
	return proc.ready(ctx)
}

func (p *Pool) search(ctx context.Context, proc *process, position, goCommand string, onInfo func([]string)) ([]string, bool, error) {
	if err := proc.send(ctx, "ucinewgame"); err != nil {
		return nil, false, err
	}
	if err := proc.ready(ctx); err != nil {
		return nil, false, err
	}
	if err := proc.send(ctx, position); err != nil {
		return nil, false, err
	}
	if err := proc.send(ctx, goCommand); err != nil {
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
	caps  engineCaps
}

// hasOption reports whether the engine listed this option in its uci reply.
func (c *engineCaps) hasOption(name string) bool { return slices.Contains(c.options, name) }

// engineCaps records which strength knobs the engine advertised in its uci reply.
// A minimal fake engine that lists no options must never receive setoption lines
// for them, so every knob is opt-in on what was actually parsed.
type engineCaps struct {
	options          []string
	hasSkillLevel    bool
	minSkill         int
	maxSkill         int
	hasLimitStrength bool
	hasElo           bool
	minElo           int
	maxElo           int
	hasMultiPV       bool
}

// parseOption reads one "option name ..." line from the uci handshake.
func (c *engineCaps) parseOption(fields []string) {
	if len(fields) < 2 || fields[1] != "name" {
		return
	}
	rest := fields[2:]
	nameEnd := slices.Index(rest, "type")
	if nameEnd < 0 {
		return
	}
	name := strings.Join(rest[:nameEnd], " ")
	attrs := map[string]string{}
	for i := nameEnd; i+1 < len(rest); i += 2 {
		attrs[rest[i]] = rest[i+1]
	}
	num := func(key string) (int, bool) {
		n, err := strconv.Atoi(attrs[key])
		return n, err == nil
	}
	c.options = append(c.options, name)
	switch name {
	case "Skill Level":
		c.hasSkillLevel = true
		c.minSkill, _ = num("min")
		c.maxSkill, _ = num("max")
	case "UCI_LimitStrength":
		c.hasLimitStrength = true
	case "UCI_Elo":
		c.hasElo = true
		c.minElo, _ = num("min")
		c.maxElo, _ = num("max")
	case "MultiPV":
		c.hasMultiPV = true
	}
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
			// Callers opt in to the lines they care about: info lines feed a
			// running search, option lines feed the handshake capability scan.
			if len(fields) > 0 && len(onInfo) > 0 && onInfo[0] != nil {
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
