package holdem

import (
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"slices"
	"strconv"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
)

const (
	phasePreflop  = "preflop"
	phaseFlop     = "flop"
	phaseTurn     = "turn"
	phaseRiver    = "river"
	phaseShowdown = "showdown"
	phaseFinished = "finished"

	minSeats = 2
	maxSeats = 6

	defaultStartingStack = 1000
	minStartingStack     = 200
	maxStartingStack     = 100000
	defaultSmallBlind    = 10
	defaultBigBlind      = 20
	escalationHands      = 6
)

var bettingPhases = []string{phasePreflop, phaseFlop, phaseTurn, phaseRiver}

type rules struct{}

// New returns a stateless Texas Hold'em engine.
func New() engine.GameEngine { return rules{} }

// RuleConfig configures a new tournament.
type RuleConfig struct {
	StartingStack   int  `json:"startingStack,omitempty"`
	SmallBlind      int  `json:"smallBlind,omitempty"`
	BigBlind        int  `json:"bigBlind,omitempty"`
	BlindEscalation bool `json:"blindEscalation,omitempty"`
}

func (cfg RuleConfig) resolve() (RuleConfig, error) {
	cfg.StartingStack = cmp.Or(cfg.StartingStack, defaultStartingStack)
	cfg.SmallBlind = cmp.Or(cfg.SmallBlind, defaultSmallBlind)
	cfg.BigBlind = cmp.Or(cfg.BigBlind, defaultBigBlind)
	switch {
	case cfg.StartingStack < minStartingStack || cfg.StartingStack > maxStartingStack:
		return RuleConfig{}, errors.New("startingStack must be within 200..100000")
	case cfg.SmallBlind < 1 || cfg.BigBlind < cfg.SmallBlind:
		return RuleConfig{}, errors.New("bigBlind must be at least smallBlind")
	case cfg.BigBlind >= cfg.StartingStack:
		return RuleConfig{}, errors.New("bigBlind must be smaller than startingStack")
	}
	return cfg, nil
}

// blindsAt returns the blinds in force for a hand number, doubling every
// escalationHands hands when escalation is enabled.
func (cfg RuleConfig) blindsAt(handNumber int) (int, int) {
	mult := 1
	if cfg.BlindEscalation {
		mult = 1 << uint(max(0, (handNumber-1)/escalationHands))
	}
	return cfg.SmallBlind * mult, cfg.BigBlind * mult
}

// state is the complete authoritative snapshot of one tournament.
type state struct {
	Seats           []engine.SeatID `json:"seats"`
	Stacks          []int           `json:"stacks"`
	StreetBet       []int           `json:"streetBet"`
	TotalBet        []int           `json:"totalBet"`
	Folded          []bool          `json:"folded"`
	AllIn           []bool          `json:"allIn"`
	Eliminated      []bool          `json:"eliminated"`
	LastAction      []string        `json:"lastAction"`
	Hole            [][]Card        `json:"hole"`
	Board           []Card          `json:"board"`
	Deck            []Card          `json:"deck"`
	DeckPos         int             `json:"deckPos"`
	HandNumber      int             `json:"handNumber"`
	Phase           string          `json:"phase"`
	Turn            int             `json:"turn"`
	DealerIdx       int             `json:"dealerIdx"`
	SmallBlindIdx   int             `json:"smallBlindIdx"`
	BigBlindIdx     int             `json:"bigBlindIdx"`
	SmallBlind      int             `json:"smallBlind"`
	BigBlind        int             `json:"bigBlind"`
	CurrentBet      int             `json:"currentBet"`
	MinRaise        int             `json:"minRaise"`
	ActedThisStreet []bool          `json:"actedThisStreet"`
	Actions         []handAction    `json:"handActions"`
	Showdown        *showdownResult `json:"showdown"`
	// SettledPot remembers the last pot for display after it was paid out;
	// it is not counted in TotalChips because the chips are back in stacks.
	SettledPot int             `json:"settledPot,omitempty"`
	Winners    []engine.SeatID `json:"winners"`
	Config     RuleConfig      `json:"config"`
	DealKey    [32]byte        `json:"dealKey"`
}

type handAction struct {
	Street string        `json:"street"`
	Seat   engine.SeatID `json:"seat"`
	Type   string        `json:"type"`
	Amount int           `json:"amount,omitempty"`
	Label  string        `json:"label"`
}

type showdownResult struct {
	WinByFold bool                     `json:"winByFold"`
	Winners   []winnerView             `json:"winners"`
	Revealed  map[engine.SeatID][]Card `json:"revealedHands"`
	Pots      []potView                `json:"pots"`
}

type winnerView struct {
	Seat     engine.SeatID `json:"seat"`
	Amount   int           `json:"amount"`
	HandName string        `json:"handName"`
	BestFive []Card        `json:"bestFive"`
}

type potView struct {
	Amount   int             `json:"amount"`
	Eligible []engine.SeatID `json:"eligible"`
}

type action struct {
	Type   string `json:"type"`
	Amount int    `json:"amount,omitempty"`
}

type event struct {
	Type   string        `json:"type"`
	Street string        `json:"street,omitempty"`
	Seat   engine.SeatID `json:"seat,omitempty"`
	Action string        `json:"action,omitempty"`
	Label  string        `json:"label,omitempty"`
	Board  []Card        `json:"board,omitempty"`
	Phase  string        `json:"phase,omitempty"`
}

// seatPlayer is the per-seat public player block.
type seatPlayer struct {
	Stack      int    `json:"stack"`
	StreetBet  int    `json:"streetBet"`
	TotalBet   int    `json:"totalBet"`
	Folded     bool   `json:"folded"`
	AllIn      bool   `json:"allIn"`
	Eliminated bool   `json:"eliminated"`
	LastAction string `json:"lastAction"`
}

type handView struct {
	Category string `json:"category"`
	Name     string `json:"name"`
	Score    int64  `json:"score"`
}

type playerView struct {
	Phase          string                       `json:"phase"`
	HandNumber     int                          `json:"handNumber"`
	Seats          []engine.SeatID              `json:"seats"`
	ActivePlayers  []engine.SeatID              `json:"activePlayers"`
	DealerSeat     engine.SeatID                `json:"dealerSeat,omitempty"`
	SmallBlindSeat engine.SeatID                `json:"smallBlindSeat,omitempty"`
	BigBlindSeat   engine.SeatID                `json:"bigBlindSeat,omitempty"`
	SmallBlind     int                          `json:"smallBlind"`
	BigBlind       int                          `json:"bigBlind"`
	Pot            int                          `json:"pot"`
	Pots           []potView                    `json:"pots"`
	CurrentBet     int                          `json:"currentBet"`
	MinRaise       int                          `json:"minRaise"`
	Community      []Card                       `json:"community"`
	Hand           []Card                       `json:"hand"`
	Hands          map[engine.SeatID][]Card     `json:"hands,omitempty"`
	HandCounts     map[engine.SeatID]int        `json:"handCounts"`
	Players        map[engine.SeatID]seatPlayer `json:"players"`
	MyBestHand     *handView                    `json:"myBestHand,omitempty"`
	Showdown       *showdownResult              `json:"showdown,omitempty"`
	HandActions    []handAction                 `json:"handActions"`
	Winners        []engine.SeatID              `json:"winners,omitempty"`
}

// actionHints mirrors the JSON contract for LegalActions.
type actionHints struct {
	Phase       string `json:"phase"`
	CanFold     bool   `json:"canFold"`
	CanCheck    bool   `json:"canCheck"`
	CanCall     bool   `json:"canCall"`
	CallAmount  int    `json:"callAmount"`
	CanRaise    bool   `json:"canRaise"`
	MinRaiseTo  int    `json:"minRaiseTo"`
	MaxRaiseTo  int    `json:"maxRaiseTo"`
	CanAllIn    bool   `json:"canAllIn"`
	CanNextHand bool   `json:"canNextHand"`
}

func (rules) ID() string      { return "texas_holdem" }
func (rules) MinPlayers() int { return minSeats }
func (rules) MaxPlayers() int { return maxSeats }

func (rules) Init(config json.RawMessage, seats []engine.SeatID, seed []byte) (engine.GameState, error) {
	var cfg RuleConfig
	if len(config) != 0 {
		if err := json.Unmarshal(config, &cfg); err != nil {
			return nil, err
		}
	}
	resolved, err := cfg.resolve()
	if err != nil {
		return nil, err
	}
	if len(seats) < minSeats || len(seats) > maxSeats {
		return nil, errors.New("texas hold'em requires 2..6 seats")
	}
	for i, seat := range seats {
		if seat == "" || slices.Contains(seats[:i], seat) {
			return nil, errors.New("seats must be distinct and non-empty")
		}
	}
	key := sha256.Sum256(seed)
	s := state{
		Seats:      slices.Clone(seats),
		Config:     resolved,
		DealKey:    key,
		DealerIdx:  -1,
		Turn:       -1,
		Winners:    []engine.SeatID{},
		Phase:      phasePreflop,
		CurrentBet: 0,
	}
	s.Stacks = make([]int, len(seats))
	s.Eliminated = make([]bool, len(seats))
	for i := range s.Stacks {
		s.Stacks[i] = resolved.StartingStack
	}
	s.resetStreet()
	s.startHand()
	return &s, nil
}

// ---- seat index helpers ----

func (s *state) index(seat engine.SeatID) int { return slices.Index(s.Seats, seat) }

func (s *state) hasChips(i int) bool { return !s.Eliminated[i] && s.Stacks[i] > 0 }

func (s *state) nextWithChips(after int) int {
	for step := 1; step <= len(s.Seats); step++ {
		i := (after + step) % len(s.Seats)
		if s.hasChips(i) {
			return i
		}
	}
	return -1
}

// canAct reports whether a seat may still put chips in on this street.
func (s *state) canAct(i int) bool { return !s.Folded[i] && !s.AllIn[i] && s.hasChips(i) }

func (s *state) nextToAct(after int) int {
	for step := 1; step <= len(s.Seats); step++ {
		i := (after + step) % len(s.Seats)
		if s.canAct(i) {
			return i
		}
	}
	return -1
}

func (s *state) countNonFolded() int {
	n := 0
	for i := range s.Seats {
		if !s.Folded[i] && !s.Eliminated[i] {
			n++
		}
	}
	return n
}

func (s *state) countCanAct() int {
	n := 0
	for i := range s.Seats {
		if s.canAct(i) {
			n++
		}
	}
	return n
}

func (s *state) potTotal() int {
	total := 0
	for _, amount := range s.TotalBet {
		total += amount
	}
	return total
}

// TotalChips is the invariant check: chips in stacks plus chips still owed to
// the pot. Once a pot has been paid out its chips are already back in stacks,
// so SettledPot is subtracted.
func (s *state) TotalChips() int {
	total := s.potTotal() - s.SettledPot
	for _, stack := range s.Stacks {
		total += stack
	}
	return total
}

func (s *state) resetStreet() {
	n := len(s.Seats)
	s.StreetBet = make([]int, n)
	s.ActedThisStreet = make([]bool, n)
	s.CurrentBet = 0
	s.MinRaise = max(s.BigBlind, 1)
}

// ---- hand lifecycle ----

func (s *state) startHand() {
	s.HandNumber++
	if len(s.Eliminated) != len(s.Seats) {
		s.Eliminated = make([]bool, len(s.Seats))
	}
	eligible := make([]int, 0, len(s.Seats))
	for i := range s.Seats {
		if s.hasChips(i) {
			eligible = append(eligible, i)
		}
	}
	if len(eligible) <= 1 {
		s.Phase = phaseFinished
		s.Turn = -1
		s.Winners = []engine.SeatID{}
		if len(eligible) == 1 {
			s.Winners = []engine.SeatID{s.Seats[eligible[0]]}
		}
		return
	}

	if s.DealerIdx < 0 {
		rng := rand.New(rand.NewChaCha8(s.DealKey))
		s.DealerIdx = eligible[rng.IntN(len(eligible))]
	} else {
		s.DealerIdx = s.nextWithChips(s.DealerIdx)
	}

	s.SmallBlind, s.BigBlind = s.Config.blindsAt(s.HandNumber)
	s.Folded = make([]bool, len(s.Seats))
	s.AllIn = make([]bool, len(s.Seats))
	s.TotalBet = make([]int, len(s.Seats))
	s.LastAction = make([]string, len(s.Seats))
	s.Hole = make([][]Card, len(s.Seats))
	s.Actions = []handAction{}
	s.Showdown = nil
	s.SettledPot = 0
	s.Winners = []engine.SeatID{}
	s.Board = []Card{}
	s.DeckPos = 0
	s.resetStreet()

	if len(eligible) == 2 {
		// Heads-up: the dealer posts the small blind and acts first preflop.
		s.SmallBlindIdx = s.DealerIdx
		s.BigBlindIdx = s.nextWithChips(s.SmallBlindIdx)
	} else {
		s.SmallBlindIdx = s.nextWithChips(s.DealerIdx)
		s.BigBlindIdx = s.nextWithChips(s.SmallBlindIdx)
	}

	s.Deck = NewDeck(handSeed(s.DealKey, s.HandNumber))
	// Deal two cards to each seat, starting immediately left of the dealer.
	for round := 0; round < 2; round++ {
		for step := 1; step <= len(s.Seats); step++ {
			i := (s.DealerIdx + step) % len(s.Seats)
			if !s.hasChips(i) {
				continue
			}
			s.Hole[i] = append(s.Hole[i], s.Deck[s.DeckPos])
			s.DeckPos++
		}
	}

	s.postBlind(s.SmallBlindIdx, s.SmallBlind)
	s.postBlind(s.BigBlindIdx, s.BigBlind)
	s.CurrentBet = max(s.StreetBet[s.SmallBlindIdx], s.StreetBet[s.BigBlindIdx])
	s.MinRaise = s.BigBlind
	s.Phase = phasePreflop
	// Preflop action starts left of the big blind, which is the dealer in a
	// heads-up game and UTG otherwise.
	s.Turn = s.BigBlindIdx
	s.proceed()
}

func (s *state) postBlind(i, amount int) {
	pay := min(amount, s.Stacks[i])
	s.Stacks[i] -= pay
	s.StreetBet[i] += pay
	s.TotalBet[i] += pay
	if s.Stacks[i] == 0 {
		s.AllIn[i] = true
	}
	s.LastAction[i] = "盲注 " + strconv.Itoa(pay)
}

// ---- street progress ----

func (s *state) streetComplete() bool {
	for i := range s.Seats {
		if !s.canAct(i) {
			continue
		}
		if !s.ActedThisStreet[i] || s.StreetBet[i] != s.CurrentBet {
			return false
		}
	}
	return true
}

// proceed advances the hand until somebody must act or the hand settles.
func (s *state) proceed() {
	for {
		if s.Phase == phaseShowdown || s.Phase == phaseFinished {
			return
		}
		if s.countNonFolded() <= 1 {
			s.finishByFold()
			return
		}
		if !s.streetComplete() {
			s.Turn = s.nextToAct(s.Turn)
			if s.Turn >= 0 {
				return
			}
			// Nobody can act any more: everyone is all-in.
			s.runout()
			return
		}
		if s.countCanAct() <= 1 {
			s.runout()
			return
		}
		if !s.nextStreet() {
			return
		}
		s.Turn = s.DealerIdx
	}
}

func (s *state) nextStreet() bool {
	switch s.Phase {
	case phasePreflop:
		s.Phase = phaseFlop
		s.dealBoard(3)
	case phaseFlop:
		s.Phase = phaseTurn
		s.dealBoard(1)
	case phaseTurn:
		s.Phase = phaseRiver
		s.dealBoard(1)
	default:
		s.settleShowdown(false)
		return false
	}
	s.resetStreet()
	return true
}

func (s *state) dealBoard(n int) {
	for k := 0; k < n && s.DeckPos < len(s.Deck); k++ {
		s.Board = append(s.Board, s.Deck[s.DeckPos])
		s.DeckPos++
	}
}

func (s *state) runout() {
	for len(s.Board) < 5 {
		s.dealBoard(1)
	}
	s.settleShowdown(false)
}

func (s *state) finishByFold() {
	s.settleShowdown(true)
}

func (s *state) finalists() []int {
	out := make([]int, 0, len(s.Seats))
	for i := range s.Seats {
		if !s.Folded[i] && !s.Eliminated[i] {
			out = append(out, i)
		}
	}
	return out
}

func (s *state) scoresFor(indices []int) handScores {
	scores := make(handScores, len(indices))
	for _, i := range indices {
		cards := append(slices.Clone(s.Hole[i]), s.Board...)
		if len(cards) < 5 {
			continue
		}
		scores[s.Seats[i]] = EvaluateBest(cards)
	}
	return scores
}

func (s *state) settleShowdown(winByFold bool) {
	order := slices.Clone(s.Seats)
	folded := make(map[engine.SeatID]bool, len(s.Seats))
	contrib := make(map[engine.SeatID]int, len(s.Seats))
	for i, seat := range s.Seats {
		// An eliminated seat was never dealt into this hand: it must count as
		// folded, otherwise the fold-pot fallback can pay it chips back.
		folded[seat] = s.Folded[i] || s.Eliminated[i]
		contrib[seat] = s.TotalBet[i]
	}

	indices := s.finalists()
	set := settlePots(order, contrib, folded, s.Seats[s.DealerIdx], s.scoresFor(indices))
	for seat, amount := range set.Awards {
		s.Stacks[s.index(seat)] += amount
	}

	showdown := &showdownResult{
		WinByFold: winByFold,
		Winners:   []winnerView{},
		Revealed:  map[engine.SeatID][]Card{},
		Pots:      make([]potView, 0, len(set.Pots)),
	}
	scores := s.scoresFor(indices)
	type award struct {
		seat   engine.SeatID
		amount int
	}
	awards := make([]award, 0, len(set.Awards))
	for seat, amount := range set.Awards {
		awards = append(awards, award{seat, amount})
	}
	slices.SortFunc(awards, func(a, b award) int {
		if a.amount != b.amount {
			return b.amount - a.amount
		}
		return s.index(a.seat) - s.index(b.seat)
	})
	for _, a := range awards {
		w := winnerView{Seat: a.seat, Amount: a.amount}
		if rank, ok := scores[a.seat]; ok {
			w.HandName = rank.Name
			if !winByFold {
				w.BestFive = slices.Clone(rank.BestFive)
			}
		}
		showdown.Winners = append(showdown.Winners, w)
	}
	for _, pot := range set.Pots {
		showdown.Pots = append(showdown.Pots, potView{Amount: pot.Amount, Eligible: pot.Winners})
	}
	if !winByFold {
		for _, i := range indices {
			showdown.Revealed[s.Seats[i]] = slices.Clone(s.Hole[i])
		}
	}

	for i := range s.Seats {
		if s.Stacks[i] == 0 {
			s.Eliminated[i] = true
		}
	}
	s.Showdown = showdown
	// SettledPot records the pot that was just paid out. TotalBet keeps its
	// values so the UI can still show what each seat put in, and TotalChips
	// subtracts SettledPot so the paid chips are not counted twice.
	s.SettledPot = set.Total
	s.Phase = phaseShowdown
	s.Turn = -1

	remaining := 0
	last := -1
	for i := range s.Seats {
		if s.Stacks[i] > 0 {
			remaining++
			last = i
		}
	}
	if remaining <= 1 {
		s.Phase = phaseFinished
		s.Winners = []engine.SeatID{}
		if last >= 0 {
			s.Winners = []engine.SeatID{s.Seats[last]}
		}
	}
}

// nextHandSeat is the placeholder active seat while waiting for the next hand.
func (s *state) nextHandSeat() int {
	if s.Phase != phaseShowdown {
		return -1
	}
	return s.nextWithChips(s.DealerIdx)
}

func (s state) ActivePlayers() []engine.SeatID {
	switch s.Phase {
	case phaseFinished:
		return []engine.SeatID{}
	case phaseShowdown:
		if i := s.nextHandSeat(); i >= 0 {
			return []engine.SeatID{s.Seats[i]}
		}
		return []engine.SeatID{}
	default:
		if s.Turn >= 0 && s.canAct(s.Turn) {
			return []engine.SeatID{s.Seats[s.Turn]}
		}
		return []engine.SeatID{}
	}
}

// ---- action handling ----

func (s *state) toCall(i int) int { return max(0, s.CurrentBet-s.StreetBet[i]) }

func (s *state) maxTotal(i int) int { return s.StreetBet[i] + s.Stacks[i] }

func (s *state) canRaise(i int) bool {
	if s.StreetBet[i]+s.Stacks[i] <= s.CurrentBet {
		return false
	}
	if s.Stacks[i] <= s.toCall(i) {
		return false
	}
	// A short all-in does not reopen betting for players who already acted.
	return !s.ActedThisStreet[i]
}

func (s *state) minRaiseTo(i int) int {
	floor := s.CurrentBet + s.MinRaise
	return min(floor, s.maxTotal(i))
}

func (s *state) legalEvent(viewer engine.SeatID, data json.RawMessage) (event, error) {
	var a action
	if err := json.Unmarshal(data, &a); err != nil {
		return event{}, err
	}
	i := s.index(viewer)
	if i < 0 {
		return event{}, errors.New("unknown seat")
	}

	if s.Phase == phaseShowdown && a.Type == "next_hand" {
		if s.Eliminated[i] || s.Stacks[i] <= 0 {
			return event{}, errors.New("eliminated seats cannot start the next hand")
		}
		return event{Type: "next_hand", Seat: viewer, Phase: phaseShowdown}, nil
	}
	if !slices.Contains(bettingPhases, s.Phase) {
		return event{}, errors.New("no betting is allowed in this phase")
	}
	if !s.canAct(i) || s.Turn != i {
		return event{}, errors.New("seat cannot act now")
	}

	toCall := s.toCall(i)
	switch a.Type {
	case "fold":
		return event{Type: "action", Seat: viewer, Action: "fold", Street: s.Phase}, nil
	case "check":
		if toCall != 0 {
			return event{}, errors.New("cannot check facing a bet")
		}
		return event{Type: "action", Seat: viewer, Action: "check", Street: s.Phase}, nil
	case "call":
		if toCall == 0 {
			return event{}, errors.New("nothing to call")
		}
		return event{Type: "action", Seat: viewer, Action: "call", Street: s.Phase}, nil
	case "all_in":
		if s.Stacks[i] <= 0 {
			return event{}, errors.New("no chips left")
		}
		return event{Type: "action", Seat: viewer, Action: "all_in", Street: s.Phase}, nil
	case "raise":
		if !s.canRaise(i) {
			return event{}, errors.New("raising is not available")
		}
		if a.Amount <= s.CurrentBet {
			return event{}, errors.New("raise must exceed the current bet")
		}
		if a.Amount > s.maxTotal(i) {
			return event{}, errors.New("raise exceeds available chips")
		}
		if a.Amount < s.minRaiseTo(i) && a.Amount != s.maxTotal(i) {
			return event{}, errors.New("raise is below the minimum")
		}
		return event{Type: "action", Seat: viewer, Action: "raise", Street: s.Phase, Label: "加注至 " + strconv.Itoa(a.Amount)}, nil
	}
	return event{}, errors.New("unsupported action")
}

func (rules) Validate(current engine.GameState, seat engine.SeatID, data json.RawMessage) error {
	_, err := current.(*state).legalEvent(seat, data)
	return err
}

func (rules) Apply(current engine.GameState, seat engine.SeatID, data json.RawMessage) (engine.GameState, json.RawMessage, error) {
	prev := current.(*state)
	e, err := prev.legalEvent(seat, data)
	if err != nil {
		return nil, nil, err
	}
	// Copy the value and every slice an action can touch so the input state
	// stays immutable for callers that still hold it.
	s := *prev
	s.Hole = slices.Clone(s.Hole)
	for i := range s.Hole {
		s.Hole[i] = slices.Clone(s.Hole[i])
	}
	s.Stacks = slices.Clone(s.Stacks)
	s.StreetBet = slices.Clone(s.StreetBet)
	s.TotalBet = slices.Clone(s.TotalBet)
	s.Folded = slices.Clone(s.Folded)
	s.AllIn = slices.Clone(s.AllIn)
	s.Eliminated = slices.Clone(s.Eliminated)
	s.LastAction = slices.Clone(s.LastAction)
	s.ActedThisStreet = slices.Clone(s.ActedThisStreet)
	s.Board = slices.Clone(s.Board)
	s.Deck = slices.Clone(s.Deck)
	s.Actions = slices.Clone(s.Actions)
	s.Winners = slices.Clone(s.Winners)

	a := action{Type: e.Action}
	if e.Action == "raise" || e.Action == "all_in" {
		var raw action
		if err := json.Unmarshal(data, &raw); err == nil {
			a = raw
		}
	}
	if e.Type == "next_hand" {
		s.startHand()
		return &s, mustMarshal(e), nil
	}
	s.bet(s.index(seat), a)
	return &s, mustMarshal(e), nil
}

func mustMarshal(v any) json.RawMessage {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return raw
}

// bet applies a betting action and advances the hand.
func (s *state) bet(i int, a action) {
	seat := s.Seats[i]
	toCall := s.toCall(i)
	label := ""
	amount := 0
	switch a.Type {
	case "fold":
		s.Folded[i] = true
		s.ActedThisStreet[i] = true
		label = "弃牌"
	case "check":
		s.ActedThisStreet[i] = true
		label = "过牌"
	case "call":
		pay := min(toCall, s.Stacks[i])
		s.commit(i, pay)
		s.ActedThisStreet[i] = true
		amount = pay
		label = "跟注 " + strconv.Itoa(pay)
		if s.AllIn[i] {
			label = "全下 " + strconv.Itoa(pay)
		}
	case "raise":
		total := min(a.Amount, s.maxTotal(i))
		amount = total
		s.commit(i, total-s.StreetBet[i])
		s.ActedThisStreet[i] = true
		s.raiseTo(i, total)
		label = "加注至 " + strconv.Itoa(total)
		if s.AllIn[i] {
			label = "全下 " + strconv.Itoa(total)
		}
	case "all_in":
		total := s.maxTotal(i)
		amount = total
		s.commit(i, s.Stacks[i])
		s.ActedThisStreet[i] = true
		if total > s.CurrentBet {
			s.raiseTo(i, total)
		}
		label = "全下 " + strconv.Itoa(total)
	}
	s.LastAction[i] = label
	s.Actions = append(s.Actions, handAction{Street: s.Phase, Seat: seat, Type: a.Type, Amount: amount, Label: label})
	s.proceed()
}

// commit moves chips from a stack into the pot for this street.
func (s *state) commit(i, pay int) {
	pay = min(pay, s.Stacks[i])
	s.Stacks[i] -= pay
	s.StreetBet[i] += pay
	s.TotalBet[i] += pay
	if s.Stacks[i] == 0 {
		s.AllIn[i] = true
	}
}

// raiseTo records an aggressive action and reopens the action accordingly.
func (s *state) raiseTo(i, total int) {
	previous := s.CurrentBet
	increment := total - previous
	s.CurrentBet = max(s.CurrentBet, total)
	if increment >= s.MinRaise {
		s.MinRaise = increment
		for k := range s.ActedThisStreet {
			s.ActedThisStreet[k] = false
		}
	}
	s.ActedThisStreet[i] = true
}

// ---- projection ----

func (rules) MarshalState(current engine.GameState) (json.RawMessage, error) {
	return json.Marshal(current.(*state))
}

func (rules) UnmarshalState(data json.RawMessage) (engine.GameState, error) {
	var s state
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	if len(s.Seats) < minSeats || len(s.Seats) > maxSeats {
		return nil, errors.New("invalid holdem snapshot")
	}
	if len(s.Stacks) != len(s.Seats) {
		return nil, errors.New("invalid holdem snapshot")
	}
	return &s, nil
}

func (rules) Project(current engine.GameState, viewer engine.SeatID) (json.RawMessage, error) {
	return json.Marshal(current.(*state).viewFor(viewer))
}

func (r rules) ProjectSpectator(current engine.GameState, mode string) (json.RawMessage, error) {
	if mode == "" || mode == "hidden" {
		return r.Project(current, "")
	}
	if mode != "all" {
		return nil, errors.New("invalid spectator mode")
	}
	s := current.(*state)
	v := s.viewFor("")
	v.Hands = make(map[engine.SeatID][]Card, len(s.Seats))
	for i, seat := range s.Seats {
		if !s.Eliminated[i] {
			v.Hands[seat] = slices.Clone(s.Hole[i])
		}
	}
	return json.Marshal(v)
}

func (rules) ProjectEvent(raw json.RawMessage, _ engine.SeatID) (json.RawMessage, error) {
	return raw, nil
}

func (s state) viewFor(viewer engine.SeatID) playerView {
	v := playerView{
		Phase: s.Phase, HandNumber: s.HandNumber, Seats: s.Seats,
		ActivePlayers: s.ActivePlayers(), SmallBlind: s.SmallBlind, BigBlind: s.BigBlind,
		Pot: s.potTotal(), CurrentBet: s.CurrentBet, MinRaise: s.MinRaise,
		Community: slices.Clone(s.Board), Hand: []Card{},
		HandCounts:  make(map[engine.SeatID]int, len(s.Seats)),
		Players:     make(map[engine.SeatID]seatPlayer, len(s.Seats)),
		HandActions: slices.Clone(s.Actions),
	}
	if len(v.Community) == 0 {
		v.Community = []Card{}
	}
	if len(v.HandActions) == 0 {
		v.HandActions = []handAction{}
	}
	if s.DealerIdx >= 0 {
		v.DealerSeat = s.Seats[s.DealerIdx]
	}
	if s.SmallBlindIdx >= 0 && s.SmallBlindIdx < len(s.Seats) {
		v.SmallBlindSeat = s.Seats[s.SmallBlindIdx]
	}
	if s.BigBlindIdx >= 0 && s.BigBlindIdx < len(s.Seats) {
		v.BigBlindSeat = s.Seats[s.BigBlindIdx]
	}
	folded := make(map[engine.SeatID]bool, len(s.Seats))
	contrib := make(map[engine.SeatID]int, len(s.Seats))
	for i, seat := range s.Seats {
		// Eliminated seats are out of the hand, so the pot list never offers
		// them as a possible winner.
		folded[seat] = s.Folded[i] || s.Eliminated[i]
		contrib[seat] = s.TotalBet[i]
		v.HandCounts[seat] = len(s.Hole[i])
		v.Players[seat] = seatPlayer{
			Stack: s.Stacks[i], StreetBet: s.StreetBet[i], TotalBet: s.TotalBet[i],
			Folded: s.Folded[i], AllIn: s.AllIn[i], Eliminated: s.Eliminated[i],
			LastAction: s.LastAction[i],
		}
		if viewer != "" && viewer == seat {
			v.Hand = slices.Clone(s.Hole[i])
		}
	}
	v.Pots = make([]potView, 0, len(s.Seats))
	for _, pot := range buildPots(s.Seats, contrib, folded) {
		v.Pots = append(v.Pots, potView(pot))
	}
	if v.Hand == nil {
		v.Hand = []Card{}
	}
	if len(v.Hand)+len(s.Board) >= 5 && viewer != "" {
		if i := s.index(viewer); i >= 0 {
			rank := EvaluateBest(append(slices.Clone(s.Hole[i]), s.Board...))
			v.MyBestHand = &handView{Category: rank.Category, Name: rank.Name, Score: rank.Score}
		}
	}
	if s.Showdown != nil {
		v.Showdown = s.Showdown
		v.Hands = s.Showdown.Revealed
	}
	if len(s.Winners) > 0 {
		v.Winners = s.Winners
	}
	return v
}

func (rules) LegalActions(current engine.GameState, seat engine.SeatID) (json.RawMessage, error) {
	s := current.(*state)
	i := s.index(seat)
	if i < 0 {
		return nil, errors.New("unknown seat")
	}
	h := actionHints{Phase: s.Phase}
	switch {
	case s.Phase == phaseShowdown:
		h.CanNextHand = !s.Eliminated[i] && s.Stacks[i] > 0
		return json.Marshal(h)
	case !slices.Contains(bettingPhases, s.Phase):
		return json.Marshal(h)
	}
	if s.Turn != i || !s.canAct(i) {
		return json.Marshal(h)
	}
	toCall := s.toCall(i)
	h.CanFold = true
	h.CanCheck = toCall == 0
	h.CanCall = toCall > 0
	h.CallAmount = min(toCall, s.Stacks[i])
	h.CanAllIn = s.Stacks[i] > 0
	h.CanRaise = s.canRaise(i)
	h.MaxRaiseTo = s.maxTotal(i)
	if h.CanRaise {
		h.MinRaiseTo = s.minRaiseTo(i)
	}
	return json.Marshal(h)
}

func (rules) CheckResult(current engine.GameState) *engine.GameResult {
	s := current.(*state)
	if s.Phase != phaseFinished {
		return &engine.GameResult{Winners: []engine.SeatID{}}
	}
	winners := slices.Clone(s.Winners)
	if winners == nil {
		winners = []engine.SeatID{}
	}
	return &engine.GameResult{Finished: true, Winners: winners, Reason: "holdem_win"}
}

// ResolveResign hands the match to the surviving seat with the largest stack.
func (rules) ResolveResign(current engine.GameState, seat engine.SeatID) *engine.GameResult {
	s := current.(*state)
	best := -1
	winners := []engine.SeatID{}
	for i, id := range s.Seats {
		if id == seat || s.Stacks[i] <= 0 {
			continue
		}
		switch {
		case s.Stacks[i] > best:
			best, winners = s.Stacks[i], []engine.SeatID{id}
		case s.Stacks[i] == best:
			winners = append(winners, id)
		}
	}
	return &engine.GameResult{Finished: true, Winners: winners, Reason: "resign"}
}
