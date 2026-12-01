// Package mahjong implements an extensible four-player Mahjong engine
// supporting Japanese Riichi, Sichuan Blood Battle, and Chinese Standard (MCR).
package mahjong

import (
	"fmt"
	"slices"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
)

const (
	seatCount = 4
)

// Basic tile kinds (0..33): 1m..9m (万), 1p..9p (筒), 1s..9s (索), winds, and dragons.
const (
	Kind1m = 0
	Kind5m = 4
	Kind9m = 8
	Kind1p = 9
	Kind5p = 13
	Kind9p = 17
	Kind1s = 18
	Kind5s = 22
	Kind9s = 26

	KindEast  = 27
	KindSouth = 28
	KindWest  = 29
	KindNorth = 30
	KindWhite = 31
	KindGreen = 32
	KindRed   = 33

	BasicKindCount = 34
)

// Flower tile kinds (34..41) and numbered suit identifiers.
const (
	KindFlowerBase = 34
	FlowerCount    = 8
	TotalKindCount = BasicKindCount + FlowerCount

	SuitMan    = 0
	SuitPin    = 1
	SuitSou    = 2
	SuitHonor  = 3
	SuitFlower = 4
)

// Tile represents one physical tile with a stable unique ID across the hand.
type Tile struct {
	ID   int  `json:"id"`
	Kind int  `json:"kind"`
	Red  bool `json:"red,omitempty"`
}

// Meld represents an open or concealed meld (chi, pon, minggang, angang, kagang).
type Meld struct {
	Type      string        `json:"type"`
	Tiles     []Tile        `json:"tiles"`
	FromSeat  engine.SeatID `json:"fromSeat,omitempty"`
	ClaimedID int           `json:"claimedId,omitempty"`
	Open      bool          `json:"open"`
}

// Discard records one tile thrown into a seat's discard river.
type Discard struct {
	Tile      Tile `json:"tile"`
	Tsumogiri bool `json:"tsumogiri,omitempty"`
	Riichi    bool `json:"riichi,omitempty"`
	Claimed   bool `json:"claimed,omitempty"`
}

// SuitOf returns SuitMan/SuitPin/SuitSou/SuitHonor/SuitFlower.
func SuitOf(kind int) int {
	switch {
	case kind < 0:
		return -1
	case kind < 9:
		return SuitMan
	case kind < 18:
		return SuitPin
	case kind < 27:
		return SuitSou
	case kind < 34:
		return SuitHonor
	case kind < TotalKindCount:
		return SuitFlower
	default:
		return -1
	}
}

// NumOf returns 1..9 for suited tiles, or 0 for honors/flowers.
func NumOf(kind int) int {
	if kind < 0 || kind >= 27 {
		return 0
	}
	return kind%9 + 1
}

// IsSuited reports whether kind is a numbered tile (man/pin/sou).
func IsSuited(kind int) bool { return kind >= 0 && kind < 27 }

// IsHonor reports whether kind is a wind or dragon.
func IsHonor(kind int) bool { return kind >= 27 && kind < 34 }

// IsWind reports whether kind is East/South/West/North.
func IsWind(kind int) bool { return kind >= KindEast && kind <= KindNorth }

// IsDragon reports whether kind is White/Green/Red.
func IsDragon(kind int) bool { return kind >= KindWhite && kind <= KindRed }

// IsFlower reports whether kind is one of the 8 MCR flower/season tiles.
func IsFlower(kind int) bool { return kind >= KindFlowerBase && kind < TotalKindCount }

// IsTerminal reports whether kind is a 1 or 9 of a numbered suit.
func IsTerminal(kind int) bool {
	if !IsSuited(kind) {
		return false
	}
	n := kind % 9
	return n == 0 || n == 8
}

// IsSimple reports whether kind is 2..8 of a numbered suit.
func IsSimple(kind int) bool { return IsSuited(kind) && !IsTerminal(kind) }

// IsTerminalOrHonor reports whether kind is a yaochuuhai (1/9/honor).
func IsTerminalOrHonor(kind int) bool { return IsTerminal(kind) || IsHonor(kind) }

// IsGreen reports whether kind belongs to All Green (23468s + Green Dragon).
func IsGreen(kind int) bool {
	switch kind {
	case Kind1s + 1, Kind1s + 2, Kind1s + 3, Kind1s + 5, Kind1s + 7, KindGreen:
		return true
	default:
		return false
	}
}

// IsReversible reports whether kind is symmetric (MCR Reversible Tiles / 推不倒):
// 1,2,3,4,5,8,9p + 2,4,5,6,8,9s + White Dragon.
func IsReversible(kind int) bool {
	switch kind {
	case Kind1p + 0, Kind1p + 1, Kind1p + 2, Kind1p + 3, Kind1p + 4, Kind1p + 7, Kind1p + 8,
		Kind1s + 1, Kind1s + 3, Kind1s + 4, Kind1s + 5, Kind1s + 7, Kind1s + 8,
		KindWhite:
		return true
	default:
		return false
	}
}

// NextDoraKind maps a Riichi dora indicator kind to the actual dora kind.
func NextDoraKind(indicator int) int {
	switch {
	case indicator >= 0 && indicator < 27:
		base := (indicator / 9) * 9
		return base + (indicator%9+1)%9
	case indicator >= KindEast && indicator <= KindNorth:
		return KindEast + (indicator-KindEast+1)%4
	case indicator >= KindWhite && indicator <= KindRed:
		return KindWhite + (indicator-KindWhite+1)%3
	default:
		return indicator
	}
}

// CountTiles builds a 34-kind frequency histogram from basic tiles.
func CountTiles(tiles []Tile) [BasicKindCount]int {
	var counts [BasicKindCount]int
	for _, t := range tiles {
		if t.Kind >= 0 && t.Kind < BasicKindCount {
			counts[t.Kind]++
		}
	}
	return counts
}

// LockedCounts counts tiles committed into fixed melds (used for 4-copy bounds).
func LockedCounts(melds []Meld) [BasicKindCount]int {
	var counts [BasicKindCount]int
	for _, m := range melds {
		for _, t := range m.Tiles {
			if t.Kind >= 0 && t.Kind < BasicKindCount {
				counts[t.Kind]++
			}
		}
	}
	return counts
}

// SortTiles sorts tiles deterministically by kind, red flag, and physical ID.
func SortTiles(tiles []Tile) {
	slices.SortFunc(tiles, func(a, b Tile) int {
		if a.Kind != b.Kind {
			return a.Kind - b.Kind
		}
		if a.Red != b.Red {
			if a.Red {
				return -1
			}
			return 1
		}
		return a.ID - b.ID
	})
}

var (
	cnDigits = [...]string{"一", "二", "三", "四", "五", "六", "七", "八", "九"}
	cnSuits  = [...]string{"万", "筒", "索"}
	cnHonors = [...]string{"东", "南", "西", "北", "白", "发", "中"}
	cnFlower = [...]string{"春", "夏", "秋", "冬", "梅", "兰", "菊", "竹"}
)

// TileName returns a concise Chinese display name for a tile kind.
func TileName(kind int, red bool) string {
	switch {
	case kind >= 0 && kind < 27:
		prefix := ""
		if red {
			prefix = "赤"
		}
		return prefix + cnDigits[kind%9] + cnSuits[kind/9]
	case kind >= 27 && kind < 34:
		return cnHonors[kind-27]
	case kind >= KindFlowerBase && kind < TotalKindCount:
		return cnFlower[kind-KindFlowerBase]
	default:
		return fmt.Sprintf("牌%d", kind)
	}
}

// SuitName returns the Chinese label for a numbered suit (0=万, 1=筒, 2=索).
func SuitName(suit int) string {
	if suit >= 0 && suit < len(cnSuits) {
		return cnSuits[suit]
	}
	return ""
}
