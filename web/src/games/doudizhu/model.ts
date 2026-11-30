/** 斗地主契约（与 Worker V2 的 playerView JSON 对齐）。 */
export type DoudizhuSuit = "S" | "H" | "C" | "D" | "J"

export interface DoudizhuCard {
  id: number
  /** 单副 54 张，默认 0；后端若省略该字段也能正常渲染。 */
  deck?: number
  suit: DoudizhuSuit
  /** 2..14(A)，15 小王，16 大王。 */
  rank: number
}

export interface DoudizhuPattern {
  type: string
  mainRank: number
  length: number
  bombTier?: number
}

export type DoudizhuPhase = "bidding" | "playing" | "finished"

/** 某席位在当前一圈里的动作。 */
export interface DoudizhuTableAction {
  type: "play" | "pass"
  cards?: DoudizhuCard[]
  pattern?: DoudizhuPattern
}

/** 本局历史里的一手出牌。 */
export interface DoudizhuPlayRecord {
  seat: string
  cards: DoudizhuCard[]
  pattern: DoudizhuPattern
}

export interface DoudizhuView {
  phase: DoudizhuPhase
  seats: string[]
  activePlayers: string[]
  hand: DoudizhuCard[]
  /** 仅观战 / 终局回放时后端可选附带可见明牌。 */
  hands?: Record<string, DoudizhuCard[]>
  handCounts: Record<string, number>
  /** 3 张底牌；叫分阶段通常为空数组。 */
  kitty: DoudizhuCard[]
  /** 地主席位；叫分未结束时为空串。 */
  landlord: string
  /** 席位 → 叫分（0 表示不叫）。 */
  bids: Record<string, number>
  highestBid: number
  baseScore: number
  multiplier: number
  bombsPlayed: number
  spring: boolean
  antiSpring: boolean
  redealCount: number
  shuffleMode: string
  lastPlay: { seat: string; cards: DoudizhuCard[]; pattern: DoudizhuPattern } | null
  passCount: number
  /** 三席各自在「本圈」的动作（live 局必有；旧回放可能缺省）。 */
  tablePlays?: Record<string, DoudizhuTableAction>
  /** 本局按时间顺序的全部出牌记录（100% 公开信息）。 */
  playHistory?: DoudizhuPlayRecord[]
}

/** game.state.payload.legalActions：斗地主不是数组而是动作提示对象。 */
export interface DoudizhuHints {
  phase?: DoudizhuPhase
  /** 当前可叫的分值（0 表示不叫）。 */
  allowedBids?: number[]
  mustLead?: boolean
  canPass?: boolean
}

export type DoudizhuAction =
  | { type: "bid"; score: 0 | 1 | 2 | 3 }
  | { type: "play"; cards: number[] }
  | { type: "pass" }

/** 与 Wave 2 引擎接线共享的单行提示。 */
export interface EngineHintLine {
  action: Record<string, unknown>
  uci?: string
  ponder?: string
  pv?: string[]
  scoreCp?: number
  mateIn?: number
  label?: string
  reason?: string
}

export interface EngineHint {
  version: number
  engine: string
  depth?: number
  lines: EngineHintLine[]
}

/** 席位元数据（房间页传入；回放页缺省时按人类在线处理）。 */
export interface DoudizhuTableSeatMeta {
  seatId: string
  nickname: string
  type?: "human" | "bot"
  online?: boolean
  botLevel?: number
}

/** 斗地主观战视角（后端支持 landlord / peasants / hidden / all）。 */
export type DoudizhuSpectatorView = "hidden" | "all" | "landlord" | "peasants" | "team0" | "team1"

export const PHASE_LABELS: Record<DoudizhuPhase, string> = {
  bidding: "叫分抢地主",
  playing: "出牌阶段",
  finished: "本局结束",
}

export function rankLabel(rank: number): string {
  if (rank === 11) return "J"
  if (rank === 12) return "Q"
  if (rank === 13) return "K"
  if (rank === 14) return "A"
  if (rank === 15) return "小王"
  if (rank === 16) return "大王"
  return String(rank)
}

const SUIT_GLYPH: Record<DoudizhuSuit, string> = { S: "♠", H: "♥", C: "♣", D: "♦", J: "" }

export function suitGlyph(suit: DoudizhuSuit): string {
  return SUIT_GLYPH[suit] ?? ""
}

export function isRedSuit(suit: DoudizhuSuit): boolean {
  return suit === "H" || suit === "D"
}

export const PATTERN_LABELS: Record<string, string> = {
  single: "单张",
  pair: "对子",
  triple: "三张",
  triple_with_single: "三带一",
  triple_single: "三带一",
  triple_with_pair: "三带二",
  triple_pair: "三带二",
  straight: "顺子",
  consecutive_pairs: "连对",
  straight_pair: "连对",
  pair_straight: "连对",
  airplane: "飞机",
  plane: "飞机",
  airplane_with_single: "飞机带翅膀",
  airplane_with_wings: "飞机带翅膀",
  airplane_singles: "飞机带翅膀",
  airplane_pairs: "飞机带翅膀",
  plane_single: "飞机带翅膀",
  plane_pair: "飞机带翅膀",
  four_with_two_single: "四带二",
  four_with_two: "四带二",
  four_two_single: "四带二",
  four_two_singles: "四带二",
  four_two_pair: "四带两对",
  four_two_pairs: "四带两对",
  bomb: "炸弹",
  rocket: "王炸",
  king_bomb: "王炸",
  joker_bomb: "王炸",
}

export function patternLabel(pattern: Partial<DoudizhuPattern> | null | undefined): string {
  if (!pattern?.type) return ""
  return PATTERN_LABELS[pattern.type] ?? pattern.type
}

export function isRocket(pattern: Partial<DoudizhuPattern> | null | undefined): boolean {
  const t = pattern?.type
  return t === "rocket" || t === "king_bomb" || t === "joker_bomb"
}

/** 炸弹 / 王炸，UI 用暖色强调。 */
export function isBombPattern(pattern: Partial<DoudizhuPattern> | null | undefined): boolean {
  return pattern?.type === "bomb" || isRocket(pattern)
}

export function bombBanner(pattern: Partial<DoudizhuPattern>): string {
  return isRocket(pattern) ? "🚀 王炸!" : "💣 炸弹!"
}

/** 斗地主牌力序：3..A(3..14) < 2(15) < 小王(16) < 大王(17)。 */
export function doudizhuStrength(rank: number): number {
  if (rank === 2) return 15
  if (rank === 15) return 16
  if (rank === 16) return 17
  return rank
}

/** 按斗地主牌力从大到小（大王 > 小王 > 2 > A > ... > 3）；同点数按花色稳定排序。 */
export function sortByRank(cards: DoudizhuCard[]): DoudizhuCard[] {
  const order: Record<DoudizhuSuit, number> = { J: 0, S: 1, H: 2, C: 3, D: 4 }
  return [...cards].sort((a, b) => {
    const sa = doudizhuStrength(a.rank)
    const sb = doudizhuStrength(b.rank)
    if (sa !== sb) return sb - sa
    if (a.suit !== b.suit) return order[a.suit] - order[b.suit]
    return a.id - b.id
  })
}

export function bidLabel(score: number | undefined): string {
  if (score === undefined || !Number.isFinite(score)) return ""
  return score > 0 ? `叫 ${score} 分` : "不叫"
}

const SHUFFLE_TAGS: Record<string, string> = {
  standard: "",
  riffle: "轻洗牌",
  no_shuffle: "不洗牌",
}

export function shuffleTag(mode: string | undefined): string {
  if (!mode) return ""
  return SHUFFLE_TAGS[mode] ?? mode
}
