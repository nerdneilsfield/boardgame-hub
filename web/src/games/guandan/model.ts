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

/** 后端随 view 下发的当前规则摘要。 */
export interface GuandanRulesView {
  preset: string
  shuffleMode: string
  tributeEnabled: boolean
  returnMaxRank: number
  wildcardEnabled: boolean
  passAMode: string
  mustPlayLevels?: number[]
  firstLeadMode: string
  aceFails: [number, number]
}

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
  rules?: GuandanRulesView
  /** 四席各自在「本圈」的动作（live 局必有；旧回放可能缺省）。 */
  tablePlays?: Record<string, GuandanTableAction>
  /** 本副按时间顺序的全部出牌记录（100% 公开信息）。 */
  playHistory?: GuandanPlayRecord[]
}

/** 某席位在当前一圈里的动作。 */
export interface GuandanTableAction {
  type: "play" | "pass"
  cards?: GuandanCard[]
  pattern?: GuandanPattern
}

/** 本副历史里的一手出牌。 */
export interface GuandanPlayRecord {
  seat: string
  cards: GuandanCard[]
  pattern: GuandanPattern
}

const PRESET_LABELS: Record<string, string> = {
  standard: "国标竞技",
  jiangsu: "江苏传统",
  anhui: "安徽休闲",
  custom: "自定义",
}

const SHUFFLE_LABELS: Record<string, string> = {
  standard: "标准随机",
  riffle: "实牌轻洗",
  no_shuffle: "不洗牌·炸弹场",
}

const PASS_A_LABELS: Record<string, string> = {
  standard: "国标过A",
  three_fail_reset: "3次过A打回2",
  any_head: "头游即过A",
}

export function passALabel(mode: string | undefined): string {
  if (!mode) return ""
  return PASS_A_LABELS[mode] ?? mode
}

/** 已知预设/洗牌模式返回中文，未知值原样返回，空值返回空串。 */
export function presetLabel(preset: string | undefined): string {
  if (!preset) return ""
  return PRESET_LABELS[preset] ?? preset
}

export function shuffleLabel(mode: string | undefined): string {
  if (!mode) return ""
  return SHUFFLE_LABELS[mode] ?? mode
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

/** game.state.payload.event（掼蛋）；其余游戏为 undefined。 */
export interface GuandanEvent {
  type: string
  seat?: string
  cards?: GuandanCard[]
  pattern?: GuandanPattern
  fromSeat?: string
  toSeat?: string
  card?: GuandanCard
}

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
  if (rank === 11) return "J"
  if (rank === 12) return "Q"
  if (rank === 13) return "K"
  if (rank === 14) return "A"
  if (rank === 15) return "小王"
  if (rank === 16) return "大王"
  return String(rank)
}

const SUIT_GLYPH: Record<GuandanCard["suit"], string> = { S: "♠", H: "♥", C: "♣", D: "♦", J: "" }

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

/** 炸弹类牌型（炸弹 / 同花顺 / 天王炸），UI 用暖色强调。 */
export function isBombPattern(pattern: Partial<GuandanPattern> | null | undefined): boolean {
  const t = pattern?.type
  return t === "bomb" || t === "straight_flush" || t === "four_kings" || t === "joker_bomb"
}

/** 名次标签：头游 / 二游 / 三游 / 末游。 */
export const FINISH_RANK_LABELS = ["头游", "二游", "三游", "末游"] as const

export function finishRankLabel(orderIndex: number | null): string | null {
  return orderIndex === null || orderIndex < 0 || orderIndex > 3 ? null : FINISH_RANK_LABELS[orderIndex]
}

export const TEAM_LABELS = ["红队", "蓝队"] as const

/** 与 Go 侧 EvalPatternWithOptions 同步的轻量前端牌型识别，用于手牌选中时实时预览。 */
export function evalGuandanPattern(cards: GuandanCard[], levelRank: number, wildcardEnabled: boolean): GuandanPattern | null {
  const n = cards.length
  if (n === 0 || n > 10 || levelRank < 2 || levelRank > 14) return null
  const counts = new Array<number>(17).fill(0)
  let wild = 0
  let sameSuit = true
  let suit = ""
  for (const c of cards) {
    if (c.rank < 2 || c.rank > 16) return null
    if (wildcardEnabled && isWild(c, levelRank)) {
      wild += 1
      continue
    }
    counts[c.rank] = (counts[c.rank] ?? 0) + 1
    if (!suit) suit = c.suit
    sameSuit = sameSuit && c.suit === suit
  }
  if (wild > 2 || (counts[15] ?? 0) > 2 || (counts[16] ?? 0) > 2) return null

  let best: GuandanPattern | null = null
  const consider = (type: string, mainRank: number, bombTier: number) => {
    if (!best || bombTier > (best.bombTier ?? 0) || (bombTier === (best.bombTier ?? 0) && mainRank > best.mainRank)) {
      best = { type, mainRank, length: n, bombTier }
    }
  }
  if (n === 4 && counts[15] === 2 && counts[16] === 2) {
    return { type: "joker_bomb", mainRank: 0, length: 4, bombTier: 9 }
  }
  for (let rank = 2; rank <= 16; rank++) {
    if (counts[rank] !== n - wild || (rank >= 15 && (wild > 0 || n > 2))) continue
    const strength = rankStrength(rank, levelRank)
    if (n === 1) consider("single", strength, 0)
    else if (n === 2) consider("pair", strength, 0)
    else if (n === 3) consider("triple", strength, 0)
    else if (n === 4 || n === 5) consider("bomb", strength, n - 3)
    else consider("bomb", strength, n - 2)
  }

  const sequenceHigh = (groups: number, copies: number): number => {
    for (let high = 14; high >= groups; high--) {
      let fixed = 0
      for (let rank = high - groups + 1; rank <= high; rank++) {
        const face = rank === 1 ? 14 : rank
        if ((counts[face] ?? 0) > copies) {
          fixed = -1
          break
        }
        fixed += counts[face] ?? 0
      }
      if (fixed === n - wild) return high
    }
    return 0
  }

  if (n === 5) {
    for (let triple = 2; triple <= 14; triple++) {
      if ((counts[triple] ?? 0) > 3 || (counts[triple] ?? 0) + wild < 3) continue
      for (let pair = 2; pair <= 14; pair++) {
        if (pair !== triple && (counts[pair] ?? 0) <= 2 && (counts[triple] ?? 0) + (counts[pair] ?? 0) === n - wild) {
          consider("full_house", rankStrength(triple, levelRank), 0)
        }
      }
    }
    const high = sequenceHigh(5, 1)
    if (high !== 0) {
      consider("straight", high, 0)
      if (sameSuit) consider("straight_flush", high, 3)
    }
  } else if (n === 6) {
    const tubeHigh = sequenceHigh(3, 2)
    if (tubeHigh !== 0) consider("tube", tubeHigh, 0)
    const plateHigh = sequenceHigh(2, 3)
    if (plateHigh !== 0) consider("plate", plateHigh, 0)
  }
  return best
}

/** 对齐 Go 侧 CanBeat：prev 为空表示自由出牌。 */
export function canBeatGuandanPattern(prev: GuandanPattern | null | undefined, next: GuandanPattern | null): boolean {
  if (!next?.type) return false
  if (!prev?.type) return true
  const prevTier = prev.bombTier ?? 0
  const nextTier = next.bombTier ?? 0
  if (nextTier !== prevTier) return nextTier > prevTier
  return next.type === prev.type && next.length === prev.length && next.mainRank > prev.mainRank
}
