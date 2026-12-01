package mahjong

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
)

type rulesEngine struct{}

// New returns a stateless multi-ruleset Mahjong GameEngine.
func New() engine.GameEngine { return rulesEngine{} }

func (rulesEngine) ID() string      { return "mahjong" }
func (rulesEngine) MinPlayers() int { return seatCount }
func (rulesEngine) MaxPlayers() int { return seatCount }

// ClaimResponse records one seat's submitted choice during a ClaimWindow.
type ClaimResponse struct {
	Seat  int    `json:"seat"`
	Type  string `json:"type"` // "pass", "chi", "pon", "minggang", "ron"
	Tiles []int  `json:"tiles,omitempty"`
}

// ClaimWindow represents an open response window after a discard or kakan.
type ClaimWindow struct {
	ID            int                   `json:"id"`
	FromSeat      int                   `json:"fromSeat"`
	Tile          Tile                  `json:"tile"`
	IsRobbingKan  bool                  `json:"isRobbingKan,omitempty"`
	PendingKanID  string                `json:"pendingKanId,omitempty"`
	KakanMeldIdx  int                   `json:"kakanMeldIdx,omitempty"`
	EligibleSeats []int                 `json:"eligibleSeats"`
	Responses     map[int]ClaimResponse `json:"responses"`
}

// state is the complete immutable match snapshot persisted to SQLite.
type state struct {
	Seats   [seatCount]engine.SeatID `json:"seats"`
	Rules   RulesView                `json:"rules"`
	DealKey [32]byte                 `json:"dealKey"`

	Phase      string `json:"phase"`
	HandNumber int    `json:"handNumber"` // 1-based total hand counter
	RoundWind  int    `json:"roundWind"`  // 0=East, 1=South
	DealerIdx  int    `json:"dealerIdx"`  // 0..3
	Honba      int    `json:"honba"`
	Pot        int    `json:"pot"` // Riichi sticks deposited (1000 each)

	Scores       [seatCount]int       `json:"scores"`
	HandStartScr [seatCount]int       `json:"handStartScores"`
	Wall         []Tile               `json:"wall"`
	DeadWall     []Tile               `json:"deadWall,omitempty"`
	DoraCount    int                  `json:"doraCount,omitempty"` // Riichi revealed dora indicators (1..5)
	Hands        [seatCount][]Tile    `json:"hands"`
	Melds        [seatCount][]Meld    `json:"melds"`
	Discards     [seatCount][]Discard `json:"discards"`
	Flowers      [seatCount][]Tile    `json:"flowers"`

	Turn        int            `json:"turn"`
	LastDrawnID int            `json:"lastDrawnId"` // -1 if after chi/pon (not freshly drawn)
	JustDrew    bool           `json:"justDrew"`
	AfterKan    bool           `json:"afterKan,omitempty"`
	LastKanDisc bool           `json:"lastKanDiscard,omitempty"` // Sichuan: previous discard came right after a kan
	TotalKans   int            `json:"totalKans,omitempty"`
	FirstTurnOK bool           `json:"firstTurnOk,omitempty"` // No melds/kans yet in the hand
	TurnCounts  [seatCount]int `json:"turnCounts"`

	// Riichi-specific per-hand flags.
	Riichi          [seatCount]bool `json:"riichi"`
	DoubleRiichi    [seatCount]bool `json:"doubleRiichi"`
	Ippatsu         [seatCount]bool `json:"ippatsu"`
	RiichiDeclared  bool            `json:"riichiDeclared,omitempty"` // Waiting for discard claim window to settle
	TempFuriten     [seatCount]bool `json:"tempFuriten"`
	RiichiFuriten   [seatCount]bool `json:"riichiFuriten"`
	KuikaeForbidden []int           `json:"kuikaeForbidden,omitempty"` // Tile kinds forbidden to discard this turn

	// Sichuan-specific per-hand fields.
	SwapChoices   map[int][]int   `json:"swapChoices,omitempty"`
	SwapDir       int             `json:"swapDir,omitempty"` // 1=ccw, 2=across, 3=cw
	VoidSuits     [seatCount]int  `json:"voidSuits"`         // -1 if unset, else 0/1/2
	VoidChosen    [seatCount]bool `json:"voidChosen"`
	WonSeats      [seatCount]bool `json:"wonSeats"`
	WinOrder      []int           `json:"winOrder,omitempty"`
	HandWins      []WinRecord     `json:"handWins,omitempty"`
	HandTransfers []Transfer      `json:"handTransfers,omitempty"`
	KanCharges    []KanCharge     `json:"kanCharges,omitempty"`
	MissedRonFan  [seatCount]int  `json:"missedRonFan"` // -1 if none, else highest fan passed since last draw/play

	// Active response window & hand result.
	WindowSeq   int             `json:"windowSeq"`
	Claim       *ClaimWindow    `json:"claim,omitempty"`
	LastResult  *HandResult     `json:"lastResult,omitempty"`
	NextRenchan bool            `json:"nextRenchan,omitempty"`
	Winners     []engine.SeatID `json:"winners,omitempty"`
}

// Action is the client/bot payload for game.action.
type Action struct {
	Type  string `json:"type"`
	Tile  *int   `json:"tile,omitempty"`  // discard / riichi / kakan
	Tiles []int  `json:"tiles,omitempty"` // swap_three / chi / pon / minggang / angang
	Suit  *int   `json:"suit,omitempty"`  // choose_void (0=man, 1=pin, 2=sou)
}

// WaitPreview describes one tile that completes a hand when a given discard is played.
type WaitPreview struct {
	Kind   int  `json:"kind"`
	Remain int  `json:"remain"`
	Valid  bool `json:"valid"` // true if satisfies ruleset win threshold (yaku / >=minFan / non-furiten)
}

// ActionHints is returned by LegalActions to drive both UI controls and Bot masks.
type ActionHints struct {
	Phase            string  `json:"phase"`
	WindowID         int     `json:"windowId,omitempty"`
	CanDiscardIDs    []int   `json:"canDiscardIds,omitempty"`
	RiichiDiscardIDs []int   `json:"riichiDiscardIds,omitempty"`
	AnkanGroups      [][]int `json:"ankanGroups,omitempty"`
	KakanIDs         []int   `json:"kakanIds,omitempty"`
	CanTsumo         bool    `json:"canTsumo,omitempty"`
	CanKyushu        bool    `json:"canKyushu,omitempty"`
	CanPass          bool    `json:"canPass,omitempty"`
	CanRon           bool    `json:"canRon,omitempty"`
	CanPon           bool    `json:"canPon,omitempty"`
	PonTiles         [][]int `json:"ponTiles,omitempty"`
	CanMinggang      bool    `json:"canMinggang,omitempty"`
	MinggangTiles    []int   `json:"minggangTiles,omitempty"`
	ChiOptions       [][]int `json:"chiOptions,omitempty"`
	SwapSuits        []int   `json:"swapSuits,omitempty"`
	VoidSuits        []int   `json:"voidSuits,omitempty"`
	CanNextHand      bool    `json:"canNextHand,omitempty"`
}

// PlayerView is the projected state sent to each client or spectator.
type PlayerView struct {
	Phase          string                      `json:"phase"`
	Rules          RulesView                   `json:"rules"`
	HandNumber     int                         `json:"handNumber"`
	RoundWind      int                         `json:"roundWind"`
	DealerSeat     engine.SeatID               `json:"dealerSeat"`
	Honba          int                         `json:"honba"`
	Pot            int                         `json:"pot"`
	Seats          [seatCount]engine.SeatID    `json:"seats"`
	ActivePlayers  []engine.SeatID             `json:"activePlayers"`
	TurnSeat       engine.SeatID               `json:"turnSeat"`
	WallRemaining  int                         `json:"wallRemaining"`
	DoraIndicators []Tile                      `json:"doraIndicators,omitempty"`
	Scores         map[engine.SeatID]int       `json:"scores"`
	Hand           []Tile                      `json:"hand"`
	Hands          map[engine.SeatID][]Tile    `json:"hands,omitempty"`
	HandCounts     map[engine.SeatID]int       `json:"handCounts"`
	LastDrawnID    int                         `json:"lastDrawnId"`
	Melds          map[engine.SeatID][]Meld    `json:"melds"`
	Discards       map[engine.SeatID][]Discard `json:"discards"`
	Flowers        map[engine.SeatID][]Tile    `json:"flowers,omitempty"`
	Riichi         map[engine.SeatID]bool      `json:"riichi,omitempty"`
	VoidSuits      map[engine.SeatID]int       `json:"voidSuits,omitempty"`
	WonSeats       map[engine.SeatID]bool      `json:"wonSeats,omitempty"`
	HandWins       []WinRecord                 `json:"handWins,omitempty"`
	SwapSubmitted  map[engine.SeatID]bool      `json:"swapSubmitted,omitempty"`
	VoidSubmitted  map[engine.SeatID]bool      `json:"voidSubmitted,omitempty"`
	ClaimTile      *Tile                       `json:"claimTile,omitempty"`
	ClaimFromSeat  engine.SeatID               `json:"claimFromSeat,omitempty"`
	ClaimRobKan    bool                        `json:"claimRobKan,omitempty"`
	TenpaiHints    map[int][]WaitPreview       `json:"tenpaiHints,omitempty"`
	LastResult     *HandResult                 `json:"lastResult,omitempty"`
	Winners        []engine.SeatID             `json:"winners,omitempty"`
}

type gameEvent struct {
	Type       string        `json:"type"`
	Seat       engine.SeatID `json:"seat,omitempty"`
	FromSeat   engine.SeatID `json:"fromSeat,omitempty"`
	Tile       *Tile         `json:"tile,omitempty"`
	Tiles      []Tile        `json:"tiles,omitempty"`
	MeldType   string        `json:"meldType,omitempty"`
	Suit       *int          `json:"suit,omitempty"`
	SwapDir    int           `json:"swapDir,omitempty"`
	Wins       []WinRecord   `json:"wins,omitempty"`
	HandResult *HandResult   `json:"handResult,omitempty"`
	Private    bool          `json:"private,omitempty"`
}

func (rulesEngine) Init(config json.RawMessage, seats []engine.SeatID, seed []byte) (engine.GameState, error) {
	var cfg RuleConfig
	if len(config) > 0 {
		if err := json.Unmarshal(config, &cfg); err != nil {
			return nil, err
		}
	}
	if len(seats) != seatCount {
		return nil, errors.New("mahjong requires four seats")
	}
	for i, seat := range seats {
		if seat == "" || seat == PotAccount || slices.Contains(seats[:i], seat) {
			return nil, errors.New("mahjong seats must be distinct and non-empty")
		}
	}
	resolved, err := cfg.resolve()
	if err != nil {
		return nil, err
	}
	key := sha256.Sum256(seed)
	s := state{
		Seats:       [seatCount]engine.SeatID(seats),
		Rules:       resolved,
		DealKey:     key,
		HandNumber:  1,
		RoundWind:   0,
		DealerIdx:   0,
		LastDrawnID: -1,
		Winners:     []engine.SeatID{},
	}
	for i := range seatCount {
		s.Scores[i] = resolved.StartScore
		s.VoidSuits[i] = -1
		s.MissedRonFan[i] = -1
	}
	s.startHand()
	return s, nil
}

func (s *state) rs() ruleset { return lookupRuleset(s.Rules.Variant) }

func (s *state) clone() state {
	c := *s
	c.Wall = slices.Clone(s.Wall)
	c.DeadWall = slices.Clone(s.DeadWall)
	for i := range seatCount {
		c.Hands[i] = slices.Clone(s.Hands[i])
		c.Melds[i] = make([]Meld, len(s.Melds[i]))
		for j, m := range s.Melds[i] {
			m.Tiles = slices.Clone(m.Tiles)
			c.Melds[i][j] = m
		}
		c.Discards[i] = slices.Clone(s.Discards[i])
		c.Flowers[i] = slices.Clone(s.Flowers[i])
	}
	c.KuikaeForbidden = slices.Clone(s.KuikaeForbidden)
	if s.SwapChoices != nil {
		c.SwapChoices = make(map[int][]int, len(s.SwapChoices))
		for k, v := range s.SwapChoices {
			c.SwapChoices[k] = slices.Clone(v)
		}
	}
	c.WinOrder = slices.Clone(s.WinOrder)
	c.HandWins = slices.Clone(s.HandWins)
	c.HandTransfers = slices.Clone(s.HandTransfers)
	c.KanCharges = make([]KanCharge, len(s.KanCharges))
	for i, kc := range s.KanCharges {
		kc.Transfers = slices.Clone(kc.Transfers)
		c.KanCharges[i] = kc
	}
	if s.Claim != nil {
		cw := *s.Claim
		cw.EligibleSeats = slices.Clone(cw.EligibleSeats)
		cw.Responses = make(map[int]ClaimResponse, len(cw.Responses))
		for k, v := range s.Claim.Responses {
			v.Tiles = slices.Clone(v.Tiles)
			cw.Responses[k] = v
		}
		c.Claim = &cw
	}
	c.Winners = slices.Clone(s.Winners)
	return c
}

func (s *state) startHand() {
	rs := s.rs()
	spec := rs.DeckSpec(s.Rules)
	s.DealKey = sha256.Sum256(s.DealKey[:])
	rng := rand.New(rand.NewChaCha8(s.DealKey))

	deck := buildDeck(spec)
	rng.Shuffle(len(deck), func(i, j int) { deck[i], deck[j] = deck[j], deck[i] })

	s.HandStartScr = s.Scores
	s.DeadWall = nil
	if spec.deadWallSize > 0 && len(deck) >= spec.deadWallSize {
		s.DeadWall = slices.Clone(deck[len(deck)-spec.deadWallSize:])
		deck = deck[:len(deck)-spec.deadWallSize]
	}
	s.Wall = deck
	s.DoraCount = 0
	if spec.deadWallSize > 0 {
		s.DoraCount = 1
	}

	for i := range seatCount {
		s.Hands[i] = make([]Tile, 0, 14)
		s.Melds[i] = nil
		s.Discards[i] = nil
		s.Flowers[i] = nil
		s.TurnCounts[i] = 0
		s.Riichi[i] = false
		s.DoubleRiichi[i] = false
		s.Ippatsu[i] = false
		s.TempFuriten[i] = false
		s.RiichiFuriten[i] = false
		s.VoidSuits[i] = -1
		s.VoidChosen[i] = false
		s.WonSeats[i] = false
		s.MissedRonFan[i] = -1
	}
	s.KuikaeForbidden = nil
	s.SwapChoices = nil
	s.SwapDir = 1 + rng.IntN(3)
	s.WinOrder = nil
	s.HandWins = nil
	s.HandTransfers = nil
	s.KanCharges = nil
	s.Claim = nil
	s.LastResult = nil
	s.NextRenchan = false
	s.TotalKans = 0
	s.AfterKan = false
	s.LastKanDisc = false
	s.RiichiDeclared = false
	s.FirstTurnOK = true

	// Deal 13 tiles to each seat, then 14th tile to dealer.
	for round := range 13 {
		_ = round
		for offset := range seatCount {
			seat := (s.DealerIdx + offset) % seatCount
			s.Hands[seat] = append(s.Hands[seat], s.popWallFront())
		}
	}
	dealerTile := s.popWallFront()
	s.Hands[s.DealerIdx] = append(s.Hands[s.DealerIdx], dealerTile)
	for i := range seatCount {
		SortTiles(s.Hands[i])
	}
	s.Turn = s.DealerIdx
	s.LastDrawnID = dealerTile.ID
	s.JustDrew = true
	s.Phase = PhasePlaying

	rs.InitHand(s)
}

func buildDeck(spec deckSpec) []Tile {
	maxKind := 27
	if spec.includeHonors {
		maxKind = BasicKindCount
	}
	tiles := make([]Tile, 0, 144)
	id := 0
	for k := range maxKind {
		for copyIdx := range 4 {
			red := spec.redFives && copyIdx == 0 && (k == Kind5m || k == Kind5p || k == Kind5s)
			tiles = append(tiles, Tile{ID: id, Kind: k, Red: red})
			id++
		}
	}
	if spec.includeFlowers {
		for f := KindFlowerBase; f < TotalKindCount; f++ {
			tiles = append(tiles, Tile{ID: id, Kind: f})
			id++
		}
	}
	return tiles
}

func (s *state) popWallFront() Tile {
	t := s.Wall[0]
	s.Wall = s.Wall[1:]
	return t
}

func (s *state) popWallBack() (Tile, bool) {
	if len(s.Wall) == 0 {
		return Tile{}, false
	}
	if len(s.DeadWall) > 0 {
		// Replace the spent rinshan slot in place. Indicator positions must stay fixed.
		idx := len(s.DeadWall) - s.TotalKans
		t := s.DeadWall[idx]
		s.DeadWall[idx] = s.Wall[len(s.Wall)-1]
		s.Wall = s.Wall[:len(s.Wall)-1]
		return t, true
	}
	t := s.Wall[len(s.Wall)-1]
	s.Wall = s.Wall[:len(s.Wall)-1]
	return t, true
}

// replaceFlowers replaces any flower tiles in a seat's hand with tail draws (MCR).
func (s *state) replaceFlowers(seat int) bool {
	for {
		idx := slices.IndexFunc(s.Hands[seat], func(t Tile) bool { return IsFlower(t.Kind) })
		if idx < 0 {
			break
		}
		flower := s.Hands[seat][idx]
		s.Hands[seat] = slices.Delete(s.Hands[seat], idx, idx+1)
		s.Flowers[seat] = append(s.Flowers[seat], flower)
		replacement, ok := s.popWallBack()
		if !ok {
			return false
		}
		s.Hands[seat] = append(s.Hands[seat], replacement)
		if seat == s.Turn {
			s.LastDrawnID = replacement.ID
		}
	}
	SortTiles(s.Hands[seat])
	return true
}

// drawFor draws one tile for seat (auto-replacing MCR flowers), or settles exhaustive draw.
func (s *state) drawFor(seat int, fromTail bool) {
	s.Turn = seat
	s.KuikaeForbidden = nil
	s.AfterKan = fromTail
	s.LastKanDisc = false
	s.MissedRonFan[seat] = -1
	s.TempFuriten[seat] = false

	var drawn Tile
	if fromTail {
		var ok bool
		drawn, ok = s.popWallBack()
		if !ok {
			s.rs().OnExhaustiveDraw(s)
			return
		}
	} else {
		if len(s.Wall) == 0 {
			s.rs().OnExhaustiveDraw(s)
			return
		}
		drawn = s.popWallFront()
	}

	s.Hands[seat] = append(s.Hands[seat], drawn)
	s.LastDrawnID = drawn.ID
	s.JustDrew = true
	if s.Rules.FlowersEnabled && IsFlower(drawn.Kind) {
		s.AfterKan = false // A flower replacement is not a kong replacement.
		if !s.replaceFlowers(seat) {
			s.rs().OnExhaustiveDraw(s)
			return
		}
	}
	SortTiles(s.Hands[seat])
	s.Phase = PhasePlaying
}

func (s *state) nextAliveSeat(after int) int {
	for step := 1; step <= seatCount; step++ {
		idx := (after + step) % seatCount
		if !s.WonSeats[idx] {
			return idx
		}
	}
	return -1
}

func (s *state) aliveCount() int {
	n := 0
	for i := range seatCount {
		if !s.WonSeats[i] {
			n++
		}
	}
	return n
}

func (s *state) doraIndicators() []Tile {
	if s.DoraCount <= 0 || len(s.DeadWall) == 0 {
		return nil
	}
	// Indicators sit at even indices 0, 2, 4, 6, 8 of DeadWall; ura at 1, 3, 5, 7, 9.
	out := make([]Tile, 0, s.DoraCount)
	for i := range s.DoraCount {
		idx := i * 2
		if idx < len(s.DeadWall) {
			out = append(out, s.DeadWall[idx])
		}
	}
	return out
}

func (s *state) uraIndicators() []Tile {
	if s.DoraCount <= 0 || len(s.DeadWall) == 0 {
		return nil
	}
	out := make([]Tile, 0, s.DoraCount)
	for i := range s.DoraCount {
		idx := i*2 + 1
		if idx < len(s.DeadWall) {
			out = append(out, s.DeadWall[idx])
		}
	}
	return out
}

func (s *state) visibleBasicCounts(viewer int) [BasicKindCount]int {
	var counts [BasicKindCount]int
	for _, t := range s.doraIndicators() {
		if t.Kind < BasicKindCount {
			counts[t.Kind]++
		}
	}
	for seat := range seatCount {
		for _, d := range s.Discards[seat] {
			if !d.Claimed && d.Tile.Kind < BasicKindCount {
				counts[d.Tile.Kind]++
			}
		}
		for _, m := range s.Melds[seat] {
			for _, t := range m.Tiles {
				if t.Kind < BasicKindCount {
					counts[t.Kind]++
				}
			}
		}
		if s.WonSeats[seat] && seat != viewer {
			for _, t := range s.Hands[seat] {
				if t.Kind < BasicKindCount {
					counts[t.Kind]++
				}
			}
		}
	}
	var robbed [BasicKindCount]bool
	for _, win := range s.HandWins {
		if win.RobbingKan && !robbed[win.WinTile.Kind] {
			counts[win.WinTile.Kind]++
			robbed[win.WinTile.Kind] = true
		}
	}
	if viewer >= 0 && viewer < seatCount {
		for _, t := range s.Hands[viewer] {
			if t.Kind < BasicKindCount {
				counts[t.Kind]++
			}
		}
	}
	return counts
}

// ActivePlayers returns all seats currently allowed to submit an action.
func (s state) ActivePlayers() []engine.SeatID {
	switch s.Phase {
	case PhaseFinished:
		return []engine.SeatID{}
	case PhaseSwapThree:
		out := make([]engine.SeatID, 0, seatCount)
		for i := range seatCount {
			if len(s.SwapChoices[i]) == 0 {
				out = append(out, s.Seats[i])
			}
		}
		return out
	case PhaseChooseVoid:
		out := make([]engine.SeatID, 0, seatCount)
		for i := range seatCount {
			if !s.VoidChosen[i] {
				out = append(out, s.Seats[i])
			}
		}
		return out
	case PhasePlaying:
		if s.Turn >= 0 && s.Turn < seatCount {
			return []engine.SeatID{s.Seats[s.Turn]}
		}
		return []engine.SeatID{}
	case PhaseClaim:
		if s.Claim == nil {
			return []engine.SeatID{}
		}
		out := make([]engine.SeatID, 0, len(s.Claim.EligibleSeats))
		for _, seat := range s.Claim.EligibleSeats {
			if _, done := s.Claim.Responses[seat]; !done {
				out = append(out, s.Seats[seat])
			}
		}
		return out
	case PhaseHandResult:
		// Expose Seat 0 (host's default seat) so human host sees the button and
		// all-bot rooms have a single deterministic bot advance the hand.
		return []engine.SeatID{s.Seats[0]}
	default:
		return []engine.SeatID{}
	}
}

func (s *state) seatIndex(seat engine.SeatID) int { return slices.Index(s.Seats[:], seat) }

func (s *state) legalHintsFor(seat int) ActionHints {
	hints := ActionHints{Phase: s.Phase}
	if seat < 0 || seat >= seatCount {
		return hints
	}
	if !slices.Contains(s.ActivePlayers(), s.Seats[seat]) {
		return hints
	}
	rs := s.rs()
	switch s.Phase {
	case PhaseSwapThree:
		var suitCounts [3]int
		for _, t := range s.Hands[seat] {
			if su := SuitOf(t.Kind); su >= 0 && su < 3 {
				suitCounts[su]++
			}
		}
		for su := range 3 {
			if suitCounts[su] >= 3 {
				hints.SwapSuits = append(hints.SwapSuits, su)
			}
		}
	case PhaseChooseVoid:
		hints.VoidSuits = []int{SuitMan, SuitPin, SuitSou}
	case PhasePlaying:
		for _, t := range s.Hands[seat] {
			if rs.CanDiscard(s, seat, t) {
				hints.CanDiscardIDs = append(hints.CanDiscardIDs, t.ID)
			}
		}
		hints.RiichiDiscardIDs = rs.RiichiDiscardIDs(s, seat)
		if s.JustDrew {
			hints.AnkanGroups = rs.CanAnkan(s, seat)
			hints.KakanIDs = rs.CanKakan(s, seat)
			hints.CanKyushu = rs.CanKyushu(s, seat)
			if _, ok := rs.EvaluateWin(s, s.tsumoCtx(seat)); ok {
				hints.CanTsumo = true
			}
		}
	case PhaseClaim:
		if s.Claim != nil {
			hints.WindowID = s.Claim.ID
			opts := rs.AllowedClaims(s, seat, s.Claim.FromSeat, s.Claim.Tile, s.Claim.IsRobbingKan)
			hints.CanPass = true
			hints.CanRon = opts.CanRon
			hints.CanPon = opts.CanPon
			hints.PonTiles = opts.PonTiles
			hints.CanMinggang = opts.CanMinggang
			hints.MinggangTiles = opts.MinggangTiles
			hints.ChiOptions = opts.ChiOptions
		}
	case PhaseHandResult:
		hints.CanNextHand = true
	}
	return hints
}

func (s *state) tsumoCtx(seat int) winContext {
	var winTile Tile
	if idx := slices.IndexFunc(s.Hands[seat], func(t Tile) bool { return t.ID == s.LastDrawnID }); idx >= 0 {
		winTile = s.Hands[seat][idx]
	} else if len(s.Hands[seat]) > 0 {
		winTile = s.Hands[seat][len(s.Hands[seat])-1]
	}
	return winContext{
		Seat:      seat,
		FromSeat:  -1,
		Tile:      winTile,
		Tsumo:     true,
		AfterKan:  s.AfterKan,
		LastTile:  len(s.Wall) == 0 && (!s.AfterKan || s.Rules.Variant == VariantMCR),
		FirstTurn: s.FirstTurnOK && s.TurnCounts[seat] == 0 && len(s.Melds[seat]) == 0,
	}
}

func (s *state) validateAction(seat int, a Action) error {
	if seat < 0 || seat >= seatCount {
		return errors.New("unknown seat")
	}
	// In hand_result, any seated player may click next_hand so multi-human rooms never stall.
	if s.Phase == PhaseHandResult && a.Type == "next_hand" {
		return nil
	}
	if !slices.Contains(s.ActivePlayers(), s.Seats[seat]) {
		return errors.New("seat cannot act in this phase")
	}
	hints := s.legalHintsFor(seat)

	switch s.Phase {
	case PhaseSwapThree:
		if a.Type != "swap_three" || len(a.Tiles) != 3 {
			return errors.New("swap_three requires exactly 3 tiles")
		}
		return validateSwapTiles(s.Hands[seat], a.Tiles)
	case PhaseChooseVoid:
		if a.Type != "choose_void" || a.Suit == nil || !slices.Contains(hints.VoidSuits, *a.Suit) {
			return errors.New("choose_void requires suit 0, 1, or 2")
		}
		return nil
	case PhasePlaying:
		switch a.Type {
		case "discard":
			if a.Tile == nil || !slices.Contains(hints.CanDiscardIDs, *a.Tile) {
				return errors.New("tile cannot be discarded")
			}
			return nil
		case "riichi":
			if a.Tile == nil || !slices.Contains(hints.RiichiDiscardIDs, *a.Tile) {
				return errors.New("cannot declare riichi with this tile")
			}
			return nil
		case "tsumo":
			if !hints.CanTsumo {
				return errors.New("cannot declare tsumo")
			}
			return nil
		case "angang":
			if !containsTileGroup(hints.AnkanGroups, a.Tiles) {
				return errors.New("invalid concealed kan tiles")
			}
			return nil
		case "kagang":
			if a.Tile == nil || !slices.Contains(hints.KakanIDs, *a.Tile) {
				return errors.New("invalid added kan tile")
			}
			return nil
		case "kyushu":
			if !hints.CanKyushu {
				return errors.New("cannot declare nine terminals abortive draw")
			}
			return nil
		default:
			return errors.New("unsupported playing action")
		}
	case PhaseClaim:
		switch a.Type {
		case "pass":
			if !hints.CanPass {
				return errors.New("cannot pass")
			}
			return nil
		case "ron":
			if !hints.CanRon {
				return errors.New("cannot declare ron")
			}
			return nil
		case "pon":
			if !hints.CanPon {
				return errors.New("cannot pon")
			}
			if len(a.Tiles) > 0 && !containsTileGroup(hints.PonTiles, a.Tiles) {
				return errors.New("invalid pon tiles")
			}
			return nil
		case "minggang":
			if !hints.CanMinggang {
				return errors.New("cannot declare open kan")
			}
			if len(a.Tiles) > 0 && !sameIDSet(hints.MinggangTiles, a.Tiles) {
				return errors.New("invalid open kan tiles")
			}
			return nil
		case "chi":
			if !containsTileGroup(hints.ChiOptions, a.Tiles) {
				return errors.New("invalid chi option")
			}
			return nil
		default:
			return errors.New("unsupported claim action")
		}
	default:
		return errors.New("game is finished")
	}
}

func validateSwapTiles(hand []Tile, ids []int) error {
	seen := make(map[int]bool, 3)
	suit := -1
	for _, id := range ids {
		if seen[id] {
			return errors.New("duplicate swap tile")
		}
		seen[id] = true
		idx := slices.IndexFunc(hand, func(t Tile) bool { return t.ID == id })
		if idx < 0 {
			return errors.New("swap tile not in hand")
		}
		su := SuitOf(hand[idx].Kind)
		if su < 0 || su > 2 {
			return errors.New("swap tile must be suited")
		}
		if suit < 0 {
			suit = su
		} else if su != suit {
			return errors.New("swap tiles must share one suit")
		}
	}
	return nil
}

func sameIDSet(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	ca := slices.Clone(a)
	cb := slices.Clone(b)
	slices.Sort(ca)
	slices.Sort(cb)
	return slices.Equal(ca, cb)
}

func containsTileGroup(groups [][]int, target []int) bool {
	for _, g := range groups {
		if sameIDSet(g, target) {
			return true
		}
	}
	return false
}

func (rulesEngine) Validate(current engine.GameState, seat engine.SeatID, data json.RawMessage) error {
	s := current.(state)
	var a Action
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	return s.validateAction(s.seatIndex(seat), a)
}

func (rulesEngine) Apply(current engine.GameState, seat engine.SeatID, data json.RawMessage) (engine.GameState, json.RawMessage, error) {
	orig := current.(state)
	s := orig.clone()
	var a Action
	if err := json.Unmarshal(data, &a); err != nil {
		return nil, nil, err
	}
	idx := s.seatIndex(seat)
	if err := s.validateAction(idx, a); err != nil {
		return nil, nil, err
	}
	ev := s.applyAction(idx, a)
	raw, err := json.Marshal(ev)
	return s, raw, err
}

func (s *state) applyAction(seat int, a Action) gameEvent {
	switch s.Phase {
	case PhaseSwapThree:
		return s.applySwapThree(seat, a.Tiles)
	case PhaseChooseVoid:
		return s.applyChooseVoid(seat, *a.Suit)
	case PhasePlaying:
		return s.applyPlaying(seat, a)
	case PhaseClaim:
		return s.applyClaim(seat, a)
	case PhaseHandResult:
		return s.applyNextHand(seat)
	default:
		return gameEvent{Type: "noop"}
	}
}

func (s *state) applySwapThree(seat int, tileIDs []int) gameEvent {
	if s.SwapChoices == nil {
		s.SwapChoices = make(map[int][]int, seatCount)
	}
	s.SwapChoices[seat] = slices.Clone(tileIDs)
	if len(s.SwapChoices) < seatCount {
		return gameEvent{Type: "swap_submit", Seat: s.Seats[seat], Private: true}
	}
	// All four seats submitted: execute simultaneous exchange in direction SwapDir.
	var outgoing [seatCount][]Tile
	for i := range seatCount {
		for _, id := range s.SwapChoices[i] {
			pos := slices.IndexFunc(s.Hands[i], func(t Tile) bool { return t.ID == id })
			outgoing[i] = append(outgoing[i], s.Hands[i][pos])
			s.Hands[i] = slices.Delete(s.Hands[i], pos, pos+1)
			if i == s.DealerIdx && id == s.LastDrawnID {
				s.LastDrawnID = -1
			}
		}
	}
	for i := range seatCount {
		dest := (i + s.SwapDir) % seatCount
		s.Hands[dest] = append(s.Hands[dest], outgoing[i]...)
		SortTiles(s.Hands[dest])
	}
	s.SwapChoices = nil
	s.Phase = PhaseChooseVoid
	return gameEvent{Type: "swap_complete", SwapDir: s.SwapDir}
}

func (s *state) applyChooseVoid(seat int, suit int) gameEvent {
	s.VoidSuits[seat] = suit
	s.VoidChosen[seat] = true
	for i := range seatCount {
		if !s.VoidChosen[i] {
			return gameEvent{Type: "void_submit", Seat: s.Seats[seat], Private: true}
		}
	}
	s.Phase = PhasePlaying
	return gameEvent{Type: "void_complete"}
}

func (s *state) applyPlaying(seat int, a Action) gameEvent {
	rs := s.rs()
	switch a.Type {
	case "tsumo":
		ctx := s.tsumoCtx(seat)
		score, _ := rs.EvaluateWin(s, ctx)
		rs.OnWins(s, []winContext{ctx}, []WinScore{score})
		ev := gameEvent{Type: "tsumo", Seat: s.Seats[seat], Tile: &ctx.Tile}
		if s.LastResult != nil {
			ev.HandResult = s.LastResult
		}
		return ev

	case "kyushu":
		s.finishDraw("kyushu", nil, nil, nil, true)
		return gameEvent{Type: "kyushu", Seat: s.Seats[seat], HandResult: s.LastResult}

	case "angang":
		var meldTiles []Tile
		for _, id := range a.Tiles {
			pos := slices.IndexFunc(s.Hands[seat], func(t Tile) bool { return t.ID == id })
			meldTiles = append(meldTiles, s.Hands[seat][pos])
			s.Hands[seat] = slices.Delete(s.Hands[seat], pos, pos+1)
		}
		SortTiles(meldTiles)
		s.Melds[seat] = append(s.Melds[seat], Meld{Type: "angang", Tiles: meldTiles, Open: false})
		s.TotalKans++
		s.FirstTurnOK = false
		s.clearIppatsu()
		kanID := fmt.Sprintf("h%d-k%d", s.HandNumber, s.TotalKans)
		rs.OnKanSettled(s, seat, "angang", -1, kanID)
		s.drawFor(seat, true)
		return gameEvent{Type: "angang", Seat: s.Seats[seat], Tiles: meldTiles, MeldType: "angang"}

	case "kagang":
		pos := slices.IndexFunc(s.Hands[seat], func(t Tile) bool { return t.ID == *a.Tile })
		tile := s.Hands[seat][pos]
		s.Hands[seat] = slices.Delete(s.Hands[seat], pos, pos+1)
		meldIdx := slices.IndexFunc(s.Melds[seat], func(m Meld) bool {
			return m.Type == "pon" && len(m.Tiles) > 0 && m.Tiles[0].Kind == tile.Kind
		})
		// Open a robbing-kan claim window before settling kan payout or drawing rinshan.
		if s.openClaimWindow(seat, tile, true, meldIdx) {
			return gameEvent{Type: "kagang_pending", Seat: s.Seats[seat], Tile: &tile, MeldType: "kagang"}
		}
		s.completeKakan(seat, meldIdx, tile)
		return gameEvent{Type: "kagang", Seat: s.Seats[seat], Tile: &tile, MeldType: "kagang"}

	case "discard", "riichi":
		pos := slices.IndexFunc(s.Hands[seat], func(t Tile) bool { return t.ID == *a.Tile })
		tile := s.Hands[seat][pos]
		tsumogiri := s.JustDrew && tile.ID == s.LastDrawnID
		s.Hands[seat] = slices.Delete(s.Hands[seat], pos, pos+1)
		SortTiles(s.Hands[seat])
		s.JustDrew = false
		s.LastDrawnID = -1
		s.KuikaeForbidden = nil
		s.TurnCounts[seat]++
		// If this seat was already in ippatsu and completed their turn without winning, ippatsu ends.
		if s.Ippatsu[seat] {
			s.Ippatsu[seat] = false
		}
		declRiichi := a.Type == "riichi"
		if declRiichi {
			s.RiichiDeclared = true
		}
		wasAfterKan := s.AfterKan
		s.AfterKan = false
		s.LastKanDisc = wasAfterKan
		s.Discards[seat] = append(s.Discards[seat], Discard{
			Tile:      tile,
			Tsumogiri: tsumogiri,
			Riichi:    declRiichi,
		})
		// Check if any opponent can claim this discard.
		if s.openClaimWindow(seat, tile, false, -1) {
			evType := "discard"
			if declRiichi {
				evType = "riichi"
			}
			return gameEvent{Type: evType, Seat: s.Seats[seat], Tile: &tile}
		}
		// No claims: finalize riichi deposit (if any) and advance to next alive seat.
		s.finalizeRiichiDeposit(seat)
		if s.Rules.Variant == VariantRiichi && s.checkFourKansAbort() {
			return gameEvent{Type: "four_kans", Seat: s.Seats[seat], Tile: &tile, HandResult: s.LastResult}
		}
		next := s.nextAliveSeat(seat)
		if next < 0 {
			rs.OnExhaustiveDraw(s)
		} else {
			s.drawFor(next, false)
		}
		evType := "discard"
		if declRiichi {
			evType = "riichi"
		}
		return gameEvent{Type: evType, Seat: s.Seats[seat], Tile: &tile}
	}
	return gameEvent{Type: "noop"}
}

func (s *state) completeKakan(seat, meldIdx int, tile Tile) {
	s.FirstTurnOK = false
	s.clearIppatsu()
	s.Melds[seat][meldIdx].Type = "kagang"
	s.Melds[seat][meldIdx].Tiles = append(s.Melds[seat][meldIdx].Tiles, tile)
	SortTiles(s.Melds[seat][meldIdx].Tiles)
	s.TotalKans++
	kanID := fmt.Sprintf("h%d-k%d", s.HandNumber, s.TotalKans)
	s.rs().OnKanSettled(s, seat, "kagang", -1, kanID)
	s.drawFor(seat, true)
}

func (s *state) finalizeRiichiDeposit(seat int) {
	if !s.RiichiDeclared {
		return
	}
	s.RiichiDeclared = false
	s.Riichi[seat] = true
	s.Ippatsu[seat] = true
	if s.FirstTurnOK && s.TurnCounts[seat] == 1 {
		s.DoubleRiichi[seat] = true
	}
	tr := Transfer{From: s.Seats[seat], To: PotAccount, Amount: 1000, Cause: "riichi_deposit"}
	applyTransfers(&s.Scores, &s.Pot, s.Seats, []Transfer{tr})
	s.HandTransfers = append(s.HandTransfers, tr)
}

func (s *state) clearIppatsu() {
	for i := range seatCount {
		s.Ippatsu[i] = false
	}
}

func (s *state) openClaimWindow(fromSeat int, tile Tile, isRobbingKan bool, kakanMeldIdx int) bool {
	rs := s.rs()
	var eligible []int
	for step := 1; step < seatCount; step++ {
		seat := (fromSeat + step) % seatCount
		if s.WonSeats[seat] {
			continue
		}
		opts := rs.AllowedClaims(s, seat, fromSeat, tile, isRobbingKan)
		if s.Rules.Variant == VariantRiichi && !opts.CanRon && (riichiRules{}).completesHand(s, seat, tile) {
			s.markMissedRiichiRon(seat)
		}
		if opts.hasAny() {
			eligible = append(eligible, seat)
		}
	}
	if len(eligible) == 0 {
		return false
	}
	s.WindowSeq++
	s.Claim = &ClaimWindow{
		ID:            s.WindowSeq,
		FromSeat:      fromSeat,
		Tile:          tile,
		IsRobbingKan:  isRobbingKan,
		KakanMeldIdx:  kakanMeldIdx,
		EligibleSeats: eligible,
		Responses:     make(map[int]ClaimResponse, len(eligible)),
	}
	s.Phase = PhaseClaim
	return true
}

func claimPriority(kind string) int {
	switch kind {
	case "ron":
		return 3
	case "pon", "minggang":
		return 2
	case "chi":
		return 1
	default:
		return 0
	}
}

func (s *state) applyClaim(seat int, a Action) gameEvent {
	cw := s.Claim
	rs := s.rs()

	// Record missed ron for furiten (Riichi) or passed-hand protection (Sichuan).
	if a.Type != "ron" {
		ronCtx := s.ronCtx(seat, cw.FromSeat, cw.Tile, cw.IsRobbingKan)
		if s.Rules.Variant == VariantRiichi && (riichiRules{}).completesHand(s, seat, cw.Tile) {
			s.markMissedRiichiRon(seat)
		} else if s.Rules.Variant == VariantSichuan {
			if sc, ok := rs.EvaluateWin(s, ronCtx); ok && sc.TotalFan > s.MissedRonFan[seat] {
				s.MissedRonFan[seat] = sc.TotalFan
			}
		}
	}

	cw.Responses[seat] = ClaimResponse{Seat: seat, Type: a.Type, Tiles: slices.Clone(a.Tiles)}

	// Check whether any remaining unresponded seat could still outrank or tie the best submitted claim.
	bestPrio, bestIndex := 0, len(cw.EligibleSeats)
	for i, other := range cw.EligibleSeats {
		if p := claimPriority(cw.Responses[other].Type); p > bestPrio {
			bestPrio, bestIndex = p, i
		}
	}
	multiRon := s.Rules.Variant == VariantSichuan || (s.Rules.Variant == VariantRiichi && s.Rules.MultiRon)
	for i, other := range cw.EligibleSeats {
		if _, done := cw.Responses[other]; done {
			continue
		}
		opts := rs.AllowedClaims(s, other, cw.FromSeat, cw.Tile, cw.IsRobbingKan)
		maxPossible := 0
		if opts.CanRon {
			maxPossible = 3
		} else if opts.CanPon || opts.CanMinggang {
			maxPossible = 2
		} else if len(opts.ChiOptions) > 0 {
			maxPossible = 1
		}
		if maxPossible > bestPrio || (maxPossible == bestPrio && (i < bestIndex || (maxPossible == 3 && multiRon))) {
			return gameEvent{Type: "claim_submit", Seat: s.Seats[seat], Private: true}
		}
	}

	// Resolve the claim window deterministically!
	return s.resolveClaimWindow()
}

func (s *state) ronCtx(seat, fromSeat int, tile Tile, isRobbingKan bool) winContext {
	return winContext{
		Seat:       seat,
		FromSeat:   fromSeat,
		Tile:       tile,
		Tsumo:      false,
		RobbingKan: isRobbingKan,
		LastTile:   len(s.Wall) == 0 && !isRobbingKan && (s.Rules.Variant != VariantRiichi || !s.LastKanDisc),
		GangPao:    s.LastKanDisc && !isRobbingKan,
	}
}

func (s *state) resolveClaimWindow() gameEvent {
	cw := s.Claim
	s.Claim = nil
	rs := s.rs()

	// 1. Check ron responses in counter-clockwise order from FromSeat.
	var ronSeats []int
	for step := 1; step < seatCount; step++ {
		seat := (cw.FromSeat + step) % seatCount
		if resp, ok := cw.Responses[seat]; ok && resp.Type == "ron" {
			ronSeats = append(ronSeats, seat)
		}
	}
	if len(ronSeats) > 0 {
		// WRC / head-bump mode (MultiRon == false) keeps only the closest winner in turn order.
		if s.Rules.Variant == VariantMCR || (s.Rules.Variant == VariantRiichi && !s.Rules.MultiRon) {
			ronSeats = ronSeats[:1]
		}
		// Riichi declaration discard intercepted by ron does NOT pay the 1000 deposit.
		s.RiichiDeclared = false
		ctxs := make([]winContext, 0, len(ronSeats))
		scores := make([]WinScore, 0, len(ronSeats))
		for _, ws := range ronSeats {
			ctx := s.ronCtx(ws, cw.FromSeat, cw.Tile, cw.IsRobbingKan)
			sc, _ := rs.EvaluateWin(s, ctx)
			ctxs = append(ctxs, ctx)
			scores = append(scores, sc)
		}
		rs.OnWins(s, ctxs, scores)
		ev := gameEvent{Type: "ron", FromSeat: s.Seats[cw.FromSeat], Tile: &cw.Tile}
		if s.LastResult != nil {
			ev.HandResult = s.LastResult
		}
		return ev
	}

	// If robbing-kan window had all passes, complete the kakan now.
	if cw.IsRobbingKan {
		s.completeKakan(cw.FromSeat, cw.KakanMeldIdx, cw.Tile)
		return gameEvent{Type: "kagang", Seat: s.Seats[cw.FromSeat], Tile: &cw.Tile, MeldType: "kagang"}
	}

	// Non-ron claim or all-pass: finalize pending riichi deposit (riichi succeeds even if called!).
	s.finalizeRiichiDeposit(cw.FromSeat)
	if s.Rules.Variant == VariantRiichi && s.checkFourKansAbort() {
		return gameEvent{Type: "four_kans", FromSeat: s.Seats[cw.FromSeat], HandResult: s.LastResult}
	}

	// 2. Check pon / minggang (unique by tile count).
	for _, seat := range cw.EligibleSeats {
		resp, ok := cw.Responses[seat]
		if !ok || (resp.Type != "pon" && resp.Type != "minggang") {
			continue
		}
		return s.executeOpenMeld(seat, cw.FromSeat, cw.Tile, resp.Type, resp.Tiles)
	}

	// 3. Check chi (only next seat).
	for _, seat := range cw.EligibleSeats {
		resp, ok := cw.Responses[seat]
		if !ok || resp.Type != "chi" {
			continue
		}
		return s.executeOpenMeld(seat, cw.FromSeat, cw.Tile, "chi", resp.Tiles)
	}

	// 4. Everyone passed: advance to next alive seat and draw.
	next := s.nextAliveSeat(cw.FromSeat)
	if next < 0 {
		rs.OnExhaustiveDraw(s)
	} else {
		s.drawFor(next, false)
	}
	return gameEvent{Type: "claim_pass", FromSeat: s.Seats[cw.FromSeat]}
}

func (s *state) executeOpenMeld(seat, fromSeat int, claimed Tile, meldType string, chosenIDs []int) gameEvent {
	rs := s.rs()
	if len(s.Discards[fromSeat]) > 0 {
		s.Discards[fromSeat][len(s.Discards[fromSeat])-1].Claimed = true
	}

	// If client omitted explicit tile IDs for pon/minggang, auto-select matching tiles.
	if len(chosenIDs) == 0 {
		need := 2
		if meldType == "minggang" {
			need = 3
		}
		for _, t := range s.Hands[seat] {
			if t.Kind == claimed.Kind {
				chosenIDs = append(chosenIDs, t.ID)
				if len(chosenIDs) == need {
					break
				}
			}
		}
	}

	meldTiles := make([]Tile, 0, len(chosenIDs)+1)
	var handKinds []int
	for _, id := range chosenIDs {
		pos := slices.IndexFunc(s.Hands[seat], func(t Tile) bool { return t.ID == id })
		t := s.Hands[seat][pos]
		meldTiles = append(meldTiles, t)
		handKinds = append(handKinds, t.Kind)
		s.Hands[seat] = slices.Delete(s.Hands[seat], pos, pos+1)
	}
	meldTiles = append(meldTiles, claimed)
	SortTiles(meldTiles)

	s.Melds[seat] = append(s.Melds[seat], Meld{
		Type:      meldType,
		Tiles:     meldTiles,
		FromSeat:  s.Seats[fromSeat],
		ClaimedID: claimed.ID,
		Open:      true,
	})
	s.FirstTurnOK = false
	s.clearIppatsu()
	s.TempFuriten[seat] = false // WRC: calling a meld clears temporary furiten for the caller.
	s.MissedRonFan[seat] = -1
	s.LastKanDisc = false

	if meldType == "minggang" {
		s.TotalKans++
		kanID := fmt.Sprintf("h%d-k%d", s.HandNumber, s.TotalKans)
		rs.OnKanSettled(s, seat, "minggang", fromSeat, kanID)
		s.drawFor(seat, true)
		return gameEvent{Type: "minggang", Seat: s.Seats[seat], FromSeat: s.Seats[fromSeat], Tiles: meldTiles, MeldType: "minggang"}
	}

	// Pon or Chi: caller must now discard (no draw). Set Riichi kuikae restrictions.
	s.Turn = seat
	s.JustDrew = false
	s.LastDrawnID = -1
	s.Phase = PhasePlaying
	s.KuikaeForbidden = nil
	if s.Rules.Variant == VariantRiichi {
		s.KuikaeForbidden = computeKuikae(meldType, claimed.Kind, handKinds)
	}
	return gameEvent{Type: meldType, Seat: s.Seats[seat], FromSeat: s.Seats[fromSeat], Tiles: meldTiles, MeldType: meldType}
}

// computeKuikae returns the tile kinds forbidden to discard immediately after chi/pon in Riichi.
func computeKuikae(meldType string, claimedKind int, handKinds []int) []int {
	if meldType == "pon" {
		return []int{claimedKind}
	}
	if meldType != "chi" || len(handKinds) != 2 {
		return nil
	}
	forbidden := []int{claimedKind}
	a, b := handKinds[0], handKinds[1]
	if a > b {
		a, b = b, a
	}
	// If the two tiles from hand are adjacent (e.g. 56 calling 4), both 4 and 7 are forbidden.
	if b-a == 1 {
		if claimedKind == a-1 && b%9 < 8 {
			forbidden = append(forbidden, b+1)
		} else if claimedKind == b+1 && a%9 > 0 {
			forbidden = append(forbidden, a-1)
		}
	}
	return forbidden
}

func (s *state) fourKansAbortPending() bool {
	if s.TotalKans < 4 {
		return false
	}
	// Abort if two or more distinct players have declared kans.
	kanPlayers := 0
	for i := range seatCount {
		for _, m := range s.Melds[i] {
			if m.Type == "angang" || m.Type == "minggang" || m.Type == "kagang" {
				kanPlayers++
				break
			}
		}
	}
	return kanPlayers >= 2
}

func (s *state) checkFourKansAbort() bool {
	if !s.fourKansAbortPending() {
		return false
	}
	s.finishDraw("four_kans", nil, nil, nil, true)
	return true
}

func (s *state) finishDraw(reason string, tenpai, flowerPigs []engine.SeatID, transfers []Transfer, renchan bool) {
	applyTransfers(&s.Scores, &s.Pot, s.Seats, transfers)
	s.HandTransfers = append(s.HandTransfers, transfers...)
	deltas := make(map[engine.SeatID]int, seatCount)
	after := make(map[engine.SeatID]int, seatCount)
	revealed := make(map[engine.SeatID][]Tile, seatCount)
	for i := range seatCount {
		seat := s.Seats[i]
		deltas[seat] = s.Scores[i] - s.HandStartScr[i]
		after[seat] = s.Scores[i]
		if slices.Contains(tenpai, seat) || s.WonSeats[i] || len(flowerPigs) > 0 {
			revealed[seat] = slices.Clone(s.Hands[i])
		}
	}
	s.NextRenchan = renchan
	s.LastResult = &HandResult{
		HandNumber:     s.HandNumber,
		RoundWind:      s.RoundWind,
		DealerIdx:      s.DealerIdx,
		Honba:          s.Honba,
		Reason:         reason,
		Wins:           slices.Clone(s.HandWins),
		TenpaiSeats:    tenpai,
		FlowerPigSeats: flowerPigs,
		Transfers:      slices.Clone(s.HandTransfers),
		ScoreDeltas:    deltas,
		ScoresAfter:    after,
		RevealedHands:  revealed,
		Renchan:        renchan,
	}
	s.Phase = PhaseHandResult
	if s.Rules.MatchLength == LengthSingle {
		s.finishMatch()
	}
}

func (s *state) finishMatch() {
	// In Riichi, remaining pot sticks at match end go to the top-ranked seat.
	if s.Pot > 0 {
		topIdx := 0
		for i := 1; i < seatCount; i++ {
			if s.Scores[i] > s.Scores[topIdx] {
				topIdx = i
			}
		}
		tr := Transfer{From: PotAccount, To: s.Seats[topIdx], Amount: s.Pot, Cause: "final_pot"}
		applyTransfers(&s.Scores, &s.Pot, s.Seats, []Transfer{tr})
		if s.LastResult != nil {
			result := *s.LastResult
			result.Transfers = append(slices.Clone(result.Transfers), tr)
			result.ScoreDeltas = maps.Clone(result.ScoreDeltas)
			result.ScoresAfter = maps.Clone(result.ScoresAfter)
			result.ScoreDeltas[s.Seats[topIdx]] += tr.Amount
			result.ScoresAfter[s.Seats[topIdx]] = s.Scores[topIdx]
			s.LastResult = &result
		}
	}
	maxScore := s.Scores[0]
	for i := 1; i < seatCount; i++ {
		if s.Scores[i] > maxScore {
			maxScore = s.Scores[i]
		}
	}
	winners := make([]engine.SeatID, 0, seatCount)
	for i := range seatCount {
		if s.Scores[i] == maxScore {
			winners = append(winners, s.Seats[i])
		}
	}
	s.Winners = winners
	s.Phase = PhaseFinished
}

func (s *state) applyNextHand(seat int) gameEvent {
	if s.rs().AdvanceNextHand(s) {
		s.finishMatch()
		return gameEvent{Type: "match_finished", Seat: s.Seats[seat]}
	}
	s.HandNumber++
	s.startHand()
	return gameEvent{Type: "next_hand", Seat: s.Seats[seat]}
}

func (rulesEngine) MarshalState(current engine.GameState) (json.RawMessage, error) {
	return json.Marshal(current.(state))
}

func (rulesEngine) UnmarshalState(data json.RawMessage) (engine.GameState, error) {
	var s state
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	if !s.Rules.valid() {
		return nil, errors.New("invalid mahjong snapshot")
	}
	return s, nil
}

func (rulesEngine) Project(current engine.GameState, viewer engine.SeatID) (json.RawMessage, error) {
	s := current.(state)
	return json.Marshal(s.viewFor(viewer, false))
}

func (rulesEngine) ProjectSpectator(current engine.GameState, mode string) (json.RawMessage, error) {
	s := current.(state)
	switch mode {
	case "", "hidden":
		return json.Marshal(s.viewFor("", false))
	case "all":
		return json.Marshal(s.viewFor("", true))
	default:
		return nil, errors.New("invalid spectator mode")
	}
}

func (s *state) viewFor(viewer engine.SeatID, revealAll bool) PlayerView {
	viewerIdx := s.seatIndex(viewer)
	v := PlayerView{
		Phase:          s.Phase,
		Rules:          s.Rules,
		HandNumber:     s.HandNumber,
		RoundWind:      s.RoundWind,
		DealerSeat:     s.Seats[s.DealerIdx],
		Honba:          s.Honba,
		Pot:            s.Pot,
		Seats:          s.Seats,
		ActivePlayers:  s.ActivePlayers(),
		TurnSeat:       s.Seats[s.Turn],
		WallRemaining:  len(s.Wall),
		DoraIndicators: s.doraIndicators(),
		Scores:         make(map[engine.SeatID]int, seatCount),
		Hand:           []Tile{},
		HandCounts:     make(map[engine.SeatID]int, seatCount),
		LastDrawnID:    -1,
		Melds:          make(map[engine.SeatID][]Meld, seatCount),
		Discards:       make(map[engine.SeatID][]Discard, seatCount),
		LastResult:     s.LastResult,
		Winners:        slices.Clone(s.Winners),
	}
	if s.Rules.Variant == VariantRiichi {
		v.Riichi = make(map[engine.SeatID]bool, seatCount)
	}
	if s.Rules.Variant == VariantSichuan {
		v.VoidSuits = make(map[engine.SeatID]int, seatCount)
		v.WonSeats = make(map[engine.SeatID]bool, seatCount)
		v.HandWins = slices.Clone(s.HandWins)
		if s.Phase == PhaseSwapThree {
			v.SwapSubmitted = make(map[engine.SeatID]bool, seatCount)
			for i := range seatCount {
				v.SwapSubmitted[s.Seats[i]] = len(s.SwapChoices[i]) == 3
			}
		}
		if s.Phase == PhaseChooseVoid {
			v.VoidSubmitted = make(map[engine.SeatID]bool, seatCount)
			for i := range seatCount {
				v.VoidSubmitted[s.Seats[i]] = s.VoidChosen[i]
			}
		}
	}
	if s.Rules.Variant == VariantMCR && s.Rules.FlowersEnabled {
		v.Flowers = make(map[engine.SeatID][]Tile, seatCount)
	}
	if revealAll {
		v.Hands = make(map[engine.SeatID][]Tile, seatCount)
	}
	allVoidDone := s.Phase != PhaseSwapThree && s.Phase != PhaseChooseVoid
	for i := range seatCount {
		seat := s.Seats[i]
		v.Scores[seat] = s.Scores[i]
		v.HandCounts[seat] = len(s.Hands[i])
		v.Melds[seat] = slices.Clone(s.Melds[i])
		v.Discards[seat] = slices.Clone(s.Discards[i])
		if v.Riichi != nil {
			v.Riichi[seat] = s.Riichi[i]
		}
		if v.VoidSuits != nil {
			if allVoidDone || i == viewerIdx || revealAll {
				v.VoidSuits[seat] = s.VoidSuits[i]
			} else {
				v.VoidSuits[seat] = -1
			}
		}
		if v.WonSeats != nil {
			v.WonSeats[seat] = s.WonSeats[i]
		}
		if v.Flowers != nil {
			v.Flowers[seat] = slices.Clone(s.Flowers[i])
		}
		if i == viewerIdx {
			v.Hand = slices.Clone(s.Hands[i])
			if s.Turn == i && s.JustDrew {
				v.LastDrawnID = s.LastDrawnID
			}
		}
		if revealAll {
			v.Hands[seat] = slices.Clone(s.Hands[i])
		}
	}
	if s.Phase == PhaseClaim && s.Claim != nil {
		t := s.Claim.Tile
		v.ClaimTile = &t
		v.ClaimFromSeat = s.Seats[s.Claim.FromSeat]
		v.ClaimRobKan = s.Claim.IsRobbingKan
	}
	// Compute per-discard tenpai hints for the active acting player.
	if viewerIdx >= 0 && s.Phase == PhasePlaying && s.Turn == viewerIdx {
		v.TenpaiHints = s.computeTenpaiHints(viewerIdx)
	}
	return v
}

func (s *state) computeTenpaiHints(seat int) map[int][]WaitPreview {
	rs := s.rs()
	visible := s.visibleBasicCounts(seat)
	opts := rs.FormOpts(s, seat)
	var out map[int][]WaitPreview
	seenKind := make(map[int][]WaitPreview)

	for _, t := range s.Hands[seat] {
		if !rs.CanDiscard(s, seat, t) {
			continue
		}
		if cached, ok := seenKind[t.Kind]; ok {
			if len(cached) > 0 {
				if out == nil {
					out = make(map[int][]WaitPreview)
				}
				out[t.ID] = cached
			}
			continue
		}
		// Build 13-tile counts after discarding t.
		counts := CountTiles(s.Hands[seat])
		counts[t.Kind]--
		waits := WaitingKinds(counts, s.Melds[seat], opts)
		var previews []WaitPreview
		for _, wk := range waits {
			rem := max(0, 4-visible[wk])
			// Check whether winning on wk satisfies ruleset scoring threshold (on tsumo or ron).
			valid := s.canWinOnWait(seat, t.ID, wk)
			previews = append(previews, WaitPreview{Kind: wk, Remain: rem, Valid: valid})
		}
		seenKind[t.Kind] = previews
		if len(previews) > 0 {
			if out == nil {
				out = make(map[int][]WaitPreview)
			}
			out[t.ID] = previews
		}
	}
	return out
}

func (s *state) canWinOnWait(seat, discardID, waitKind int) bool {
	rs := s.rs()
	probe := s.clone()
	pos := slices.IndexFunc(probe.Hands[seat], func(t Tile) bool { return t.ID == discardID })
	if pos < 0 {
		return false
	}
	discarded := probe.Hands[seat][pos]
	probe.Hands[seat] = slices.Delete(probe.Hands[seat], pos, pos+1)
	probe.Discards[seat] = append(probe.Discards[seat], Discard{Tile: discarded})
	syn := Tile{ID: -100 - waitKind, Kind: waitKind}
	// Check ron validity first, then tsumo validity (e.g. Riichi furiten or menzen tsumo).
	if _, ok := rs.EvaluateWin(&probe, winContext{Seat: seat, FromSeat: (seat + 1) % seatCount, Tile: syn, Tsumo: false}); ok {
		return true
	}
	probe.Hands[seat] = append(probe.Hands[seat], syn)
	if _, ok := rs.EvaluateWin(&probe, winContext{Seat: seat, FromSeat: -1, Tile: syn, Tsumo: true}); ok {
		return true
	}
	return false
}

func (rulesEngine) ProjectEvent(raw json.RawMessage, viewer engine.SeatID) (json.RawMessage, error) {
	var e gameEvent
	if err := json.Unmarshal(raw, &e); err != nil {
		return nil, err
	}
	if e.Private && (viewer == "" || viewer != e.Seat) {
		return json.Marshal(gameEvent{Type: e.Type, Seat: e.Seat, Private: true})
	}
	return raw, nil
}

func (rulesEngine) LegalActions(current engine.GameState, seat engine.SeatID) (json.RawMessage, error) {
	s := current.(state)
	return json.Marshal(s.legalHintsFor(s.seatIndex(seat)))
}

func (rulesEngine) CheckResult(current engine.GameState) *engine.GameResult {
	s := current.(state)
	if s.Phase != PhaseFinished {
		return &engine.GameResult{Winners: []engine.SeatID{}}
	}
	return &engine.GameResult{
		Finished: true,
		Winners:  slices.Clone(s.Winners),
		Reason:   "mahjong_" + s.Rules.Variant,
	}
}

// ResolveResign credits the highest-scoring non-resigning seat(s) on resign or timeout.
func (rulesEngine) ResolveResign(current engine.GameState, loser engine.SeatID) *engine.GameResult {
	s := current.(state)
	winners := make([]engine.SeatID, 0, seatCount-1)
	best := 0
	haveBest := false
	for i := range seatCount {
		if s.Seats[i] == loser {
			continue
		}
		if !haveBest || s.Scores[i] > best {
			best = s.Scores[i]
			haveBest = true
			winners = winners[:0]
			winners = append(winners, s.Seats[i])
		} else if s.Scores[i] == best {
			winners = append(winners, s.Seats[i])
		}
	}
	return &engine.GameResult{Finished: true, Winners: winners, Reason: "resign"}
}
