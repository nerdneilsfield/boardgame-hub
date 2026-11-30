package doudizhu_ai

import (
	"cmp"
	"errors"
	"math"
	"slices"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
	"github.com/nerdneilsfield/boardgame-hub/internal/engine/doudizhu"
	esrrhs "github.com/nerdneilsfield/boardgame-hub/third_party/esrrhs-doudizhu_ai-f21caa0"
)

type rankCounts = [esrrhs.RankSize]int32

type scoredPlay struct {
	doudizhu.Candidate
	score float64
}

func advancedBidStrength(hand []doudizhu.Card) (strength, steps int) {
	strength = handStrength(hand)
	if ranks, err := countRanks(hand); err == nil {
		steps = esrrhs.MinSteps(ranks)
		strength += 2 * (7 - steps)
	}
	return strength, steps
}

// The upstream order is 3 through A, then 2, small joker and big joker.
func rankIndex(rank int) int {
	switch {
	case rank == 2:
		return 12
	case rank >= 15:
		return rank - 2
	default:
		return rank - 3
	}
}

func countRanks(cards []doudizhu.Card) (rankCounts, error) {
	var counts rankCounts
	for _, card := range cards {
		if card.Rank < 2 || card.Rank > 16 {
			return counts, errors.New("invalid Dou Dizhu card rank")
		}
		counts[rankIndex(card.Rank)]++
	}
	return counts, nil
}

var neuralKinds = map[string]esrrhs.CardType{
	doudizhu.TypeSingle:          esrrhs.CardSingle,
	doudizhu.TypePair:            esrrhs.CardPair,
	doudizhu.TypeTriple:          esrrhs.CardTriple,
	doudizhu.TypeTripleSingle:    esrrhs.CardTriplePlusOne,
	doudizhu.TypeTriplePair:      esrrhs.CardTriplePlusPair,
	doudizhu.TypeStraight:        esrrhs.CardStraight,
	doudizhu.TypePairStraight:    esrrhs.CardConsecutivePairs,
	doudizhu.TypeAirplane:        esrrhs.CardAirplane,
	doudizhu.TypeAirplaneSingles: esrrhs.CardAirplanePlusSingles,
	doudizhu.TypeAirplanePairs:   esrrhs.CardAirplanePlusPairs,
	doudizhu.TypeFourTwoSingles:  esrrhs.CardFourPlusTwo,
	doudizhu.TypeFourTwoPairs:    esrrhs.CardFourPlusTwoPairs,
	doudizhu.TypeBomb:            esrrhs.CardBomb,
	doudizhu.TypeRocket:          esrrhs.CardRocket,
}

// The rules engine's MainRank uses the same 3..17 ordering as Move.
func neuralMove(cards rankCounts, pattern doudizhu.Pattern, seat int) *esrrhs.Move {
	return esrrhs.NewMove(neuralKinds[pattern.Type], pattern.MainRank, cards, seat)
}

func neuralView(seat engine.SeatID, view seatView) (*esrrhs.PublicView, error) {
	me := slices.Index(view.Seats, seat)
	landlord := slices.Index(view.Seats, view.Landlord)
	if view.Phase != "playing" || len(view.Seats) != 3 || me < 0 || landlord < 0 || len(view.Kitty) != 3 {
		return nil, errors.New("incomplete Dou Dizhu public view")
	}
	hand, err := countRanks(view.Hand)
	if err != nil {
		return nil, err
	}
	bottom, err := countRanks(view.Kitty)
	if err != nil {
		return nil, err
	}
	history := make([]*esrrhs.Move, 0, 3*len(view.PlayHistory))
	counts := [3]int{17, 17, 17}
	counts[landlord] += 3
	turn, passes := landlord, 0
	var last *esrrhs.Move
	advanceTo := func(target int) bool {
		for range 2 {
			if turn == target || last == nil {
				break
			}
			history = append(history, esrrhs.PassMove(turn))
			turn = (turn + 1) % 3
			passes++
			if passes == 2 {
				turn, passes, last = last.PlayerID(), 0, nil
			}
		}
		return turn == target
	}
	for _, play := range view.PlayHistory {
		id := slices.Index(view.Seats, play.Seat)
		if id < 0 || !advanceTo(id) {
			return nil, errors.New("invalid Dou Dizhu public turn history")
		}
		cards, err := countRanks(play.Cards)
		if err != nil {
			return nil, err
		}
		pattern, ok := doudizhu.EvalPattern(play.Cards)
		if !ok {
			return nil, errors.New("invalid Dou Dizhu public play")
		}
		last = neuralMove(cards, pattern, id)
		history = append(history, last)
		counts[id] -= len(play.Cards)
		turn, passes = (id+1)%3, 0
	}
	if !advanceTo(me) || passes != view.PassCount || (last == nil) != (view.LastPlay == nil) {
		return nil, errors.New("public history does not reach the current Dou Dizhu trick")
	}
	if last != nil {
		cards, err := countRanks(view.LastPlay.Cards)
		if err != nil || view.Seats[last.PlayerID()] != view.LastPlay.Seat || cards != last.Counts() {
			return nil, errors.New("public history does not match the last Dou Dizhu play")
		}
	}
	for i, id := range view.Seats {
		if counts[i] <= 0 || counts[i] != view.HandCounts[id] {
			return nil, errors.New("public history does not match remaining Dou Dizhu card counts")
		}
	}
	if counts[me] != len(view.Hand) {
		return nil, errors.New("visible hand does not match remaining Dou Dizhu card count")
	}
	return esrrhs.NewPublicView(me, landlord, hand, bottom, counts, history, last, passes), nil
}

func neuralOptions(hand rankCounts, prev doudizhu.Pattern) []rankCounts {
	if prev.BombTier == 2 {
		return nil
	}
	// The local rules decide what beats the current play. Start with the
	// upstream lead set, which enumerates every kicker instead of one per core.
	options := esrrhs.Legal(hand, rankCounts{})
	if prev.Type != "" && prev.Type != doudizhu.TypeAirplaneSingles {
		return options
	}
	for low := 0; low < 12; low++ {
		var core rankCounts
		hasFourth := false
		for high := low; high < 12 && high-low < 5 && hand[high] >= 3; high++ {
			core[high] = 3
			hasFourth = hasFourth || hand[high] == 4
			wings := high - low + 1
			if hasFourth && wings >= 2 && (prev.Type == "" || prev.Length == 4*wings) {
				options = addCoreWings(options, hand, core, 0, wings, false)
			}
		}
	}
	return options
}

// Local rules allow a fourth card of an airplane's own rank as a single wing.
func addCoreWings(options []rankCounts, hand, core rankCounts, from, remaining int, usedFourth bool) []rankCounts {
	if remaining == 0 {
		if usedFourth {
			options = append(options, core)
		}
		return options
	}
	for rank := from; rank < len(core); rank++ {
		fourth := core[rank] == 3
		for take := int32(1); take <= min(hand[rank]-core[rank], int32(remaining)); take++ {
			core[rank] += take
			options = addCoreWings(options, hand, core, rank+1, remaining-int(take), usedFourth || fourth)
			core[rank] -= take
		}
	}
	return options
}

// scoreNeural ranks physical plays using only the acting seat's projection.
func scoreNeural(seat engine.SeatID, view seatView, hints legalHints) ([]scoredPlay, error) {
	public, err := neuralView(seat, view)
	if err != nil {
		return nil, err
	}
	policy, err := esrrhs.LoadEmbedded()
	if err != nil {
		return nil, err
	}
	observation, err := esrrhs.Observe(public)
	if err != nil {
		return nil, err
	}
	prev := previousPattern(view)
	var byRank [esrrhs.RankSize][]doudizhu.Card
	var seenIDs [54]bool
	for _, card := range view.Hand {
		if card.ID < 0 || card.ID >= len(seenIDs) || seenIDs[card.ID] || doudizhu.ParseCard(card.ID).Rank != card.Rank {
			return nil, errors.New("invalid physical Dou Dizhu hand")
		}
		seenIDs[card.ID] = true
		i := rankIndex(card.Rank)
		byRank[i] = append(byRank[i], card)
	}

	hand := observation.MyHandCounts()
	options := neuralOptions(hand, prev)
	seen := make(map[rankCounts]bool, len(options))
	plays := make([]scoredPlay, 0, len(options)+1)
	features := make([]float32, 0, (len(options)+1)*esrrhs.ActionSize)
	add := func(cards rankCounts, candidate doudizhu.Candidate) {
		move := esrrhs.PassMove(observation.Seat())
		if candidate.Pattern.Type != "" {
			move = neuralMove(cards, candidate.Pattern, observation.Seat())
		}
		offset := len(features)
		features = append(features, make([]float32, esrrhs.ActionSize)...)
		esrrhs.ActionFeature(observation, move, features, offset)
		plays = append(plays, scoredPlay{Candidate: candidate})
	}
	var cardsBuf [20]doudizhu.Card
	for _, option := range options {
		cards := cardsBuf[:0]
		for i, n := range option {
			if n < 0 || int(n) > len(byRank[i]) {
				return nil, errors.New("neural candidate does not map to the hand")
			}
			cards = append(cards, byRank[i][:n]...)
		}
		pattern, ok := doudizhu.EvalPattern(cards)
		if !ok || !doudizhu.CanBeat(prev, pattern) {
			continue
		}
		if seen[option] {
			continue
		}
		seen[option] = true
		ids := make([]int, len(cards))
		for i, card := range cards {
			ids[i] = card.ID
		}
		slices.Sort(ids)
		add(option, doudizhu.Candidate{Cards: ids, Pattern: pattern})
	}
	if hints.CanPass && public.LastMove() != nil {
		add(rankCounts{}, doudizhu.Candidate{})
	}
	if len(plays) == 0 {
		return nil, errors.New("no compatible neural Dou Dizhu candidate")
	}
	var node [esrrhs.NodeSize]float32
	var sequence [esrrhs.SeqSize]float32
	esrrhs.Encode(observation, node[:], sequence[:])
	scores, err := policy.Score(observation.ActorIndex(), node[:], sequence[:], features, len(plays))
	if err != nil {
		return nil, err
	}
	for i, score := range scores {
		plays[i].score = float64(score)
		if math.IsNaN(plays[i].score) || math.IsInf(plays[i].score, 0) {
			return nil, errors.New("invalid neural Dou Dizhu score")
		}
	}
	slices.SortStableFunc(plays, func(a, b scoredPlay) int { return cmp.Compare(b.score, a.score) })
	return plays, nil
}
