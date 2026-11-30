import { PATTERN_LABELS, rankStrength } from "../games/guandan/model.ts"
import type { GuandanPattern } from "../games/guandan/model.ts"

export interface GuandanRecommendation {
  action: { type: "play"; cards: number[] } | { type: "pass" } | { type: "tribute" | "return_tribute"; card: number }
  cardIds: number[]
  label: string
  reason: string
}

export interface GuandanHandDigest {
  bombs: number
  wilds: number
  bigJokers: number
  smallJokers: number
  levelCards: number
}

type Card = { id: number; suit: string; rank: number }
type Pattern = Required<GuandanPattern>

interface TacticsInput {
  hand: Card[]
  levelRank: number
  wildcardEnabled: boolean
  phase: string
  lastPlay: { seat: string; pattern: GuandanPattern } | null
  mySeatId: string
  teammateSeatId: string
  eligibleCards?: number[]
  canPass: boolean
}

const suits = ["S", "H", "C", "D"]
const naturalRank = (rank: number): number => rank === 1 ? 14 : rank
const face = (rank: number): string => ["J", "Q", "K", "A"][naturalRank(rank) - 11] ?? String(rank)
const isWild = (card: Card, level: number, enabled: boolean): boolean =>
  enabled && card.suit === "H" && card.rank === level

function sequenceHigh(counts: number[], fixed: number, groups: number, copies: number): number {
  for (let high = 14; high >= groups; high--) {
    let matched = 0
    for (let rank = high - groups + 1; rank <= high; rank++) {
      const count = counts[naturalRank(rank)]
      if (count > copies) {
        matched = -1
        break
      }
      matched += count
    }
    if (matched === fixed) return high
  }
  return 0
}

// Match the server's interpretation when a wildcard permits several patterns.
function patternOf(cards: Card[], level: number, wildcardEnabled: boolean): Pattern | undefined {
  const counts = Array<number>(17).fill(0)
  const length = cards.length
  let fixed = 0, suit = "", sameSuit = true
  for (const card of cards) {
    if (isWild(card, level, wildcardEnabled)) continue
    counts[card.rank]++
    fixed++
    if (!suit) suit = card.suit
    sameSuit &&= suit === card.suit
  }
  const wilds = length - fixed
  let best: Pattern | undefined
  function consider(type: string, mainRank: number, bombTier = 0) {
    if (!best || bombTier > best.bombTier || (bombTier === best.bombTier && mainRank > best.mainRank)) {
      best = { type, mainRank, length, bombTier }
    }
  }

  if (length === 4 && counts[15] === 2 && counts[16] === 2) {
    return { type: "joker_bomb", mainRank: 0, length, bombTier: 9 }
  }
  for (let rank = 2; rank <= 16; rank++) {
    if (counts[rank] !== fixed || (rank >= 15 && (wilds || length > 2))) continue
    const strength = rankStrength(rank, level)
    if (length <= 3) consider(["single", "pair", "triple"][length - 1], strength)
    else consider("bomb", strength, length <= 5 ? length - 3 : length - 2)
  }

  if (length === 5) {
    for (let triple = 2; triple <= 14; triple++) {
      if (counts[triple] > 3 || counts[triple] + wilds < 3) continue
      for (let pair = 2; pair <= 14; pair++) {
        if (pair !== triple && counts[pair] <= 2 && counts[triple] + counts[pair] === fixed) {
          consider("full_house", rankStrength(triple, level))
        }
      }
    }
    const high = sequenceHigh(counts, fixed, 5, 1)
    if (high) consider(sameSuit ? "straight_flush" : "straight", high, sameSuit ? 3 : 0)
  } else if (length === 6) {
    const tube = sequenceHigh(counts, fixed, 3, 2)
    const plate = sequenceHigh(counts, fixed, 2, 3)
    if (tube) consider("tube", tube)
    if (plate) consider("plate", plate)
  }
  return best
}

function beats(previous: GuandanPattern, next: Pattern): boolean {
  const tier = previous.bombTier ?? 0
  if (next.bombTier !== tier) return next.bombTier > tier
  return next.type === previous.type && next.length === previous.length && next.mainRank > previous.mainRank
}

function pass(reason: string): GuandanRecommendation {
  return { action: { type: "pass" }, cardIds: [], label: "建议不出", reason }
}

export function analyzeGuandanTactics(params: TacticsInput): {
  recommendation: GuandanRecommendation | null
  digest: GuandanHandDigest
} {
  const { hand, levelRank, wildcardEnabled, phase, lastPlay, mySeatId, teammateSeatId, eligibleCards, canPass } = params
  const ranks: Card[][] = Array.from({ length: 17 }, () => [])
  const wild: Card[] = []
  for (const card of hand) {
    if (isWild(card, levelRank, wildcardEnabled)) wild.push(card)
    else ranks[card.rank].push(card)
  }
  const digest: GuandanHandDigest = {
    bombs: ranks.slice(2, 15).filter((cards) => cards.length >= 4).length
      + Number(ranks[15].length === 2 && ranks[16].length === 2),
    wilds: wild.length,
    bigJokers: ranks[16].length,
    smallJokers: ranks[15].length,
    levelCards: hand.filter((card) => card.rank === levelRank).length,
  }
  let recommendation: GuandanRecommendation | null = null
  const result = () => ({ recommendation, digest })

  if (phase === "tribute" || phase === "return_tribute") {
    const eligible = hand.filter((card) => eligibleCards?.includes(card.id))
      .sort((a, b) => rankStrength(a.rank, levelRank) - rankStrength(b.rank, levelRank) || a.id - b.id)
    const weakest = eligible[0]
    if (weakest) {
      recommendation = {
        action: { type: phase, card: weakest.id },
        cardIds: [weakest.id],
        label: phase === "tribute" ? "推荐进贡" : "推荐还贡",
        reason: "选可交换牌中最小的一张",
      }
    }
    return result()
  }

  if (phase !== "playing" || hand.length === 0 || lastPlay?.seat === mySeatId) return result()
  const teammateControls = lastPlay?.seat === teammateSeatId
    && ((lastPlay.pattern.bombTier ?? 0) > 0 || lastPlay.pattern.mainRank >= 14)
  if (canPass && teammateControls) {
    recommendation = pass("队友大牌控场，建议过牌省力")
    return result()
  }

  const seen = new Set<string>()
  let bestScore = Infinity
  let savedBomb = false
  function consider(cards: Card[]) {
    if (cards.length === 0 || cards.length > 10) return
    const ids = cards.map((card) => card.id).sort((a, b) => a - b)
    const key = ids.join(",")
    if (seen.has(key)) return
    seen.add(key)

    const pattern = patternOf(cards, levelRank, wildcardEnabled)
    if (!pattern || (lastPlay && !beats(lastPlay.pattern, pattern))) return

    const finishes = cards.length === hand.length
    if (!finishes && canPass && lastPlay && !(lastPlay.pattern.bombTier ?? 0) && pattern.bombTier >= 5) {
      savedBomb = true
      return
    }
    const played = new Set(ids)
    const spentWilds = wild.filter((card) => played.has(card.id)).length
    const brokenBombs = ranks.slice(2, 15).filter((group) => {
      if (group.length < 4) return false
      const used = group.filter((card) => played.has(card.id)).length
      return used > 0 && used < group.length
    }).length
    const score = finishes ? -1000 : lastPlay
      ? pattern.bombTier * 1000 + brokenBombs * 30 + spentWilds * 12 + pattern.mainRank
      : (pattern.bombTier ? 75 + pattern.bombTier * 16 : 0)
        + brokenBombs * 90 + spentWilds * 24 - cards.length * 14 + pattern.mainRank
    if (score >= bestScore) return
    bestScore = score

    const label = PATTERN_LABELS[pattern.type]
    const run = pattern.type === "straight" || pattern.type === "straight_flush"
      ? ` (${face(pattern.mainRank - 4)}-${face(pattern.mainRank)})` : ""
    recommendation = {
      action: { type: "play", cards: ids },
      cardIds: ids,
      label: `推荐出牌：${label}${run}`,
      reason: finishes ? "一手出完" : lastPlay
        ? pattern.bombTier ? "用较小的炸弹压制" : "用较小的同类牌型压制"
        : cards.length > 1 ? "优先打出小组合" : "先走小单张",
    }
  }

  // Each shape only needs representative cards of the requested ranks and suits.
  function build(shape: [rank: number, count: number][], suit?: string, mixed?: [number, string]): Card[] {
    const selected: Card[] = []
    let spent = 0
    for (const [rank, count] of shape) {
      const natural = ranks[rank].filter((card) =>
        (!suit || card.suit === suit) && (rank !== mixed?.[0] || card.suit !== mixed[1]),
      ).slice(0, count)
      const need = count - natural.length
      if (need && (rank >= 15 || spent + need > wild.length)) return []
      selected.push(...natural, ...wild.slice(spent, spent + need))
      spent += need
    }
    return selected
  }

  consider(hand)
  for (const card of hand) consider([card])
  consider([...ranks[15], ...ranks[16]])
  for (let rank = 2; rank <= 16; rank++) {
    const limit = rank >= 15 ? 2 : ranks[rank].length + wild.length
    for (let count = 2; count <= limit; count++) consider(build([[rank, count]]))
    if (rank > 14 || limit < 3) continue
    for (let pair = 2; pair <= 14; pair++) {
      if (pair !== rank) consider(build([[rank, 3], [pair, 2]]))
    }
  }

  for (const [groups, copies] of [[5, 1], [3, 2], [2, 3]]) {
    for (let high = groups; high <= 14; high++) {
      const shape = Array.from({ length: groups }, (_, i): [number, number] =>
        [naturalRank(high - groups + 1 + i), copies],
      )
      const cards = build(shape)
      consider(cards)
      if (groups !== 5 || !cards.length) continue
      for (const suit of suits) consider(build(shape, suit))
      const fixed = cards.filter((card) => !isWild(card, levelRank, wildcardEnabled))
      if (fixed.every((card) => card.suit === fixed[0].suit)) {
        for (const card of fixed) consider(build(shape, undefined, [card.rank, card.suit]))
      }
    }
  }

  if (!recommendation && canPass && lastPlay) {
    recommendation = pass(savedBomb ? "保留大炸弹" : "手牌没有更大的组合")
  }
  return result()
}
