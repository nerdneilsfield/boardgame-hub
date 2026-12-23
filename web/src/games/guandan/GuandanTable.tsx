import { useHandRange } from "../PlayTools"
import { useEffect, useMemo, useRef, useState, type CSSProperties, type ReactNode } from "react"
import { analyzeGuandanTactics } from "../../assist/guandanTactics"
import { Button } from "../../components/Button"
import { playSound } from "../../audio/sound"
import { useAssist } from "../../store/assist"
import { GUANDAN_THEMES, usePrefs } from "../../store/prefs"
import type { EngineHintPayload, SpectatorViewMode } from "../../net/types"
import { EngineBadge } from "../chess/ChessBoard"
import { botLevelLabel } from "../../utils/botLevels"
import {
  canBeatGuandanPattern,
  evalGuandanPattern,
  finishRankLabel,
  isBombPattern,
  isRedSuit,
  isWild,
  passALabel,
  patternLabel,
  PHASE_LABELS,
  presetLabel,
  rankLabel,
  shuffleLabel,
  sortByRank,
  sortByStrength,
  suitGlyph,
  TEAM_LABELS,
  type GuandanAction,
  type GuandanCard,
  type GuandanHints,
  type GuandanTableAction,
  type GuandanView,
} from "./model"

export type { GuandanView } from "./model"
export type { GuandanEvent } from "./model"

/** 席位元数据（房间页传入；回放页缺省时按人类在线处理）。 */
export interface GuandanTableSeatMeta {
  seatId: string
  nickname: string
  type?: "human" | "bot"
  online?: boolean
  botLevel?: number
}

interface GuandanTableProps {
  view: GuandanView
  /** 后端 legalActions 原值；掼蛋下为 GuandanHints 对象，非对象时视为无提示。 */
  legalActions: unknown
  /** 我的席位；观战 / 回放传空串。 */
  mySeatId: string
  /** 仅控制按钮是否可点（非本人回合、暂停时为 false），不影响座位朝向。 */
  canMove: boolean
  seatsMeta?: GuandanTableSeatMeta[]
  /** 观战者手牌可见模式；玩家忽略。非掼蛋模式值按默认朝向处理。 */
  spectatorView?: SpectatorViewMode
  /** 正在思考的 Bot 席位。 */
  thinkingSeats?: string[]
  /** 服务端引擎分析（game.hint 单播）；关闭战辅时为 null。 */
  engineHint?: EngineHintPayload | null
  hintLoading?: boolean
  onAction: (action: GuandanAction) => void
}

// ---------------------------------------------------------------------------
// 牌面
// ---------------------------------------------------------------------------

type CardSize = "hand" | "trick" | "mini"

const SIZE_CLASS: Record<CardSize, string> = {
  hand: "h-[104px] w-[72px] sm:h-[118px] sm:w-[82px]",
  trick: "h-[84px] w-[58px] sm:h-[94px] sm:w-[66px]",
  mini: "h-[52px] w-[38px]",
}
const CORNER_CLASS: Record<CardSize, string> = {
  hand: "text-base sm:text-lg",
  trick: "text-sm sm:text-base",
  mini: "text-[11px]",
}
const EMBLEM_CLASS: Record<CardSize, string> = {
  hand: "text-3xl sm:text-4xl",
  trick: "text-2xl sm:text-3xl",
  mini: "text-base",
}

/** 右下角倒置角标（旋转 180°，与左上角标镜像）。 */
function InvertedCorner({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <span className={`absolute bottom-0.5 right-1 rotate-180 leading-none ${className}`} aria-hidden>
      {children}
    </span>
  )
}

const JOKER_EMBLEM_CLASS: Record<CardSize, string> = {
  hand: "h-11 w-11 sm:h-12 sm:w-12",
  trick: "h-9 w-9",
  mini: "h-5 w-5",
}

/** 大小王中央的冠冕徽记（纯内联 SVG，绝无 emoji）。 */
function JokerEmblem({ big, size }: { big: boolean; size: CardSize }) {
  const crown = big ? "#dc2626" : "#334155"
  const trim = big ? "#f59e0b" : "#94a3b8"
  const gem = big ? "#fbbf24" : "#cbd5e1"
  return (
    <svg viewBox="0 0 48 48" className={JOKER_EMBLEM_CLASS[size]} aria-hidden data-joker-emblem="true">
      <path d="M7 33 L9 16 L17 23 L24 10 L31 23 L39 16 L41 33 Z" fill={crown} stroke={trim} strokeWidth={1.5} strokeLinejoin="round" />
      <rect x="8" y="33" width="32" height="6" rx="2.5" fill={crown} stroke={trim} strokeWidth={1.5} />
      <circle cx="24" cy="9" r="2.2" fill={gem} stroke={trim} strokeWidth={0.8} />
      <circle cx="17" cy="29" r="1.8" fill={gem} />
      <circle cx="31" cy="29" r="1.8" fill={gem} />
      <circle cx="24" cy="25" r="1.8" fill={gem} />
      <circle cx="14" cy="36" r="1" fill={gem} opacity={0.9} />
      <circle cx="24" cy="36" r="1" fill={gem} opacity={0.9} />
      <circle cx="34" cy="36" r="1" fill={gem} opacity={0.9} />
    </svg>
  )
}

/** J / Q / K 的宫廷内框：细金线 + 字母水印 + 花色。 */
function CourtWatermark({ label, suit, red, size }: { label: string; suit: string; red: boolean; size: CardSize }) {
  const letter = size === "hand" ? "text-2xl sm:text-3xl" : size === "trick" ? "text-xl" : "text-sm"
  const glyph = size === "hand" ? "text-base" : size === "trick" ? "text-sm" : "text-[10px]"
  return (
    <span
      className={`pointer-events-none absolute left-1/2 top-1/2 flex -translate-x-1/2 -translate-y-1/2 flex-col items-center justify-center rounded-[3px] border px-2 py-1 ${
        red ? "border-red-400/35 bg-gradient-to-b from-white/50 to-transparent" : "border-amber-700/30 bg-gradient-to-b from-white/50 to-transparent"
      } ${size === "mini" ? "gap-0 px-0.5 py-0.5" : "gap-0.5"}`}
      aria-hidden
      data-court="true"
    >
      <span className={`${letter} font-black leading-none ${red ? "text-red-500/30" : "text-slate-700/25"}`}>{label}</span>
      <span className={`${glyph} leading-none ${red ? "text-red-500/35" : "text-slate-700/25"}`}>{suit}</span>
    </span>
  )
}

interface CardFaceProps {
  card: GuandanCard
  levelRank: number
  size: CardSize
  selected?: boolean
  onClick?: () => void
  dimmed?: boolean
  /** 本局是否启用逢人配；false 时级牌不显示配徽与金边。 */
  wildcardEnabled?: boolean
  /** 战术辅助推荐牌：右上角一枚微弱翠金圆点。 */
  recommended?: boolean
  /** 手牌弹簧手感（悬停 / 选中抬起）。 */
  spring?: boolean
  /** 发牌错峰延迟。 */
  dealDelay?: number
  className?: string
}

function CardFace({ card, levelRank, size, selected = false, onClick, dimmed = false, wildcardEnabled = true, recommended = false, spring = false, dealDelay, className = "" }: CardFaceProps) {
  const red = isRedSuit(card.suit)
  const wild = wildcardEnabled && isWild(card, levelRank)
  const label = rankLabel(card.rank)
  const suit = suitGlyph(card.suit)
  const joker = card.suit === "J"
  const bigJoker = joker && card.rank === 16
  const isCourt = !joker && (card.rank === 11 || card.rank === 12 || card.rank === 13)
  const isAce = !joker && card.rank === 14
  const corner = CORNER_CLASS[size]
  const interactive = !!onClick
  const cornerSuit = size === "mini" ? "text-[10px]" : "text-sm"
  // 王牌：大王绯红金、小王银靛；级牌金环；其余素白。
  const faceTone = bigJoker
    ? "from-rose-50 via-white to-amber-50 ring-1 ring-rose-300/70 text-rose-800"
    : joker
      ? "from-indigo-50/60 via-white to-slate-50 ring-1 ring-slate-300/80 text-indigo-900"
      : wild
        ? "from-white via-[#fffbeb] to-[#fef3c7] ring-2 ring-amber-400/80"
        : "from-white to-[#faf8f4]"

  const jokerCorner = (prefix: string) => (
    <span className={`flex flex-col items-center font-bold leading-[1.05] ${corner} ${bigJoker ? "text-rose-600" : "text-slate-800"}`} data-joker-corner={prefix}>
      <span>{bigJoker ? "大" : "小"}</span>
      <span>王</span>
    </span>
  )

  return (
    <button
      type="button"
      onClick={onClick}
      disabled={!interactive}
      aria-pressed={interactive ? selected : undefined}
      aria-label={joker ? label : `${suit}${label}`}
      data-card-face="true"
      data-card-id={card.id}
      style={dealDelay !== undefined ? ({ "--deal-delay": `${dealDelay}ms` } as CSSProperties) : undefined}
      className={`relative shrink-0 overflow-hidden rounded-[6px] border bg-white text-left shadow-md transition-all duration-150 ${
        SIZE_CLASS[size]
      } ${selected ? "-translate-y-5 border-amber-400 shadow-lg ring-2 ring-amber-400 z-10" : wild ? "border-amber-300" : "border-gray-300"} ${
        interactive ? "cursor-pointer hover:-translate-y-2 hover:z-20 hover:shadow-xl" : "cursor-default"
      } ${spring ? "card-spring" : ""} ${dimmed ? "opacity-40" : ""} ${red ? "text-red-600" : "text-gray-900"} ${className}`}
    >
      {/* 象牙光泽内层（data-card-face 的白底由 index.css 兜底，渐变放在内层） */}
      <span className={`pointer-events-none absolute inset-0 bg-gradient-to-b ${faceTone}`} aria-hidden />
      {wild && <span className="pointer-events-none absolute inset-0 bg-[linear-gradient(115deg,transparent_30%,rgba(255,255,255,0.55)_45%,transparent_60%)]" aria-hidden />}
      {recommended && (
        <span
          className={`pointer-events-none absolute right-1 ${wild ? "top-6" : "top-1"} z-10 h-2 w-2 rounded-full bg-gradient-to-br from-emerald-400 to-amber-400 shadow-[0_0_6px_rgba(16,185,129,0.9)] ring-1 ring-white`}
          data-assist="card-dot"
          aria-hidden
        />
      )}
      {/* 中央：王牌冠冕 / A 大花色 / JQK 宫廷框 / 其余花色水印 */}
      {joker ? (
        <span className="pointer-events-none absolute inset-0 flex items-center justify-center">
          <JokerEmblem big={bigJoker} size={size} />
        </span>
      ) : isAce ? (
        <span
          className={`pointer-events-none absolute inset-0 flex items-center justify-center font-bold ${EMBLEM_CLASS[size]} ${red ? "text-red-500/35" : "text-slate-800/25"} ${wild ? "text-amber-500/40" : ""}`}
          aria-hidden
        >
          {suit}
        </span>
      ) : isCourt ? (
        <CourtWatermark label={label} suit={suit} red={red} size={size} />
      ) : (
        <span
          className={`pointer-events-none absolute inset-0 flex items-center justify-center font-bold ${EMBLEM_CLASS[size]} ${red ? "text-red-500/25" : "text-gray-800/20"} ${wild ? "text-amber-500/40" : ""}`}
          aria-hidden
        >
          {suit}
        </span>
      )}
      {/* 左上角标：王牌为竖排「大/小 + 王」，其余为点数 + 花色 */}
      {joker ? (
        <span className="absolute left-1 top-0.5">{jokerCorner("tl")}</span>
      ) : (
        <span className={`absolute left-1 top-0.5 font-bold leading-none ${corner} ${red ? "text-red-600" : "text-gray-900"}`}>
          <span className="block">{label}</span>
          <span className={`block ${cornerSuit}`}>{suit}</span>
        </span>
      )}
      {/* 右下倒置角标 */}
      {joker ? (
        <InvertedCorner>{jokerCorner("br")}</InvertedCorner>
      ) : (
        <InvertedCorner className={`font-bold ${corner} ${red ? "text-red-600" : "text-gray-900"}`}>
          <span className="block">{label}</span>
          <span className={`block ${cornerSuit}`}>{suit}</span>
        </InvertedCorner>
      )}
      {/* 级牌金徽（仅启用逢人配时） */}
      {wild && (
        <span
          className={`absolute right-0 top-0 rounded-bl-md bg-gradient-to-br from-amber-300 via-amber-500 to-amber-700 font-bold text-white shadow-[0_1px_4px_rgba(251,191,36,0.7)] ${
            size === "mini" ? "px-1 text-[10px]" : "px-1.5 text-xs"
          }`}
        >
          配
        </span>
      )}
    </button>
  )
}

/** 重叠排列的一行牌。 */
function CardRow({
  cards,
  levelRank,
  size,
  wildcardEnabled = true,
  overlap = "[&>*:not(:first-child)]:-ml-4",
}: {
  cards: GuandanCard[]
  levelRank: number
  size: CardSize
  wildcardEnabled?: boolean
  overlap?: string
}) {
  return (
    <div className={`flex items-end ${overlap}`}>
      {cards.map((c) => (
        <CardFace key={c.id} card={c} levelRank={levelRank} size={size} wildcardEnabled={wildcardEnabled} />
      ))}
    </div>
  )
}

/** 把 n 张牌均匀拆成最多 2 行。 */
function splitRows<T>(items: T[]): T[][] {
  if (items.length <= 14) return [items]
  const half = Math.ceil(items.length / 2)
  return [items.slice(0, half), items.slice(half)]
}

/** 炸弹横幅文案：天王炸 / 同花顺 / N 炸。 */
function bombBanner(play: NonNullable<GuandanView["lastPlay"]>): string {
  const t = play.pattern.type
  if (t === "four_kings" || t === "joker_bomb") return "💥 天王炸!"
  if (t === "straight_flush") return "🔥 同花顺!"
  return `💣 ${play.cards.length} 炸!`
}

/** 四席各自在桌面上的出牌区：显示本圈这一席的动作。 */
function SeatPlayZone({
  seat,
  action,
  isLeading,
  levelRank,
  wildcardEnabled,
  fly,
}: {
  seat: string
  action: GuandanTableAction | null
  isLeading: boolean
  levelRank: number
  wildcardEnabled: boolean
  fly?: { x: string; y: string; key: number } | null
}) {
  if (!action) return null
  if (action.type === "pass") {
    return (
      <div className="flex justify-center" data-play-zone={seat} data-play-kind="pass">
        <span className="rounded-full bg-black/35 px-3 py-1 text-xs font-semibold text-teal-100/90 ring-1 ring-white/15">不出</span>
      </div>
    )
  }
  const cards = action.cards ?? []
  if (cards.length === 0) return null
  const bomb = isBombPattern(action.pattern)
  return (
    <div
      className={`flex flex-col items-center gap-1 rounded-lg px-1.5 py-1 transition-all ${
        isLeading ? "bg-amber-400/10 ring-1 ring-amber-300/70 shadow-[0_0_14px_rgba(251,191,36,0.35)]" : "opacity-75"
      }`}
      data-play-zone={seat}
      data-play-kind="play"
      data-play-leading={isLeading ? "true" : "false"}
    >
      {action.pattern && (
        <span
          className={`rounded px-1.5 py-0.5 text-[10px] font-semibold ${
            bomb ? "bg-gradient-to-r from-amber-500 to-red-500 text-white shadow" : "bg-teal-400/25 text-teal-50"
          }`}
        >
          {patternLabel(action.pattern)}
        </span>
      )}
      <div key={fly?.key} className={isLeading && fly ? "animate-trick-fly" : undefined} style={fly ? ({ "--fly-x": fly.x, "--fly-y": fly.y } as CSSProperties) : undefined}>
        <CardRow cards={cards} levelRank={levelRank} size="trick" wildcardEnabled={wildcardEnabled} overlap="[&>*:not(:first-child)]:-ml-5" />
      </div>
    </div>
  )
}

/** 规则 HUD 标签。 */
function ruleTags(rules: GuandanView["rules"] | undefined): string[] {
  if (!rules) return []
  const tags: string[] = []
  const preset = presetLabel(rules.preset)
  if (preset) tags.push(preset)
  const shuffle = shuffleLabel(rules.shuffleMode)
  if (shuffle) tags.push(rules.shuffleMode === "no_shuffle" ? `🔥 ${shuffle}` : shuffle)
  if (!rules.tributeEnabled) tags.push("免进贡")
  if (rules.wildcardEnabled === false) tags.push("无逢人配")
  if (rules.passAMode && rules.passAMode !== "standard") {
    const label = passALabel(rules.passAMode)
    if (label) tags.push(label)
  }
  if (Array.isArray(rules.mustPlayLevels) && rules.mustPlayLevels.length > 0) {
    tags.push(`必打 ${rules.mustPlayLevels.map(rankLabel).join("/")}`)
  }
  if (Array.isArray(rules.aceFails)) {
    if (rules.aceFails[0] > 0) tags.push(`红队过A失利 ${rules.aceFails[0]}/3`)
    if (rules.aceFails[1] > 0) tags.push(`蓝队过A失利 ${rules.aceFails[1]}/3`)
  }
  return tags
}

// ---------------------------------------------------------------------------
// 席位面板
// ---------------------------------------------------------------------------

interface SeatPanelProps {
  seatId: string
  seatNumber: number
  team: 0 | 1
  title: string
  name: string
  /** Bot 席的小徽标，例如 `Bot·困难`。 */
  botPill?: string
  subLabel: string
  count: number
  finishRank: string | null
  active: boolean
  thinking: boolean
  isMe: boolean
  online: boolean | null
  compact?: boolean
}

function SeatPanel({ seatId, seatNumber, team, title, name, botPill, subLabel, count, finishRank, active, thinking, isMe, online, compact }: SeatPanelProps) {
  const teamLabel = TEAM_LABELS[team]
  return (
    <div
      data-seat={seatId}
      data-active={active ? "true" : "false"}
      className={`relative rounded-xl border px-3 py-2 shadow-md backdrop-blur ${
        active ? "border-amber-300 bg-amber-50/95 ring-2 ring-amber-300" : "border-white/20 bg-white/90"
      } ${isMe ? "outline outline-2 outline-blue-400" : ""} ${compact ? "min-w-[8.5rem]" : "min-w-[10rem]"}`}
    >
      <div className="flex items-center gap-2">
        <span className={`inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-[11px] font-semibold text-white ${team === 0 ? "bg-red-600" : "bg-blue-600"}`}>
          <span className="h-1.5 w-1.5 rounded-full bg-white/80" />
          {teamLabel}
        </span>
        <span className="text-xs font-semibold text-gray-800">{title}</span>
        {isMe && <span className="rounded bg-blue-100 px-1 text-[11px] text-blue-700">我</span>}
      </div>
      <div className="mt-0.5 flex items-baseline gap-1.5">
        <span className="truncate text-sm font-medium text-gray-900">{name}</span>
        {botPill && <span className="shrink-0 rounded bg-stone-200/80 px-1.5 py-px text-[10px] text-stone-600">{botPill}</span>}
      </div>
      <div className="mt-0.5 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[11px] text-gray-600">
        <span className="inline-flex items-center gap-1 rounded bg-emerald-900/10 px-1.5 py-0.5 font-mono">
          <span className="inline-block h-3 w-2 rounded-[2px] border border-red-800/40 bg-[repeating-linear-gradient(45deg,#b91c1c_0_2px,#ef4444_2px_4px)]" />
          余 {count} 张
        </span>
        {finishRank && (
          <span className={`rounded px-1.5 py-0.5 font-semibold ${finishRank === "头游" ? "bg-amber-100 text-amber-800" : "bg-gray-100 text-gray-700"}`}>{finishRank}</span>
        )}
        {online !== null && <span className={online ? "text-emerald-700" : "text-gray-400"}>{online ? "在线" : "离线"}</span>}
        {subLabel && <span className="text-gray-500">{subLabel}</span>}
      </div>
      {(active || thinking) && (
        <span className={`absolute -top-2.5 right-2 rounded-full px-2 py-0.5 text-[11px] font-semibold shadow ${
          thinking ? "animate-pulse bg-amber-400 text-amber-950" : "bg-amber-300 text-amber-950"
        }`}>
          {thinking ? "思考中…" : active ? "行棋中" : ""}
        </span>
      )}
      <span className="absolute -left-2 -top-2 flex h-5 w-5 items-center justify-center rounded-full bg-gray-900 text-[10px] font-bold text-white shadow">{seatNumber}</span>
    </div>
  )
}

// ---------------------------------------------------------------------------
// 牌桌
// ---------------------------------------------------------------------------

export function GuandanTable({
  view,
  legalActions,
  mySeatId,
  canMove,
  seatsMeta = [],
  spectatorView,
  thinkingSeats = [],
  engineHint = null,
  hintLoading = false,
  onAction,
}: GuandanTableProps) {
  const themeKey = usePrefs((s) => s.guandanTableTheme)
  const theme = GUANDAN_THEMES[themeKey] ?? GUANDAN_THEMES.emerald
  const hints: GuandanHints | null = legalActions && typeof legalActions === "object" && !Array.isArray(legalActions) ? (legalActions as GuandanHints) : null
  const [sort, setSort] = useState<"strength" | "rank">("strength")
  const [selected, setSelected] = useState<number[]>([])
  const seats = view.seats ?? []
  const levelRank = view.levelRank
  const hands = view.hands ?? {}
  const rules = view.rules
  const wildcardEnabled = rules?.wildcardEnabled !== false

  // 最近一手牌变化：弹跳动画 + 炸弹震屏/横幅（重连首帧不触发）。
  const lastPlayKey = view.lastPlay ? `${view.round}:${view.lastPlay.seat}:${view.lastPlay.cards.map((c) => c.id).join(",")}:${view.lastPlay.pattern.type}` : ""
  const prevPlayKey = useRef<string | null>(null)
  const [popKey, setPopKey] = useState(0)
  const [bombFx, setBombFx] = useState<{ key: string; label: string } | null>(null)
  const bombTimer = useRef<number>(0)

  // 发牌错峰：新一轮或手牌 0 → 非 0 时重放。
  const dealRef = useRef<{ round: number; len: number } | null>(null)
  const [dealKey, setDealKey] = useState(0)
  const assistEnabled = useAssist((s) => s.enabled)
  useEffect(() => {
    if (prevPlayKey.current === null) {
      prevPlayKey.current = lastPlayKey
      return
    }
    if (lastPlayKey === prevPlayKey.current) return
    prevPlayKey.current = lastPlayKey
    setPopKey((k) => k + 1)
    if (view.lastPlay && (view.lastPlay.pattern.bombTier ?? 0) > 0) {
      const label = bombBanner(view.lastPlay)
      setBombFx({ key: `${lastPlayKey}:${Date.now()}`, label })
      window.clearTimeout(bombTimer.current)
      bombTimer.current = window.setTimeout(() => setBombFx(null), 1400)
    }
  }, [lastPlayKey, view.lastPlay])
  useEffect(() => () => window.clearTimeout(bombTimer.current), [])

  // 发牌动画触发点。
  useEffect(() => {
    const len = view.hand?.length ?? 0
    const prev = dealRef.current
    if (prev && (prev.round !== view.round || (prev.len === 0 && len > 0))) setDealKey((k) => k + 1)
    dealRef.current = { round: view.round, len }
  }, [view.round, view.hand])

  const myIndex = seats.indexOf(mySeatId)
  const isPlayer = myIndex >= 0
  // 观战朝向：蓝队视角时 s1 在下、s3 在上；其余固定 s0 在下。
  const spectatingTeam1 = !isPlayer && (spectatorView === "team1" || (!spectatorView && !!hands.s1 && !hands.s0))
  const bottomIndex = isPlayer ? myIndex : spectatingTeam1 ? 1 : 0
  const bottomSeat = seats[bottomIndex] ?? ""
  const topSeat = seats[(bottomIndex + 2) % 4] ?? ""
  const rightSeat = seats[(bottomIndex + 1) % 4] ?? ""
  const leftSeat = seats[(bottomIndex + 3) % 4] ?? ""
  const teamOf = (seat: string): 0 | 1 => (Math.max(0, seats.indexOf(seat)) % 2 === 0 ? 0 : 1)
  const numOf = (seat: string) => seats.indexOf(seat) + 1

  useEffect(() => {
    setSelected([])
  }, [view.hand, view.round, view.phase])

  // 玩家看自己的 hand；观战者按视角看 hands 里可见的席位。
  const revealed = (seat: string): GuandanCard[] => (isPlayer ? (seat === mySeatId ? (view.hand ?? []) : []) : (hands[seat] ?? []))
  const bottomHand = revealed(bottomSeat)
  const topHand = revealed(topSeat)
  const allFourRevealed = !isPlayer && seats.every((s) => hands[s])

  const sorted = useMemo(() => (sort === "strength" ? sortByStrength(bottomHand, levelRank) : sortByRank(bottomHand)), [bottomHand, sort, levelRank])
  const handRows = splitRows(sorted)
  const range = useHandRange(sorted.map(card => card.id), selected, setSelected)
  useEffect(() => {
    if (!canMove || view.phase !== "playing") range.reset()
  }, [canMove, view.phase])
  const orderIndex = new Map(sorted.map((c, i) => [c.id, i] as const))

  const eligible = new Set(hints?.eligibleCards ?? [])
  const selectable = (card: GuandanCard): boolean => {
    if (!canMove) return false
    if (view.phase === "tribute" || view.phase === "return_tribute") return eligible.size === 0 || eligible.has(card.id)
    return true
  }
  const toggle = (card: GuandanCard) => {
    if (!selectable(card)) return
    playSound("card_select")
    if (view.phase === "tribute" || view.phase === "return_tribute") {
      setSelected([card.id])
      return
    }
    setSelected((prev) => (prev.includes(card.id) ? prev.filter((id) => id !== card.id) : [...prev, card.id]))
  }

  const iAmActive = canMove && view.activePlayers.includes(bottomSeat)
  const canPlay = iAmActive && view.phase === "playing" && selected.length > 0
  const canPass = iAmActive && view.phase === "playing" && !!hints?.canPass
  const canConfirmTribute = iAmActive && (view.phase === "tribute" || view.phase === "return_tribute") && selected.length === 1
  const selectedPreview = useMemo(() => {
    if (!isPlayer || view.phase !== "playing" || selected.length === 0) return null
    const picked = bottomHand.filter((c) => selected.includes(c.id))
    if (picked.length === 0) return null
    const pattern = evalGuandanPattern(picked, levelRank, wildcardEnabled)
    if (!pattern) return { ok: false, text: "未构成合法牌型" }
    const label = patternLabel(pattern)
    if (!view.lastPlay) return { ok: true, text: `${label} · 可出` }
    if (canBeatGuandanPattern(view.lastPlay.pattern, pattern)) {
      return { ok: true, text: `${label} · 可压制 ${patternLabel(view.lastPlay.pattern)}` }
    }
    return { ok: false, text: `${label} · 打不过 ${patternLabel(view.lastPlay.pattern)}` }
  }, [isPlayer, view.phase, view.lastPlay, selected, bottomHand, levelRank, wildcardEnabled])

  const finishRankOf = (seat: string) => finishRankLabel(view.finishOrder.indexOf(seat))
  const metaOf = (seat: string) => seatsMeta.find((m) => m.seatId === seat)
  const nameOf = (seat: string) => {
    const m = metaOf(seat)
    if (m?.type === "bot") return m.nickname || "Bot"
    return m?.nickname || seat
  }
  const botPillOf = (seat: string) => {
    const m = metaOf(seat)
    if (m?.type !== "bot") return undefined
    return `Bot·${botLevelLabel(m.botLevel)}`
  }
  const subOf = (seat: string) => {
    const m = metaOf(seat)
    if (m?.type === "bot") return ""
    return m ? "" : seat
  }
  const onlineOf = (seat: string) => {
    const m = metaOf(seat)
    if (!m || m.type === "bot") return null
    return m.online ?? true
  }
  const isThinking = (seat: string) => metaOf(seat)?.type === "bot" && thinkingSeats.includes(seat)

  const activeSeat = view.activePlayers[0] ?? ""
  // 本圈每席动作：优先 tablePlays，旧回放无该字段时按 lastPlay 兜底合成。
  const tableActionOf = (seat: string): GuandanTableAction | null => {
    const direct = view.tablePlays?.[seat]
    if (direct && (direct.type === "pass" || (direct.cards?.length ?? 0) > 0)) return direct
    if (view.lastPlay?.seat === seat) return { type: "play", cards: view.lastPlay.cards, pattern: view.lastPlay.pattern }
    return null
  }
  // 出牌飞入方向按该席相对我的方位决定。
  const flyFor = (seat: string): { x: string; y: string; key: number } => {
    const rel = (seats.indexOf(seat) - bottomIndex + 4) % 4
    const v = rel === 0 ? { x: "0px", y: "36px" } : rel === 1 ? { x: "48px", y: "0px" } : rel === 2 ? { x: "0px", y: "-36px" } : { x: "-48px", y: "0px" }
    return { ...v, key: popKey }
  }

  // ---- 战术辅助（仅在开启且本人是玩家时计算，否则恒为 null） ----
  const assist = useMemo(
    () =>
      assistEnabled && isPlayer
        ? analyzeGuandanTactics({
            hand: view.hand ?? [],
            levelRank,
            wildcardEnabled,
            phase: view.phase,
            lastPlay: view.lastPlay,
            mySeatId,
            teammateSeatId: topSeat,
            eligibleCards: hints?.eligibleCards,
            canPass,
          })
        : null,
    [assistEnabled, isPlayer, view.hand, levelRank, wildcardEnabled, view.phase, view.lastPlay, mySeatId, topSeat, hints?.eligibleCards, canPass],
  )

  // ---- 服务端引擎线路：有结果时优先于本地推荐 ----
  const engineLines = useMemo(() => {
    if (!assistEnabled || !isPlayer || !canMove || !engineHint?.lines?.length) return []
    return engineHint.lines
      .map((line) => {
        const action = line.action ?? {}
        const type = typeof action.type === "string" ? action.type : ""
        const cards = Array.isArray(action.cards) ? (action.cards as unknown[]).map(Number).filter((n) => Number.isFinite(n)) : []
        const card = typeof action.card === "number" ? action.card : Number.NaN
        return { line, type, cards, card: Number.isFinite(card) ? card : null }
      })
      .filter((entry) => entry.type === "pass" || entry.cards.length > 0 || entry.card !== null)
      .slice(0, 3)
  }, [assistEnabled, isPlayer, canMove, engineHint])
  const [selectedHintIdx, setSelectedHintIdx] = useState(0)
  useEffect(() => {
    setSelectedHintIdx(0)
  }, [engineHint])
  const activeHintIdx = engineLines.length > 0 ? Math.min(selectedHintIdx, engineLines.length - 1) : 0
  const activeHint = engineLines[activeHintIdx]
  // 推荐牌：引擎线路优先，否则本地分析。
  const recommendedIds = new Set(
    engineLines.length > 0
      ? activeHint?.type === "play"
        ? activeHint.cards
        : activeHint?.card !== null && activeHint?.card !== undefined
          ? [activeHint.card]
          : []
      : (assist?.recommendation?.cardIds ?? []),
  )
  const applyHint = (entry: (typeof engineLines)[number]) => {
    if (entry.type === "pass") {
      setSelected([])
      return
    }
    if (entry.type === "play") setSelected(entry.cards)
    else if (entry.card !== null) setSelected([entry.card])
  }

  // ---- 本副已出牌总览（100% 公开信息） ----
  const history = view.playHistory ?? []
  const totalPlayed = history.reduce((n, h) => n + h.cards.length, 0)
  const playedCounts: Record<number, number> = {}
  for (const h of history) for (const c of h.cards) playedCounts[c.rank] = (playedCounts[c.rank] ?? 0) + 1
  const rankLedger = [16, 15, 14, 13, 12, 11, 10, 9, 8, 7, 6, 5, 4, 3, 2].map((rank) => ({
    rank,
    total: rank >= 15 ? 2 : 8,
    played: playedCounts[rank] ?? 0,
  }))
  const [playView, setPlayView] = useState<"order" | "grouped">("order")

  const [teamRed, teamBlue] = view.teamLevels

  const zoneFor = (seat: string) => (
    <SeatPlayZone
      seat={seat}
      action={tableActionOf(seat)}
      isLeading={view.lastPlay?.seat === seat}
      levelRank={levelRank}
      wildcardEnabled={wildcardEnabled}
      fly={view.lastPlay?.seat === seat ? flyFor(seat) : null}
    />
  )

  const panelFor = (seat: string, title: string, compact = false) => (
    <SeatPanel
      seatId={seat}
      seatNumber={numOf(seat)}
      team={teamOf(seat)}
      title={title}
      name={nameOf(seat)}
      botPill={botPillOf(seat)}
      subLabel={subOf(seat)}
      count={view.handCounts[seat] ?? revealed(seat).length}
      finishRank={finishRankOf(seat)}
      active={view.activePlayers.includes(seat)}
      thinking={isThinking(seat)}
      isMe={seat === mySeatId && isPlayer}
      online={onlineOf(seat)}
      compact={compact}
    />
  )

  return (
    <div className="mx-auto flex w-full max-w-[1180px] flex-col gap-3" data-phase={view.phase}>
      {/* 顶部 HUD */}
      <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[#5c3d28]/40 bg-[#fbf7ef] px-4 py-2 text-sm shadow">
        <div className="flex flex-wrap items-center gap-3">
          <span>
            第 <b className="font-mono text-base">{view.round}</b> 副
          </span>
          <span className="rounded bg-gray-200/70 px-2 py-0.5 text-xs text-gray-700">{view.roundsMode === "upgrade" ? "升级赛" : "单局"}</span>
          <span className="inline-flex items-center gap-1 rounded-md bg-gradient-to-r from-red-600 to-rose-500 px-2.5 py-0.5 font-semibold text-white shadow-sm">
            打 {rankLabel(levelRank)}
            {wildcardEnabled ? (
              <span className="ml-1 rounded bg-amber-300 px-1 text-[11px] text-amber-950">♥{rankLabel(levelRank)} 逢人配</span>
            ) : (
              <span className="ml-1 rounded bg-gray-700 px-1 text-[11px] text-gray-100">无逢人配</span>
            )}
          </span>
          <span className="text-xs text-gray-500">{PHASE_LABELS[view.phase] ?? view.phase}</span>
          {ruleTags(rules).map((tag) => (
            <span key={tag} className="rounded-full border border-amber-500/40 bg-amber-50 px-2 py-0.5 text-[11px] text-amber-800">
              {tag}
            </span>
          ))}
        </div>
        <div className="flex items-center gap-4 text-sm">
          <span className="flex items-center gap-1.5">
            <span className="h-2.5 w-2.5 rounded-full bg-red-500" />
            红队 <b className="font-mono">{rankLabel(teamRed)}</b>
          </span>
          <span className="text-gray-400">vs</span>
          <span className="flex items-center gap-1.5">
            <span className="h-2.5 w-2.5 rounded-full bg-blue-600" />
            蓝队 <b className="font-mono">{rankLabel(teamBlue)}</b>
          </span>
        </div>
      </div>

      {/* 牌桌 */}
      <div
        className={`relative rounded-2xl border-4 p-4 shadow-xl transition-colors duration-300 sm:p-6 ${bombFx ? "animate-bomb-shake" : ""}`}
        style={{ borderColor: theme.rim, backgroundImage: theme.bg }}
      >
        {/* 炸弹横幅 */}
        {bombFx && (
          <div key={bombFx.key} className="pointer-events-none absolute inset-x-0 top-2 z-30 flex justify-center">
            <span className="animate-card-pop rounded-full bg-gradient-to-r from-rose-600 via-amber-500 to-rose-600 px-5 py-2 text-lg font-black tracking-wider text-white shadow-[0_0_28px_rgba(251,191,36,0.85)] ring-2 ring-amber-200/80">
              {bombFx.label}
            </span>
          </div>
        )}
        <div className="flex min-h-[400px] flex-col justify-between gap-3 xl:min-h-[460px]">
          {/* 上：队友席位 + 其明牌 */}
          <div className="flex flex-col items-center gap-2">
            {panelFor(topSeat, topSeat === mySeatId && isPlayer ? "队友（我）" : isPlayer ? "队友" : `${TEAM_LABELS[teamOf(topSeat)]} ${numOf(topSeat)} 号`, true)}
            {zoneFor(topSeat)}
            {!isPlayer && !allFourRevealed && topHand.length > 0 && (
              <div className="rounded-lg bg-black/25 px-2 py-1.5">
                <div className="mb-1 text-center text-[11px] text-amber-100/90">
                  {TEAM_LABELS[teamOf(topSeat)]} {numOf(topSeat)} 号手牌
                </div>
                <CardRow cards={sortByStrength(topHand, levelRank)} levelRank={levelRank} size="mini" wildcardEnabled={wildcardEnabled} overlap="[&>*:not(:first-child)]:-ml-4" />
              </div>
            )}
          </div>

          {/* 中：左对手 / 中央出牌区 / 右对手 */}
          <div className="grid grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-3">
            <div className="flex items-center gap-2">
              {panelFor(leftSeat, `${TEAM_LABELS[teamOf(leftSeat)]} ${numOf(leftSeat)} 号`)}
              {zoneFor(leftSeat)}
            </div>
            <div className="flex min-h-[9rem] flex-col items-center justify-center gap-2 rounded-xl bg-black/20 px-3 py-3 text-teal-50 ring-1 ring-white/10" data-center-hub="true">
              {view.lastPlay ? (
                <div className="text-center text-xs text-teal-50/85">
                  当前最大：<b className="text-amber-200">{nameOf(view.lastPlay.seat) || view.lastPlay.seat}</b>
                  <span className="ml-1 rounded bg-teal-400/25 px-1.5 py-0.5 font-semibold">{patternLabel(view.lastPlay.pattern)}</span>
                </div>
              ) : view.phase === "playing" ? (
                <div className="text-center text-xs text-teal-50/80">
                  新圈领出 · 轮到 <b className="text-amber-200">{nameOf(activeSeat) || activeSeat}</b>
                </div>
              ) : (
                <div className="text-xs text-teal-50/60">{PHASE_LABELS[view.phase] ?? view.phase}</div>
              )}
              {view.passCount > 0 && <div className="text-xs text-teal-50/70">已不出 {view.passCount} 家</div>}
              {(view.phase === "tribute" || view.phase === "return_tribute") && canMove && (
                <Button
                  size="sm"
                  onClick={() => selected[0] !== undefined && onAction(view.phase === "tribute" ? { type: "tribute", card: selected[0] } : { type: "return_tribute", card: selected[0] })}
                  disabled={!canConfirmTribute}
                >
                  {view.phase === "tribute" ? "确认进贡" : "确认还贡"}
                </Button>
              )}
              {!iAmActive && canMove && view.phase !== "finished" && <div className="text-xs text-teal-50/70">等待其他玩家…</div>}
              {!isPlayer && spectatorView === "hidden" && view.phase !== "finished" && (
                <div className="text-xs text-teal-50/80">当前已隐藏手牌，可在上方切换红队或蓝队视角</div>
              )}
            </div>
            <div className="flex items-center gap-2">
              {zoneFor(rightSeat)}
              {panelFor(rightSeat, `${TEAM_LABELS[teamOf(rightSeat)]} ${numOf(rightSeat)} 号`)}
            </div>
          </div>

          {/* 下：我的出牌区 + 席位 + 排序 */}
          {zoneFor(bottomSeat)}
          <div className="grid grid-cols-[minmax(0,1fr)_auto] items-end gap-3">
            <div>
              {panelFor(bottomSeat, isPlayer ? "我" : `${TEAM_LABELS[teamOf(bottomSeat)]} ${numOf(bottomSeat)} 号（视角）`)}
              {!isPlayer && bottomHand.length > 0 && (
                <div className="mt-1 text-[11px] text-amber-100/90">
                  {TEAM_LABELS[teamOf(bottomSeat)]} {numOf(bottomSeat)} 号手牌
                </div>
              )}
            </div>
            <div className="flex items-center gap-1 rounded-lg bg-black/25 p-1 text-xs text-teal-50">
              <button
                type="button"
                onClick={() => setSort("strength")}
                className={`rounded px-2.5 py-1 ${sort === "strength" ? "bg-teal-50 text-teal-900 shadow" : "hover:bg-white/10"}`}
              >
                按级牌
              </button>
              <button
                type="button"
                onClick={() => setSort("rank")}
                className={`rounded px-2.5 py-1 ${sort === "rank" ? "bg-teal-50 text-teal-900 shadow" : "hover:bg-white/10"}`}
              >
                按点数
              </button>
            </div>
          </div>
        </div>
      </div>

      {/* 战术耳语条：仅在辅助开启且本人是玩家时出现 */}
      {assistEnabled && isPlayer && (assist || engineLines.length > 0 || hintLoading) && (
        <div className="flex flex-wrap items-center gap-2 rounded-full border border-emerald-200/70 bg-emerald-50/80 px-3 py-1.5 text-[11px] text-emerald-900 shadow-sm" data-assist="whisper">
          {engineLines.length > 0 ? (
            <EngineBadge engine={engineHint?.engine} depth={engineHint?.depth} loading={false} />
          ) : (
            <EngineBadge engine="掼蛋引擎" loading={false} />
          )}
          {hintLoading && engineLines.length === 0 && <span className="animate-pulse text-emerald-800/75">推演中…</span>}
          {assist && (
            <span className="rounded-full bg-white/80 px-2 py-0.5 font-mono text-emerald-800 ring-1 ring-emerald-200">
              炸×{assist.digest.bombs} · 配×{assist.digest.wilds} · 大小王×{assist.digest.bigJokers + assist.digest.smallJokers}
            </span>
          )}
          {engineLines.length > 0 ? (
            <span className="flex flex-wrap items-center gap-1">
              {engineLines.slice(0, 3).map((entry, i) => (
                <button
                  key={`${entry.type}-${i}`}
                  type="button"
                  onClick={() => {
                    setSelectedHintIdx(i)
                    applyHint(entry)
                  }}
                  aria-pressed={i === activeHintIdx}
                  className={`rounded-full border px-2.5 py-0.5 transition ${
                    i === activeHintIdx ? "border-emerald-600 bg-emerald-700 text-white shadow" : "border-emerald-200/80 bg-white/85 hover:border-emerald-400 hover:bg-white"
                  }`}
                >
                  <span className="font-medium">{entry.line.label}</span>
                  {entry.line.reason && <span className={`ml-1 ${i === activeHintIdx ? "text-emerald-100" : "text-emerald-800/70"}`}>· {entry.line.reason}</span>}
                </button>
              ))}
            </span>
          ) : assist?.recommendation ? (
            <span className="truncate">
              建议：<span className="font-medium">{assist.recommendation.label}</span>
              <span className="ml-1 text-emerald-800/75">（{assist.recommendation.reason}）</span>
            </span>
          ) : (
            !hintLoading && <span className="text-emerald-800/70">当前没有合适的出牌建议</span>
          )}
          {engineLines.length === 0 && assist?.recommendation && (assist.recommendation.cardIds.length > 0 || assist.recommendation.action.type === "pass") && (
            <button
              type="button"
              onClick={() => setSelected(assist.recommendation!.action.type === "pass" ? [] : [...assist.recommendation!.cardIds])}
              className="ml-auto rounded-full bg-emerald-700 px-2.5 py-0.5 font-medium text-white shadow hover:bg-emerald-800"
            >
              {assist.recommendation.action.type === "pass" ? "清空选中（建议不出）" : "选推荐牌"}
            </button>
          )}
          {engineLines.length > 0 && activeHint && (
            <button
              type="button"
              onClick={() => applyHint(activeHint)}
              className="ml-auto rounded-full bg-emerald-700 px-2.5 py-0.5 font-medium text-white shadow hover:bg-emerald-800"
            >
              {activeHint.type === "pass" ? "清空选中（建议不出）" : "选推荐牌"}
            </button>
          )}
        </div>
      )}

      {/* 手牌坞（四家明牌模式下已在下方完整展示，不重复渲染） */}
      {(isPlayer || !allFourRevealed) && (
      <div className="rounded-2xl border border-[#5c3d28]/40 bg-[#fbf7ef] p-3 shadow" data-hand-dock="true">
        <div className="mb-2 flex flex-wrap items-center justify-between gap-1 text-xs text-gray-500">
          <span className="flex flex-wrap items-center gap-1.5">
            <span>
              {isPlayer ? "我的手牌" : `${TEAM_LABELS[teamOf(bottomSeat)]} ${numOf(bottomSeat)} 号手牌`}
              <b className="ml-1 font-mono text-gray-700">{sorted.length}</b> 张{selected.length > 0 && <span> · 已选 {selected.length}</span>}
            </span>
            {selectedPreview && (
              <span
                data-selection-preview="true"
                className={`rounded-full px-2 py-0.5 text-[11px] font-medium ${
                  selectedPreview.ok ? "bg-emerald-100 text-emerald-800" : "bg-rose-100 text-rose-700"
                }`}
              >
                {selectedPreview.text}
              </span>
            )}
          </span>
          <span>{isPlayer ? (wildcardEnabled ? "点击选牌，再点取消；红桃级牌为“配”" : "点击选牌，再点取消") : "观战视角：仅展示当前队伍手牌"}</span>
        </div>
        {isPlayer && canMove && view.phase === "playing" && range.tools}
        {sorted.length === 0 ? (
          <p className="py-3 text-center text-sm text-gray-500">
            {isPlayer ? "无手牌" : spectatorView === "hidden" ? "当前已隐藏手牌，可在上方切换红队或蓝队视角" : "该席位暂无可展示的手牌"}
          </p>
        ) : (
          <div className={`flex flex-col gap-1 ${handRows.length === 2 ? "pb-5 pt-5" : "pt-5"} overflow-x-auto px-1`}>
            {handRows.map((row, i) => (
              <div key={i} className="flex items-end [&>*:not(:first-child)]:-ml-6 sm:[&>*:not(:first-child)]:-ml-7">
                {row.map((c) => {
                  const idx = orderIndex.get(c.id) ?? 0
                  return (
                  <CardFace
                    key={`${dealKey}-${c.id}`}
                    card={c}
                    levelRank={levelRank}
                    size="hand"
                    wildcardEnabled={wildcardEnabled}
                    selected={selected.includes(c.id)}
                    spring
                    dealDelay={Math.min(idx * 18, 360)}
                    recommended={recommendedIds.has(c.id)}
                    className={`animate-card-deal ${range.anchor === c.id ? "range-anchor" : ""}`}
                    onClick={selectable(c) ? () => view.phase === "playing" ? range.pick(c.id, () => toggle(c)) : toggle(c) : undefined}
                    dimmed={canMove && (view.phase === "tribute" || view.phase === "return_tribute") && eligible.size > 0 && !eligible.has(c.id)}
                  />
                  )
                })}
              </div>
            ))}
          </div>
        )}
        {isPlayer && canMove && view.phase === "playing" && (
          <div className="hand-actions" data-play-controls="true">
            <Button variant="secondary" disabled={!canPass} onClick={() => onAction({ type: "pass" })}>不出</Button>
            <Button disabled={!canPlay} onClick={() => onAction({ type: "play", cards: selected })}>出牌 · {selected.length} 张</Button>
          </div>
        )}
      </div>
      )}

      {/* 本副已出牌总览（始终展开，无需点击） */}
      <div className="rounded-2xl border border-[#5c3d28]/40 bg-[#fbf7ef] p-3 shadow" data-played-panel="true">
        <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
          <h3 className="text-sm font-semibold text-gray-900">本副已出牌总览</h3>
          <span className="text-[11px] text-gray-500">
            本副已出 <b className="font-mono text-gray-700">{totalPlayed}</b> 张 · 共 <b className="font-mono text-gray-700">{history.length}</b> 手
          </span>
        </div>

        {/* 余量记牌盘：15 列 */}
        <div className="overflow-x-auto pb-1">
          <div className="grid min-w-[600px] grid-cols-[repeat(15,minmax(0,1fr))] gap-1">
            {rankLedger.map((col) => {
              const remain = Math.max(0, col.total - col.played)
              const exhausted = remain === 0
              const isLevel = col.rank === levelRank
              const tone =
                col.rank === 16
                  ? "border-rose-300 bg-rose-50 text-rose-800"
                  : col.rank === 15
                    ? "border-indigo-300 bg-indigo-50 text-indigo-800"
                    : isLevel
                      ? "border-amber-400 bg-amber-50 text-amber-900 ring-1 ring-amber-300"
                      : "border-gray-200 bg-white text-gray-700"
              return (
                <div key={col.rank} data-rank-col={col.rank} className={`rounded-lg border px-1 py-1 text-center ${tone} ${exhausted ? "opacity-50" : ""}`}>
                  <div className="flex items-center justify-center gap-0.5 text-[11px] font-semibold leading-tight">
                    {rankLabel(col.rank)}
                    {isLevel && <span className="rounded bg-amber-400 px-0.5 text-[9px] font-bold text-amber-950">级</span>}
                  </div>
                  <div className={`mt-0.5 font-mono text-[10px] ${exhausted ? "line-through" : ""}`}>出 {col.played}</div>
                  <div className={`font-mono text-[10px] ${exhausted ? "line-through" : "font-semibold"}`}>余 {remain}</div>
                </div>
              )
            })}
          </div>
        </div>

        {/* 已出牌池：两种视图 */}
        <div className="mt-3 flex flex-wrap items-center justify-between gap-2">
          <span className="text-[11px] text-gray-500">本副全部已出牌池</span>
          <div className="flex items-center gap-1 rounded-lg border border-gray-200 bg-white p-0.5 text-[11px]">
            <button
              type="button"
              onClick={() => setPlayView("order")}
              className={`rounded-md px-2 py-1 ${playView === "order" ? "bg-stone-800 text-white shadow" : "text-gray-600 hover:bg-gray-100"}`}
            >
              按出牌顺序
            </button>
            <button
              type="button"
              onClick={() => setPlayView("grouped")}
              className={`rounded-md px-2 py-1 ${playView === "grouped" ? "bg-stone-800 text-white shadow" : "text-gray-600 hover:bg-gray-100"}`}
            >
              按四家分组
            </button>
          </div>
        </div>

        {history.length === 0 ? (
          <p className="mt-2 rounded-lg border border-dashed border-gray-300 px-3 py-2 text-center text-[11px] text-gray-500">
            本副尚未出牌，打出后的每一张牌都会实时显示在这里
          </p>
        ) : playView === "order" ? (
          <div className="mt-2 max-h-[260px] overflow-y-auto rounded-lg border border-gray-200 bg-white" data-play-view="order">
            {[...history].reverse().map((h, ri) => {
              const n = history.length - ri
              const bomb = isBombPattern(h.pattern)
              return (
                <div key={`${n}-${h.seat}`} className="flex flex-wrap items-center gap-2 border-b border-gray-100 px-3 py-1.5 last:border-0" data-history-row={n}>
                  <span className="font-mono text-[10px] text-gray-400">#{n}</span>
                  <span className={`h-2 w-2 rounded-full ${teamOf(h.seat) === 0 ? "bg-red-500" : "bg-blue-600"}`} />
                  <span className="text-[11px] text-gray-700">{nameOf(h.seat)}</span>
                  <span className={`rounded px-1.5 py-0.5 text-[10px] font-semibold ${bomb ? "bg-gradient-to-r from-amber-500 to-red-500 text-white shadow" : "bg-stone-100 text-stone-700"}`}>
                    {patternLabel(h.pattern)}
                  </span>
                  <div className="ml-auto">
                    <CardRow cards={h.cards} levelRank={levelRank} size="mini" wildcardEnabled={wildcardEnabled} overlap="[&>*:not(:first-child)]:-ml-3" />
                  </div>
                </div>
              )
            })}
          </div>
        ) : (
          <div className="mt-2 grid grid-cols-1 gap-2 md:grid-cols-2" data-play-view="grouped">
            {seats.map((seat) => {
              const played = history.filter((h) => h.seat === seat).flatMap((h) => h.cards)
              return (
                <div key={seat} className={`rounded-xl border-2 bg-white p-2 ${teamOf(seat) === 0 ? "border-red-600/40" : "border-blue-600/40"}`} data-grouped-seat={seat}>
                  <div className="mb-1 flex items-center gap-1.5 text-[11px] font-semibold text-gray-800">
                    <span className={`rounded px-1.5 py-0.5 text-[10px] text-white ${teamOf(seat) === 0 ? "bg-red-600" : "bg-blue-600"}`}>{TEAM_LABELS[teamOf(seat)]}</span>
                    {numOf(seat)} 号 · {nameOf(seat)}
                    <span className="ml-auto font-mono text-gray-500">{played.length} 张</span>
                  </div>
                  {played.length === 0 ? (
                    <p className="py-1 text-[11px] text-gray-400">尚未出牌</p>
                  ) : (
                    <div className="overflow-x-auto pb-1">
                      <CardRow cards={sortByStrength(played, levelRank)} levelRank={levelRank} size="mini" wildcardEnabled={wildcardEnabled} overlap="[&>*:not(:first-child)]:-ml-4" />
                    </div>
                  )}
                </div>
              )
            })}
          </div>
        )}
      </div>

      {/* 四家明牌：all 模式或终局回放 */}
      {allFourRevealed && (
        <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
          {seats.map((seat) => (
            <div key={seat} className={`rounded-xl border-2 bg-[#fbf7ef] p-3 shadow ${teamOf(seat) === 0 ? "border-red-600/50" : "border-blue-600/50"}`}>
              <div className="mb-2 flex items-center gap-2 text-sm font-semibold text-gray-900">
                <span className={`rounded px-1.5 py-0.5 text-[11px] text-white ${teamOf(seat) === 0 ? "bg-red-600" : "bg-blue-600"}`}>{TEAM_LABELS[teamOf(seat)]}</span>
                {numOf(seat)} 号 · {nameOf(seat)}
                {finishRankOf(seat) && <span className="ml-auto text-xs text-amber-700">{finishRankOf(seat)}</span>}
              </div>
              <div className="overflow-x-auto pb-1 pt-1">
                <CardRow cards={sortByStrength(hands[seat] ?? [], levelRank)} levelRank={levelRank} size="mini" wildcardEnabled={wildcardEnabled} overlap="[&>*:not(:first-child)]:-ml-4" />
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  )
}
