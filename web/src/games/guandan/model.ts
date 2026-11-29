/** 掼蛋契约（与 internal/engine/guandan 的 playerView / Card / Pattern 严格对齐）。 */
export interface GuandanCard {
  id: number
  deck: number
  suit: "S" | "H" | "C" | "D" | "J"
  /** 2..14(A)，15 小王，16 大王。 */
  rank: number
}

export interface GuandanPattern {
  type: string
  mainRank: number
  length: number
  bombTier?: number
}

export type GuandanPhase = "playing" | "tribute" | "return_tribute" | "finished"

export interface GuandanView {
  phase: GuandanPhase
  round: number
  roundsMode: "upgrade" | "single"
  levelRank: number
  teamLevels: [number, number]
  seats: string[]
  activePlayers: string[]
  hand: GuandanCard[]
  handCounts: Record<string, number>
  /** 仅终局回放时后端可选附带四家明牌。 */
  hands?: Record<string, GuandanCard[]>
  finishOrder: string[]
  lastPlay: { seat: string; cards: GuandanCard[]; pattern: GuandanPattern } | null
  passCount: number
  tributeInfo?: Record<string, unknown> | null
}

/** game.state.payload.legalActions：掼蛋不是数组而是动作提示对象。 */
export interface GuandanHints {
  phase?: GuandanPhase
  mustLead?: boolean
  canPass?: boolean
  eligibleCards?: number[]
}

export type GuandanAction =
  | { type: "play"; cards: number[] }
  | { type: "pass" }
  | { type: "tribute"; card: number }
  | { type: "return_tribute"; card: number }

export function isWild(card: GuandanCard, levelRank: number): boolean {
  return card.suit === "H" && card.rank === levelRank
}

/** 对齐 Go 侧 rankStrength：级牌 15、小王 16、大王 17，其余按自然点数。 */
export function rankStrength(rank: number, levelRank: number): number {
  if (rank >= 15) return rank + 1
  if (rank === levelRank) return 15
  return rank
}

export function rankLabel(rank: number): string {
  if (rank === 15) return "小"
  if (rank === 16) return "大"
  if (rank === 14) return "A"
  return String(rank)
}

const SUIT_GLYPH: Record<GuandanCard["suit"], string> = { S: "♠", H: "♥", C: "♣", D: "♦", J: "🃏" }

export function suitGlyph(suit: GuandanCard["suit"]): string {
  return SUIT_GLYPH[suit] ?? ""
}

export function isRedSuit(suit: GuandanCard["suit"]): boolean {
  return suit === "H" || suit === "D"
}

export const PATTERN_LABELS: Record<string, string> = {
  single: "单张",
  pair: "对子",
  triple: "三张",
  full_house: "三带二",
  straight: "顺子",
  tube: "连对",
  plate: "钢板（连三张）",
  bomb: "炸弹",
  straight_flush: "同花顺",
  four_kings: "天王炸",
  joker_bomb: "天王炸",
}

/** 按级牌大小序；同强度按花色、点数稳定排序，便于肉眼定位。 */
export function sortByStrength(cards: GuandanCard[], levelRank: number): GuandanCard[] {
  return [...cards].sort((a, b) => {
    const sa = rankStrength(a.rank, levelRank)
    const sb = rankStrength(b.rank, levelRank)
    if (sa !== sb) return sb - sa
    if (a.rank !== b.rank) return b.rank - a.rank
    if (a.suit !== b.suit) return a.suit.localeCompare(b.suit)
    return a.id - b.id
  })
}

/** 按自然点数序。 */
export function sortByRank(cards: GuandanCard[]): GuandanCard[] {
  return [...cards].sort((a, b) => {
    if (a.rank !== b.rank) return b.rank - a.rank
    if (a.suit !== b.suit) return a.suit.localeCompare(b.suit)
    return a.id - b.id
  })
}

export const PHASE_LABELS: Record<GuandanPhase, string> = {
  playing: "出牌阶段",
  tribute: "进贡",
  return_tribute: "还贡",
  finished: "已结束",
}

export function patternLabel(pattern: Partial<GuandanPattern> | null | undefined): string {
  if (!pattern?.type) return ""
  const base = PATTERN_LABELS[pattern.type] ?? pattern.type
  if (pattern.type === "bomb" || pattern.type === "straight_flush") return `${base}（${pattern.bombTier ?? ""}级）`
  return base
}
