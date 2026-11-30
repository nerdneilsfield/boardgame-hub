package holdem

import (
	"slices"
	"strconv"
	"strings"
)

// Hand categories, ordered weakest to strongest.
const (
	CatHighCard = iota
	CatOnePair
	CatTwoPair
	CatThreeOfAKind
	CatStraight
	CatFlush
	CatFullHouse
	CatFourOfAKind
	CatStraightFlush
	CatRoyalFlush
)

var categoryNames = [10]string{
	"high_card", "one_pair", "two_pair", "three_of_a_kind", "straight",
	"flush", "full_house", "four_of_a_kind", "straight_flush", "royal_flush",
}

// HandRank is a totally ordered 5..7 card hand. A larger Score always wins and
// equal Scores are exact ties, so a plain comparison settles a pot.
type HandRank struct {
	// Category is the canonical lowercase category name, e.g. "one_pair".
	Category string `json:"category"`
	// CategoryID is the numeric rank of the category, 0..9.
	CategoryID int `json:"categoryId"`
	// Name is the Chinese display name, e.g. "一对 A".
	Name     string `json:"name"`
	Score    int64  `json:"score"`
	BestFive []Card `json:"bestFive"`
}

func (h HandRank) String() string {
	return h.Category + "(" + strconv.FormatInt(h.Score, 10) + ")"
}

// handRank builds a HandRank from a scored category and kickers.
func handRank(category int, kickers [5]int) HandRank {
	return HandRank{
		Category:   categoryNames[category],
		CategoryID: category,
		Name:       handLabel(category, kickers),
		Score:      packedScore(category, kickers),
	}
}

// packedScore combines the category with five descending kickers.
// Kickers are 2..14, so five nibbles hold at most 0xFFFFF, which sits just
// below the category field at bit 20 and never overflows into it.
func packedScore(category int, kickers [5]int) int64 {
	out := int64(category) << 20
	for i, k := range kickers {
		out |= int64(k) << (16 - 4*i)
	}
	return out
}

// scoreFive is the allocation-free scoring kernel shared by every caller.
func scoreFive(cards *[5]Card) (int, [5]int) {
	var counts [15]int
	mask := 0
	flush := true
	for i := range cards {
		counts[cards[i].Rank]++
		mask |= 1 << cards[i].Rank
		if i > 0 && cards[i].Suit != cards[0].Suit {
			flush = false
		}
	}

	// Ranks grouped by (count desc, rank desc) so patterns read high to low.
	var groupRank, groupSize [5]int
	n := 0
	for rank := aceRank; rank >= minRank; rank-- {
		if counts[rank] == 0 {
			continue
		}
		// Insert in sorted order: larger groups first, then higher ranks.
		at := n
		for at > 0 && (groupSize[at-1] < counts[rank] ||
			(groupSize[at-1] == counts[rank] && groupRank[at-1] < rank)) {
			groupRank[at], groupSize[at] = groupRank[at-1], groupSize[at-1]
			at--
		}
		groupRank[at], groupSize[at] = rank, counts[rank]
		n++
	}

	// Descending rank list for flush and high-card kickers.
	var desc [5]int
	d := 0
	for rank := aceRank; rank >= minRank; rank-- {
		for k := 0; k < counts[rank]; k++ {
			desc[d] = rank
			d++
		}
	}

	high := straightHigh(mask)
	switch {
	case flush && high == aceRank:
		return CatRoyalFlush, [5]int{aceRank, 13, 12, 11, 10}
	case flush && high != 0:
		return CatStraightFlush, [5]int{high}
	case groupSize[0] == 4:
		return CatFourOfAKind, [5]int{groupRank[0], groupRank[1]}
	case groupSize[0] == 3 && groupSize[1] == 2:
		return CatFullHouse, [5]int{groupRank[0], groupRank[1]}
	case flush:
		return CatFlush, desc
	case high != 0:
		return CatStraight, [5]int{high}
	case groupSize[0] == 3:
		return CatThreeOfAKind, [5]int{groupRank[0], groupRank[1], groupRank[2]}
	case groupSize[0] == 2 && groupSize[1] == 2:
		return CatTwoPair, [5]int{groupRank[0], groupRank[1], groupRank[2]}
	case groupSize[0] == 2:
		return CatOnePair, [5]int{groupRank[0], groupRank[1], groupRank[2], groupRank[3]}
	default:
		return CatHighCard, desc
	}
}

// EvaluateBest returns the strongest five-card hand from 5, 6 or 7 cards.
func EvaluateBest(cards []Card) HandRank {
	if len(cards) < 5 || len(cards) > 7 {
		return HandRank{Category: categoryNames[CatHighCard], CategoryID: CatHighCard}
	}
	best := HandRank{CategoryID: -1, Score: -1}
	var bestFive [5]Card
	for a := 0; a < len(cards)-4; a++ {
		for b := a + 1; b < len(cards)-3; b++ {
			for c := b + 1; c < len(cards)-2; c++ {
				for d := c + 1; d < len(cards)-1; d++ {
					for e := d + 1; e < len(cards); e++ {
						five := [5]Card{cards[a], cards[b], cards[c], cards[d], cards[e]}
						if category, kickers := scoreFive(&five); packedScore(category, kickers) > best.Score {
							best = handRank(category, kickers)
							bestFive = five
						}
					}
				}
			}
		}
	}
	best.BestFive = bestFive[:]
	return best
}

// EvaluateFive scores exactly five cards.
func EvaluateFive(cards [5]Card) HandRank {
	category, kickers := scoreFive(&cards)
	rank := handRank(category, kickers)
	rank.BestFive = cards[:]
	return rank
}

// ScoreCards returns the packed score of the best five-card hand in a 5..7
// card set without allocating, for hot loops such as Monte Carlo rollouts.
func ScoreCards(cards []Card) int64 {
	if len(cards) < 5 || len(cards) > 7 {
		return -1
	}
	var best int64 = -1
	for a := 0; a < len(cards)-4; a++ {
		for b := a + 1; b < len(cards)-3; b++ {
			for c := b + 1; c < len(cards)-2; c++ {
				for d := c + 1; d < len(cards)-1; d++ {
					for e := d + 1; e < len(cards); e++ {
						five := [5]Card{cards[a], cards[b], cards[c], cards[d], cards[e]}
						category, kickers := scoreFive(&five)
						if score := packedScore(category, kickers); score > best {
							best = score
						}
					}
				}
			}
		}
	}
	return best
}

// BestFiveOf returns the five cards forming a hand's best combination.
func BestFiveOf(cards []Card) []Card {
	if len(cards) < 5 || len(cards) > 7 {
		return nil
	}
	var best int64 = -1
	var bestFive [5]Card
	for a := 0; a < len(cards)-4; a++ {
		for b := a + 1; b < len(cards)-3; b++ {
			for c := b + 1; c < len(cards)-2; c++ {
				for d := c + 1; d < len(cards)-1; d++ {
					for e := d + 1; e < len(cards); e++ {
						five := [5]Card{cards[a], cards[b], cards[c], cards[d], cards[e]}
						category, kickers := scoreFive(&five)
						if score := packedScore(category, kickers); score > best {
							best, bestFive = score, five
						}
					}
				}
			}
		}
	}
	return slices.Clone(bestFive[:])
}

// straightHigh returns the top card of the best straight in a rank bitmask, or
// 0 when there is none. The wheel A-2-3-4-5 reports 5.
func straightHigh(mask int) int {
	if mask&(1<<aceRank) != 0 {
		mask |= 1 << 1
	}
	for high := aceRank; high >= 5; high-- {
		window := 0b11111 << (high - 4)
		if mask&window == window {
			return high
		}
	}
	return 0
}

func handLabel(category int, kickers [5]int) string {
	switch category {
	case CatRoyalFlush:
		return "皇家同花顺"
	case CatStraightFlush:
		return "同花顺 " + RankName(kickers[0]) + " 高"
	case CatFourOfAKind:
		return "四条 " + RankName(kickers[0])
	case CatFullHouse:
		return "葫芦 " + RankName(kickers[0]) + " 带 " + RankName(kickers[1])
	case CatFlush:
		return "同花 " + RankName(kickers[0]) + " 高"
	case CatStraight:
		return "顺子 " + RankName(kickers[0]) + " 高"
	case CatThreeOfAKind:
		return "三条 " + RankName(kickers[0])
	case CatTwoPair:
		return "两对 " + RankName(kickers[0]) + "/" + RankName(kickers[1])
	case CatOnePair:
		return "一对 " + RankName(kickers[0])
	default:
		return "高牌 " + RankName(kickers[0])
	}
}

// RankName renders a rank in the conventional short form.
func RankName(rank int) string {
	switch rank {
	case 11:
		return "J"
	case 12:
		return "Q"
	case 13:
		return "K"
	case 14:
		return "A"
	default:
		return strconv.Itoa(rank)
	}
}

// CardLabel renders a card as e.g. "As" or "10h".
func CardLabel(c Card) string {
	return strings.ToLower(RankName(c.Rank)) + strings.ToLower(c.Suit)
}
