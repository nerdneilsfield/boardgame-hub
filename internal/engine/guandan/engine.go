// Package guandan implements a four-seat, two-deck Guandan rules engine.
package guandan

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"slices"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
)

const (
	phasePlaying  = "playing"
	phaseTribute  = "tribute"
	phaseReturn   = "return_tribute"
	phaseFinished = "finished"
	modeUpgrade   = "upgrade"
	modeSingle    = "single"
)

type rules struct{}

// New returns a stateless Guandan engine.
func New() engine.GameEngine { return rules{} }

type state struct {
	Seats       [seatCount]engine.SeatID `json:"seats"`
	Hands       [seatCount][]int         `json:"hands"`
	Round       int                      `json:"round"`
	RoundsMode  string                   `json:"roundsMode"`
	LevelRank   int                      `json:"levelRank"`
	LevelTeam   int                      `json:"levelTeam"`
	TeamLevels  [2]int                   `json:"teamLevels"`
	Phase       string                   `json:"phase"`
	Turn        int                      `json:"turn"`
	FinishOrder []int                    `json:"finishOrder"`
	LastPlay    *play                    `json:"lastPlay"`
	PassCount   int                      `json:"passCount"`
	Exchanges   []exchange               `json:"exchanges"`
	OpeningSeat int                      `json:"openingSeat"`
	Resisted    bool                     `json:"resisted"`
	DealKey     [32]byte                 `json:"dealKey"`
}

type action struct {
	Type  string `json:"type"`
	Cards []int  `json:"cards,omitempty"`
	Card  *int   `json:"card,omitempty"`
}

type play struct {
	Seat    engine.SeatID `json:"seat"`
	Cards   []Card        `json:"cards"`
	Pattern Pattern       `json:"pattern"`
}

type event struct {
	Type     string        `json:"type"`
	Seat     engine.SeatID `json:"seat,omitempty"`
	Cards    []Card        `json:"cards,omitempty"`
	Pattern  *Pattern      `json:"pattern,omitempty"`
	FromSeat engine.SeatID `json:"fromSeat,omitempty"`
	ToSeat   engine.SeatID `json:"toSeat,omitempty"`
	Card     *Card         `json:"card,omitempty"`
}

type playerView struct {
	Phase         string                   `json:"phase"`
	Round         int                      `json:"round"`
	RoundsMode    string                   `json:"roundsMode"`
	LevelRank     int                      `json:"levelRank"`
	TeamLevels    [2]int                   `json:"teamLevels"`
	Seats         [seatCount]engine.SeatID `json:"seats"`
	ActivePlayers []engine.SeatID          `json:"activePlayers"`
	Hand          []Card                   `json:"hand"`
	HandCounts    map[engine.SeatID]int    `json:"handCounts"`
	FinishOrder   []engine.SeatID          `json:"finishOrder"`
	LastPlay      *play                    `json:"lastPlay"`
	PassCount     int                      `json:"passCount"`
	TributeInfo   tributeView              `json:"tributeInfo"`
}

type tributeView struct {
	OpeningSeat engine.SeatID  `json:"openingSeat,omitempty"`
	Resisted    bool           `json:"resisted"`
	Exchanges   []exchangeView `json:"exchanges"`
}

type exchangeView struct {
	FromSeat   engine.SeatID `json:"fromSeat"`
	ToSeat     engine.SeatID `json:"toSeat,omitempty"`
	Tribute    *Card         `json:"tribute,omitempty"`
	Returned   bool          `json:"returned"`
	ReturnCard *Card         `json:"returnCard,omitempty"`
}

func (rules) ID() string      { return "guandan" }
func (rules) MinPlayers() int { return seatCount }
func (rules) MaxPlayers() int { return seatCount }

func (rules) Init(config json.RawMessage, seats []engine.SeatID, seed []byte) (engine.GameState, error) {
	cfg := struct {
		RoundsMode string `json:"roundsMode"`
		StartLevel int    `json:"startLevel"`
	}{modeUpgrade, firstRank}
	if len(config) != 0 {
		if err := json.Unmarshal(config, &cfg); err != nil {
			return nil, err
		}
	}
	if !validSeats(seats) {
		return nil, errors.New("guandan requires four distinct seats")
	}
	if !validMode(cfg.RoundsMode) || !validLevel(cfg.StartLevel) {
		return nil, errors.New("invalid guandan rounds mode or start level")
	}
	key := sha256.Sum256(seed)
	return state{
		Seats: [seatCount]engine.SeatID(seats), Hands: shuffledHands(key), Round: 1,
		RoundsMode: cfg.RoundsMode, LevelRank: cfg.StartLevel, TeamLevels: [2]int{cfg.StartLevel, cfg.StartLevel},
		Phase: phasePlaying, DealKey: key,
	}, nil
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

func validLevel(level int) bool  { return level >= firstRank && level <= ace }
func validMode(mode string) bool { return mode == modeSingle || mode == modeUpgrade }
func nextSeat(i int) int         { return (i + 1) % seatCount }
func teammate(i int) int         { return (i + 2) % seatCount }

func (s state) ActivePlayers() []engine.SeatID {
	out := []engine.SeatID{}
	switch s.Phase {
	case phasePlaying:
		out = append(out, s.Seats[s.Turn])
	case phaseTribute:
		for _, x := range s.Exchanges {
			if x.Tribute == nil {
				out = append(out, s.Seats[x.From])
			}
		}
	case phaseReturn:
		for _, x := range s.Exchanges {
			if x.ReturnCard == nil {
				out = append(out, s.Seats[x.To])
			}
		}
	}
	return out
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
	case "play":
		if s.Phase != phasePlaying {
			break
		}
		var seen [cardCount]bool
		for _, id := range a.Cards {
			if id < 0 || id >= cardCount || seen[id] || !slices.Contains(s.Hands[seat], id) {
				return event{}, errors.New("card is repeated or not in hand")
			}
			seen[id] = true
		}
		cards := visibleCards(a.Cards)
		pattern, ok := EvalPattern(cards, s.LevelRank)
		if !ok || (s.LastPlay != nil && !CanBeat(s.LastPlay.Pattern, pattern)) {
			return event{}, errors.New("invalid play for this trick")
		}
		return event{Type: "play", Seat: viewer, Cards: cards, Pattern: &pattern}, nil
	case "pass":
		if s.Phase == phasePlaying && s.LastPlay != nil {
			return event{Type: "pass", Seat: viewer}, nil
		}
	case phaseTribute, phaseReturn:
		giving := a.Type == phaseTribute
		if s.Phase == a.Type && a.Card != nil &&
			slices.Contains(bestExchangeCards(s.Hands[seat], s.LevelRank, giving), *a.Card) {
			card := ParseCard(*a.Card)
			return event{Type: a.Type, FromSeat: viewer, Card: &card}, nil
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
	s.FinishOrder = slices.Clone(s.FinishOrder)
	s.Exchanges = slices.Clone(s.Exchanges)
	index := slices.Index(s.Seats[:], seat)
	switch e.Type {
	case "play":
		s.play(index, e)
	case "pass":
		s.pass()
	case phaseTribute:
		pending := s.pendingExchange(index, true)
		s.giveTribute(pending, *e.Card)
		if to := s.Exchanges[pending].To; to >= 0 {
			e.ToSeat = s.Seats[to]
		}
	case phaseReturn:
		pending := s.pendingExchange(index, false)
		e.ToSeat = s.Seats[s.Exchanges[pending].From]
		s.returnTribute(pending, *e.Card)
	}
	raw, err := json.Marshal(e)
	return s, raw, err
}

func (s *state) play(seat int, e event) {
	s.Hands[seat] = slices.DeleteFunc(s.Hands[seat], func(id int) bool {
		return slices.ContainsFunc(e.Cards, func(card Card) bool { return id == card.ID })
	})
	s.LastPlay = &play{Seat: e.Seat, Cards: e.Cards, Pattern: *e.Pattern}
	s.PassCount = 0
	if len(s.Hands[seat]) == 0 {
		s.FinishOrder = append(s.FinishOrder, seat)
		if len(s.Hands[teammate(seat)]) == 0 || len(s.FinishOrder) == 3 {
			s.endRound()
			return
		}
	}
	s.Turn = s.nextInPlay(seat)
}

func (s *state) pass() {
	s.PassCount++
	owner := slices.Index(s.Seats[:], s.LastPlay.Seat)
	responders := seatCount - len(s.FinishOrder)
	if len(s.Hands[owner]) > 0 {
		responders--
	}
	if s.PassCount < responders {
		s.Turn = s.nextInPlay(s.Turn)
		return
	}
	s.Turn = owner
	if len(s.Hands[owner]) == 0 {
		s.Turn = teammate(owner)
	}
	s.LastPlay = nil
	s.PassCount = 0
}

func (s state) nextInPlay(after int) int {
	seat := nextSeat(after)
	for len(s.Hands[seat]) == 0 {
		seat = nextSeat(seat)
	}
	return seat
}

func (s *state) endRound() {
	head := s.FinishOrder[0]
	for i := nextSeat(head); i != head; i = nextSeat(i) {
		if !slices.Contains(s.FinishOrder, i) {
			s.FinishOrder = append(s.FinishOrder, i)
		}
	}
	team := head % 2
	partnerRank := slices.Index(s.FinishOrder, teammate(head))
	if s.RoundsMode == modeSingle || (s.LevelRank == ace && s.LevelTeam == team && partnerRank < 3) {
		s.Phase = phaseFinished
		return
	}
	s.TeamLevels[team] = min(ace, s.TeamLevels[team]+seatCount-partnerRank)
	s.LevelRank, s.LevelTeam = s.TeamLevels[team], team
	order := s.FinishOrder
	s.Round++
	s.DealKey = sha256.Sum256(s.DealKey[:])
	s.Hands = shuffledHands(s.DealKey)
	s.Phase, s.PassCount = phasePlaying, 0
	s.FinishOrder, s.LastPlay, s.Exchanges, s.Resisted = nil, nil, nil, false
	s.beginTribute(order)
}

func (rules) MarshalState(current engine.GameState) (json.RawMessage, error) {
	return json.Marshal(current.(state))
}

func (rules) UnmarshalState(data json.RawMessage) (engine.GameState, error) {
	var s state
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	if !validSeats(s.Seats[:]) || !validMode(s.RoundsMode) || !validLevel(s.LevelRank) {
		return nil, errors.New("invalid guandan snapshot")
	}
	return s, nil
}

func (rules) Project(current engine.GameState, viewer engine.SeatID) (json.RawMessage, error) {
	s := current.(state)
	v := playerView{
		Phase: s.Phase, Round: s.Round, RoundsMode: s.RoundsMode, LevelRank: s.LevelRank,
		TeamLevels: s.TeamLevels, Seats: s.Seats, ActivePlayers: s.ActivePlayers(), Hand: []Card{},
		HandCounts: make(map[engine.SeatID]int, seatCount), FinishOrder: []engine.SeatID{},
		LastPlay: s.LastPlay, PassCount: s.PassCount, TributeInfo: s.projectTribute(viewer),
	}
	for i, seat := range s.Seats {
		v.HandCounts[seat] = len(s.Hands[i])
		if viewer == seat {
			v.Hand = visibleCards(s.Hands[i])
		}
	}
	for _, seat := range s.FinishOrder {
		v.FinishOrder = append(v.FinishOrder, s.Seats[seat])
	}
	return json.Marshal(v)
}

func (s state) projectTribute(viewer engine.SeatID) tributeView {
	v := tributeView{Resisted: s.Resisted, Exchanges: []exchangeView{}}
	if (s.Resisted || len(s.Exchanges) != 0) && s.Phase != phaseTribute {
		v.OpeningSeat = s.Seats[s.OpeningSeat]
	}
	for _, x := range s.Exchanges {
		visible := exchangeView{FromSeat: s.Seats[x.From], Tribute: x.Tribute, Returned: x.ReturnCard != nil}
		if x.To >= 0 {
			visible.ToSeat = s.Seats[x.To]
		}
		if viewer != "" && (viewer == visible.FromSeat || viewer == visible.ToSeat) {
			visible.ReturnCard = x.ReturnCard
		}
		v.Exchanges = append(v.Exchanges, visible)
	}
	return v
}

func (rules) ProjectEvent(raw json.RawMessage, viewer engine.SeatID) (json.RawMessage, error) {
	var e event
	if err := json.Unmarshal(raw, &e); err != nil {
		return nil, err
	}
	if e.Type == phaseReturn && (viewer == "" || (viewer != e.FromSeat && viewer != e.ToSeat)) {
		return json.Marshal(event{Type: e.Type, FromSeat: e.FromSeat, ToSeat: e.ToSeat})
	}
	return raw, nil
}

type actionHints struct {
	Phase         string `json:"phase"`
	MustLead      bool   `json:"mustLead"`
	CanPass       bool   `json:"canPass"`
	EligibleCards []int  `json:"eligibleCards,omitempty"`
}

func (rules) LegalActions(current engine.GameState, seat engine.SeatID) (json.RawMessage, error) {
	s := current.(state)
	hints := actionHints{Phase: s.Phase}
	if slices.Contains(s.ActivePlayers(), seat) {
		switch s.Phase {
		case phasePlaying:
			hints.MustLead = s.LastPlay == nil
			hints.CanPass = !hints.MustLead
		case phaseTribute, phaseReturn:
			hints.EligibleCards = bestExchangeCards(s.Hands[slices.Index(s.Seats[:], seat)], s.LevelRank, s.Phase == phaseTribute)
		}
	}
	return json.Marshal(hints)
}

func (rules) CheckResult(current engine.GameState) *engine.GameResult {
	s := current.(state)
	if s.Phase != phaseFinished {
		return &engine.GameResult{Winners: []engine.SeatID{}}
	}
	team := s.FinishOrder[0] % 2
	return &engine.GameResult{
		Finished: true, Winners: []engine.SeatID{s.Seats[team], s.Seats[team+2]}, Reason: "guandan_win",
	}
}

// FallbackAction chooses one legal action without enumerating combinations.
func FallbackAction(current engine.GameState, seat engine.SeatID) (json.RawMessage, error) {
	s := current.(state)
	if !slices.Contains(s.ActivePlayers(), seat) {
		return nil, errors.New("seat cannot act in this phase")
	}
	hand := s.Hands[slices.Index(s.Seats[:], seat)]
	switch s.Phase {
	case phasePlaying:
		if s.LastPlay != nil {
			return json.Marshal(action{Type: "pass"})
		}
		id := weakestCard(hand, s.LevelRank)
		return json.Marshal(action{Type: "play", Cards: []int{id}})
	case phaseTribute, phaseReturn:
		eligible := bestExchangeCards(hand, s.LevelRank, s.Phase == phaseTribute)
		if len(eligible) != 0 {
			id := weakestCard(eligible, s.LevelRank)
			return json.Marshal(action{Type: s.Phase, Card: &id})
		}
	}
	return nil, errors.New("no fallback action")
}
