package mahjong

import "sync"

const (
	pow5Suit   = 1953125 // 5^9
	pow5Honor  = 78125   // 5^7
	infCost    = 64
	shantenInf = 16
)

var (
	pow5 = [10]int{1, 5, 25, 125, 625, 3125, 15625, 78125, 390625, 1953125}

	tablesOnce sync.Once
	suitTable  [][10]uint8 // [pow5Suit][10]: 0..4 without pair, 5..9 with pair
	honorTable [][10]uint8 // [pow5Honor][10]
)

// ShantenOpts configures which special forms and suit restrictions apply.
type ShantenOpts struct {
	AllowSevenPairs      bool
	AllowFourAsTwoPairs  bool
	AllowThirteenOrphans bool
	AllowKnitted         bool
	VoidSuit             int // -1 if none, else 0/1/2
}

// initShantenTables builds the exact base-5 replacement-number lookup tables once
// using separable 1D distance transforms seeded from all valid suit/honor targets.
func initShantenTables() {
	tablesOnce.Do(func() {
		suitTable = buildBlockTable(9, true)
		honorTable = buildBlockTable(7, false)
	})
}

func buildBlockTable(n int, allowSeq bool) [][10]uint8 {
	size := pow5[n]
	tbl := make([][10]uint8, size)
	for i := range tbl {
		for s := range 10 {
			tbl[i][s] = infCost
		}
	}

	var cur [9]int
	var seed func(pos, melds, hasPair, idx int)
	seed = func(pos, melds, hasPair, idx int) {
		stateIdx := melds + hasPair*5
		tbl[idx][stateIdx] = 0
		if pos >= n {
			return
		}
		// Advance without adding another group starting at pos.
		seed(pos+1, melds, hasPair, idx)

		// Add pair at pos (at most one pair per block).
		if hasPair == 0 && cur[pos]+2 <= 4 {
			cur[pos] += 2
			seed(pos, melds, 1, idx+2*pow5[pos])
			cur[pos] -= 2
		}
		if melds >= 4 {
			return
		}
		// Add triplet at pos.
		if cur[pos]+3 <= 4 {
			cur[pos] += 3
			seed(pos, melds+1, hasPair, idx+3*pow5[pos])
			cur[pos] -= 3
		}
		// Add sequence starting at pos.
		if allowSeq && pos+2 < n && cur[pos]+1 <= 4 && cur[pos+1]+1 <= 4 && cur[pos+2]+1 <= 4 {
			cur[pos]++
			cur[pos+1]++
			cur[pos+2]++
			seed(pos, melds+1, hasPair, idx+pow5[pos]+pow5[pos+1]+pow5[pos+2])
			cur[pos]--
			cur[pos+1]--
			cur[pos+2]--
		}
	}
	seed(0, 0, 0, 0)

	// Separable 1D distance transform along each of the n base-5 axes:
	//   - moving from h to h-1 (hand has 1 fewer tile than target): +1 replacement cost.
	//   - moving from h to h+1 (hand has 1 extra unused tile): +0 cost.
	for axis := range n {
		stride := pow5[axis]
		step := stride * 5
		for base := 0; base < size; base += step {
			for off := range stride {
				i0 := base + off
				i1 := i0 + stride
				i2 := i1 + stride
				i3 := i2 + stride
				i4 := i3 + stride
				for s := range 10 {
					v0, v1, v2, v3, v4 := tbl[i0][s], tbl[i1][s], tbl[i2][s], tbl[i3][s], tbl[i4][s]
					// High -> low: need 1 additional tile to reach target.
					if v4+1 < v3 {
						v3 = v4 + 1
					}
					if v3+1 < v2 {
						v2 = v3 + 1
					}
					if v2+1 < v1 {
						v1 = v2 + 1
					}
					if v1+1 < v0 {
						v0 = v1 + 1
					}
					// Low -> high: extra tiles in hand cost 0.
					if v0 < v1 {
						v1 = v0
					}
					if v1 < v2 {
						v2 = v1
					}
					if v2 < v3 {
						v3 = v2
					}
					if v3 < v4 {
						v4 = v3
					}
					tbl[i0][s], tbl[i1][s], tbl[i2][s], tbl[i3][s], tbl[i4][s] = v0, v1, v2, v3, v4
				}
			}
		}
	}
	return tbl
}

// Shanten returns the exact structural shanten (-1 = complete, 0 = tenpai, >=1 = tiles needed - 1).
// locked holds tile counts already consumed by fixed melds so no target can exceed 4 physical copies.
func Shanten(counts [BasicKindCount]int, fixedMelds int, locked [BasicKindCount]int, opts ShantenOpts) int {
	best := ShantenStandard(counts, fixedMelds, locked, opts.VoidSuit)

	if opts.AllowSevenPairs && fixedMelds == 0 {
		if s := shantenSevenPairs(counts, opts.AllowFourAsTwoPairs, opts.VoidSuit); s < best {
			best = s
		}
	}
	if opts.AllowThirteenOrphans && fixedMelds == 0 && opts.VoidSuit < 0 {
		if s := shantenThirteenOrphans(counts); s < best {
			best = s
		}
	}
	if opts.AllowKnitted && opts.VoidSuit < 0 {
		if fixedMelds == 0 {
			if s := shantenAllUnrelated(counts); s < best {
				best = s
			}
		}
		if fixedMelds <= 1 {
			if s := shantenKnittedStraight(counts, fixedMelds, locked); s < best {
				best = s
			}
		}
	}
	return best
}

// ShantenStandard computes the exact standard 4-meld + 1-pair shanten using the
// base-5 lookup table for unconstrained blocks and an exact capacity-bounded DP
// for any block containing fixed-meld locked tiles or a void suit.
func ShantenStandard(counts [BasicKindCount]int, fixedMelds int, locked [BasicKindCount]int, voidSuit int) int {
	needMelds := 4 - fixedMelds
	if needMelds < 0 {
		return shantenInf
	}
	if needMelds <= 1 {
		if voidSuit >= 0 {
			for k := range locked {
				if SuitOf(k) == voidSuit || IsHonor(k) {
					locked[k] = 4
				}
			}
		}
		cost := smallShapeCost(counts, locked, needMelds == 1)
		if cost >= shantenInf {
			return shantenInf
		}
		return cost - 1
	}
	initShantenTables()

	var dp [10]uint8
	for i := range dp {
		dp[i] = infCost
	}
	dp[0] = 0

	// Merge 3 numbered suits.
	for suit := range 3 {
		var block [10]uint8
		if suit == voidSuit {
			block = emptyBlockCost()
		} else if blockHasLocked(locked, suit*9, 9) {
			block = boundedSuitCost(counts, locked, suit*9, needMelds)
		} else {
			idx := 0
			base := suit * 9
			for pos := range 9 {
				idx += counts[base+pos] * pow5[pos]
			}
			block = suitTable[idx]
		}
		dp = mergeBlocks(dp, block, needMelds)
	}

	// Merge honors (skipped if Sichuan voidSuit active? Honors already 0 in Sichuan,
	// but honor caps must be 0 when voidSuit >= 0 since Sichuan has no honors).
	var honorBlock [10]uint8
	if voidSuit >= 0 {
		honorBlock = emptyBlockCost()
	} else if blockHasLocked(locked, 27, 7) {
		honorBlock = boundedHonorCost(counts, locked)
	} else {
		idx := 0
		for pos := range 7 {
			idx += counts[27+pos] * pow5[pos]
		}
		honorBlock = honorTable[idx]
	}
	dp = mergeBlocks(dp, honorBlock, needMelds)

	cost := int(dp[needMelds+5])
	if cost >= infCost {
		return shantenInf
	}
	return cost - 1
}

func emptyBlockCost() [10]uint8 {
	var b [10]uint8
	for i := range b {
		b[i] = infCost
	}
	b[0] = 0
	return b
}

func blockHasLocked(locked [BasicKindCount]int, start, n int) bool {
	for i := range n {
		if locked[start+i] > 0 {
			return true
		}
	}
	return false
}

func mergeBlocks(a, b [10]uint8, maxM int) [10]uint8 {
	var out [10]uint8
	for i := range out {
		out[i] = infCost
	}
	for ma := 0; ma <= maxM; ma++ {
		a0, a1 := a[ma], a[ma+5]
		if a0 >= infCost && a1 >= infCost {
			continue
		}
		for mb := 0; ma+mb <= maxM; mb++ {
			b0, b1 := b[mb], b[mb+5]
			m := ma + mb
			if a0+b0 < out[m] {
				out[m] = a0 + b0
			}
			if a1+b0 < out[m+5] {
				out[m+5] = a1 + b0
			}
			if a0+b1 < out[m+5] {
				out[m+5] = a0 + b1
			}
		}
	}
	return out
}

// boundedSuitCost computes exact [10]uint8 costs for a numbered suit where each
// tile k has max target capacity cap[pos] = 4 - locked[base+pos].
func boundedSuitCost(counts, locked [BasicKindCount]int, base, maxMelds int) [10]uint8 {
	// DP state over carry (c1, c2) of ongoing sequences from pos-1 and pos-2 (0..4 each),
	// melds (0..4), and hasPair (0..1).
	var cur, nxt [5][5][10]uint8
	for c1 := range 5 {
		for c2 := range 5 {
			for s := range 10 {
				cur[c1][c2][s] = infCost
			}
		}
	}
	cur[0][0][0] = 0

	for pos := range 9 {
		for c1 := 0; c1 <= maxMelds; c1++ {
			for c2 := 0; c1+c2 <= maxMelds; c2++ {
				for s := range 10 {
					nxt[c1][c2][s] = infCost
				}
			}
		}
		h := counts[base+pos]
		capPos := max(0, 4-locked[base+pos])
		canStartSeq := pos <= 6
		for c1 := 0; c1 <= maxMelds; c1++ {
			for c2 := 0; c1+c2 <= maxMelds; c2++ {
				for s := range 10 {
					cost := cur[c1][c2][s]
					if cost >= infCost {
						continue
					}
					melds := s % 5
					if melds > maxMelds {
						continue
					}
					hasPair := s / 5
					// Number of sequences already consuming a tile at pos is c1 + c2.
					baseUsed := c1 + c2
					if baseUsed > capPos {
						continue
					}
					// Choose new sequences starting at pos (sNew), triplet (0 or 1), pair (0 or 1).
					maxNewSeq := 0
					if canStartSeq {
						maxNewSeq = min(maxMelds-melds, capPos-baseUsed)
					}
					for sNew := 0; sNew <= maxNewSeq; sNew++ {
						for trip := range 2 {
							if melds+sNew+trip > maxMelds {
								break
							}
							for pair := range 2 {
								if hasPair+pair > 1 {
									break
								}
								used := baseUsed + sNew + trip*3 + pair*2
								if used > capPos {
									continue
								}
								add := uint8(0)
								if used > h {
									add = uint8(used - h)
								}
								ns := (melds + sNew + trip) + (hasPair+pair)*5
								if cost+add < nxt[sNew][c1][ns] {
									nxt[sNew][c1][ns] = cost + add
								}
							}
						}
					}
				}
			}
		}
		cur = nxt
	}
	return cur[0][0]
}

// boundedHonorCost computes exact [10]uint8 costs for the 7 honor tiles respecting locked caps.
func boundedHonorCost(counts, locked [BasicKindCount]int) [10]uint8 {
	var cur, nxt [10]uint8
	for s := range 10 {
		cur[s] = infCost
	}
	cur[0] = 0

	for pos := range 7 {
		for s := range 10 {
			nxt[s] = infCost
		}
		h := counts[27+pos]
		capPos := max(0, 4-locked[27+pos])
		for s := range 10 {
			cost := cur[s]
			if cost >= infCost {
				continue
			}
			melds := s % 5
			hasPair := s / 5
			// Use 0 tiles.
			if cost < nxt[s] {
				nxt[s] = cost
			}
			// Use 2 tiles as pair.
			if hasPair == 0 && capPos >= 2 {
				add := uint8(max(0, 2-h))
				if cost+add < nxt[melds+5] {
					nxt[melds+5] = cost + add
				}
			}
			// Use 3 tiles as triplet.
			if melds < 4 && capPos >= 3 {
				add := uint8(max(0, 3-h))
				if cost+add < nxt[(melds+1)+hasPair*5] {
					nxt[(melds+1)+hasPair*5] = cost + add
				}
			}
		}
		cur = nxt
	}
	return cur
}

func shantenSevenPairs(counts [BasicKindCount]int, allowFourAsTwo bool, voidSuit int) int {
	if !allowFourAsTwo {
		// Riichi strict seven distinct pairs.
		pairs := 0
		distinct := 0
		for k := range BasicKindCount {
			if voidSuit >= 0 && (SuitOf(k) == voidSuit || IsHonor(k)) {
				continue
			}
			if counts[k] >= 2 {
				pairs++
			}
			if counts[k] >= 1 {
				distinct++
			}
		}
		return 6 - pairs + max(0, 7-distinct)
	}
	// A kind's second pair cannot cost less than its first. Buy all free
	// pairs, then one-tile pairs, then two-tile pairs to minimize missing tiles.
	free, oneAway := 0, 0
	for k := range BasicKindCount {
		if voidSuit >= 0 && (SuitOf(k) == voidSuit || IsHonor(k)) {
			continue
		}
		free += counts[k] / 2
		oneAway += counts[k] % 2
	}
	missing := max(0, 7-free)
	return 2*missing - min(missing, oneAway) - 1
}

func shantenThirteenOrphans(counts [BasicKindCount]int) int {
	distinct := 0
	hasPair := 0
	for _, k := range thirteenOrphanKinds {
		if counts[k] > 0 {
			distinct++
			if counts[k] >= 2 {
				hasPair = 1
			}
		}
	}
	return 13 - distinct - hasPair
}

func shantenAllUnrelated(counts [BasicKindCount]int) int {
	best := shantenInf
	for _, perm := range knittedPerms {
		have := 0
		for suit := range 3 {
			res := perm[suit]
			for step := range 3 {
				if counts[suit*9+res+step*3] > 0 {
					have++
				}
			}
		}
		for k := 27; k < 34; k++ {
			if counts[k] > 0 {
				have++
			}
		}
		// 14 distinct tiles from the 16 allowed kinds.
		need := max(0, 14-have)
		if need-1 < best {
			best = need - 1
		}
	}
	return best
}

func shantenKnittedStraight(counts [BasicKindCount]int, fixedMelds int, locked [BasicKindCount]int) int {
	if fixedMelds > 1 {
		return shantenInf
	}
	best := shantenInf
	for _, perm := range knittedPerms {
		rem := counts
		remLocked := locked
		knitCost := 0
		impossible := false
		for suit := range 3 {
			res := perm[suit]
			for step := range 3 {
				k := suit*9 + res + step*3
				if locked[k] >= 4 {
					impossible = true
					break
				}
				if rem[k] > 0 {
					rem[k]--
				} else {
					knitCost++
				}
				remLocked[k]++
			}
			if impossible {
				break
			}
		}
		if impossible {
			continue
		}
		total := knitCost + smallShapeCost(rem, remLocked, fixedMelds == 0) - 1
		if total < best {
			best = total
		}
	}
	return best
}

// smallShapeCost completes a pair and, optionally, one meld. A chow can
// consume at most three pair kinds, so four cheapest pairs suffice.
func smallShapeCost(counts, locked [BasicKindCount]int, needMeld bool) int {
	var pairs [4]int
	n := 0
	for need := 0; need <= 2 && n < len(pairs); need++ {
		for k, count := range counts {
			if locked[k] <= 2 && max(0, 2-count) == need {
				pairs[n] = k
				n++
				if n == len(pairs) {
					break
				}
			}
		}
	}
	if n == 0 {
		return shantenInf
	}
	pairCost := max(0, 2-counts[pairs[0]])
	if !needMeld {
		return pairCost
	}
	best := shantenInf
	for k := range BasicKindCount {
		if locked[k] <= 1 {
			for _, p := range pairs[:n] {
				if p != k {
					best = min(best, max(0, 3-counts[k])+max(0, 2-counts[p]))
					break
				}
			}
		}
		if !IsSuited(k) || k%9 > 6 || locked[k] == 4 || locked[k+1] == 4 || locked[k+2] == 4 {
			continue
		}
		cost := max(0, 1-counts[k]) + max(0, 1-counts[k+1]) + max(0, 1-counts[k+2])
		for _, p := range pairs[:n] {
			if p < k || p > k+2 {
				best = min(best, cost+max(0, 2-counts[p]))
				break
			}
		}
		// A shared kind needs three physical copies (one chow tile and the pair).
		for p := k; p <= k+2; p++ {
			if locked[p] <= 1 {
				extra := max(0, 3-counts[p]) - max(0, 1-counts[p])
				best = min(best, cost+extra)
			}
		}
	}
	return best
}

// Ukeire computes the current shanten of a 13-tile-equivalent hand and returns
// all tile kinds whose draw strictly reduces shanten, weighted by unseen count.
// visible must already include all public tiles AND the seat's own concealed hand.
func Ukeire(counts [BasicKindCount]int, fixedMelds int, locked [BasicKindCount]int, visible [BasicKindCount]int, opts ShantenOpts) (curShanten int, totalTiles int, kinds []int) {
	curShanten = Shanten(counts, fixedMelds, locked, opts)
	if curShanten < 0 {
		return curShanten, 0, nil
	}
	for k := range BasicKindCount {
		if opts.VoidSuit >= 0 && (SuitOf(k) == opts.VoidSuit || IsHonor(k)) {
			continue
		}
		rem := 4 - visible[k]
		if rem <= 0 || counts[k]+locked[k] >= 4 {
			continue
		}
		counts[k]++
		next := Shanten(counts, fixedMelds, locked, opts)
		counts[k]--
		if next < curShanten {
			totalTiles += rem
			kinds = append(kinds, k)
		}
	}
	return curShanten, totalTiles, kinds
}
