package mahjong

import (
	"cmp"
	"errors"
	"slices"

	"github.com/nerdneilsfield/boardgame-hub/internal/engine"
)

// Supported rule variants.
const (
	VariantRiichi  = "riichi"
	VariantSichuan = "sichuan"
	VariantMCR     = "mcr"
)

// Match length presets.
const (
	LengthSingle = "single" // 1 hand
	LengthEast   = "east"   // 4 hands (East round / 1 circle)
	LengthSouth  = "south"  // 8 hands (Hanchan / 2 circles)
)

// Phases of a Mahjong match.
const (
	PhaseSwapThree  = "swap_three"
	PhaseChooseVoid = "choose_void"
	PhasePlaying    = "playing"
	PhaseClaim      = "claim"
	PhaseHandResult = "hand_result"
	PhaseFinished   = "finished"
)

// RuleConfig configures a new Mahjong room.
type RuleConfig struct {
	Variant        string `json:"variant,omitempty"`
	MatchLength    string `json:"matchLength,omitempty"`
	RedDora        *bool  `json:"redDora,omitempty"`
	Kuitan         *bool  `json:"kuitan,omitempty"`
	MultiRon       *bool  `json:"multiRon,omitempty"`
	StartScore     int    `json:"startScore,omitempty"`
	SwapThree      *bool  `json:"swapThree,omitempty"`
	MaxFan         int    `json:"maxFan,omitempty"`
	SelfDrawBonus  string `json:"selfDrawBonus,omitempty"` // "add_base" | "add_fan"
	FlowersEnabled *bool  `json:"flowersEnabled,omitempty"`
	MinFan         int    `json:"minFan,omitempty"`
}

// RulesView is the frozen, resolved rule configuration persisted in snapshots and views.
type RulesView struct {
	SchemaVersion  int    `json:"schemaVersion"`
	Variant        string `json:"variant"`
	MatchLength    string `json:"matchLength"`
	RedDora        bool   `json:"redDora"`
	Kuitan         bool   `json:"kuitan"`
	MultiRon       bool   `json:"multiRon"`
	StartScore     int    `json:"startScore"`
	SwapThree      bool   `json:"swapThree"`
	MaxFan         int    `json:"maxFan"`
	SelfDrawBonus  string `json:"selfDrawBonus"`
	FlowersEnabled bool   `json:"flowersEnabled"`
	MinFan         int    `json:"minFan"`
}

func (cfg RuleConfig) resolve() (RulesView, error) {
	variant := cmp.Or(cfg.Variant, VariantRiichi)
	if !slices.Contains([]string{VariantRiichi, VariantSichuan, VariantMCR}, variant) {
		return RulesView{}, errors.New("unknown mahjong variant")
	}
	length := cmp.Or(cfg.MatchLength, LengthEast)
	if !slices.Contains([]string{LengthSingle, LengthEast, LengthSouth}, length) {
		return RulesView{}, errors.New("invalid mahjong matchLength")
	}

	v := RulesView{
		SchemaVersion:  1,
		Variant:        variant,
		MatchLength:    length,
		RedDora:        true,
		Kuitan:         true,
		MultiRon:       true,
		SwapThree:      true,
		MaxFan:         4,
		SelfDrawBonus:  "add_base",
		FlowersEnabled: true,
		MinFan:         8,
	}

	switch variant {
	case VariantRiichi:
		v.StartScore = 25000
		if cfg.StartScore != 0 {
			if cfg.StartScore < 5000 || cfg.StartScore > 100000 {
				return RulesView{}, errors.New("invalid riichi startScore")
			}
			v.StartScore = cfg.StartScore
		}
		if cfg.RedDora != nil {
			v.RedDora = *cfg.RedDora
		}
		if cfg.Kuitan != nil {
			v.Kuitan = *cfg.Kuitan
		}
		if cfg.MultiRon != nil {
			v.MultiRon = *cfg.MultiRon
		}
	case VariantSichuan:
		v.StartScore = cfg.StartScore
		v.RedDora = false
		v.FlowersEnabled = false
		if cfg.SwapThree != nil {
			v.SwapThree = *cfg.SwapThree
		}
		if cfg.MaxFan != 0 {
			if !slices.Contains([]int{3, 4, 5, 6}, cfg.MaxFan) {
				return RulesView{}, errors.New("invalid sichuan maxFan")
			}
			v.MaxFan = cfg.MaxFan
		}
		if cfg.SelfDrawBonus != "" {
			if cfg.SelfDrawBonus != "add_base" && cfg.SelfDrawBonus != "add_fan" {
				return RulesView{}, errors.New("invalid sichuan selfDrawBonus")
			}
			v.SelfDrawBonus = cfg.SelfDrawBonus
		}
	case VariantMCR:
		v.StartScore = cfg.StartScore
		v.RedDora = false
		if cfg.FlowersEnabled != nil {
			v.FlowersEnabled = *cfg.FlowersEnabled
		}
		if cfg.MinFan != 0 {
			if cfg.MinFan != 4 && cfg.MinFan != 8 {
				return RulesView{}, errors.New("invalid mcr minFan")
			}
			v.MinFan = cfg.MinFan
		}
	}
	return v, nil
}

func (v RulesView) valid() bool {
	return slices.Contains([]string{VariantRiichi, VariantSichuan, VariantMCR}, v.Variant) &&
		slices.Contains([]string{LengthSingle, LengthEast, LengthSouth}, v.MatchLength)
}

// FanItem is one named yaku / fan entry in a winning hand breakdown.
type FanItem struct {
	Name string `json:"name"`
	Fan  int    `json:"fan"`
}

// WinScore captures the evaluated score and itemised breakdown of a winning hand.
type WinScore struct {
	Items     []FanItem `json:"items"`
	TotalFan  int       `json:"totalFan"`            // Riichi han, Sichuan fan, or MCR total fan (incl. flowers)
	BaseFan   int       `json:"baseFan,omitempty"`   // MCR non-flower fan
	Fu        int       `json:"fu,omitempty"`        // Riichi fu
	Dora      int       `json:"dora,omitempty"`      // Riichi dora count
	RedDora   int       `json:"redDora,omitempty"`   // Riichi red dora count
	UraDora   int       `json:"uraDora,omitempty"`   // Riichi ura dora count
	Yakuman   int       `json:"yakuman,omitempty"`   // Riichi yakuman multiplier
	BasePoint int       `json:"basePoint,omitempty"` // Riichi base point or Sichuan multiplier
	Label     string    `json:"label,omitempty"`     // e.g. "满贯", "跳满", "倍满", "清一色", "8番和"
}

// WinRecord records one seat's win inside a hand (Sichuan may record up to 3 wins per hand).
type WinRecord struct {
	Seat       engine.SeatID `json:"seat"`
	FromSeat   engine.SeatID `json:"fromSeat,omitempty"` // empty on tsumo
	Tsumo      bool          `json:"tsumo"`
	RobbingKan bool          `json:"robbingKan,omitempty"`
	WinTile    Tile          `json:"winTile"`
	Hand       []Tile        `json:"hand"`
	Melds      []Meld        `json:"melds"`
	Flowers    []Tile        `json:"flowers,omitempty"`
	Score      WinScore      `json:"score"`
	Points     int           `json:"points"` // net points gained by winner from this win
}

// HandResult summarises the end of a single hand (win or exhaustive/abortive draw).
type HandResult struct {
	HandNumber     int                      `json:"handNumber"`
	RoundWind      int                      `json:"roundWind"` // 0=East, 1=South
	DealerIdx      int                      `json:"dealerIdx"`
	Honba          int                      `json:"honba"`
	Reason         string                   `json:"reason"` // "tsumo", "ron", "blood_battle_end", "exhaustive_draw", "kyushu", "four_kans"
	Wins           []WinRecord              `json:"wins,omitempty"`
	TenpaiSeats    []engine.SeatID          `json:"tenpaiSeats,omitempty"`
	FlowerPigSeats []engine.SeatID          `json:"flowerPigSeats,omitempty"`
	UraIndicators  []Tile                   `json:"uraIndicators,omitempty"`
	Transfers      []Transfer               `json:"transfers,omitempty"`
	ScoreDeltas    map[engine.SeatID]int    `json:"scoreDeltas"`
	ScoresAfter    map[engine.SeatID]int    `json:"scoresAfter"`
	RevealedHands  map[engine.SeatID][]Tile `json:"revealedHands,omitempty"`
	Renchan        bool                     `json:"renchan,omitempty"`
}

// ClaimOptions lists all legal responses for one seat inside a ClaimWindow.
type ClaimOptions struct {
	CanRon        bool
	CanPon        bool
	PonTiles      [][]int
	CanMinggang   bool
	MinggangTiles []int
	ChiOptions    [][]int
}

func (c ClaimOptions) hasAny() bool {
	return c.CanRon || c.CanPon || c.CanMinggang || len(c.ChiOptions) > 0
}

type deckSpec struct {
	includeHonors  bool
	includeFlowers bool
	redFives       bool
	deadWallSize   int // 14 for Riichi, 0 for Sichuan/MCR
}

type winContext struct {
	Seat       int
	FromSeat   int // -1 on tsumo
	Tile       Tile
	Tsumo      bool
	RobbingKan bool
	AfterKan   bool // Rinshan kaihou / gang shang hua
	LastTile   bool // Haitei / Houtei / Miaoshou / Haidi
	FirstTurn  bool // Tenhou / Chiihou
	GangPao    bool // Sichuan: ron on tile discarded right after kan
}

type ruleset interface {
	ID() string
	DeckSpec(cfg RulesView) deckSpec
	InitHand(s *state)
	FormOpts(s *state, seat int) FormOpts
	ShantenOpts(s *state, seat int) ShantenOpts
	CanDiscard(s *state, seat int, tile Tile) bool
	RiichiDiscardIDs(s *state, seat int) []int
	CanAnkan(s *state, seat int) [][]int
	CanKakan(s *state, seat int) []int
	CanKyushu(s *state, seat int) bool
	EvaluateWin(s *state, ctx winContext) (WinScore, bool)
	AllowedClaims(s *state, seat, fromSeat int, tile Tile, isRobbingKan bool) ClaimOptions
	OnKanSettled(s *state, seat int, kind string, fromSeat int, kanID string)
	OnWins(s *state, wins []winContext, scores []WinScore) (handEnded bool)
	OnExhaustiveDraw(s *state)
	AdvanceNextHand(s *state) (matchFinished bool)
}

func lookupRuleset(variant string) ruleset {
	switch variant {
	case VariantRiichi:
		return riichiRules{}
	case VariantSichuan:
		return sichuanRules{}
	case VariantMCR:
		return mcrRules{}
	default:
		return riichiRules{}
	}
}
