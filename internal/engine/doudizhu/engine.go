package doudizhu

import (
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"maps"
	"math/rand/v2"
	"slices"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
)

const (
	phaseBidding  = "bidding"
	phasePlaying  = "playing"
	phaseFinished = "finished"

	shuffleStandard  = "standard"
	shuffleNoShuffle = "no_shuffle"
	bidRandom        = "random"
	bidSeat0         = "seat0"

	maxBid      = 3
	maxRedeals  = 3
	reasonLLWin = "landlord_win"
	reasonPSWin = "peasants_win"
	reasonQuit  = "resign"
)

// RuleConfig selects deck shaping and who bids first for a new match.
type RuleConfig struct {
	ShuffleMode  string `json:"shuffleMode,omitempty"`
	FirstBidMode string `json:"firstBidMode,omitempty"`
}

type rules struct{}

// New returns a stateless Dou Dizhu engine.
func New() engine.GameEngine { return rules{} }

// state is the immutable-ish core; Apply clones every mutable field before use.
type state struct {
	Seats        [seatCount]engine.SeatID      `json:"seats"`
	Hands        [seatCount][]int              `json:"hands"`
	Kitty        []int                         `json:"kitty"`
	Phase        string                        `json:"phase"`
	Turn         int                           `json:"turn"`
	Landlord     int                           `json:"landlord"`
	Winner       int                           `json:"winner"`
	Bids         map[engine.SeatID]int         `json:"bids"`
	BidCount     int                           `json:"bidCount"`
	HighestBid   int                           `json:"highestBid"`
	HighestSeat  int                           `json:"highestSeat"`
	BaseScore    int                           `json:"baseScore"`
	Multiplier   int                           `json:"multiplier"`
	BombsPlayed  int                           `json:"bombsPlayed"`
	Spring       bool                          `json:"spring"`
	AntiSpring   bool                          `json:"antiSpring"`
	RedealCount  int                           `json:"redealCount"`
	FirstBidder  int                           `json:"firstBidder"`
	LandlordPlay int                           `json:"landlordPlays"`
	PeasantPlay  int                           `json:"peasantPlays"`
	LastPlay     *play                         `json:"lastPlay"`
	TablePlays   map[engine.SeatID]tableAction `json:"tablePlays,omitempty"`
	PlayHistory  []play                        `json:"playHistory,omitempty"`
	PassCount    int                           `json:"passCount"`
	DealKey      [32]byte                      `json:"dealKey"`
	ShuffleMode  string                        `json:"shuffleMode"`
	FirstBidMode string                        `json:"firstBidMode"`
}

type action struct {
	Type  string `json:"type"`
	Score *int   `json:"score,omitempty"`
	Cards []int  `json:"cards,omitempty"`
}

type play struct {
	Seat    engine.SeatID `json:"seat"`
	Cards   []Card        `json:"cards"`
	Pattern Pattern       `json:"pattern"`
}

type tableAction struct {
	Type    string   `json:"type"`
	Cards   []Card   `json:"cards,omitempty"`
	Pattern *Pattern `json:"pattern,omitempty"`
}

type event struct {
	Type    string        `json:"type"`
	Seat    engine.SeatID `json:"seat,omitempty"`
	Cards   []Card        `json:"cards,omitempty"`
	Pattern *Pattern      `json:"pattern,omitempty"`
	Score   *int          `json:"score,omitempty"`
}

// playerView is the seat- or spectator-facing projection.
type playerView struct {
	Phase         string                        `json:"phase"`
	Seats         [seatCount]engine.SeatID      `json:"seats"`
	ActivePlayers []engine.SeatID               `json:"activePlayers"`
	Hand          []Card                        `json:"hand"`
	Hands         map[engine.SeatID][]Card      `json:"hands,omitempty"`
	HandCounts    map[engine.SeatID]int         `json:"handCounts"`
	Kitty         []Card                        `json:"kitty"`
	Landlord      engine.SeatID                 `json:"landlord"`
	Bids          map[engine.SeatID]int         `json:"bids"`
	HighestBid    int                           `json:"highestBid"`
	BaseScore     int                           `json:"baseScore"`
	Multiplier    int                           `json:"multiplier"`
	BombsPlayed   int                           `json:"bombsPlayed"`
	Spring        bool                          `json:"spring"`
	AntiSpring    bool                          `json:"antiSpring"`
	RedealCount   int                           `json:"redealCount"`
	ShuffleMode   string                        `json:"shuffleMode"`
	LastPlay      *play                         `json:"lastPlay"`
	PassCount     int                           `json:"passCount"`
	TablePlays    map[engine.SeatID]tableAction `json:"tablePlays"`
	PlayHistory   []play                        `json:"playHistory"`
}

func (rules) ID() string      { return "doudizhu" }
func (rules) MinPlayers() int { return seatCount }
func (rules) MaxPlayers() int { return seatCount }

func (rules) Init(config json.RawMessage, seats []engine.SeatID, seed []byte) (engine.GameState, error) {
	var cfg RuleConfig
	if len(config) != 0 {
		if err := json.Unmarshal(config, &cfg); err != nil {
			return nil, err
		}
	}
	if !validSeats(seats) {
		return nil, errors.New("doudizhu requires three distinct seats")
	}
	cfg.ShuffleMode = cmp.Or(cfg.ShuffleMode, shuffleStandard)
	cfg.FirstBidMode = cmp.Or(cfg.FirstBidMode, bidRandom)
	if !validShuffle(cfg.ShuffleMode) || !validBidMode(cfg.FirstBidMode) {
		return nil, errors.New("invalid doudizhu config")
	}
	key := sha256.Sum256(seed)
	first := 0
	if cfg.FirstBidMode == bidRandom {
		first = rand.New(rand.NewChaCha8(key)).IntN(seatCount)
	}
	hands, kitty := dealHands(key, cfg.ShuffleMode)
	s := state{
		Seats: [seatCount]engine.SeatID(seats), Hands: hands, Kitty: kitty,
		Phase: phaseBidding, Turn: first, Landlord: -1, Winner: -1, HighestSeat: -1,
		Bids:         make(map[engine.SeatID]int, seatCount),
		FirstBidder:  first,
		DealKey:      key,
		ShuffleMode:  cfg.ShuffleMode,
		FirstBidMode: cfg.FirstBidMode,
	}
	for _, seat := range s.Seats {
		s.Bids[seat] = -1
	}
	return s, nil
}

func validSeats(seats []engine.SeatID) bool {
	if len(seats) != seatCount {
		return false
	}
	for i, seat := range seats {
		if seat == "" || slices.Contains(seats[:i], seat) {
			return false
		}
	}
	return true
}

func validPhase(phase string) bool {
	return phase == phaseBidding || phase == phasePlaying || phase == phaseFinished
}

func validShuffle(mode string) bool { return mode == shuffleStandard || mode == shuffleNoShuffle }
func validBidMode(mode string) bool { return mode == bidRandom || mode == bidSeat0 }
func nextSeat(i int) int            { return (i + 1) % seatCount }

func (s state) ActivePlayers() []engine.SeatID {
	if s.Phase == phaseFinished {
		return []engine.SeatID{}
	}
	return []engine.SeatID{s.Seats[s.Turn]}
}

// allowedBids lists the scores the current highest bid still permits.
func (s state) allowedBids() []int {
	bids := []int{0}
	for score := s.HighestBid + 1; score <= maxBid; score++ {
		bids = append(bids, score)
	}
	return bids
}

func (s state) legalEvent(viewer engine.SeatID, data json.RawMessage) (event, error) {
	var a action
	if err := json.Unmarshal(data, &a); err != nil {
		return event{}, err
	}
	if !slices.Contains(s.ActivePlayers(), viewer) {
		return event{}, errors.New("seat cannot act in this phase")
	}
	seat := slices.Index(s.Seats[:], viewer)
	switch a.Type {
	case "bid":
		if s.Phase != phaseBidding || a.Score == nil {
			break
		}
		if !slices.Contains(s.allowedBids(), *a.Score) {
			return event{}, errors.New("bid is not allowed")
		}
		score := *a.Score
		return event{Type: "bid", Seat: viewer, Score: &score}, nil
	case "play":
		if s.Phase != phasePlaying {
			break
		}
		var seen [deckSize]bool
		for _, id := range a.Cards {
			if id < 0 || id >= deckSize || seen[id] || !slices.Contains(s.Hands[seat], id) {
				return event{}, errors.New("card is repeated or not in hand")
			}
			seen[id] = true
		}
		cards := visibleCards(a.Cards)
		pattern, ok := EvalPattern(cards)
		if !ok || (s.LastPlay != nil && !CanBeat(s.LastPlay.Pattern, pattern)) {
			return event{}, errors.New("invalid play for this trick")
		}
		return event{Type: "play", Seat: viewer, Cards: cards, Pattern: &pattern}, nil
	case "pass":
		if s.Phase == phasePlaying && s.LastPlay != nil {
			return event{Type: "pass", Seat: viewer}, nil
		}
	}
	return event{}, errors.New("action is not legal in this phase")
}

func (rules) Validate(current engine.GameState, seat engine.SeatID, data json.RawMessage) error {
	_, err := current.(state).legalEvent(seat, data)
	return err
}

func (rules) Apply(current engine.GameState, seat engine.SeatID, data json.RawMessage) (engine.GameState, json.RawMessage, error) {
	s := current.(state)
	e, err := s.legalEvent(seat, data)
	if err != nil {
		return nil, nil, err
	}

	for i := range s.Hands {
		s.Hands[i] = slices.Clone(s.Hands[i])
	}
	s.Kitty = slices.Clone(s.Kitty)
	s.Bids = maps.Clone(s.Bids)
	s.TablePlays = maps.Clone(s.TablePlays)
	s.PlayHistory = slices.Clone(s.PlayHistory)
	index := slices.Index(s.Seats[:], seat)
	switch e.Type {
	case "bid":
		s.bid(index, *e.Score)
	case "play":
		s.play(index, e)
	case "pass":
		s.pass()
	}
	raw, err := json.Marshal(e)
	return s, raw, err
}

func (s *state) bid(seat, score int) {
	s.Bids[s.Seats[seat]] = score
	s.BidCount++
	if score > 0 {
		s.HighestBid, s.HighestSeat = score, seat
	}
	switch {
	case score == maxBid:
		s.startPlay(seat, maxBid)
	case s.BidCount < seatCount:
		s.Turn = s.nextBidder(seat)
	case s.HighestBid > 0:
		s.startPlay(s.HighestSeat, s.HighestBid)
	default:
		s.redeal()
	}
}

func (s state) nextBidder(after int) int {
	seat := nextSeat(after)
	for s.Bids[s.Seats[seat]] >= 0 {
		seat = nextSeat(seat)
	}
	return seat
}

func (s *state) redeal() {
	s.RedealCount++
	if s.RedealCount < maxRedeals {
		s.DealKey = sha256.Sum256(s.DealKey[:])
		s.Hands, s.Kitty = dealHands(s.DealKey, s.ShuffleMode)
		s.Bids = make(map[engine.SeatID]int, seatCount)
		for _, seat := range s.Seats {
			s.Bids[seat] = -1
		}
		s.BidCount, s.HighestBid, s.HighestSeat = 0, 0, -1
		s.Turn = s.FirstBidder
		return
	}
	// Three all-pass rounds would deadlock the table, so the first bidder takes
	// the land at the minimum stake.
	s.startPlay(s.FirstBidder, 1)
}

func (s *state) startPlay(landlord, base int) {
	s.Landlord = landlord
	s.BaseScore = base
	s.Multiplier = base
	s.Phase = phasePlaying
	s.Hands[landlord] = append(slices.Clone(s.Hands[landlord]), s.Kitty...)
	s.Turn = landlord
	s.BombsPlayed, s.PassCount = 0, 0
	s.LandlordPlay, s.PeasantPlay = 0, 0
	s.Spring, s.AntiSpring = false, false
	s.LastPlay, s.TablePlays, s.PlayHistory = nil, nil, nil
}

func (s *state) play(seat int, e event) {
	s.Hands[seat] = slices.DeleteFunc(s.Hands[seat], func(id int) bool {
		return slices.ContainsFunc(e.Cards, func(card Card) bool { return id == card.ID })
	})
	if s.LastPlay == nil || s.TablePlays == nil {
		s.TablePlays = make(map[engine.SeatID]tableAction, seatCount)
	}
	p := *e.Pattern
	s.TablePlays[e.Seat] = tableAction{Type: "play", Cards: slices.Clone(e.Cards), Pattern: &p}
	s.PlayHistory = append(s.PlayHistory, play{Seat: e.Seat, Cards: slices.Clone(e.Cards), Pattern: p})
	s.LastPlay = &play{Seat: e.Seat, Cards: e.Cards, Pattern: p}
	s.PassCount = 0
	if p.BombTier > 0 {
		s.BombsPlayed++
		s.Multiplier *= 2
	}
	if seat == s.Landlord {
		s.LandlordPlay++
	} else {
		s.PeasantPlay++
	}
	if len(s.Hands[seat]) == 0 {
		s.finish(seat)
		return
	}
	s.Turn = nextSeat(seat)
}

// finish records the winner and applies the spring multipliers.
func (s *state) finish(winner int) {
	s.Winner = winner
	s.Phase = phaseFinished
	if winner == s.Landlord {
		if s.PeasantPlay == 0 {
			s.Spring = true
			s.Multiplier *= 2
		}
		return
	}
	if s.LandlordPlay == 1 {
		s.AntiSpring = true
		s.Multiplier *= 2
	}
}

func (s *state) pass() {
	if s.TablePlays == nil {
		s.TablePlays = make(map[engine.SeatID]tableAction, seatCount)
	}
	s.TablePlays[s.Seats[s.Turn]] = tableAction{Type: "pass"}
	s.PassCount++
	if s.PassCount < seatCount-1 {
		s.Turn = nextSeat(s.Turn)
		return
	}
	// Both responders passed: the trick returns to the player who led it, and
	// the table keeps showing that trick until the next lead clears it.
	s.Turn = slices.Index(s.Seats[:], s.LastPlay.Seat)
	s.LastPlay = nil
	s.PassCount = 0
}

func (rules) MarshalState(current engine.GameState) (json.RawMessage, error) {
	return json.Marshal(current.(state))
}

func (rules) UnmarshalState(data json.RawMessage) (engine.GameState, error) {
	s := state{Landlord: -1, HighestSeat: -1, Winner: -1}
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	snapshotInvalid := errors.New("invalid doudizhu snapshot")
	if !validSeats(s.Seats[:]) || !validPhase(s.Phase) || !validShuffle(s.ShuffleMode) || !validBidMode(s.FirstBidMode) {
		return nil, snapshotInvalid
	}
	if s.Landlord < -1 || s.Landlord >= seatCount || s.Turn < 0 || s.Turn >= seatCount {
		return nil, snapshotInvalid
	}
	var seen [deckSize]bool
	for _, hand := range s.Hands {
		if len(hand) > handSize+kittySize {
			return nil, snapshotInvalid
		}
		for _, id := range hand {
			if id < 0 || id >= deckSize || seen[id] {
				return nil, snapshotInvalid
			}
			seen[id] = true
		}
	}
	if len(s.Kitty) != 0 && len(s.Kitty) != kittySize {
		return nil, snapshotInvalid
	}
	return s, nil
}

func (rules) Project(current engine.GameState, viewer engine.SeatID) (json.RawMessage, error) {
	return json.Marshal(current.(state).viewFor(viewer))
}

func (r rules) ProjectSpectator(current engine.GameState, mode string) (json.RawMessage, error) {
	s := current.(state)
	v := s.viewFor("")
	var indices []int
	switch mode {
	case "", "hidden":
		return json.Marshal(v)
	case "landlord":
		if s.Landlord >= 0 {
			indices = []int{s.Landlord}
		} else {
			indices = []int{0}
		}
	case "peasants":
		if s.Landlord >= 0 {
			for i := range seatCount {
				if i != s.Landlord {
					indices = append(indices, i)
				}
			}
		} else {
			indices = []int{1, 2}
		}
	case "all":
		for i := range seatCount {
			indices = append(indices, i)
		}
	default:
		return nil, errors.New("invalid spectator mode")
	}
	v.Hands = make(map[engine.SeatID][]Card, len(indices))
	for _, i := range indices {
		v.Hands[s.Seats[i]] = visibleCards(s.Hands[i])
	}
	return json.Marshal(v)
}

func (s state) viewFor(viewer engine.SeatID) playerView {
	v := playerView{
		Phase: s.Phase, Seats: s.Seats, ActivePlayers: s.ActivePlayers(), Hand: []Card{},
		HandCounts: make(map[engine.SeatID]int, seatCount), Kitty: []Card{},
		Bids: make(map[engine.SeatID]int, seatCount), HighestBid: s.HighestBid,
		BaseScore: s.BaseScore, Multiplier: s.Multiplier, BombsPlayed: s.BombsPlayed,
		Spring: s.Spring, AntiSpring: s.AntiSpring, RedealCount: s.RedealCount,
		ShuffleMode: s.ShuffleMode, LastPlay: s.LastPlay, PassCount: s.PassCount,
		TablePlays:  make(map[engine.SeatID]tableAction, len(s.TablePlays)),
		PlayHistory: append([]play{}, s.PlayHistory...),
	}
	if s.Landlord >= 0 {
		v.Landlord = s.Seats[s.Landlord]
		v.Kitty = visibleCards(s.Kitty)
	}
	for i, seat := range s.Seats {
		v.HandCounts[seat] = len(s.Hands[i])
		if viewer == seat {
			v.Hand = visibleCards(s.Hands[i])
		}
	}
	for seat, score := range s.Bids {
		if score >= 0 {
			v.Bids[seat] = score
		}
	}
	maps.Copy(v.TablePlays, s.TablePlays)
	return v
}

func (rules) ProjectEvent(raw json.RawMessage, _ engine.SeatID) (json.RawMessage, error) {
	return raw, nil
}

type actionHints struct {
	Phase       string `json:"phase"`
	AllowedBids []int  `json:"allowedBids,omitempty"`
	MustLead    bool   `json:"mustLead"`
	CanPass     bool   `json:"canPass"`
}

func (rules) LegalActions(current engine.GameState, seat engine.SeatID) (json.RawMessage, error) {
	s := current.(state)
	hints := actionHints{Phase: s.Phase}
	if slices.Contains(s.ActivePlayers(), seat) {
		switch s.Phase {
		case phaseBidding:
			hints.AllowedBids = s.allowedBids()
		case phasePlaying:
			hints.MustLead = s.LastPlay == nil
			hints.CanPass = !hints.MustLead
		}
	}
	return json.Marshal(hints)
}

func (rules) CheckResult(current engine.GameState) *engine.GameResult {
	s := current.(state)
	if s.Phase != phaseFinished || s.Winner < 0 {
		return &engine.GameResult{Winners: []engine.SeatID{}}
	}
	if s.Winner == s.Landlord {
		return &engine.GameResult{Finished: true, Winners: []engine.SeatID{s.Seats[s.Landlord]}, Reason: reasonLLWin}
	}
	winners := make([]engine.SeatID, 0, seatCount-1)
	for i, seat := range s.Seats {
		if i != s.Landlord {
			winners = append(winners, seat)
		}
	}
	return &engine.GameResult{Finished: true, Winners: winners, Reason: reasonPSWin}
}

// ResolveResign hands the match to the resigning seat's opponents. During
// bidding nobody owns a side yet, so the other two seats simply take the win.
func (rules) ResolveResign(current engine.GameState, seat engine.SeatID) *engine.GameResult {
	s := current.(state)
	index := slices.Index(s.Seats[:], seat)
	if index < 0 {
		return &engine.GameResult{Winners: []engine.SeatID{}}
	}
	if s.Phase == phaseBidding || s.Landlord < 0 {
		winners := make([]engine.SeatID, 0, seatCount-1)
		for i, id := range s.Seats {
			if i != index {
				winners = append(winners, id)
			}
		}
		return &engine.GameResult{Finished: true, Winners: winners, Reason: reasonQuit}
	}
	if index == s.Landlord {
		winners := make([]engine.SeatID, 0, seatCount-1)
		for i, id := range s.Seats {
			if i != s.Landlord {
				winners = append(winners, id)
			}
		}
		return &engine.GameResult{Finished: true, Winners: winners, Reason: reasonPSWin}
	}
	return &engine.GameResult{Finished: true, Winners: []engine.SeatID{s.Seats[s.Landlord]}, Reason: reasonLLWin}
}

// FallbackAction picks the weakest legal move without searching combinations.
func FallbackAction(current engine.GameState, seat engine.SeatID) (json.RawMessage, error) {
	s := current.(state)
	if !slices.Contains(s.ActivePlayers(), seat) {
		return nil, errors.New("seat cannot act in this phase")
	}
	index := slices.Index(s.Seats[:], seat)
	switch s.Phase {
	case phaseBidding:
		score := 0
		return json.Marshal(action{Type: "bid", Score: &score})
	case phasePlaying:
		if s.LastPlay != nil {
			return json.Marshal(action{Type: "pass"})
		}
		id := weakestCard(s.Hands[index])
		return json.Marshal(action{Type: "play", Cards: []int{id}})
	}
	return nil, errors.New("no fallback action")
}
