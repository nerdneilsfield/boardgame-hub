package mahjong

import "slices"

// Hand decomposition forms.
const (
	FormStandard             = "standard"
	FormSevenPairs           = "seven_pairs"
	FormThirteenOrphans      = "thirteen_orphans"
	FormKnittedStraight      = "knitted_straight"
	FormAllUnrelated         = "all_unrelated"
	FormGreaterHonorsKnitted = "greater_honors_knitted"
)

// Wait types for standard 4-meld + 1-pair hands.
const (
	WaitRyanmen = "ryanmen" // 两面
	WaitPenchan = "penchan" // 边张
	WaitKanchan = "kanchan" // 嵌张
	WaitShanpon = "shanpon" // 双碰
	WaitTanki   = "tanki"   // 单骑
	WaitSpecial = "special" // 特殊和型
)

// Group kind constants.
const (
	GroupSeq     = "seq"
	GroupTriplet = "triplet"
	GroupQuad    = "quad"
)

// Group is one meld (sequence, triplet, or quad) inside a hand decomposition.
type Group struct {
	Kind      string
	Tile      int  // lowest tile for seq, or tile kind for triplet/quad
	Open      bool // true for chi/pon/minggang/kagang, or triplet completed by ron
	Fixed     bool // true when originating from an already-declared meld
	Concealed bool // true for concealed triplet/quad (including angang)
	Quad      bool // true for minggang/angang/kagang
	FixedIdx  int  // index in melds slice if Fixed, else -1
}

// HandDecomp is one complete interpretation of a winning 14-tile hand.
type HandDecomp struct {
	Form        string
	Pair        int
	Groups      []Group // length 4 for standard, length 1 for knitted_straight, else 0
	WaitType    string
	WinGroupIdx int // index into Groups that absorbed winKind, or -1 if absorbed by Pair/special
	// KnittedPerm holds the 3-suit assignment for knitted/unrelated forms:
	// suit s uses residue KnittedPerm[s] in {0(147), 1(258), 2(369)}.
	KnittedPerm [3]int
	WinInKnit   bool // for knitted_straight: whether winKind belongs to the 9 knitted tiles
}

// FormOpts specifies which winning forms and tile constraints a ruleset permits.
type FormOpts struct {
	AllowSevenPairs      bool
	AllowFourAsTwoPairs  bool // Sichuan / MCR allow 4 identical tiles as 2 pairs
	AllowThirteenOrphans bool
	AllowKnitted         bool // MCR: Knitted Straight, All Unrelated, Greater Honors & Knitted
	VoidSuit             int  // -1 if no void suit, else 0/1/2
}

// Six permutations assigning {147(0), 258(1), 369(2)} to {Man, Pin, Sou}.
var knittedPerms = [6][3]int{
	{0, 1, 2},
	{0, 2, 1},
	{1, 0, 2},
	{1, 2, 0},
	{2, 0, 1},
	{2, 1, 0},
}

// thirteenOrphanKinds lists the 13 terminal and honor kinds.
var thirteenOrphanKinds = [13]int{
	Kind1m, Kind9m, Kind1p, Kind9p, Kind1s, Kind9s,
	KindEast, KindSouth, KindWest, KindNorth, KindWhite, KindGreen, KindRed,
}

// DecomposeAll enumerates all valid winning interpretations of a complete hand
// (concealed counts already include winKind).
func DecomposeAll(counts [BasicKindCount]int, melds []Meld, winKind int, isTsumo bool, opts FormOpts) []HandDecomp {
	if winKind < 0 || winKind >= BasicKindCount || counts[winKind] <= 0 {
		return nil
	}
	if opts.VoidSuit >= 0 {
		if hasVoidTile(counts, melds, opts.VoidSuit) {
			return nil
		}
	}

	concealedTotal := 0
	for _, c := range counts {
		if c < 0 || c > 4 {
			return nil
		}
		concealedTotal += c
	}
	neededMelds := 4 - len(melds)
	if neededMelds < 0 || concealedTotal != neededMelds*3+2 {
		return nil
	}

	fixedGroups := meldsToGroups(melds)
	var out []HandDecomp

	// 1. Standard 4-meld + 1-pair decompositions.
	out = append(out, decomposeStandard(counts, fixedGroups, neededMelds, winKind, isTsumo)...)

	// 2. Seven pairs (must be closed: 0 declared melds).
	if opts.AllowSevenPairs && len(melds) == 0 {
		if isSevenPairs(counts, opts.AllowFourAsTwoPairs) {
			out = append(out, HandDecomp{
				Form:        FormSevenPairs,
				Pair:        winKind,
				WaitType:    WaitTanki,
				WinGroupIdx: -1,
			})
		}
	}

	// 3. Thirteen orphans (must be closed: 0 declared melds).
	if opts.AllowThirteenOrphans && len(melds) == 0 {
		if pair, ok := isThirteenOrphans(counts); ok {
			wt := WaitSpecial
			if pair == winKind {
				wt = WaitTanki
			}
			out = append(out, HandDecomp{
				Form:        FormThirteenOrphans,
				Pair:        pair,
				WaitType:    wt,
				WinGroupIdx: -1,
			})
		}
	}

	// 4. MCR knitted forms: Greater Honors & Knitted, All Unrelated, Knitted Straight.
	if opts.AllowKnitted {
		if len(melds) == 0 {
			if perm, greater, ok := matchUnrelated(counts); ok {
				form := FormAllUnrelated
				if greater {
					form = FormGreaterHonorsKnitted
				}
				out = append(out, HandDecomp{
					Form:        form,
					Pair:        -1,
					WaitType:    WaitSpecial,
					WinGroupIdx: -1,
					KnittedPerm: perm,
				})
			}
		}
		if len(melds) <= 1 {
			out = append(out, decomposeKnittedStraight(counts, fixedGroups, winKind, isTsumo)...)
		}
	}

	return out
}

// CanWin reports whether counts + melds form any valid winning hand under opts.
func CanWin(counts [BasicKindCount]int, melds []Meld, opts FormOpts) bool {
	if opts.VoidSuit >= 0 && hasVoidTile(counts, melds, opts.VoidSuit) {
		return false
	}
	concealedTotal := 0
	for _, c := range counts {
		if c < 0 || c > 4 {
			return false
		}
		concealedTotal += c
	}
	neededMelds := 4 - len(melds)
	if neededMelds < 0 || concealedTotal != neededMelds*3+2 {
		return false
	}
	// Fast standard check.
	if canFormStandard(counts, neededMelds) {
		return true
	}
	if opts.AllowSevenPairs && len(melds) == 0 && isSevenPairs(counts, opts.AllowFourAsTwoPairs) {
		return true
	}
	if opts.AllowThirteenOrphans && len(melds) == 0 {
		if _, ok := isThirteenOrphans(counts); ok {
			return true
		}
	}
	if opts.AllowKnitted {
		if len(melds) == 0 {
			if _, _, ok := matchUnrelated(counts); ok {
				return true
			}
		}
		if len(melds) <= 1 && canFormKnittedStraight(counts, len(melds)) {
			return true
		}
	}
	return false
}

// WaitingKinds returns all basic tile kinds (0..33) that complete a winning hand
// given a 13-tile-equivalent concealed hand (3*(4-len(melds))+1 tiles).
func WaitingKinds(counts [BasicKindCount]int, melds []Meld, opts FormOpts) []int {
	locked := LockedCounts(melds)
	var waits []int
	for k := range BasicKindCount {
		if opts.VoidSuit >= 0 && SuitOf(k) == opts.VoidSuit {
			continue
		}
		if counts[k]+locked[k] >= 4 {
			continue
		}
		counts[k]++
		if CanWin(counts, melds, opts) {
			waits = append(waits, k)
		}
		counts[k]--
	}
	return waits
}

func hasVoidTile(counts [BasicKindCount]int, melds []Meld, voidSuit int) bool {
	start := voidSuit * 9
	for k := start; k < start+9; k++ {
		if counts[k] > 0 {
			return true
		}
	}
	for _, m := range melds {
		for _, t := range m.Tiles {
			if SuitOf(t.Kind) == voidSuit {
				return true
			}
		}
	}
	return false
}

func meldsToGroups(melds []Meld) []Group {
	groups := make([]Group, 0, len(melds))
	for i, m := range melds {
		if len(m.Tiles) == 0 {
			continue
		}
		minKind := m.Tiles[0].Kind
		for _, t := range m.Tiles[1:] {
			if t.Kind < minKind {
				minKind = t.Kind
			}
		}
		g := Group{
			Tile:     minKind,
			Open:     m.Open,
			Fixed:    true,
			FixedIdx: i,
		}
		switch m.Type {
		case "chi":
			g.Kind = GroupSeq
		case "pon":
			g.Kind = GroupTriplet
		case "angang":
			g.Kind = GroupQuad
			g.Open = false
			g.Concealed = true
			g.Quad = true
		case "minggang", "kagang":
			g.Kind = GroupQuad
			g.Open = true
			g.Quad = true
		}
		groups = append(groups, g)
	}
	return groups
}

func canFormStandard(counts [BasicKindCount]int, neededMelds int) bool {
	for pair := range BasicKindCount {
		if counts[pair] < 2 {
			continue
		}
		counts[pair] -= 2
		if canExtractMelds(&counts, 0, neededMelds) {
			counts[pair] += 2
			return true
		}
		counts[pair] += 2
	}
	return false
}

func canExtractMelds(counts *[BasicKindCount]int, start, need int) bool {
	if need == 0 {
		return true
	}
	i := start
	for i < BasicKindCount && counts[i] == 0 {
		i++
	}
	if i >= BasicKindCount {
		return false
	}
	if counts[i] >= 3 {
		counts[i] -= 3
		if canExtractMelds(counts, i, need-1) {
			counts[i] += 3
			return true
		}
		counts[i] += 3
	}
	if i < 27 && i%9 <= 6 && counts[i+1] > 0 && counts[i+2] > 0 {
		counts[i]--
		counts[i+1]--
		counts[i+2]--
		if canExtractMelds(counts, i, need-1) {
			counts[i]++
			counts[i+1]++
			counts[i+2]++
			return true
		}
		counts[i]++
		counts[i+1]++
		counts[i+2]++
	}
	return false
}

func decomposeStandard(counts [BasicKindCount]int, fixed []Group, neededMelds, winKind int, isTsumo bool) []HandDecomp {
	var out []HandDecomp
	buf := make([]Group, 0, neededMelds)

	for pair := range BasicKindCount {
		if counts[pair] < 2 {
			continue
		}
		counts[pair] -= 2
		var sets [][]Group
		extractAllMelds(&counts, 0, neededMelds, buf[:0], &sets)
		counts[pair] += 2

		for _, concealed := range sets {
			// Combine fixed + concealed into a 4-group slice and attach winKind.
			base := make([]Group, 0, 4)
			base = append(base, fixed...)
			base = append(base, concealed...)

			// Option A: winKind completes the pair (tanki).
			if pair == winKind {
				out = append(out, HandDecomp{
					Form:        FormStandard,
					Pair:        pair,
					Groups:      slices.Clone(base),
					WaitType:    WaitTanki,
					WinGroupIdx: -1,
				})
			}

			// Option B: winKind completes one of the concealed melds.
			// Deduplicate identical concealed groups that can absorb winKind.
			seenGroup := make(map[Group]bool, len(base))
			for idx := len(fixed); idx < len(base); idx++ {
				g := base[idx]
				if !groupContainsKind(g, winKind) || seenGroup[g] {
					continue
				}
				seenGroup[g] = true
				groups := slices.Clone(base)
				wt := waitTypeForGroup(g, winKind)
				if g.Kind == GroupTriplet && !isTsumo {
					// Ron-completed triplet counts as open for fu and concealed-triplet yaku.
					groups[idx].Concealed = false
				}
				out = append(out, HandDecomp{
					Form:        FormStandard,
					Pair:        pair,
					Groups:      groups,
					WaitType:    wt,
					WinGroupIdx: idx,
				})
			}
		}
	}
	return out
}

func extractAllMelds(counts *[BasicKindCount]int, start, need int, cur []Group, out *[][]Group) {
	if need == 0 {
		*out = append(*out, slices.Clone(cur))
		return
	}
	i := start
	for i < BasicKindCount && counts[i] == 0 {
		i++
	}
	if i >= BasicKindCount {
		return
	}
	if counts[i] >= 3 {
		counts[i] -= 3
		extractAllMelds(counts, i, need-1, append(cur, Group{
			Kind: GroupTriplet, Tile: i, Concealed: true, FixedIdx: -1,
		}), out)
		counts[i] += 3
	}
	if i < 27 && i%9 <= 6 && counts[i+1] > 0 && counts[i+2] > 0 {
		counts[i]--
		counts[i+1]--
		counts[i+2]--
		extractAllMelds(counts, i, need-1, append(cur, Group{
			Kind: GroupSeq, Tile: i, Concealed: true, FixedIdx: -1,
		}), out)
		counts[i]++
		counts[i+1]++
		counts[i+2]++
	}
}

func groupContainsKind(g Group, kind int) bool {
	if g.Kind == GroupSeq {
		return kind >= g.Tile && kind <= g.Tile+2
	}
	return g.Tile == kind
}

func waitTypeForGroup(g Group, winKind int) string {
	if g.Kind != GroupSeq {
		return WaitShanpon
	}
	offset := winKind - g.Tile
	num := g.Tile % 9 // 0..6 for 1..7
	switch offset {
	case 1:
		return WaitKanchan
	case 0:
		if num == 6 { // 7-8-9 waiting on 7
			return WaitPenchan
		}
		return WaitRyanmen
	case 2:
		if num == 0 { // 1-2-3 waiting on 3
			return WaitPenchan
		}
		return WaitRyanmen
	default:
		return WaitRyanmen
	}
}

func isSevenPairs(counts [BasicKindCount]int, allowFourAsTwo bool) bool {
	pairs := 0
	for _, c := range counts {
		switch c {
		case 0:
		case 2:
			pairs++
		case 4:
			if !allowFourAsTwo {
				return false
			}
			pairs += 2
		default:
			return false
		}
	}
	return pairs == 7
}

func isThirteenOrphans(counts [BasicKindCount]int) (int, bool) {
	pair := -1
	total := 0
	for _, k := range thirteenOrphanKinds {
		switch counts[k] {
		case 1:
			total++
		case 2:
			if pair >= 0 {
				return -1, false
			}
			pair = k
			total += 2
		default:
			return -1, false
		}
	}
	if total != 14 || pair < 0 {
		return -1, false
	}
	return pair, true
}

func matchUnrelated(counts [BasicKindCount]int) ([3]int, bool, bool) {
	honors := 0
	for k := 27; k < 34; k++ {
		if counts[k] > 1 {
			return [3]int{}, false, false
		}
		honors += counts[k]
	}
	if honors < 5 {
		return [3]int{}, false, false
	}
	for _, perm := range knittedPerms {
		suited := 0
		ok := true
		for suit := range 3 {
			res := perm[suit]
			for pos := range 9 {
				k := suit*9 + pos
				c := counts[k]
				if c == 0 {
					continue
				}
				if c > 1 || pos%3 != res {
					ok = false
					break
				}
				suited++
			}
			if !ok {
				break
			}
		}
		if ok && suited+honors == 14 {
			return perm, honors == 7, true
		}
	}
	return [3]int{}, false, false
}

func canFormKnittedStraight(counts [BasicKindCount]int, fixedCount int) bool {
	if fixedCount > 1 {
		return false
	}
	need := 1 - fixedCount
	for _, perm := range knittedPerms {
		rem := counts
		ok := true
		for suit := range 3 {
			res := perm[suit]
			for step := range 3 {
				k := suit*9 + res + step*3
				if rem[k] == 0 {
					ok = false
					break
				}
				rem[k]--
			}
			if !ok {
				break
			}
		}
		if ok && canFormStandard(rem, need) {
			return true
		}
	}
	return false
}

func decomposeKnittedStraight(counts [BasicKindCount]int, fixed []Group, winKind int, isTsumo bool) []HandDecomp {
	if len(fixed) > 1 {
		return nil
	}
	need := 1 - len(fixed)
	var out []HandDecomp
	for _, perm := range knittedPerms {
		rem := counts
		ok := true
		inKnit := false
		for suit := range 3 {
			res := perm[suit]
			for step := range 3 {
				k := suit*9 + res + step*3
				if rem[k] == 0 {
					ok = false
					break
				}
				if k == winKind {
					inKnit = true
				}
				rem[k]--
			}
			if !ok {
				break
			}
		}
		if !ok {
			continue
		}
		// Remaining 2 or 5 tiles must form `need` melds + 1 pair.
		for pair := range BasicKindCount {
			if rem[pair] < 2 {
				continue
			}
			rem[pair] -= 2
			var sets [][]Group
			extractAllMelds(&rem, 0, need, nil, &sets)
			rem[pair] += 2
			for _, concealed := range sets {
				base := make([]Group, 0, 1)
				base = append(base, fixed...)
				base = append(base, concealed...)
				// Case 1: winKind belongs to the 9 knitted tiles.
				if inKnit {
					out = append(out, HandDecomp{
						Form:        FormKnittedStraight,
						Pair:        pair,
						Groups:      slices.Clone(base),
						WaitType:    WaitSpecial,
						WinGroupIdx: -1,
						KnittedPerm: perm,
						WinInKnit:   true,
					})
				}
				// Case 2: winKind completes the pair.
				if pair == winKind && rem[winKind] > 0 {
					out = append(out, HandDecomp{
						Form:        FormKnittedStraight,
						Pair:        pair,
						Groups:      slices.Clone(base),
						WaitType:    WaitTanki,
						WinGroupIdx: -1,
						KnittedPerm: perm,
						WinInKnit:   false,
					})
				}
				// Case 3: winKind completes the single concealed meld.
				if len(fixed) == 0 && len(base) == 1 && groupContainsKind(base[0], winKind) && rem[winKind] > 0 {
					groups := slices.Clone(base)
					if groups[0].Kind == GroupTriplet && !isTsumo {
						groups[0].Concealed = false
					}
					out = append(out, HandDecomp{
						Form:        FormKnittedStraight,
						Pair:        pair,
						Groups:      groups,
						WaitType:    waitTypeForGroup(groups[0], winKind),
						WinGroupIdx: 0,
						KnittedPerm: perm,
						WinInKnit:   false,
					})
				}
			}
		}
	}
	return out
}
