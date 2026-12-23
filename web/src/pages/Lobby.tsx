import { RoomDates, MatchDates } from "../components/GameDates"
import { useEffect, useState, type ReactNode } from "react"
import { createRoom, deleteRoom, ensureGuest, listMatches, listRooms } from "../net/api"
import { ApiError } from "../net/api"
import type { DoudizhuConfig, GameId, GuandanConfig, HoldemConfig, MahjongConfig, MatchSummary, RoomSummary, TimeControl } from "../net/types"
import { useSession } from "../store/session"
import { isGameVisible, useHiddenGames } from "../store/hiddenGames"
import { Button } from "../components/Button"
import { PrefsToolbar } from "../components/PrefsToolbar"
import { poeticRoomName, poeticRoomSubtitle, randomPoeticNickname } from "../utils/poeticNames"

export const GAME_LABELS: Record<GameId, string> = {
  chess: "国际象棋",
  gomoku: "五子棋",
  reversi: "黑白棋",
  jungle: "斗兽棋",
  xiangqi: "中国象棋",
  guandan: "掼蛋",
  doudizhu: "斗地主",
  texas_holdem: "德州扑克",
  mahjong: "麻将",
}

const GAME_BADGES: Record<GameId, { short: string; className: string }> = {
  reversi: { short: "黑白棋", className: "bg-emerald-100 text-emerald-800" },
  jungle: { short: "斗兽棋", className: "bg-rose-100 text-rose-800" },
  gomoku: { short: "五子棋", className: "bg-stone-100 text-stone-800" },
  chess: { short: "国象", className: "bg-amber-100 text-amber-900" },
  xiangqi: { short: "象棋", className: "bg-red-100 text-red-800" },
  guandan: { short: "掼蛋", className: "bg-emerald-100 text-emerald-800" },
  doudizhu: { short: "斗地主", className: "bg-orange-100 text-orange-800 ring-1 ring-inset ring-orange-300/70" },
  texas_holdem: { short: "德扑", className: "bg-indigo-100 text-indigo-800 ring-1 ring-inset ring-indigo-300/70" },
  mahjong: { short: "麻将", className: "bg-teal-100 text-teal-800 ring-1 ring-inset ring-teal-300/70" },
}

const MATCH_STATUS_LABELS: Record<MatchSummary["status"], string> = {
  playing: "进行中",
  finished: "已结束",
  aborted: "已中止",
}

/** 终局原因中文；stalemate 在象棋为"困毙"，国象为"逼和"，由 gameOverReason 处理。 */
const REASON_LABELS: Record<string, string> = {
  disc_count: "终局数子",
  den_taken: "攻占兽穴",
  no_moves: "对方无棋可走",
  quiet_draw: "连续 100 手未吃子，和棋",
  five_in_row: "五子连珠",
  board_full: "满盘和棋",
  checkmate: "将死",
  resign: "投降",
  timeout: "超时",
  stalemate: "逼和",
  threefold_repetition: "三次重复和棋",
  fivefold_repetition: "五次重复和棋",
  sixty_move_rule: "六十回合和棋",
  seventy_five_move_rule: "七十五回合和棋",
  insufficient_material: "子力不足和棋",
  guandan_win: "掼蛋完赛",
  landlord_win: "地主获胜",
  peasants_win: "农民获胜",
  holdem_win: "德扑夺冠",
  mahjong_riichi: "立直麻将完赛",
  mahjong_sichuan: "四川麻将完赛",
  mahjong_mcr: "国标麻将完赛",
  aborted: "中止",
}

export function gameOverReason(reason: string | undefined, gameId?: string): string {
  if (!reason) return ""
  if (reason === "stalemate" && gameId === "xiangqi") return "困毙"
  return REASON_LABELS[reason] ?? reason
}

const STATUS_LABELS: Record<RoomSummary["status"], string> = {
  waiting: "等待中",
  playing: "对局中",
  finished: "已结束",
  aborted: "已中止",
}

const PRESETS: { label: string; hint: string; value: TimeControl | null }[] = [
  { label: "不限时", hint: "休闲对局", value: null },
  { label: "3+2 快棋", hint: "3 分钟 · 每步加 2 秒", value: { initialMs: 180_000, incrementMs: 2_000 } },
  { label: "10+5 常规", hint: "10 分钟 · 每步加 5 秒", value: { initialMs: 600_000, incrementMs: 5_000 } },
  { label: "30+0 慢棋", hint: "30 分钟 · 无加秒", value: { initialMs: 1_800_000, incrementMs: 0 } },
]

function sameTimeControl(a: TimeControl | null, b: TimeControl | null): boolean {
  if (a === null || b === null) return a === b
  return a.initialMs === b.initialMs && a.incrementMs === b.incrementMs
}

/** 对局 ID → 亭名所用的基础房间号：`R-xxxx-M1` 与 `R-xxxx-M2` 归入同一座亭。 */
function pavilionKey(matchId: string): string {
  const parts = matchId.split("-")
  return parts.length > 2 ? parts.slice(0, 2).join("-") : matchId
}

export function navigate(path: string): void {
  window.history.pushState(null, "", path)
  window.dispatchEvent(new PopStateEvent("popstate"))
}

/* ---------- 掼蛋规则配置 ---------- */

type GuandanPreset = "standard" | "jiangsu" | "anhui" | "custom"
type ShuffleMode = "standard" | "riffle" | "no_shuffle"
type PassAMode = "standard" | "three_fail_reset" | "any_head"
type ReturnMaxRank = 10 | 14

/** 发送给 POST /api/rooms 的掼蛋规则：共享契约字段加上预设名。 */
type GuandanSetup = Required<GuandanConfig> & {
  preset: GuandanPreset
  shuffleMode: ShuffleMode
  returnMaxRank: ReturnMaxRank
  passAMode: PassAMode
  firstLeadMode: "random" | "seat0"
}

const RANK_LABEL: Record<number, string> = { 11: "J", 12: "Q", 13: "K", 14: "A" }
const rankName = (r: number) => RANK_LABEL[r] ?? String(r)
const START_LEVELS = [2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14]
const MUST_PLAY_OPTIONS = [2, 5, 10, 14]

const PRESET_DEFS: Record<Exclude<GuandanPreset, "custom">, { label: string; tagline: string; detail: string; setup: Omit<GuandanSetup, "preset"> }> = {
  standard: {
    label: "国标竞技",
    tagline: "正式比赛规则",
    detail: "升级赛 2→A · 标准随机 · 标准进贡（还贡 ≤10）· 队友非末游过 A",
    setup: {
      roundsMode: "upgrade",
      startLevel: 2,
      shuffleMode: "standard",
      tributeEnabled: true,
      returnMaxRank: 10,
      wildcardEnabled: true,
      passAMode: "standard",
      mustPlayLevels: [],
      firstLeadMode: "random",
    },
  },
  jiangsu: {
    label: "江苏传统",
    tagline: "线下牌桌口味",
    detail: "升级赛 2→A · 模拟实牌轻洗 · 必打 2/5/10/A · 3 次过 A 不过打回 2",
    setup: {
      roundsMode: "upgrade",
      startLevel: 2,
      shuffleMode: "riffle",
      tributeEnabled: true,
      returnMaxRank: 10,
      wildcardEnabled: true,
      passAMode: "three_fail_reset",
      mustPlayLevels: [2, 5, 10, 14],
      firstLeadMode: "random",
    },
  },
  anhui: {
    label: "安徽休闲",
    tagline: "轻松炸弹场",
    detail: "升级赛 2→A · 不洗牌炸弹场 · 免进贡 · 头游即过 A",
    setup: {
      roundsMode: "upgrade",
      startLevel: 2,
      shuffleMode: "no_shuffle",
      tributeEnabled: false,
      returnMaxRank: 10,
      wildcardEnabled: true,
      passAMode: "any_head",
      mustPlayLevels: [],
      firstLeadMode: "random",
    },
  },
}

const SHUFFLE_DEFS: { id: ShuffleMode; label: string; hint: string; emoji?: string }[] = [
  { id: "standard", label: "标准随机", hint: "完全均匀洗牌" },
  { id: "riffle", label: "模拟实牌轻洗", hint: "贴近线下手洗的牌型分布" },
  { id: "no_shuffle", label: "不洗牌 · 炸弹场", hint: "牌型成团，高概率出炸弹与同花顺", emoji: "🔥" },
]

const PASS_A_DEFS: { id: PassAMode; label: string }[] = [
  { id: "standard", label: "国标（队友非末游）" },
  { id: "three_fail_reset", label: "江苏（3 次不过打回 2）" },
  { id: "any_head", label: "休闲（头游即过 A）" },
]

const fromPreset = (preset: Exclude<GuandanPreset, "custom">): GuandanSetup => ({ preset, ...PRESET_DEFS[preset].setup })

/** 当前设置若与某预设完全一致，则视为该预设；否则为 custom。 */
function detectPreset(s: GuandanSetup): GuandanPreset {
  if (s.preset !== "custom") {
    const ref = PRESET_DEFS[s.preset].setup
    if (sameSetup({ ...s, preset: "custom" }, { preset: "custom", ...ref })) return s.preset
  }
  for (const p of ["standard", "jiangsu", "anhui"] as const) {
    if (sameSetup({ ...s, preset: "custom" }, { preset: "custom", ...PRESET_DEFS[p].setup })) return p
  }
  return "custom"
}

function sameSetup(a: GuandanSetup, b: GuandanSetup): boolean {
  return (
    a.roundsMode === b.roundsMode &&
    a.startLevel === b.startLevel &&
    a.shuffleMode === b.shuffleMode &&
    a.tributeEnabled === b.tributeEnabled &&
    a.returnMaxRank === b.returnMaxRank &&
    a.wildcardEnabled === b.wildcardEnabled &&
    a.passAMode === b.passAMode &&
    a.firstLeadMode === b.firstLeadMode &&
    a.mustPlayLevels.length === b.mustPlayLevels.length &&
    a.mustPlayLevels.every((v, i) => v === b.mustPlayLevels[i])
  )
}

/** 修改任一高级项后自动切到 custom（除非恰好回到某预设）。 */
function patchSetup(prev: GuandanSetup, patch: Partial<GuandanSetup>): GuandanSetup {
  const next: GuandanSetup = { ...prev, ...patch, preset: "custom" }
  return { ...next, preset: detectPreset(next) }
}

/* ---------- 斗地主 / 德州扑克 创建配置 ---------- */

type DoudizhuSetup = Required<DoudizhuConfig>

/** 斗地主只开放随机首家叫分。 */
const defaultDoudizhu = (): DoudizhuSetup => ({ shuffleMode: "standard", firstBidMode: "random" })

const DOUDIZHU_SHUFFLE_DEFS: { id: DoudizhuSetup["shuffleMode"]; label: string; hint: string; emoji?: string }[] = [
  { id: "standard", label: "标准随机", hint: "完全均匀洗牌" },
  { id: "no_shuffle", label: "不洗牌 · 炸弹场", hint: "牌型成团，高概率摸到炸弹与王炸", emoji: "🔥" },
]

/** 发送给 POST /api/rooms 的德州扑克规则。 */
type HoldemSetup = Required<HoldemConfig>

const STACK_DEFS: { stack: number; label: string }[] = [
  { stack: 500, label: "500（快速）" },
  { stack: 1000, label: "1,000（标准）" },
  { stack: 2000, label: "2,000（深筹）" },
]

const BLIND_DEFS: { id: string; smallBlind: number; bigBlind: number }[] = [
  { id: "10/20", smallBlind: 10, bigBlind: 20 },
  { id: "25/50", smallBlind: 25, bigBlind: 50 },
  { id: "50/100", smallBlind: 50, bigBlind: 100 },
]

const defaultHoldem = (): HoldemSetup => ({ startingStack: 1000, smallBlind: 10, bigBlind: 20, blindEscalation: false })

/* ---------- 麻将 创建配置 ---------- */

type MahjongVariant = "riichi" | "sichuan" | "mcr"
type MahjongLength = "single" | "east" | "south"

/** 发送给 POST /api/rooms 的麻将规则：共享契约字段全部展开。 */
type MahjongSetup = Required<MahjongConfig>

const MAHJONG_PRESETS: Record<MahjongVariant, { label: string; tagline: string; detail: string; setup: Omit<MahjongSetup, "variant" | "matchLength"> }> = {
  riichi: {
    label: "日本立直麻将",
    tagline: "立直 · 番符 · 宝牌",
    detail: "25,000 起 · 赤宝牌 / 食断 / 多响 · 立直供托与里宝牌",
    setup: { redDora: true, kuitan: true, multiRon: true, startScore: 0, swapThree: true, maxFan: 4, selfDrawBonus: "add_base", flowersEnabled: true, minFan: 8 },
  },
  sichuan: {
    label: "四川血战到底",
    tagline: "血战 · 定缺 · 查花猪",
    detail: "换三张 / 定缺 · 封顶 4 番 · 自摸加底 · 无花牌无赤牌",
    setup: { redDora: false, kuitan: true, multiRon: true, startScore: 0, swapThree: true, maxFan: 4, selfDrawBonus: "add_base", flowersEnabled: false, minFan: 8 },
  },
  mcr: {
    label: "国标麻将",
    tagline: "81 番种 · 起和 8 番",
    detail: "含花牌 · 起和 8 番 · 推不倒与国标配牌",
    setup: { redDora: false, kuitan: true, multiRon: true, startScore: 0, swapThree: true, maxFan: 4, selfDrawBonus: "add_base", flowersEnabled: true, minFan: 8 },
  },
}

const defaultMahjong = (variant: MahjongVariant = "riichi"): MahjongSetup => ({ variant, matchLength: "east", ...MAHJONG_PRESETS[variant].setup })

const MAHJONG_LENGTHS: { id: MahjongLength; label: string; hint: string }[] = [
  { id: "single", label: "单局", hint: "只打一手，立刻结算" },
  { id: "east", label: "东风战", hint: "东一 ~ 东四局" },
  { id: "south", label: "半庄战", hint: "东场 + 南场共八局" },
]

const MAHJONG_MAX_FAN = [3, 4, 5, 6] as const
const MAHJONG_MIN_FAN = [4, 8] as const

function patchMahjong(prev: MahjongSetup, patch: Partial<MahjongSetup>): MahjongSetup {
  return { ...prev, ...patch }
}

/* ---------- 视觉组件 ---------- */

/** 随机昵称按钮的小笔触图标。 */
function BrushIcon({ className = "h-3.5 w-3.5" }: { className?: string }) {
  return (
    <svg viewBox="0 0 16 16" className={className} aria-hidden="true" fill="none" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round">
      <path d="M2.5 13.5c.6-2 1.6-3.1 2.6-3.6" />
      <path d="M4 10.5c-.9-1.3-.4-2.6.7-3.2 1-.5 2 .1 2.6 1.1" />
      <path d="M6.7 8.6 12.4 2.9c.6-.6 1.5-.6 2.1 0 .6.6.6 1.5 0 2.1L8.7 10.6" />
    </svg>
  )
}

function HubMark() {
  return (
    <svg viewBox="0 0 48 48" className="h-10 w-10" aria-hidden="true" fill="none" strokeWidth="3">
      <path stroke="var(--brand, #fde68a)" d="M4 27V13L24 2l20 11v22L24 46 4 35v-3M4 13l20 11 20-11M24 24v22" />
      <path stroke="var(--brand-alt, #f59e0b)" d="M14 19V8m20 11V8M12 29l5 3m14 0 5-3" />
    </svg>
  )
}

/** 国际象棋：王与后剪影。 */
function ChessEmblem() {
  return (
    <svg viewBox="0 0 80 48" className="h-12 w-20" aria-hidden="true">
      <defs>
        <linearGradient id="emb-ivory" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" stopColor="#fffbeb" />
          <stop offset="1" stopColor="#d6d3d1" />
        </linearGradient>
      </defs>
      <ellipse cx="30" cy="44" rx="18" ry="3" fill="#000" opacity="0.25" />
      <ellipse cx="58" cy="44" rx="14" ry="2.5" fill="#000" opacity="0.25" />
      {/* 王 */}
      <path d="M22 42h16l-2-6h-12Z M24 34h12l-2-10h-8Z M26 22h8l-1.5-8h-5Z" fill="url(#emb-ivory)" stroke="#78350f" strokeWidth="0.8" />
      <path d="M30 6v8M26 9h8" stroke="#fbbf24" strokeWidth="2.2" strokeLinecap="round" />
      {/* 后 */}
      <path d="M50 42h16l-2-6h-12Z M52 34h12l-3-12h-6Z M55 20h6l-2-10-1 3-1-3Z" fill="url(#emb-ivory)" stroke="#78350f" strokeWidth="0.8" />
      <circle cx="58" cy="9" r="1.8" fill="#fbbf24" />
    </svg>
  )
}

/** 中国象棋：红底描金印章「帥」。 */
function XiangqiEmblem() {
  return (
    <svg viewBox="0 0 80 48" className="h-12 w-20" aria-hidden="true">
      <defs>
        <radialGradient id="emb-seal" cx="50%" cy="40%" r="65%">
          <stop offset="0" stopColor="#fca5a5" />
          <stop offset="1" stopColor="#991b1b" />
        </radialGradient>
      </defs>
      <ellipse cx="40" cy="44" rx="22" ry="3" fill="#000" opacity="0.25" />
      <circle cx="40" cy="23" r="20" fill="url(#emb-seal)" stroke="#fbbf24" strokeWidth="2" />
      <circle cx="40" cy="23" r="16.5" fill="none" stroke="#fef3c7" strokeWidth="0.8" opacity="0.8" />
      <text
        x="40"
        y="24"
        textAnchor="middle"
        dominantBaseline="central"
        fontSize="22"
        fontWeight="700"
        fill="#fef3c7"
        style={{ fontFamily: '"Noto Serif SC", "Songti SC", "STKaiti", "KaiTi", serif' }}
      >
        帥
      </text>
    </svg>
  )
}

/** 掼蛋：扇形 A 与红桃级牌「配」。 */
function GuandanEmblem() {
  return (
    <svg viewBox="0 0 80 48" className="h-12 w-20" aria-hidden="true">
      <ellipse cx="40" cy="44" rx="22" ry="3" fill="#000" opacity="0.25" />
      <g transform="rotate(-14 30 34)">
        <rect x="20" y="12" width="20" height="28" rx="3" fill="#fff" stroke="#a16207" strokeWidth="1" />
        <text x="30" y="22" textAnchor="middle" fontSize="10" fontWeight="700" fill="#111827">
          A
        </text>
        <text x="30" y="36" textAnchor="middle" fontSize="14" fill="#111827">
          ♠
        </text>
      </g>
      <g transform="rotate(12 52 34)">
        <rect x="42" y="12" width="20" height="28" rx="3" fill="#fff" stroke="#a16207" strokeWidth="1" />
        <text x="52" y="22" textAnchor="middle" fontSize="10" fontWeight="700" fill="#dc2626">
          10
        </text>
        <text x="52" y="36" textAnchor="middle" fontSize="14" fill="#dc2626">
          ♥
        </text>
        <circle cx="59" cy="15" r="5.5" fill="#fbbf24" stroke="#92400e" strokeWidth="0.8" />
        <text x="59" y="15.6" textAnchor="middle" dominantBaseline="central" fontSize="7" fontWeight="700" fill="#78350f">
          配
        </text>
      </g>
    </svg>
  )
}

/** 斗地主：鎏金皇冠下扇开的大王、小王与 2。 */
function DoudizhuEmblem() {
  return (
    <svg viewBox="0 0 80 48" className="h-12 w-20" aria-hidden="true">
      <defs>
        <linearGradient id="emb-crown" x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" stopColor="#fef3c7" />
          <stop offset="1" stopColor="#d97706" />
        </linearGradient>
      </defs>
      <ellipse cx="40" cy="44" rx="23" ry="3" fill="#000" opacity="0.25" />
      <g transform="rotate(-18 24 36)">
        <rect x="14" y="18" width="17" height="24" rx="2.5" fill="#fffbeb" stroke="#b45309" strokeWidth="0.9" />
        <text x="22.5" y="25" textAnchor="middle" fontSize="5.5" fontWeight="700" fill="#b91c1c">
          小王
        </text>
        <text x="22.5" y="38" textAnchor="middle" fontSize="12" fill="#b91c1c">
          ♛
        </text>
      </g>
      <g transform="rotate(0 40 36)">
        <rect x="31.5" y="15" width="17" height="27" rx="2.5" fill="#fffbeb" stroke="#b45309" strokeWidth="0.9" />
        <text x="40" y="22" textAnchor="middle" fontSize="5.5" fontWeight="700" fill="#b91c1c">
          大王
        </text>
        <text x="40" y="36" textAnchor="middle" fontSize="13" fill="#b91c1c">
          ♚
        </text>
      </g>
      <g transform="rotate(18 56 36)">
        <rect x="49" y="18" width="17" height="24" rx="2.5" fill="#fff" stroke="#b45309" strokeWidth="0.9" />
        <text x="57.5" y="30.5" textAnchor="middle" fontSize="13" fontWeight="700" fill="#111827">
          2
        </text>
        <text x="57.5" y="40" textAnchor="middle" fontSize="9" fill="#dc2626">
          ♦
        </text>
      </g>
      <g>
        <path d="M31 14 32.6 5.5 37 9.5 40 3.5 43 9.5 47.4 5.5 49 14Z" fill="url(#emb-crown)" stroke="#78350f" strokeWidth="0.7" strokeLinejoin="round" />
        <rect x="31.4" y="14.4" width="17.2" height="2.4" rx="0.9" fill="url(#emb-crown)" stroke="#78350f" strokeWidth="0.6" />
        <circle cx="32.6" cy="5" r="1.2" fill="#fef3c7" />
        <circle cx="40" cy="3" r="1.2" fill="#fef3c7" />
        <circle cx="47.4" cy="5" r="1.2" fill="#fef3c7" />
      </g>
    </svg>
  )
}

/** 德州扑克：鎏金筹码与扇开的黑桃 A、K 底牌。 */
function HoldemEmblem() {
  return (
    <svg viewBox="0 0 80 48" className="h-12 w-20" aria-hidden="true">
      <defs>
        <linearGradient id="emb-chip-gold" x1="0" y1="0" x2="1" y2="1">
          <stop offset="0" stopColor="#fde68a" />
          <stop offset="1" stopColor="#b45309" />
        </linearGradient>
        <radialGradient id="emb-chip-ivory" cx="40%" cy="35%" r="70%">
          <stop offset="0" stopColor="#ffffff" />
          <stop offset="1" stopColor="#e7e5e4" />
        </radialGradient>
      </defs>
      <ellipse cx="41" cy="44" rx="24" ry="3" fill="#000" opacity="0.25" />
      <g transform="rotate(-12 26 36)">
        <rect x="17" y="12" width="18" height="26" rx="2.5" fill="#fff" stroke="#1e3a8a" strokeWidth="0.9" />
        <text x="21.5" y="21.5" textAnchor="middle" fontSize="9" fontWeight="700" fill="#0f172a">
          A
        </text>
        <text x="21.5" y="27" textAnchor="middle" fontSize="7" fill="#0f172a">
          ♠
        </text>
        <text x="30.5" y="35.5" textAnchor="middle" fontSize="14" fill="#0f172a">
          ♠
        </text>
      </g>
      <g transform="rotate(10 48 36)">
        <rect x="39" y="12" width="18" height="26" rx="2.5" fill="#fff" stroke="#1e3a8a" strokeWidth="0.9" />
        <text x="43.5" y="21.5" textAnchor="middle" fontSize="9" fontWeight="700" fill="#0f172a">
          K
        </text>
        <text x="43.5" y="27" textAnchor="middle" fontSize="7" fill="#0f172a">
          ♠
        </text>
        <text x="52.5" y="35.5" textAnchor="middle" fontSize="14" fill="#0f172a">
          ♠
        </text>
      </g>
      <g transform="translate(62 29)">
        <ellipse cx="0" cy="10" rx="12" ry="3.4" fill="#78350f" />
        <rect x="-12" y="0" width="24" height="10" rx="1.6" fill="url(#emb-chip-gold)" stroke="#78350f" strokeWidth="0.7" />
        <ellipse cx="0" cy="0" rx="12" ry="4.6" fill="#fffbeb" stroke="#78350f" strokeWidth="0.7" />
        <path
          d="M-12 0a12 4.6 0 0 0 24 0v10a12 3.4 0 0 1-24 0Z"
          fill="url(#emb-chip-gold)"
          stroke="#78350f"
          strokeWidth="0.7"
        />
        {[-9, -4.5, 0, 4.5, 9].map((x) => (
          <rect key={x} x={x - 1.1} y={3.2} width="2.2" height="4.6" rx="0.6" fill="#fffbeb" opacity="0.9" />
        ))}
        <ellipse cx="0" cy="0" rx="12" ry="4.6" fill="url(#emb-chip-ivory)" stroke="#78350f" strokeWidth="0.8" />
        <ellipse cx="0" cy="0" rx="8.4" ry="3.1" fill="none" stroke="#b45309" strokeWidth="0.8" strokeDasharray="2.2 1.6" />
        <text x="0" y="0" textAnchor="middle" dominantBaseline="central" fontSize="5.4" fontWeight="700" fill="#78350f">
          500
        </text>
      </g>
    </svg>
  )
}

/** 麻将：玉白「中」「發」双牌徽章。 */
function MahjongEmblem() {
  const serif = '"Noto Serif SC", "Songti SC", "STKaiti", "KaiTi", serif'
  return (
    <svg viewBox="0 0 80 48" className="h-12 w-20" aria-hidden="true">
      <defs>
        <linearGradient id="emb-mj-ivory" x1="0" y1="0" x2="0.35" y2="1">
          <stop offset="0" stopColor="#ffffff" />
          <stop offset="1" stopColor="#efe8d2" />
        </linearGradient>
      </defs>
      <ellipse cx="40" cy="44" rx="24" ry="3" fill="#000" opacity="0.25" />
      <g transform="rotate(-9 30 30)">
        <rect x="17" y="8" width="25" height="35" rx="4" fill="url(#emb-mj-ivory)" stroke="#c9bfa3" strokeWidth="1" />
        <rect x="20.5" y="11.5" width="18" height="28" rx="2" fill="none" stroke="#1d4ed8" strokeWidth="0.8" opacity="0.45" />
        <text x="29.5" y="34" textAnchor="middle" fontSize="23" fontWeight="700" fill="#c81e1e" fontFamily={serif}>
          中
        </text>
      </g>
      <g transform="rotate(9 51 30)">
        <rect x="38.5" y="8" width="25" height="35" rx="4" fill="url(#emb-mj-ivory)" stroke="#c9bfa3" strokeWidth="1" />
        <text x="51" y="34" textAnchor="middle" fontSize="21" fontWeight="700" fill="#15803d" fontFamily={serif}>
          發
        </text>
        <circle cx="59.5" cy="13" r="2.6" fill="#fbbf24" stroke="#92400e" strokeWidth="0.6" />
      </g>
      <g fill="#0f766e" opacity="0.85">
        <circle cx="30" cy="7" r="1.6" />
        <circle cx="51" cy="7" r="1.6" />
      </g>
    </svg>
  )
}

function ReversiEmblem() {
  return (
    <svg viewBox="0 0 80 48" className="h-12 w-20" aria-hidden="true">
      <g transform="rotate(-12 40 24)" stroke="#51f3cf" strokeWidth="1.4">
        <circle cx="29" cy="13" r="10" fill="#eaffff" /><circle cx="51" cy="13" r="10" fill="#091020" />
        <circle cx="29" cy="35" r="10" fill="#091020" /><circle cx="51" cy="35" r="10" fill="#eaffff" />
      </g>
    </svg>
  )
}

function JungleEmblem() {
  return (
    <svg viewBox="0 0 80 48" className="h-12 w-20" aria-hidden="true">
      <path d="M17 3 31 9 40 6 49 9 63 3 59 23 50 37 40 45 30 37 21 23Z" fill="#220e23" stroke="#ff80ad" strokeWidth="2" />
      <path d="M22 15 35 20 32 25 26 23Z M58 15 45 20 48 25 54 23Z" fill="#71ffed" />
      <path d="M34 29H46L40 36Z M37 10H43L40 22Z" fill="#ff80ad" />
    </svg>
  )
}

function GomokuEmblem() {
  return (
    <svg viewBox="0 0 80 48" className="h-12 w-20" aria-hidden="true">
      <rect x="18" y="2" width="44" height="44" rx="4" fill="#edbf7a" />
      <path d="M24 8h32v32H24z M24 24h32 M40 8v32" stroke="#73431e" fill="none" />
      {[24, 40, 56].map(x => <circle key={x} cx={x} cy={64 - x} r="7" fill="#18181b" />)}
      <circle cx="24" cy="24" r="7" fill="ivory" /><circle cx="40" cy="8" r="7" fill="ivory" />
    </svg>
  )
}

function SudokuEmblem() {
  return (
    <svg viewBox="0 0 80 48" className="h-12 w-20" aria-hidden="true">
      <ellipse cx="40" cy="45" rx="25" ry="3" fill="#000" opacity=".25" />
      <rect x="19" y="3" width="42" height="42" rx="4" fill="#fffbeb" />
      <path fill="#fbbf24" d="M33 17h14v14H33z" />
      <path stroke="#94a3b8" d="M33 3v42M47 3v42M19 17h42M19 31h42" />
      <g textAnchor="middle" fontSize="12" fontWeight="bold" fill="#312e81">
        <text x="26" y="14">5</text><text x="54" y="14">3</text>
        <text x="40" y="28">7</text>
        <text x="26" y="42">2</text><text x="54" y="42">9</text>
      </g>
    </svg>
  )
}

const SUDOKU_CARD = {
  id: "sudoku" as const,
  title: "数独",
  tagline: "9×9 单人解谜 · 入门到大师六档难度",
  emblem: SudokuEmblem,
  banner: "from-indigo-950 via-indigo-800 to-slate-900",
  glow: "ring-indigo-400",
}

const GAME_CARDS: { id: GameId; title: string; tagline: string; emblem: () => ReactNode; banner: string; glow: string }[] = [
  {
    id: "chess",
    title: "国际象棋",
    tagline: "8×8 经典博弈 · Stockfish 强力引擎",
    emblem: ChessEmblem,
    banner: "from-amber-900 via-amber-800 to-stone-900",
    glow: "ring-amber-400",
  },
  {
    id: "xiangqi",
    title: "中国象棋",
    tagline: "楚河汉界 · Pikafish NNUE 引擎",
    emblem: XiangqiEmblem,
    banner: "from-red-900 via-red-800 to-stone-900",
    glow: "ring-amber-400",
  },
  {
    id: "gomoku",
    title: "五子棋",
    tagline: "15×15 自由规则 · 黑先白后，五子连珠",
    emblem: GomokuEmblem,
    banner: "from-stone-900 via-stone-700 to-yellow-950",
    glow: "ring-yellow-600",
  },
  {
    id: "reversi",
    title: "黑白棋",
    tagline: "8×8 翻子对决 · 夹击、抢角、收官",
    emblem: ReversiEmblem,
    banner: "from-teal-950 via-emerald-800 to-slate-900",
    glow: "ring-teal-500",
  },
  {
    id: "jungle",
    title: "斗兽棋",
    tagline: "狮虎跳河 · 巧用陷阱，攻占兽穴",
    emblem: JungleEmblem,
    banner: "from-rose-950 via-rose-900 to-stone-950",
    glow: "ring-rose-400",
  },
  {
    id: "guandan",
    title: "掼蛋",
    tagline: "两副牌组队升级 · 逢人配 & 炸弹场",
    emblem: GuandanEmblem,
    banner: "from-emerald-900 via-emerald-800 to-stone-900",
    glow: "ring-amber-400",
  },
  {
    id: "doudizhu",
    title: "斗地主",
    tagline: "三人叫分对抗 · 炸弹与王炸",
    emblem: DoudizhuEmblem,
    banner: "from-amber-800 via-orange-800 to-red-900",
    glow: "ring-orange-400",
  },
  {
    id: "texas_holdem",
    title: "德州扑克",
    tagline: "2–6人无限注 · 边池与心理博弈",
    emblem: HoldemEmblem,
    banner: "from-slate-900 via-blue-900 to-indigo-950",
    glow: "ring-sky-400",
  },
  {
    id: "mahjong",
    title: "麻将",
    tagline: "立直 / 川麻 / 国标 · 四家牌桌与 AI",
    emblem: MahjongEmblem,
    banner: "from-teal-900 via-emerald-900 to-stone-900",
    glow: "ring-teal-400",
  },
]

function GameBadge({ gameId }: { gameId: GameId }) {
  const b = GAME_BADGES[gameId] ?? { short: gameId, className: "bg-gray-100 text-gray-700" }
  return <span className={`rounded px-1.5 py-0.5 text-xs font-medium ${b.className}`}>{b.short}</span>
}

/** 可选中的药丸按钮。 */
function Pill({ active, onClick, children, title }: { active: boolean; onClick: () => void; children: ReactNode; title?: string }) {
  return (
    <button
      type="button"
      title={title}
      aria-pressed={active}
      onClick={onClick}
      className={`rounded-full border px-3 py-1.5 text-sm font-medium transition-all duration-150 active:scale-[0.98] ${
        active
          ? "border-amber-500 bg-amber-50 text-amber-900 shadow-sm ring-1 ring-amber-400/60"
          : "border-gray-300/90 bg-white/90 text-gray-700 hover:border-amber-400/70 hover:bg-amber-50/50"
      }`}
    >
      {children}
    </button>
  )
}

/* ---------- 页面 ---------- */

export function Lobby() {
  const guest = useSession((s) => s.guest)
  const ready = useSession((s) => s.ready)
  const init = useSession((s) => s.init)
  const setNickname = useSession((s) => s.setNickname)
  const holdemEnabled = useHiddenGames((s) => s.holdemEnabled)
  const [nickname, setNicknameInput] = useState(guest?.nickname ?? "")
  const [rooms, setRooms] = useState<RoomSummary[]>([])
  const [listError, setListError] = useState<string | null>(null)
  const [matches, setMatches] = useState<MatchSummary[]>([])
  const [matchesError, setMatchesError] = useState<string | null>(null)
  const [gameId, setGameId] = useState<GameId>("chess")
  const [guandan, setGuandan] = useState<GuandanSetup>(() => fromPreset("standard"))
  const [advancedOpen, setAdvancedOpen] = useState(false)
  const [doudizhu, setDoudizhu] = useState<DoudizhuSetup>(defaultDoudizhu)
  const [holdem, setHoldem] = useState<HoldemSetup>(defaultHoldem)
  const [mahjong, setMahjong] = useState<MahjongSetup>(() => defaultMahjong("riichi"))
  const [timeControl, setTimeControl] = useState<TimeControl | null>(PRESETS[0]!.value)
  const [creating, setCreating] = useState(false)
  const [createError, setCreateError] = useState<string | null>(null)
  const [confirmCloseId, setConfirmCloseId] = useState<string | null>(null)
  const [closingRoomId, setClosingRoomId] = useState<string | null>(null)

  useEffect(() => {
    if (!confirmCloseId) return
    const timer = window.setTimeout(() => setConfirmCloseId(null), 4000)
    return () => window.clearTimeout(timer)
  }, [confirmCloseId])

  const handleCloseLobbyRoom = async (id: string) => {
    if (!guest || closingRoomId) return
    if (confirmCloseId !== id) {
      setConfirmCloseId(id)
      return
    }
    setConfirmCloseId(null)
    setClosingRoomId(id)
    try {
      await deleteRoom(id, guest.token)
      await Promise.all([refresh(), refreshMatches()])
    } catch (err) {
      setListError(err instanceof Error ? err.message : String(err))
    } finally {
      setClosingRoomId(null)
    }
  }

  useEffect(() => {
    if (!ready) void init()
  }, [ready, init])

  useEffect(() => {
    if (guest) setNicknameInput((prev) => prev || guest.nickname)
  }, [guest])

  const refresh = async () => {
    try {
      setRooms(await listRooms())
      setListError(null)
    } catch (err) {
      setListError(err instanceof Error ? err.message : String(err))
    }
  }

  const refreshMatches = async () => {
    try {
      setMatches(await listMatches())
      setMatchesError(null)
    } catch (err) {
      setMatchesError(err instanceof Error ? err.message : String(err))
    }
  }

  useEffect(() => {
    void refresh()
    void refreshMatches()
    const timer = window.setInterval(() => {
      void refresh()
      void refreshMatches()
    }, 5000)
    return () => window.clearInterval(timer)
  }, [])

  const visibleCards = GAME_CARDS.filter((c) => isGameVisible(c.id, holdemEnabled))
  const effectiveGameId: GameId = isGameVisible(gameId, holdemEnabled) ? gameId : "chess"
  const currentCard = visibleCards.find((c) => c.id === effectiveGameId) ?? visibleCards[0]!
  const visibleRooms = rooms.filter((r) => isGameVisible(r.gameId, holdemEnabled))
  const visibleMatches = matches.filter((m) => isGameVisible(m.gameId, holdemEnabled))

  useEffect(() => {
    if (gameId !== effectiveGameId) {
      setGameId(effectiveGameId)
      setCreateError(null)
    }
  }, [gameId, effectiveGameId])

  const buildRequest = () => {
    if (effectiveGameId === "guandan") return { gameId: effectiveGameId, config: guandan, timeControl: null }
    if (effectiveGameId === "doudizhu") return { gameId: effectiveGameId, config: doudizhu, timeControl: null }
    if (effectiveGameId === "texas_holdem") return { gameId: effectiveGameId, config: holdem, timeControl: null }
    if (effectiveGameId === "mahjong") return { gameId: effectiveGameId, config: mahjong, timeControl: null }
    return { gameId: effectiveGameId, config: undefined, timeControl }
  }

  const handleCreate = async () => {
    if (!guest || creating) return
    setCreating(true)
    setCreateError(null)
    try {
      const room = await createRoom(buildRequest(), guest.token)
      navigate(`/rooms/${room.id}`)
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        // token 失效：重建访客后再试一次
        try {
          const g = await ensureGuest()
          const room = await createRoom(buildRequest(), g.token)
          navigate(`/rooms/${room.id}`)
          return
        } catch (err2) {
          setCreateError(err2 instanceof Error ? err2.message : String(err2))
          return
        }
      }
      setCreateError(err instanceof Error ? err.message : String(err))
    } finally {
      setCreating(false)
    }
  }

  const toggleMustPlay = (level: number) => {
    const has = guandan.mustPlayLevels.includes(level)
    const next = has ? guandan.mustPlayLevels.filter((v) => v !== level) : [...guandan.mustPlayLevels, level].sort((a, b) => a - b)
    setGuandan((prev) => patchSetup(prev, { mustPlayLevels: next }))
  }

  return (
    <div className="hub-lobby mx-auto max-w-5xl px-4 py-6">
      {/* 顶栏 */}
      <header className="relative mb-8 rounded-2xl border border-amber-200/70 bg-gradient-to-r from-stone-900 via-stone-800 to-stone-900 p-4 text-white shadow-lg shadow-stone-900/20">
        {/* 圆角裁切与暖金辉光都在装饰层里，标题栏本体不裁剪，外观浮层才能居中展开。 */}
        <div className="pointer-events-none absolute inset-0 overflow-hidden rounded-2xl" aria-hidden="true">
          <div className="absolute inset-0 bg-[radial-gradient(ellipse_at_top_left,rgba(251,191,36,0.18),transparent_55%)]" />
        </div>
        <div className="relative flex flex-wrap items-center justify-between gap-4">
          <div className="flex items-center gap-3">
            <HubMark />
            <div>
              <h1 className="text-2xl font-bold tracking-wide text-amber-50">Boardgame Hub</h1>
              <p className="text-xs text-amber-200/80">好友联机 / 人机对战 / 单人挑战</p>
            </div>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <input
              value={nickname}
              onChange={(e) => setNicknameInput(e.target.value)}
              maxLength={24}
              placeholder="昵称"
              aria-label="昵称"
              className="w-36 rounded-md border border-white/20 bg-white/10 px-3 py-1.5 text-sm text-white placeholder:text-white/50 focus:border-amber-400 focus:outline-none"
            />
            <Button
              size="sm"
              variant="onDark"
              disabled={!nickname.trim() || nickname.trim() === guest?.nickname}
              onClick={() => void setNickname(nickname)}
            >
              保存昵称
            </Button>
            <button
              type="button"
              title="随机更换昵称"
              aria-label="随机更换昵称"
              onClick={() => {
                const next = randomPoeticNickname(nickname)
                setNicknameInput(next)
                void setNickname(next)
              }}
              className="inline-flex items-center gap-1.5 rounded-md border border-white/20 bg-white/10 px-2.5 py-1.5 text-sm font-medium text-amber-50 transition-all duration-150 hover:border-amber-400/70 hover:bg-white/20 active:scale-[0.98] focus:outline-none focus-visible:ring-2 focus-visible:ring-amber-400"
            >
              <BrushIcon />
              随机昵称
            </button>
            <Button size="sm" variant="onDark" onClick={() => navigate("/learn")}>
              规则教程
            </Button>
            <PrefsToolbar surface="dark" />
          </div>
        </div>
      </header>

      {/* 游戏选择 */}
      <section className="mb-8">
        <h2 className="mb-3 text-lg font-semibold text-gray-900">选择游戏</h2>
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3">
          {[...visibleCards, SUDOKU_CARD].map((card) => {
            const solo = card.id === "sudoku"
            const selected = card.id === effectiveGameId
            return (
              <div
                key={card.id}
                data-game={card.id} data-selected={selected}
                className={`game-card group relative flex flex-col overflow-hidden rounded-2xl border bg-white shadow-sm transition-all duration-200 hover:-translate-y-0.5 hover:shadow-lg ${
                  selected ? `border-transparent ring-2 ${card.glow} ring-offset-2 shadow-xl` : "border-gray-200 hover:border-amber-300/60"
                }`}
              >
                <button
                  type="button"
                  aria-pressed={solo ? undefined : selected}
                  onClick={() => card.id === "sudoku" ? navigate("/sudoku") : setGameId(card.id)}
                  className="flex flex-1 flex-col text-left focus:outline-none focus-visible:ring-2 focus-visible:ring-amber-500 focus-visible:ring-inset"
                >
                  <div className={`game-banner relative bg-gradient-to-br ${card.banner} px-4 py-5`}>
                    <div className="pointer-events-none absolute inset-0 bg-[radial-gradient(circle_at_80%_20%,rgba(255,255,255,0.14),transparent_50%)]" aria-hidden="true" />
                    <div className="relative flex items-center justify-center transition-transform duration-300 group-hover:scale-105">
                      <card.emblem />
                    </div>
                    {selected && (
                      <span className="absolute right-3 top-3 rounded-full bg-amber-400 px-2.5 py-0.5 text-xs font-bold text-amber-950 shadow">
                        已选
                      </span>
                    )}
                  </div>
                  <div className="flex flex-1 flex-col px-4 pb-2 pt-3">
                    <h3 className="text-lg font-bold text-gray-900">{card.title}</h3>
                    <p className="mt-1 flex-1 text-sm text-gray-600 lg:text-[13px]">{card.tagline}</p>
                  </div>
                </button>
                <div className="px-4 pb-4">
                  <button
                    type="button"
                    onClick={() => navigate(solo ? "/sudoku" : `/learn/${card.id}`)}
                    className="text-sm font-medium text-amber-700 hover:text-amber-900 hover:underline focus:outline-none focus-visible:ring-2 focus-visible:ring-amber-500 focus-visible:ring-offset-2"
                  >
                    {solo ? "进入数独 →" : "查看规则 →"}
                  </button>
                </div>
              </div>
            )
          })}
        </div>
      </section>

      {/* 配置面板 */}
      <section className="mb-8 rounded-2xl border border-gray-200 bg-white p-5 shadow-sm">
        <div className="mb-4 flex flex-wrap items-center justify-between gap-2">
          <h2 className="text-lg font-semibold text-gray-900">
            创建房间 · <span className="text-amber-800">{currentCard.title}</span>
          </h2>
          <button type="button" onClick={() => navigate(`/learn/${effectiveGameId}`)} className="text-sm text-blue-600 hover:text-blue-800 hover:underline">
            查看《{GAME_LABELS[effectiveGameId]}》规则教程 →
          </button>
        </div>

        {effectiveGameId === "doudizhu" ? (
          <div className="space-y-5">
            <p className="max-w-3xl text-sm leading-6 text-gray-600">
              3 人局，每人 17 张 + 3 张底牌，随机首家叫分（1/2/3 分），叫分最高者当地主并收底牌；炸弹、王炸与春天均翻倍。
            </p>
            <div>
              <p className="mb-2 text-sm font-medium text-gray-700">洗牌模式</p>
              <div className="flex flex-wrap gap-2">
                {DOUDIZHU_SHUFFLE_DEFS.map((opt) => (
                  <Pill
                    key={opt.id}
                    active={doudizhu.shuffleMode === opt.id}
                    onClick={() => setDoudizhu((prev) => ({ ...prev, shuffleMode: opt.id }))}
                    title={opt.hint}
                  >
                    {opt.emoji && <span className="mr-1">{opt.emoji}</span>}
                    {opt.label}
                    <span className="ml-1.5 hidden text-xs font-normal text-gray-500 sm:inline">{opt.hint}</span>
                  </Pill>
                ))}
              </div>
            </div>
          </div>
        ) : effectiveGameId === "texas_holdem" ? (
          <div className="space-y-5">
            <p className="max-w-3xl text-sm leading-6 text-gray-600">
              2–6 人任意入座开局（支持 2 人单挑或人机混排），自动处理主池与多级边池。
            </p>
            <div>
              <p className="mb-2 text-sm font-medium text-gray-700">起始筹码</p>
              <div className="flex flex-wrap gap-2">
                {STACK_DEFS.map((opt) => (
                  <Pill key={opt.stack} active={holdem.startingStack === opt.stack} onClick={() => setHoldem((prev) => ({ ...prev, startingStack: opt.stack }))}>
                    {opt.label}
                  </Pill>
                ))}
              </div>
            </div>
            <div>
              <p className="mb-2 text-sm font-medium text-gray-700">盲注档位</p>
              <div className="flex flex-wrap gap-2">
                {BLIND_DEFS.map((opt) => (
                  <Pill
                    key={opt.id}
                    active={holdem.smallBlind === opt.smallBlind && holdem.bigBlind === opt.bigBlind}
                    onClick={() => setHoldem((prev) => ({ ...prev, smallBlind: opt.smallBlind, bigBlind: opt.bigBlind }))}
                  >
                    {opt.id}
                  </Pill>
                ))}
              </div>
            </div>
            <div>
              <p className="mb-2 text-sm font-medium text-gray-700">涨盲</p>
              <Pill active={holdem.blindEscalation} onClick={() => setHoldem((prev) => ({ ...prev, blindEscalation: !prev.blindEscalation }))}>
                每 6 手盲注翻倍
              </Pill>
            </div>
          </div>
        ) : effectiveGameId === "mahjong" ? (
          <div className="space-y-6">
            <p className="max-w-3xl text-sm leading-6 text-gray-600">
              四人麻将，可选日本立直、四川血战到底、国标麻将三套规则；四个座位均可由好友或 AI 入座，支持观战与明牌回放。
            </p>
            <div>
              <p className="mb-2 text-sm font-medium text-gray-700">规则方案</p>
              <div className="grid grid-cols-1 gap-3 md:grid-cols-3">
                {(Object.keys(MAHJONG_PRESETS) as MahjongVariant[]).map((id) => {
                  const def = MAHJONG_PRESETS[id]
                  const active = mahjong.variant === id
                  return (
                    <button
                      key={id}
                      type="button"
                      aria-pressed={active}
                      onClick={() => setMahjong(defaultMahjong(id))}
                      className={`relative rounded-xl border px-3.5 py-3 text-left transition-all duration-150 active:scale-[0.98] ${
                        active ? "border-teal-500 bg-teal-50 shadow-sm ring-1 ring-teal-400/60" : "border-gray-300/90 bg-white/90 hover:border-teal-400/70 hover:bg-teal-50/50"
                      }`}
                    >
                      <div className="flex items-center justify-between gap-2">
                        <span className={`text-sm font-bold ${active ? "text-teal-900" : "text-gray-900"}`}>{def.label}</span>
                        <span className="rounded-full bg-stone-100 px-2 py-0.5 text-[11px] text-stone-600">{def.tagline}</span>
                      </div>
                      <p className="mt-1 text-xs leading-5 text-gray-600">{def.detail}</p>
                    </button>
                  )
                })}
              </div>
            </div>

            <Field label="局制" hint="决定一盘打几手">
              <div className="flex flex-wrap gap-2">
                {MAHJONG_LENGTHS.map((opt) => (
                  <Pill key={opt.id} active={mahjong.matchLength === opt.id} onClick={() => setMahjong((prev) => patchMahjong(prev, { matchLength: opt.id }))} title={opt.hint}>
                    {opt.label}
                    <span className="ml-1.5 hidden text-xs font-normal text-gray-500 sm:inline">{opt.hint}</span>
                  </Pill>
                ))}
              </div>
            </Field>

            {mahjong.variant === "riichi" && (
              <>
                <Field label="赤宝牌" hint="红五万/筒/索各一张，额外计宝牌">
                  <div className="flex flex-wrap gap-2">
                    <Pill active={mahjong.redDora} onClick={() => setMahjong((prev) => patchMahjong(prev, { redDora: true }))}>赤宝牌</Pill>
                    <Pill active={!mahjong.redDora} onClick={() => setMahjong((prev) => patchMahjong(prev, { redDora: false }))}>无赤牌</Pill>
                  </div>
                </Field>
                <Field label="食断" hint="鸣牌后的断幺九是否计役">
                  <div className="flex flex-wrap gap-2">
                    <Pill active={mahjong.kuitan} onClick={() => setMahjong((prev) => patchMahjong(prev, { kuitan: true }))}>食断</Pill>
                    <Pill active={!mahjong.kuitan} onClick={() => setMahjong((prev) => patchMahjong(prev, { kuitan: false }))}>无食断</Pill>
                  </div>
                </Field>
                <Field label="多响" hint="一炮多响时是否允许多家和牌">
                  <div className="flex flex-wrap gap-2">
                    <Pill active={mahjong.multiRon} onClick={() => setMahjong((prev) => patchMahjong(prev, { multiRon: true }))}>多响</Pill>
                    <Pill active={!mahjong.multiRon} onClick={() => setMahjong((prev) => patchMahjong(prev, { multiRon: false }))}>头跳</Pill>
                  </div>
                </Field>
              </>
            )}

            {mahjong.variant === "sichuan" && (
              <>
                <Field label="换三张" hint="开局交换三张同花色牌">
                  <div className="flex flex-wrap gap-2">
                    <Pill active={mahjong.swapThree} onClick={() => setMahjong((prev) => patchMahjong(prev, { swapThree: true }))}>换三张</Pill>
                    <Pill active={!mahjong.swapThree} onClick={() => setMahjong((prev) => patchMahjong(prev, { swapThree: false }))}>免换三张</Pill>
                  </div>
                </Field>
                <Field label="封顶番数" hint="单局最高计番上限">
                  <div className="flex flex-wrap gap-1.5">
                    {MAHJONG_MAX_FAN.map((fan) => (
                      <button
                        key={fan}
                        type="button"
                        aria-pressed={mahjong.maxFan === fan}
                        onClick={() => setMahjong((prev) => patchMahjong(prev, { maxFan: fan }))}
                        className={`h-8 min-w-8 rounded-md border px-2 text-sm font-semibold transition-all active:scale-[0.97] ${
                          mahjong.maxFan === fan ? "border-teal-500 bg-teal-100 text-teal-900" : "border-gray-300 bg-white text-gray-800 hover:border-teal-400"
                        }`}
                      >
                        {fan} 番
                      </button>
                    ))}
                  </div>
                </Field>
                <Field label="自摸加成">
                  <div className="flex flex-wrap gap-2">
                    <Pill active={mahjong.selfDrawBonus === "add_base"} onClick={() => setMahjong((prev) => patchMahjong(prev, { selfDrawBonus: "add_base" }))}>自摸加底</Pill>
                    <Pill active={mahjong.selfDrawBonus === "add_fan"} onClick={() => setMahjong((prev) => patchMahjong(prev, { selfDrawBonus: "add_fan" }))}>自摸加番</Pill>
                  </div>
                </Field>
              </>
            )}

            {mahjong.variant === "mcr" && (
              <>
                <Field label="花牌" hint="春夏秋冬 / 梅兰菊竹，摸到补花并计番">
                  <div className="flex flex-wrap gap-2">
                    <Pill active={mahjong.flowersEnabled} onClick={() => setMahjong((prev) => patchMahjong(prev, { flowersEnabled: true }))}>含花牌</Pill>
                    <Pill active={!mahjong.flowersEnabled} onClick={() => setMahjong((prev) => patchMahjong(prev, { flowersEnabled: false }))}>无花牌</Pill>
                  </div>
                </Field>
                <Field label="起和番数" hint="未达起和番数不可和牌">
                  <div className="flex flex-wrap gap-2">
                    {MAHJONG_MIN_FAN.map((fan) => (
                      <Pill key={fan} active={mahjong.minFan === fan} onClick={() => setMahjong((prev) => patchMahjong(prev, { minFan: fan }))}>
                        {fan} 番
                      </Pill>
                    ))}
                  </div>
                </Field>
              </>
            )}
          </div>
        ) : effectiveGameId === "guandan" ? (
          <div className="space-y-6">
            {/* 预设 */}
            <div>
              <p className="mb-2 text-sm font-medium text-gray-700">地方规则方案</p>
              <div className="grid grid-cols-1 gap-3 md:grid-cols-3">
                {(Object.keys(PRESET_DEFS) as (keyof typeof PRESET_DEFS)[]).map((id) => {
                  const def = PRESET_DEFS[id]
                  const active = guandan.preset === id
                  return (
                    <button
                      key={id}
                      type="button"
                      aria-pressed={active}
                      onClick={() => setGuandan(fromPreset(id))}
                      className={`relative rounded-xl border px-3.5 py-3 text-left transition-all duration-150 active:scale-[0.98] ${
                        active ? "border-amber-500 bg-amber-50 shadow-sm ring-1 ring-amber-400/60" : "border-gray-300/90 bg-white/90 hover:border-amber-400/70 hover:bg-amber-50/50"
                      }`}
                    >
                      <div className="flex items-center justify-between gap-2">
                        <span className={`text-sm font-bold ${active ? "text-amber-900" : "text-gray-900"}`}>{def.label}</span>
                        <span className="rounded-full bg-stone-100 px-2 py-0.5 text-[11px] text-stone-600">{def.tagline}</span>
                      </div>
                      <p className="mt-1 text-xs leading-5 text-gray-600">{def.detail}</p>
                    </button>
                  )
                })}
                {guandan.preset === "custom" && (
                  <div className="flex items-center rounded-xl border border-dashed border-amber-400 bg-amber-50/60 px-3.5 py-3 text-sm text-amber-900 md:col-span-3">
                    当前为自定义方案：已在预设基础上手动调整，创建时按下方所有设置生效。
                  </div>
                )}
              </div>
            </div>

            {/* 洗牌模式 */}
            <div>
              <p className="mb-2 text-sm font-medium text-gray-700">洗牌模式</p>
              <div className="flex flex-wrap gap-2">
                {SHUFFLE_DEFS.map((s) => (
                  <Pill key={s.id} active={guandan.shuffleMode === s.id} onClick={() => setGuandan((prev) => patchSetup(prev, { shuffleMode: s.id }))} title={s.hint}>
                    {s.emoji && <span className="mr-1">{s.emoji}</span>}
                    {s.label}
                    <span className="ml-1.5 hidden text-xs font-normal text-gray-500 sm:inline">{s.hint}</span>
                  </Pill>
                ))}
              </div>
            </div>

            {/* 赛制 */}
            <div>
              <p className="mb-2 text-sm font-medium text-gray-700">赛制</p>
              <div className="flex flex-wrap gap-2">
                {(
                  [
                    ["upgrade", "升级赛（2→A）"],
                    ["single", "单局快速"],
                  ] as const
                ).map(([mode, label]) => (
                  <Pill key={mode} active={guandan.roundsMode === mode} onClick={() => setGuandan((prev) => patchSetup(prev, { roundsMode: mode }))}>
                    {label}
                  </Pill>
                ))}
              </div>
            </div>

            {/* 高级微调 */}
            <div className="rounded-xl border border-gray-200 bg-gray-50/60">
              <button
                type="button"
                aria-expanded={advancedOpen}
                onClick={() => setAdvancedOpen((v) => !v)}
                className="flex w-full items-center justify-between px-4 py-3 text-left text-sm font-medium text-gray-800"
              >
                <span>高级地方规则微调</span>
                <span className={`text-gray-500 transition-transform duration-200 ${advancedOpen ? "rotate-180" : ""}`}>▾</span>
              </button>
              {advancedOpen && (
                <div className="space-y-5 border-t border-gray-200 px-4 py-4">
                  <Field label="起始级牌">
                    <div className="flex flex-wrap gap-1.5">
                      {START_LEVELS.map((lv) => (
                        <button
                          key={lv}
                          type="button"
                          aria-pressed={guandan.startLevel === lv}
                          onClick={() => setGuandan((prev) => patchSetup(prev, { startLevel: lv }))}
                          className={`h-8 min-w-8 rounded-md border px-2 text-sm font-semibold transition-all active:scale-[0.97] ${
                            guandan.startLevel === lv ? "border-amber-500 bg-amber-100 text-amber-900" : "border-gray-300 bg-white text-gray-800 hover:border-amber-400"
                          }`}
                        >
                          {rankName(lv)}
                        </button>
                      ))}
                    </div>
                  </Field>

                  <Field label="进贡设置">
                    <div className="flex flex-wrap items-center gap-2">
                      <Pill active={guandan.tributeEnabled} onClick={() => setGuandan((prev) => patchSetup(prev, { tributeEnabled: true }))}>
                        开启进贡
                      </Pill>
                      <Pill active={!guandan.tributeEnabled} onClick={() => setGuandan((prev) => patchSetup(prev, { tributeEnabled: false }))}>
                        免进贡
                      </Pill>
                      {guandan.tributeEnabled && (
                        <span className="ml-2 inline-flex items-center gap-2 text-xs text-gray-600">
                          还贡上限
                          {(
                            [
                              [10, "国标 ≤10"],
                              [14, "不限点数（非王）"],
                            ] as const
                          ).map(([v, label]) => (
                            <Pill key={v} active={guandan.returnMaxRank === v} onClick={() => setGuandan((prev) => patchSetup(prev, { returnMaxRank: v }))}>
                              {label}
                            </Pill>
                          ))}
                        </span>
                      )}
                    </div>
                  </Field>

                  <Field label="过 A 规则">
                    <div className="flex flex-wrap gap-2">
                      {PASS_A_DEFS.map((p) => (
                        <Pill key={p.id} active={guandan.passAMode === p.id} onClick={() => setGuandan((prev) => patchSetup(prev, { passAMode: p.id }))}>
                          {p.label}
                        </Pill>
                      ))}
                    </div>
                  </Field>

                  <Field label="必打级牌" hint="到达这些级牌时必须停留，不能跳过">
                    <div className="flex flex-wrap gap-1.5">
                      {MUST_PLAY_OPTIONS.map((lv) => {
                        const on = guandan.mustPlayLevels.includes(lv)
                        return (
                          <button
                            key={lv}
                            type="button"
                            aria-pressed={on}
                            onClick={() => toggleMustPlay(lv)}
                            className={`h-8 min-w-8 rounded-md border px-2 text-sm font-semibold transition-all active:scale-[0.97] ${
                              on ? "border-emerald-500 bg-emerald-100 text-emerald-900" : "border-gray-300 bg-white text-gray-800 hover:border-emerald-400"
                            }`}
                          >
                            {rankName(lv)}
                          </button>
                        )
                      })}
                    </div>
                  </Field>

                  <Field label="逢人配（红桃级牌百搭）">
                    <div className="flex flex-wrap gap-2">
                      <Pill active={guandan.wildcardEnabled} onClick={() => setGuandan((prev) => patchSetup(prev, { wildcardEnabled: true }))}>
                        开启
                      </Pill>
                      <Pill active={!guandan.wildcardEnabled} onClick={() => setGuandan((prev) => patchSetup(prev, { wildcardEnabled: false }))}>
                        关闭
                      </Pill>
                    </div>
                  </Field>

                  <Field label="首局先手">
                    <div className="flex flex-wrap gap-2">
                      {(
                        [
                          ["random", "随机翻牌先手"],
                          ["seat0", "固定 1 号位"],
                        ] as const
                      ).map(([v, label]) => (
                        <Pill key={v} active={guandan.firstLeadMode === v} onClick={() => setGuandan((prev) => patchSetup(prev, { firstLeadMode: v }))}>
                          {label}
                        </Pill>
                      ))}
                    </div>
                  </Field>
                </div>
              )}
            </div>
          </div>
        ) : (
          <div>
            <p className="mb-2 text-sm font-medium text-gray-700">时间控制</p>
            <div className="grid grid-cols-2 gap-3 md:grid-cols-4">
              {PRESETS.map((p) => {
                const active = sameTimeControl(timeControl, p.value)
                return (
                  <button
                    key={p.label}
                    type="button"
                    aria-pressed={active}
                    onClick={() => setTimeControl(p.value)}
                    className={`rounded-xl border px-3 py-2.5 text-left transition-all duration-150 active:scale-[0.98] ${
                      active ? "border-amber-500 bg-amber-50 shadow-sm ring-1 ring-amber-400/60" : "border-gray-300/90 bg-white/90 hover:border-amber-400/70 hover:bg-amber-50/50"
                    }`}
                  >
                    <div className={`text-sm font-semibold ${active ? "text-amber-900" : "text-gray-900"}`}>{p.label}</div>
                    <div className="text-xs text-gray-500">{p.hint}</div>
                  </button>
                )
              })}
            </div>
          </div>
        )}

        {createError && <p className="mt-3 text-sm text-red-600">{createError}</p>}
        <div className="mt-5 flex flex-wrap items-center gap-3">
          <Button disabled={!guest || creating} onClick={() => void handleCreate()}>
            {creating ? "创建中…" : "创建并进入房间"}
          </Button>
          {effectiveGameId === "guandan" && (
            <span className="text-xs text-gray-500">
              {guandan.preset === "custom" ? "自定义" : PRESET_DEFS[guandan.preset].label} · {SHUFFLE_DEFS.find((s) => s.id === guandan.shuffleMode)?.label} · 起打 {rankName(guandan.startLevel)}
            </span>
          )}
          {effectiveGameId === "doudizhu" && <span className="text-xs text-gray-500">3 人 · 17 张 + 3 底牌 · {DOUDIZHU_SHUFFLE_DEFS.find((s) => s.id === doudizhu.shuffleMode)?.label}</span>}
          {effectiveGameId === "texas_holdem" && (
            <span className="text-xs text-gray-500">
              2–6 人 · {holdem.startingStack.toLocaleString("en-US")} 筹码 · 盲注 {holdem.smallBlind}/{holdem.bigBlind} · {holdem.blindEscalation ? "每 6 手涨盲" : "不涨盲"}
            </span>
          )}
          {effectiveGameId === "mahjong" && (
            <span className="text-xs text-gray-500">
              4 人 · {MAHJONG_PRESETS[mahjong.variant].label} · {MAHJONG_LENGTHS.find((l) => l.id === mahjong.matchLength)?.label}
            </span>
          )}
        </div>
      </section>

      {/* 房间列表 */}
      <section>
        <div className="mb-3 flex items-center justify-between">
          <h2 className="text-lg font-semibold text-gray-900">房间列表</h2>
          <Button size="sm" variant="ghost" onClick={() => void refresh()}>
            刷新
          </Button>
        </div>
        {listError && <p className="mb-2 text-sm text-red-600">{listError}</p>}
        {visibleRooms.length === 0 ? (
          <p className="text-sm text-gray-500">暂无房间，创建一个开始对局吧。</p>
        ) : (
          <ul className="grid grid-cols-1 gap-3 md:grid-cols-2">
            {visibleRooms.map((room) => {
              const full = room.humanCount + room.botCount >= room.seatCount
              return (
                <li key={room.id} className="flex flex-wrap items-center gap-3 rounded-xl border border-gray-200 bg-white p-4 shadow-sm transition-shadow hover:shadow-md">
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <GameBadge gameId={room.gameId} />
                      <span className="text-base font-semibold tracking-wide text-gray-900">{poeticRoomName(room.id)}</span>
                      <span className="text-xs text-gray-500">{poeticRoomSubtitle(room.id)}</span>
                      <span
                        className={`inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 text-xs font-medium ${
                          room.status === "playing" ? "bg-green-100 text-green-800" : room.status === "waiting" ? "bg-yellow-100 text-yellow-800" : "bg-gray-100 text-gray-600"
                        }`}
                      >
                        {room.status === "playing" && <span className="relative flex h-2 w-2">
                          <span className="absolute inline-flex h-full w-full animate-ping rounded-full bg-green-400 opacity-75" />
                          <span className="relative inline-flex h-2 w-2 rounded-full bg-green-500" />
                        </span>}
                        {STATUS_LABELS[room.status] ?? room.status}
                      </span>
                    </div>
                    <div className="mt-0.5 text-[11px] font-mono text-gray-600 opacity-60">{room.id}</div>
                    <div className="mt-1.5 flex flex-wrap items-center gap-1.5 text-xs text-gray-500">
                      <span className="rounded-full bg-gray-100 px-2 py-0.5">
                        {room.humanCount + room.botCount}/{room.seatCount} 座
                      </span>
                      <span>人类 {room.humanCount}</span>
                      <span>· Bot {room.botCount}</span>
                      <span>· 观战 {room.spectatorCount}</span>
                    </div>
                    <RoomDates room={room} />
                  </div>
                  <Button size="sm" disabled={room.status !== "waiting" || full} onClick={() => navigate(`/rooms/${room.id}?role=player`)}>
                    加入对局
                  </Button>
                  <Button size="sm" variant="secondary" onClick={() => navigate(`/rooms/${room.id}?role=spectator`)}>
                    观战
                  </Button>
                  {guest && room.hostId === guest.userId && (
                    <Button
                      size="sm"
                      variant="danger"
                      disabled={closingRoomId === room.id}
                      onClick={() => void handleCloseLobbyRoom(room.id)}
                    >
                      {closingRoomId === room.id ? "关闭中…" : confirmCloseId === room.id ? "确认关闭？" : "关闭"}
                    </Button>
                  )}
                </li>
              )
            })}
          </ul>
        )}
      </section>

      {/* 历史对局 */}
      <section className="mt-8">
        <div className="mb-3 flex items-center justify-between">
          <h2 className="text-lg font-semibold text-gray-900">历史对局 / 回放</h2>
          <Button size="sm" variant="ghost" onClick={() => void refreshMatches()}>
            刷新
          </Button>
        </div>
        {matchesError && <p className="mb-2 text-sm text-red-600">{matchesError}</p>}
        {visibleMatches.length === 0 ? (
          <p className="text-sm text-gray-500">暂无可显示的历史对局。</p>
        ) : (
          <ul className="grid grid-cols-1 gap-3 md:grid-cols-2">
            {visibleMatches.map((m) => {
              const replayable = m.status !== "playing"
              return (
                <li key={m.id} className="flex flex-wrap items-center gap-3 rounded-xl border border-gray-200 bg-white p-4 shadow-sm" data-match-id={m.id}>
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <GameBadge gameId={m.gameId} />
                      <span className="text-base font-semibold tracking-wide text-gray-900">{poeticRoomName(pavilionKey(m.id))}</span>
                      <span className="text-xs text-gray-500">{poeticRoomSubtitle(pavilionKey(m.id))}</span>
                      <span
                        className={`rounded-full px-2 py-0.5 text-xs font-medium ${
                          m.status === "playing" ? "bg-green-100 text-green-800" : m.status === "finished" ? "bg-gray-100 text-gray-600" : "bg-yellow-100 text-yellow-800"
                        }`}
                      >
                        {MATCH_STATUS_LABELS[m.status] ?? m.status}
                      </span>
                    </div>
                    <div className="mt-0.5 text-[11px] font-mono text-gray-600 opacity-60">{m.id}</div>
                    <div className="mt-1.5 text-xs text-gray-500">
                      第 {m.version} 手
                      {gameOverReason(m.result?.reason, m.gameId) && <span> · {gameOverReason(m.result?.reason, m.gameId)}</span>}
                    </div>
                    <MatchDates match={m} />
                  </div>
                  <Button size="sm" variant="secondary" disabled={!replayable} onClick={() => navigate(`/replay/${m.id}`)}>
                    回放
                  </Button>
                </li>
              )
            })}
          </ul>
        )}
      </section>
    </div>
  )
}

function Field({ label, hint, children }: { label: string; hint?: string; children: ReactNode }) {
  return (
    <div className="grid gap-2 md:grid-cols-[140px_1fr] md:items-start">
      <div>
        <p className="text-sm font-medium text-gray-800">{label}</p>
        {hint && <p className="text-xs text-gray-500">{hint}</p>}
      </div>
      <div>{children}</div>
    </div>
  )
}
