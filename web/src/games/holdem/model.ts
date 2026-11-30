/** 德州扑克契约（与 Worker V3 的 playerView JSON 对齐）。 */
export type HoldemSuit = "S" | "H" | "C" | "D"

export interface HoldemCard {
  id?: number
  deck?: number
  suit: HoldemSuit
  /** 2..14(A)。 */
  rank: number
}

export type HoldemPhase = "preflop" | "flop" | "turn" | "river" | "showdown" | "finished"

export interface HoldemPlayer {
  seat?: string
  nickname?: string
  /** 筹码余额；stack 为兼容别名。 */
  chips?: number
  stack?: number
  /** 本街已下注；streetBet 为兼容别名。 */
  bet?: number
  streetBet?: number
  totalBet?: number
  folded?: boolean
  allIn?: boolean
  all_in?: boolean
  eliminated?: boolean
  /** 座位状态兜底：folded / all_in / eliminated / active。 */
  status?: string
  /** 该席最近一次动作。 */
  lastAction?: string
  holeCards?: HoldemCard[]
  cards?: HoldemCard[]
}

export type HoldemPlayers = Record<string, HoldemPlayer> | HoldemPlayer[]

export interface HoldemPot {
  amount?: number
  eligible?: string[]
  seats?: string[]
  main?: boolean
}

export type HoldemPots = HoldemPot[] | { main?: number; side?: number; sides?: number[]; total?: number }

export interface HoldemBestHand {
  name?: string
  label?: string
  handName?: string
  category?: string
  description?: string
  score?: number
  cards?: HoldemCard[]
}

export interface HoldemShowdownWinner {
  seat: string
  handName?: string
  hand?: string
  handLabel?: string
  amount?: number
  won?: number
  pot?: number
  bestFive?: HoldemCard[]
}

export interface HoldemShowdown {
  winners?: Array<string | HoldemShowdownWinner>
  results?: HoldemShowdownWinner[]
  winner?: string
  handName?: string
  amount?: number
  /** 对手全部弃牌直接收池，没有摊牌牌型。 */
  winByFold?: boolean
  /** 摊牌时公开的底牌。 */
  revealedHands?: Record<string, HoldemCard[]>
  pots?: HoldemPot[]
}

/** 本手行动记录（按街标记，便于底部行动流水）。 */
export interface HoldemActionRecord {
  street?: HoldemPhase | string
  seat: string
  /** 引擎字段为 type；action 为旧回放兼容别名。 */
  type?: string
  action?: string
  amount?: number
  to?: number
  /** 引擎已生成的中文动作文案（例如「加注至 40」）。 */
  label?: string
}

export interface HoldemView {
  phase: HoldemPhase
  handNumber: number
  seats: string[]
  activePlayers: string[]
  dealerSeat: string
  smallBlindSeat: string
  bigBlindSeat: string
  smallBlind: number
  bigBlind: number
  pot: number
  pots: HoldemPots
  currentBet: number
  minRaise: number
  community: HoldemCard[]
  hand: HoldemCard[]
  /** 仅观战 / 摊牌时后端可选附带可见底牌。 */
  hands?: Record<string, HoldemCard[]>
  handCounts: Record<string, number>
  players: HoldemPlayers
  myBestHand?: HoldemBestHand | null
  showdown?: HoldemShowdown | null
  handActions?: HoldemActionRecord[]
  /** 整场比赛结束时由后端附带的总冠军（终局摊牌时仍以 showdown 为准）。 */
  winners?: string[]
}

export interface HoldemHints {
  phase?: HoldemPhase
  canFold?: boolean
  canCheck?: boolean
  canCall?: boolean
  callAmount?: number
  canRaise?: boolean
  minRaiseTo?: number
  maxRaiseTo?: number
  canAllIn?: boolean
  canNextHand?: boolean
}

export type HoldemAction =
  | { type: "fold" }
  | { type: "check" }
  | { type: "call" }
  | { type: "raise"; amount: number }
  | { type: "all_in" }
  | { type: "next_hand" }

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
export interface HoldemTableSeatMeta {
  seatId: string
  nickname: string
  type?: "human" | "bot"
  online?: boolean
  botLevel?: number
}

/** 德州观战视角（后端仅支持 hidden / all；其余值按隐藏处理）。 */
export type HoldemSpectatorView = "hidden" | "all" | "team0" | "team1" | "landlord" | "peasants"

export const PHASE_LABELS: Record<HoldemPhase, string> = {
  preflop: "翻前",
  flop: "翻牌",
  turn: "转牌",
  river: "河牌",
  showdown: "摊牌",
  finished: "已结束",
}

const STREET_LABELS: Record<string, string> = {
  preflop: "翻前",
  flop: "翻牌",
  turn: "转牌",
  river: "河牌",
  showdown: "摊牌",
  finished: "结束",
}

export function phaseLabel(phase: HoldemPhase | undefined): string {
  if (!phase) return ""
  return PHASE_LABELS[phase] ?? phase
}

export function streetLabel(street: string | undefined): string {
  if (!street) return ""
  return STREET_LABELS[street] ?? street
}

const ACTION_LABELS: Record<string, string> = {
  fold: "弃牌",
  check: "过牌",
  call: "跟注",
  raise: "加注",
  bet: "下注",
  all_in: "全下",
  allin: "全下",
  post: "下注",
  win: "赢得",
  muck: "弃牌",
  next_hand: "下一手",
}

export function formatChips(amount: number | undefined): string {
  const value = Number.isFinite(amount) ? Math.round(amount as number) : 0
  return value.toLocaleString("zh-CN")
}

/** 行动记录 → 中文短标签（优先使用引擎下发的 label）。 */
export function actionLabel(record: Pick<HoldemActionRecord, "type" | "action" | "amount" | "to" | "label">): string {
  const provided = record.label?.trim()
  if (provided) return provided
  const kind = record.type ?? record.action ?? ""
  const base = ACTION_LABELS[kind] ?? kind
  const amount = record.to ?? record.amount
  if (kind === "raise" || kind === "bet" || kind === "post") {
    return typeof amount === "number" ? `${base}${kind === "raise" ? "至" : ""} ${formatChips(amount)}` : base
  }
  if ((kind === "call" || kind === "win" || kind === "all_in" || kind === "allin") && typeof amount === "number") {
    return `${base} ${formatChips(amount)}`
  }
  return base
}

export function rankLabel(rank: number): string {
  if (rank === 11) return "J"
  if (rank === 12) return "Q"
  if (rank === 13) return "K"
  if (rank === 14) return "A"
  return String(rank)
}

const SUIT_GLYPH: Record<HoldemSuit, string> = { S: "♠", H: "♥", C: "♣", D: "♦" }

export function suitGlyph(suit: HoldemSuit): string {
  return SUIT_GLYPH[suit] ?? ""
}

export function isRedSuit(suit: HoldemSuit): boolean {
  return suit === "H" || suit === "D"
}

/** 总底池 + 主池 / 各边池明细。 */
export function potBreakdown(view: Pick<HoldemView, "pot" | "pots">): { total: number; main: number; sides: number[] } {
  const pot = Math.max(0, Math.round(view.pot ?? 0))
  const raw = view.pots
  let main = pot
  let sides: number[] = []
  if (Array.isArray(raw)) {
    if (raw.length > 0) {
      main = Math.max(0, Math.round(raw[0]?.amount ?? 0))
      sides = raw.slice(1).map((p) => Math.max(0, Math.round(p?.amount ?? 0)))
    }
    const sum = main + sides.reduce((n, x) => n + x, 0)
    return { total: pot > 0 ? pot : sum, main: main > 0 ? main : Math.max(0, pot - sides.reduce((n, x) => n + x, 0)), sides }
  }
  if (raw && typeof raw === "object") {
    main = Math.max(0, Math.round(raw.main ?? 0))
    sides = (raw.sides ?? (raw.side !== undefined ? [raw.side] : [])).map((x) => Math.max(0, Math.round(x)))
    const sum = main + sides.reduce((n, x) => n + x, 0)
    return { total: pot > 0 ? pot : Math.max(0, Math.round(raw.total ?? sum)), main: main > 0 ? main : sum > 0 ? Math.max(0, sum - sides.reduce((n, x) => n + x, 0)) : 0, sides }
  }
  return { total: pot, main: pot, sides }
}

export function playerOf(view: Pick<HoldemView, "players">, seat: string): HoldemPlayer {
  const raw = view.players
  if (Array.isArray(raw)) return raw.find((p) => p.seat === seat) ?? {}
  return raw?.[seat] ?? {}
}

export function playerChips(player: HoldemPlayer): number {
  return Math.max(0, Math.round(player.chips ?? player.stack ?? 0))
}

export function playerBet(player: HoldemPlayer): number {
  return Math.max(0, Math.round(player.bet ?? player.streetBet ?? 0))
}

export function isFolded(player: HoldemPlayer): boolean {
  return player.folded === true || player.status === "folded"
}

export function isAllIn(player: HoldemPlayer): boolean {
  return player.allIn === true || player.all_in === true || player.status === "all_in"
}

export function isEliminated(player: HoldemPlayer): boolean {
  return player.eliminated === true || player.status === "eliminated"
}

export function bestHandName(view: Pick<HoldemView, "myBestHand">): string {
  const best = view.myBestHand
  return best?.name ?? best?.label ?? best?.handName ?? best?.category ?? ""
}

/** 摊牌赢家（兼容字符串数组 / 对象数组 / winner 字段；无 showdown 时回退整场 winners）。 */
export function showdownWinners(view: Pick<HoldemView, "showdown" | "winners">): HoldemShowdownWinner[] {
  const showdown = view.showdown
  const raw = showdown?.winners ?? showdown?.results ?? []
  const list = raw.map((w) => (typeof w === "string" ? { seat: w } : w))
  if (list.length > 0) return list
  if (view.winners && view.winners.length > 0) return view.winners.map((seat) => ({ seat }))
  if (showdown?.winner) return [{ seat: showdown.winner, handName: showdown.handName, amount: showdown.amount }]
  return []
}
