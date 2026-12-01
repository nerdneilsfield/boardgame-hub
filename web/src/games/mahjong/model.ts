/** 麻将契约（与 internal/engine/mahjong 的 PlayerView / ActionHints / Action 严格对齐）。 */

/** 一张实体麻将牌：id 全局唯一，kind 见下方常量，red 表示赤宝牌。 */
export interface MahjongTile {
  id: number
  kind: number
  red?: boolean
}

/** 副露（吃 / 碰 / 明杠 / 暗杠 / 加杠）。 */
export interface MahjongMeld {
  type: string
  tiles: MahjongTile[]
  /** 被鸣的牌来自哪一席（暗杠为空）。 */
  fromSeat?: string
  /** 被鸣走的那张牌的 id；用于画横置来源牌。 */
  claimedId?: number
  open: boolean
}

/** 牌河里的一张弃牌。 */
export interface MahjongDiscard {
  tile: MahjongTile
  /** 摸切（刚摸到即打出）。 */
  tsumogiri?: boolean
  /** 立直宣言牌，横置显示。 */
  riichi?: boolean
  /** 已被他人鸣走，牌河内淡化区分。 */
  claimed?: boolean
}

// ---- 牌种编码（与 tile.go 完全一致） ----
export const KIND_1M = 0
export const KIND_9M = 8
export const KIND_1P = 9
export const KIND_9P = 17
export const KIND_1S = 18
export const KIND_9S = 26
export const KIND_EAST = 27
export const KIND_SOUTH = 28
export const KIND_WEST = 29
export const KIND_NORTH = 30
export const KIND_WHITE = 31
export const KIND_GREEN = 32
export const KIND_RED = 33
export const KIND_FLOWER_BASE = 34
export const TOTAL_KIND_COUNT = 42

export const SUIT_MAN = 0
export const SUIT_PIN = 1
export const SUIT_SOU = 2
export const SUIT_HONOR = 3
export const SUIT_FLOWER = 4

/** 对齐 tile.go SuitOf：0/1/2=万筒索，3=字牌，4=花牌，-1 非法。 */
export function suitOf(kind: number): number {
  if (kind < 0) return -1
  if (kind < 9) return SUIT_MAN
  if (kind < 18) return SUIT_PIN
  if (kind < 27) return SUIT_SOU
  if (kind < 34) return SUIT_HONOR
  if (kind < TOTAL_KIND_COUNT) return SUIT_FLOWER
  return -1
}

/** 对齐 tile.go NumOf：万筒索返回 1..9，字牌 / 花牌返回 0。 */
export function numOf(kind: number): number {
  if (kind < 0 || kind >= 27) return 0
  return (kind % 9) + 1
}

export function isSuited(kind: number): boolean {
  return kind >= 0 && kind < 27
}

export function isHonor(kind: number): boolean {
  return kind >= 27 && kind < 34
}

export function isWind(kind: number): boolean {
  return kind >= KIND_EAST && kind <= KIND_NORTH
}

export function isDragon(kind: number): boolean {
  return kind >= KIND_WHITE && kind <= KIND_RED
}

export function isFlower(kind: number): boolean {
  return kind >= KIND_FLOWER_BASE && kind < TOTAL_KIND_COUNT
}

/** 对齐 tile.go NextDoraKind：宝牌指示牌 → 实际宝牌种。 */
export function nextDoraKind(indicator: number): number {
  if (indicator >= 0 && indicator < 27) {
    const base = Math.floor(indicator / 9) * 9
    return base + ((indicator % 9) + 1) % 9
  }
  if (indicator >= KIND_EAST && indicator <= KIND_NORTH) {
    return KIND_EAST + ((indicator - KIND_EAST + 1) % 4)
  }
  if (indicator >= KIND_WHITE && indicator <= KIND_RED) {
    return KIND_WHITE + ((indicator - KIND_WHITE + 1) % 3)
  }
  return indicator
}

const CN_DIGITS = ["一", "二", "三", "四", "五", "六", "七", "八", "九"]
const CN_SUITS = ["万", "筒", "索"]
const CN_HONORS = ["东", "南", "西", "北", "白", "发", "中"]
const CN_FLOWERS = ["春", "夏", "秋", "冬", "梅", "兰", "菊", "竹"]

/** 对齐 tile.go TileName：牌面中文名。 */
export function tileName(kind: number, red = false): string {
  if (kind >= 0 && kind < 27) {
    return `${red ? "赤" : ""}${CN_DIGITS[kind % 9] ?? ""}${CN_SUITS[Math.floor(kind / 9)] ?? ""}`
  }
  if (kind >= 27 && kind < 34) return CN_HONORS[kind - 27] ?? ""
  if (kind >= KIND_FLOWER_BASE && kind < TOTAL_KIND_COUNT) return CN_FLOWERS[kind - KIND_FLOWER_BASE] ?? ""
  return `牌${kind}`
}

/** 花色中文名（万 / 筒 / 索 / 字 / 花）。 */
export function suitName(suit: number): string {
  if (suit === SUIT_MAN) return "万"
  if (suit === SUIT_PIN) return "筒"
  if (suit === SUIT_SOU) return "索"
  if (suit === SUIT_HONOR) return "字牌"
  if (suit === SUIT_FLOWER) return "花牌"
  return ""
}

// ---- 规则 ----

export type MahjongVariant = "riichi" | "sichuan" | "mcr"
export type MahjongMatchLength = "single" | "east" | "south"
export type MahjongPhase = "swap_three" | "choose_void" | "playing" | "claim" | "hand_result" | "finished"

export interface MahjongRulesView {
  schemaVersion: number
  variant: MahjongVariant | string
  matchLength: MahjongMatchLength | string
  redDora: boolean
  kuitan: boolean
  multiRon: boolean
  startScore: number
  swapThree: boolean
  maxFan: number
  selfDrawBonus: string
  flowersEnabled: boolean
  minFan: number
}

/** POST /api/rooms 的麻将私有配置，对齐 RuleConfig；单一来源见 net/types。 */
export type { MahjongConfig } from "../../net/types"

// ---- 结算 ----

export interface MahjongFanItem {
  name: string
  fan: number
}

export interface MahjongWinScore {
  items: MahjongFanItem[]
  totalFan: number
  baseFan?: number
  fu?: number
  dora?: number
  redDora?: number
  uraDora?: number
  yakuman?: number
  basePoint?: number
  label?: string
}

export interface MahjongWinRecord {
  seat: string
  fromSeat?: string
  tsumo: boolean
  robbingKan?: boolean
  winTile: MahjongTile
  hand: MahjongTile[]
  melds: MahjongMeld[]
  flowers?: MahjongTile[]
  score: MahjongWinScore
  points: number
}

export interface MahjongTransfer {
  from: string
  to: string
  amount: number
  cause: string
}

export interface MahjongHandResult {
  handNumber: number
  roundWind: number
  dealerIdx: number
  honba: number
  reason: string
  wins?: MahjongWinRecord[]
  tenpaiSeats?: string[]
  flowerPigSeats?: string[]
  uraIndicators?: MahjongTile[]
  transfers?: MahjongTransfer[]
  scoreDeltas: Record<string, number>
  scoresAfter: Record<string, number>
  revealedHands?: Record<string, MahjongTile[]>
  renchan?: boolean
}

/** 一次报听预览：打出某张牌后能听的牌与余量。 */
export interface MahjongWaitPreview {
  kind: number
  remain: number
  /** true 表示满足规则起和门槛（有役 / 达番 / 非振听）。 */
  valid: boolean
}

// ---- 视图 ----

export interface MahjongView {
  phase: MahjongPhase
  rules: MahjongRulesView
  handNumber: number
  roundWind: number
  dealerSeat: string
  honba: number
  pot: number
  seats: string[]
  activePlayers: string[]
  turnSeat: string
  wallRemaining: number
  doraIndicators?: MahjongTile[]
  scores: Record<string, number>
  hand: MahjongTile[]
  /** 观战 all 视角 / 终局时后端附带的其他席位明牌。 */
  hands?: Record<string, MahjongTile[]>
  handCounts: Record<string, number>
  lastDrawnId: number
  melds: Record<string, MahjongMeld[]>
  discards: Record<string, MahjongDiscard[]>
  flowers?: Record<string, MahjongTile[]>
  riichi?: Record<string, boolean>
  voidSuits?: Record<string, number>
  wonSeats?: Record<string, boolean>
  handWins?: MahjongWinRecord[]
  swapSubmitted?: Record<string, boolean>
  voidSubmitted?: Record<string, boolean>
  claimTile?: MahjongTile
  claimFromSeat?: string
  claimRobKan?: boolean
  /** 键为手牌 id；仅轮到自己出牌时后端下发。 */
  tenpaiHints?: Record<string, MahjongWaitPreview[]>
  lastResult?: MahjongHandResult
  winners?: string[]
}

/** game.state.payload.legalActions：麻将为动作提示对象。 */
export interface MahjongActionHints {
  phase?: MahjongPhase
  windowId?: number
  canDiscardIds?: number[]
  riichiDiscardIds?: number[]
  ankanGroups?: number[][]
  kakanIds?: number[]
  canTsumo?: boolean
  canKyushu?: boolean
  canPass?: boolean
  canRon?: boolean
  canPon?: boolean
  ponTiles?: number[][]
  canMinggang?: boolean
  minggangTiles?: number[]
  chiOptions?: number[][]
  swapSuits?: number[]
  voidSuits?: number[]
  canNextHand?: boolean
}

/** game.action payload，对齐 engine.Action。 */
export type MahjongAction =
  | { type: "discard"; tile: number }
  | { type: "riichi"; tile: number }
  | { type: "tsumo" }
  | { type: "kyushu" }
  | { type: "angang"; tiles: number[] }
  | { type: "kagang"; tile: number }
  | { type: "swap_three"; tiles: number[] }
  | { type: "choose_void"; suit: number }
  | { type: "pass" }
  | { type: "ron" }
  | { type: "pon"; tiles?: number[] }
  | { type: "minggang"; tiles?: number[] }
  | { type: "chi"; tiles: number[] }
  | { type: "next_hand" }

/** 席位元数据（房间页传入；回放页缺省时按人类在线处理）。 */
export interface MahjongTableSeatMeta {
  seatId: string
  nickname: string
  type?: "human" | "bot"
  online?: boolean
  botLevel?: number
}

/** 麻将观战视角（后端仅支持 hidden / all；其余值按隐藏处理）。 */
export type MahjongSpectatorView = "hidden" | "all" | "team0" | "team1" | "landlord" | "peasants"

// ---- 中文文案 ----

export const VARIANT_LABELS: Record<string, string> = {
  riichi: "日本立直",
  sichuan: "四川血战到底",
  mcr: "国标麻将",
}

export const LENGTH_LABELS: Record<string, string> = {
  single: "单局",
  east: "东风战",
  south: "半庄战",
}

export const PHASE_LABELS: Record<MahjongPhase, string> = {
  swap_three: "换三张",
  choose_void: "定缺",
  playing: "出牌",
  claim: "鸣牌",
  hand_result: "局末结算",
  finished: "已结束",
}

export const WIND_LABELS = ["东", "南", "西", "北"] as const

export const MELD_LABELS: Record<string, string> = {
  chi: "吃",
  pon: "碰",
  minggang: "明杠",
  angang: "暗杠",
  kagang: "加杠",
}

const REASON_LABELS: Record<string, string> = {
  tsumo: "自摸",
  ron: "荣和",
  blood_battle_end: "血战结束",
  exhaustive_draw: "流局",
  kyushu: "九种九牌",
  four_kans: "四杠散了",
  riichi: "立直",
  win: "和牌",
}

export function reasonLabel(reason: string | undefined): string {
  if (!reason) return ""
  return REASON_LABELS[reason] ?? reason
}

const SELF_DRAW_LABELS: Record<string, string> = {
  add_base: "自摸加底",
  add_fan: "自摸加番",
}

export function selfDrawLabel(mode: string | undefined): string {
  if (!mode) return ""
  return SELF_DRAW_LABELS[mode] ?? mode
}

export function variantLabel(variant: string | undefined): string {
  if (!variant) return ""
  return VARIANT_LABELS[variant] ?? variant
}

export function lengthLabel(length: string | undefined): string {
  if (!length) return ""
  return LENGTH_LABELS[length] ?? length
}

export function phaseLabel(phase: MahjongPhase | undefined): string {
  if (!phase) return ""
  return PHASE_LABELS[phase] ?? phase
}

/** 「东一局」等风圈局名：roundWind 0=东 1=南；handNumber 为总手数。 */
export function roundLabel(roundWind: number, handNumber: number): string {
  const wind = WIND_LABELS[Math.max(0, Math.min(3, roundWind))] ?? "东"
  const seatHand = ((handNumber - 1) % 4) + 1
  const num = ["一", "二", "三", "四"][seatHand - 1] ?? String(seatHand)
  return `${wind}${num}局`
}

export const MELD_TYPE_LABELS = MELD_LABELS

export function meldLabel(type: string | undefined): string {
  if (!type) return ""
  return MELD_LABELS[type] ?? type
}

/** 分红 / 黑两种和牌结果的强调色。 */
export function scoreColor(delta: number): string {
  if (delta > 0) return "text-emerald-700"
  if (delta < 0) return "text-rose-700"
  return "text-gray-500"
}
