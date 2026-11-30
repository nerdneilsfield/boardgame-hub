import { useEffect, useMemo, useRef, useState, type CSSProperties, type ReactNode } from "react"
import { playSound } from "../../audio/sound"
import { Button } from "../../components/Button"
import { useAssist } from "../../store/assist"
import { GUANDAN_THEMES, usePrefs } from "../../store/prefs"
import { botLevelLabel } from "../../utils/botLevels"
import {
  bidLabel,
  bombBanner,
  isBombPattern,
  isRedSuit,
  patternLabel,
  PHASE_LABELS,
  rankLabel,
  shuffleTag,
  sortByRank,
  suitGlyph,
  type DoudizhuAction,
  type DoudizhuCard,
  type DoudizhuHints,
  type DoudizhuSpectatorView,
  type DoudizhuTableAction,
  type DoudizhuTableSeatMeta,
  type DoudizhuView,
  type EngineHint,
  type EngineHintLine,
} from "./model"

// ---------------------------------------------------------------------------
// 扑克牌面（斗地主 / 德州共用，牌桌与教学页都从这里取同一套面子）
// ---------------------------------------------------------------------------

/** 任意一张“面子”只需要花色与点数；id 用于列表 key，可省略。 */
export interface FaceCard {
  id?: number
  suit: DoudizhuCard["suit"]
  rank: number
}

export type FaceCardSize = "hand" | "trick" | "mini" | "board" | "tiny"

const SIZE_CLASS: Record<FaceCardSize, string> = {
  hand: "h-[104px] w-[72px] sm:h-[118px] sm:w-[82px]",
  trick: "h-[84px] w-[58px] sm:h-[94px] sm:w-[66px]",
  mini: "h-[52px] w-[38px]",
  board: "h-[72px] w-[48px] sm:h-[108px] sm:w-[76px]",
  tiny: "h-9 w-[26px]",
}

const CORNER_CLASS: Record<FaceCardSize, string> = {
  hand: "text-base sm:text-lg",
  trick: "text-sm sm:text-base",
  mini: "text-[11px]",
  board: "text-sm sm:text-base",
  tiny: "text-[8px]",
}

const EMBLEM_CLASS: Record<FaceCardSize, string> = {
  hand: "text-3xl sm:text-4xl",
  trick: "text-2xl sm:text-3xl",
  mini: "text-base",
  board: "text-2xl sm:text-3xl",
  tiny: "text-[10px]",
}

const JOKER_EMBLEM_CLASS: Record<FaceCardSize, string> = {
  hand: "h-11 w-11 sm:h-12 sm:w-12",
  trick: "h-9 w-9",
  mini: "h-5 w-5",
  board: "h-8 w-8 sm:h-10 sm:w-10",
  tiny: "h-3.5 w-3.5",
}

const BACK_PATTERN =
  "bg-[radial-gradient(circle_at_30%_20%,rgba(255,255,255,0.3),transparent_44%),repeating-linear-gradient(45deg,rgba(255,255,255,0.12)_0_2px,transparent_2px_5px),repeating-linear-gradient(-45deg,rgba(0,0,0,0.16)_0_2px,transparent_2px_5px)]"

function InvertedCorner({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <span className={`absolute bottom-0.5 right-1 rotate-180 leading-none ${className ?? ""}`} aria-hidden>
      {children}
    </span>
  )
}

/** 大小王中央的冠冕徽记：纯内联 SVG，绝无小丑牌表情。 */
function JokerEmblem({ big, size }: { big: boolean; size: FaceCardSize }) {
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
function CourtWatermark({ label, suit, red, size }: { label: string; suit: string; red: boolean; size: FaceCardSize }) {
  const letter = size === "hand" || size === "board" ? "text-2xl sm:text-3xl" : size === "trick" ? "text-xl" : size === "tiny" ? "text-[9px]" : "text-sm"
  const glyph = size === "hand" || size === "board" ? "text-base" : size === "trick" ? "text-sm" : size === "tiny" ? "text-[7px]" : "text-[10px]"
  return (
    <span
      className={`pointer-events-none absolute left-1/2 top-1/2 flex -translate-x-1/2 -translate-y-1/2 flex-col items-center justify-center rounded-[3px] border ${
        red ? "border-red-400/35 bg-gradient-to-b from-white/55 to-transparent" : "border-amber-700/30 bg-gradient-to-b from-white/55 to-transparent"
      } ${size === "tiny" ? "gap-0 px-0 py-0" : size === "mini" ? "gap-0 px-0.5 py-0.5" : "gap-0.5 px-2 py-1"}`}
      aria-hidden
      data-court="true"
    >
      <span className={`${letter} font-black leading-none ${red ? "text-red-500/30" : "text-slate-700/25"}`}>{label}</span>
      <span className={`${glyph} leading-none ${red ? "text-red-500/35" : "text-slate-700/25"}`}>{suit}</span>
    </span>
  )
}

interface PlayingCardFaceProps {
  card: FaceCard
  size?: FaceCardSize
  selected?: boolean
  onClick?: () => void
  dimmed?: boolean
  /** 手牌弹簧手感（悬停 / 选中抬起）。 */
  spring?: boolean
  /** 发牌错峰延迟。 */
  dealDelay?: number
  className?: string
}

/** 标准豪华扑克牌面：清晰点数 + 宫廷内框 + 竖排大小王 + SVG 冠冕。 */
export function PlayingCardFace({
  card,
  size = "mini",
  selected = false,
  onClick,
  dimmed = false,
  spring = false,
  dealDelay,
  className = "",
}: PlayingCardFaceProps) {
  const red = isRedSuit(card.suit)
  const joker = card.suit === "J"
  const bigJoker = joker && card.rank === 16
  const label = rankLabel(card.rank)
  const suit = suitGlyph(card.suit)
  const isCourt = !joker && (card.rank === 11 || card.rank === 12 || card.rank === 13)
  const isAce = !joker && card.rank === 14
  const interactive = !!onClick
  const corner = CORNER_CLASS[size]
  const cornerSuit = size === "tiny" ? "text-[7px]" : size === "mini" ? "text-[10px]" : "text-sm"
  const tone = bigJoker
    ? "from-rose-50 via-white to-amber-50 ring-1 ring-rose-300/70 text-rose-800"
    : joker
      ? "from-indigo-50/60 via-white to-slate-50 ring-1 ring-slate-300/80 text-indigo-900"
      : "from-white to-[#faf8f4]"

  const jokerCorner = (prefix: string) => (
    <span
      className={`flex flex-col items-center font-bold leading-[1.05] ${corner} ${
        bigJoker ? "text-rose-600 drop-shadow-[0_1px_0_rgba(251,191,36,0.55)]" : "text-indigo-900"
      }`}
      data-joker-corner={prefix}
    >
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
      className={`relative shrink-0 overflow-hidden rounded-[7px] border bg-white text-left shadow-md transition-all duration-150 ${SIZE_CLASS[size]} ${
        selected ? "-translate-y-5 z-10 border-amber-400 shadow-lg ring-2 ring-amber-400" : "border-gray-300"
      } ${
        interactive ? "cursor-pointer hover:-translate-y-2 hover:z-20 hover:shadow-xl" : "cursor-default"
      } ${spring ? "card-spring" : ""} ${dimmed ? "opacity-40" : ""} ${red ? "text-red-600" : "text-gray-900"} ${className}`}
    >
      {/* data-card-face 的白底由 index.css 兜底，渐变放在内层，主题反色时仍是实体白牌。 */}
      <span className={`pointer-events-none absolute inset-0 bg-gradient-to-b ${tone}`} aria-hidden />
      <span className="pointer-events-none absolute inset-x-1 top-0 h-px bg-white/80" aria-hidden />
      {/* 中央：王牌冠冕 / A 大花色 / JQK 宫廷框 / 其余花色水印 */}
      {joker ? (
        <span className="pointer-events-none absolute inset-0 flex items-center justify-center">
          <JokerEmblem big={bigJoker} size={size} />
        </span>
      ) : isAce ? (
        <span className={`pointer-events-none absolute inset-0 flex items-center justify-center font-bold ${EMBLEM_CLASS[size]} ${red ? "text-red-500/35" : "text-slate-800/25"}`} aria-hidden>
          {suit}
        </span>
      ) : isCourt ? (
        <CourtWatermark label={label} suit={suit} red={red} size={size} />
      ) : (
        <span className={`pointer-events-none absolute inset-0 flex items-center justify-center font-bold ${EMBLEM_CLASS[size]} ${red ? "text-red-500/25" : "text-gray-800/20"}`} aria-hidden>
          {suit}
        </span>
      )}
      {/* 左上角标：王牌竖排「大/小 + 王」，其余点数 + 花色 */}
      <span className="absolute left-1 top-0.5">
        {joker ? (
          jokerCorner("tl")
        ) : (
          <span className={`block font-bold leading-none ${corner} ${red ? "text-red-600" : "text-gray-900"}`}>
            <span className="block">{label}</span>
            <span className={`block ${cornerSuit}`}>{suit}</span>
          </span>
        )}
      </span>
      {/* 右下倒置角标 */}
      {joker ? (
        <InvertedCorner>{jokerCorner("br")}</InvertedCorner>
      ) : (
        <InvertedCorner className={`font-bold ${corner} ${red ? "text-red-600" : "text-gray-900"}`}>
          <span className="block">{label}</span>
          <span className={`block ${cornerSuit}`}>{suit}</span>
        </InvertedCorner>
      )}
    </button>
  )
}

/** 优雅菱纹牌背；叫分阶段的底牌、对手手牌与已淘汰信息都用它。 */
export function PlayingCardBack({ size = "mini", className = "" }: { size?: FaceCardSize; className?: string }) {
  return (
    <div
      data-card-back="true"
      aria-label="牌背"
      className={`relative shrink-0 overflow-hidden rounded-[6px] border-2 border-[#f2e4c4] bg-[#7f1d1d] shadow-md ${SIZE_CLASS[size]} ${className}`}
    >
      <span className={`pointer-events-none absolute inset-[3px] rounded-[3px] border border-amber-200/45 ${BACK_PATTERN}`} aria-hidden />
      <span className="absolute inset-0 flex items-center justify-center">
        <svg viewBox="0 0 32 32" className="h-1/2 w-1/2 text-amber-200/85" aria-hidden>
          <path d="M16 3 L26 16 L16 29 L6 16 Z" fill="none" stroke="currentColor" strokeWidth="1.4" />
          <path d="M16 8 L21 16 L16 24 L11 16 Z" fill="currentColor" opacity="0.55" />
        </svg>
      </span>
    </div>
  )
}

/** 重叠排列的一行静态牌（出牌区、明牌、教学页）。 */
export function PlayingCardRow({
  cards,
  size = "mini",
  overlap = "[&>*:not(:first-child)]:-ml-4",
  className = "",
}: {
  cards: FaceCard[]
  size?: FaceCardSize
  overlap?: string
  className?: string
}) {
  return (
    <div className={`flex items-end ${overlap} ${className}`}>
      {cards.map((card, i) => (
        <PlayingCardFace key={card.id ?? `${card.suit}-${card.rank}-${i}`} card={card} size={size} />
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

// ---------------------------------------------------------------------------
// 席位与出牌区
// ---------------------------------------------------------------------------

function SeatPlayZone({
  seat,
  action,
  isLeading,
  fly,
}: {
  seat: string
  action: DoudizhuTableAction | null
  isLeading: boolean
  fly?: { x: string; y: string; key: number } | null
}) {
  if (!action) return null
  if (action.type === "pass") {
    return (
      <div className="flex justify-center" data-play-zone={seat} data-play-kind="pass">
        <span className="rounded-full bg-black/40 px-3 py-1 text-xs font-semibold text-teal-50/90 ring-1 ring-white/15">不出</span>
      </div>
    )
  }
  const cards = action.cards ?? []
  if (cards.length === 0) return null
  const bomb = isBombPattern(action.pattern)
  return (
    <div
      className={`flex max-w-full flex-col items-center gap-1 rounded-lg px-1.5 py-1 transition-all ${
        isLeading ? "bg-amber-400/10 ring-1 ring-amber-300/80 shadow-[0_0_16px_rgba(251,191,36,0.4)]" : "opacity-75"
      }`}
      data-play-zone={seat}
      data-play-kind="play"
      data-play-leading={isLeading ? "true" : "false"}
    >
      {action.pattern && (
        <span className={`rounded px-1.5 py-0.5 text-[10px] font-semibold ${bomb ? "bg-gradient-to-r from-amber-500 to-red-500 text-white shadow" : "bg-teal-400/25 text-teal-50"}`}>
          {patternLabel(action.pattern)}
        </span>
      )}
      <div key={fly?.key} className={isLeading && fly ? "animate-trick-fly" : undefined} style={fly ? ({ "--fly-x": fly.x, "--fly-y": fly.y } as CSSProperties) : undefined}>
        <div className="max-w-full overflow-x-auto pb-0.5">
          <PlayingCardRow cards={cards} size="trick" overlap="[&>*:not(:first-child)]:-ml-5" />
        </div>
      </div>
    </div>
  )
}

interface SeatPanelProps {
  seatId: string
  seatNumber: number
  isLandlord: boolean
  /** 地主是否已确定；未确定前显示「待定」而不是「农民」。 */
  roleKnown: boolean
  name: string
  botPill?: string
  count: number
  isMe: boolean
  active: boolean
  thinking: boolean
  online: boolean | null
  bid?: number
  showBid: boolean
  revealed?: DoudizhuCard[]
  compact?: boolean
}

function SeatPanel({
  seatId,
  seatNumber,
  isLandlord,
  roleKnown,
  name,
  botPill,
  count,
  isMe,
  active,
  thinking,
  online,
  bid,
  showBid,
  revealed = [],
  compact,
}: SeatPanelProps) {
  return (
    <div
      data-seat={seatId}
      data-role={isLandlord ? "landlord" : roleKnown ? "farmer" : "pending"}
      data-active={active ? "true" : "false"}
      className={`relative rounded-xl border px-3 py-2 shadow-md backdrop-blur ${
        active ? "border-amber-300 bg-amber-50/95 ring-2 ring-amber-300" : "border-white/20 bg-white/90"
      } ${isMe ? "outline outline-2 outline-blue-400" : ""} ${compact ? "min-w-[8.5rem]" : "min-w-[10rem]"}`}
    >
      <div className="flex flex-wrap items-center gap-1.5">
        {isLandlord ? (
          <span className="inline-flex items-center gap-1 rounded bg-gradient-to-r from-amber-300 via-yellow-400 to-amber-500 px-1.5 py-0.5 text-[11px] font-bold text-amber-950 shadow-sm ring-1 ring-amber-200" data-role-badge="landlord">
            <span aria-hidden>👑</span>地主
          </span>
        ) : roleKnown ? (
          <span className="inline-flex items-center gap-1 rounded bg-emerald-600 px-1.5 py-0.5 text-[11px] font-semibold text-white" data-role-badge="farmer">
            <span className="h-1.5 w-1.5 rounded-full bg-white/80" aria-hidden />
            农民
          </span>
        ) : (
          <span className="inline-flex items-center gap-1 rounded bg-gray-200 px-1.5 py-0.5 text-[11px] font-semibold text-gray-600" data-role-badge="pending">
            待定
          </span>
        )}
        {isMe && <span className="rounded bg-blue-100 px-1 text-[11px] text-blue-700">我</span>}
        {showBid && bid !== undefined && (
          <span className={`rounded px-1.5 py-0.5 text-[11px] font-semibold ${bid > 0 ? "bg-amber-100 text-amber-800" : "bg-gray-100 text-gray-600"}`} data-bid={seatId}>
            {bidLabel(bid)}
          </span>
        )}
      </div>
      <div className="mt-0.5 flex items-baseline gap-1.5">
        <span className="truncate text-sm font-medium text-gray-900">{name}</span>
        {botPill && <span className="shrink-0 rounded bg-stone-200/80 px-1.5 py-px text-[10px] text-stone-600">{botPill}</span>}
      </div>
      <div className="mt-0.5 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[11px] text-gray-600">
        <span className="inline-flex items-center gap-1 rounded bg-emerald-900/10 px-1.5 py-0.5 font-mono">
          <span className="inline-block h-3 w-2 rounded-[2px] border border-red-800/40 bg-[repeating-linear-gradient(45deg,#b91c1c_0_2px,#ef4444_2px_4px)]" aria-hidden />
          余 {count} 张
        </span>
        {online !== null && <span className={online ? "text-emerald-700" : "text-gray-400"}>{online ? "在线" : "离线"}</span>}
      </div>
      {revealed.length > 0 && (
        <div className="mt-1 max-w-[15rem] overflow-x-auto pb-1 pt-1" data-revealed-seat={seatId}>
          <PlayingCardRow cards={sortByRank(revealed)} size="tiny" overlap="[&>*:not(:first-child)]:-ml-3" />
        </div>
      )}
      {(active || thinking) && (
        <span
          className={`absolute -top-2.5 right-2 rounded-full px-2 py-0.5 text-[11px] font-semibold shadow ${
            thinking ? "animate-pulse bg-amber-400 text-amber-950" : "bg-amber-300 text-amber-950"
          }`}
        >
          {thinking ? "思考中…" : "行动中"}
        </span>
      )}
      <span className="absolute -left-2 -top-2 flex h-5 w-5 items-center justify-center rounded-full bg-gray-900 text-[10px] font-bold text-white shadow">{seatNumber}</span>
    </div>
  )
}

// ---------------------------------------------------------------------------
// 牌桌
// ---------------------------------------------------------------------------

interface DoudizhuTableProps {
  view: DoudizhuView
  /** 后端 legalActions 原值；斗地主下为 DoudizhuHints 对象。 */
  legalActions: unknown
  /** 我的席位；观战 / 回放传空串。 */
  mySeatId: string
  canMove: boolean
  seatsMeta?: DoudizhuTableSeatMeta[]
  /** 观战者明牌模式；hidden 隐藏，landlord / peasants / all 均展示后端下发的明牌。 */
  spectatorView?: DoudizhuSpectatorView
  thinkingSeats?: string[]
  /** Wave 2 引擎接线；关闭战辅时整条提示条不渲染。 */
  engineHint?: EngineHint | null
  hintLoading?: boolean
  onAction: (action: DoudizhuAction) => void
}

function hintActionText(action: Record<string, unknown> | undefined): string {
  if (!action) return "提示"
  const type = String(action.type ?? "")
  if (type === "play") {
    const cards = action.cards
    return Array.isArray(cards) ? `出 ${cards.length} 张` : "出牌"
  }
  if (type === "pass") return "不出"
  if (type === "bid") return bidLabel(Number(action.score)) || "叫分"
  return type
}

function outcomeOf(view: DoudizhuView, seats: string[]): { title: string; detail: string } | null {
  if (view.phase !== "finished") return null
  const landlord = view.landlord
  if (!landlord) return { title: "本局结束", detail: "地主尚未确定" }
  const counts = view.handCounts ?? {}
  const landlordEmpty = (counts[landlord] ?? 1) === 0
  const farmers = seats.filter((seat) => seat !== landlord)
  const farmerOut = farmers.some((seat) => (counts[seat] ?? 1) === 0)
  if (!landlordEmpty && !farmerOut) return { title: "本局结束", detail: "等待终局结果同步" }
  const landlordWon = landlordEmpty
  if (landlordWon) {
    const extra = view.spring ? "春天 ×2 · " : ""
    return { title: "地主获胜", detail: `${extra}${view.baseScore * view.multiplier} 分入账` }
  }
  const extra = view.antiSpring ? "反春天 ×2 · " : ""
  return { title: "农民获胜", detail: `${extra}两位农民联手守住了胜利` }
}

export function DoudizhuTable({
  view,
  legalActions,
  mySeatId,
  canMove,
  seatsMeta = [],
  spectatorView,
  thinkingSeats = [],
  engineHint,
  hintLoading = false,
  onAction,
}: DoudizhuTableProps) {
  const themeKey = usePrefs((s) => s.guandanTableTheme)
  const theme = GUANDAN_THEMES[themeKey] ?? GUANDAN_THEMES.emerald
  const assistEnabled = useAssist((s) => s.enabled)
  const hints: DoudizhuHints | null =
    legalActions && typeof legalActions === "object" && !Array.isArray(legalActions) ? (legalActions as DoudizhuHints) : null

  const seats = view.seats ?? []
  const isPlayer = seats.indexOf(mySeatId) >= 0
  const bottomSeat = isPlayer ? mySeatId : view.landlord && seats.includes(view.landlord) ? view.landlord : (seats[0] ?? "")
  const bottomIndex = Math.max(0, seats.indexOf(bottomSeat))
  const leftSeat = seats[(bottomIndex + 2) % 3] ?? ""
  const rightSeat = seats[(bottomIndex + 1) % 3] ?? ""
  const landlord = view.landlord ?? ""
  const phase = view.phase
  const activeSeat = view.activePlayers[0] ?? ""
  const iAmActive = canMove && view.activePlayers.includes(bottomSeat)

  const [selected, setSelected] = useState<number[]>([])
  const [playView, setPlayView] = useState<"order" | "grouped">("order")
  const [hintPick, setHintPick] = useState<number | null>(null)
  const [popKey, setPopKey] = useState(0)
  const [bombFx, setBombFx] = useState<{ key: string; label: string } | null>(null)
  const bombTimer = useRef<number>(0)

  // 最近一手变化：重连首帧不补放动画。
  const lastPlayKey = view.lastPlay
    ? `${view.lastPlay.seat}:${view.lastPlay.cards.map((c) => c.id).join(",")}:${view.lastPlay.pattern.type}`
    : ""
  const prevPlayKey = useRef<string | null>(null)
  useEffect(() => {
    if (prevPlayKey.current === null) {
      prevPlayKey.current = lastPlayKey
      return
    }
    if (lastPlayKey === prevPlayKey.current) return
    prevPlayKey.current = lastPlayKey
    setPopKey((k) => k + 1)
    if (view.lastPlay && isBombPattern(view.lastPlay.pattern)) {
      setBombFx({ key: `${lastPlayKey}:${Date.now()}`, label: bombBanner(view.lastPlay.pattern) })
      window.clearTimeout(bombTimer.current)
      bombTimer.current = window.setTimeout(() => setBombFx(null), 1500)
    }
  }, [lastPlayKey, view.lastPlay])
  useEffect(() => () => window.clearTimeout(bombTimer.current), [])

  // 底牌揭晓：一声轻巧的翻牌。
  const kittyKey = `${landlord}:${(view.kitty ?? []).map((c) => c.id).join(",")}`
  const prevKitty = useRef<string | null>(null)
  useEffect(() => {
    if (prevKitty.current === null) {
      prevKitty.current = kittyKey
      return
    }
    if (kittyKey === prevKitty.current) return
    prevKitty.current = kittyKey
    if (landlord && (view.kitty?.length ?? 0) > 0) playSound("card_flip")
  }, [kittyKey, landlord, view.kitty])

  // 重发 / 重新发牌时错峰出牌动画。
  const dealRef = useRef<{ redeal: number; len: number } | null>(null)
  const [dealKey, setDealKey] = useState(0)
  useEffect(() => {
    const len = view.hand?.length ?? 0
    const prev = dealRef.current
    if (prev && (prev.redeal !== view.redealCount || (prev.len === 0 && len > 0))) setDealKey((k) => k + 1)
    dealRef.current = { redeal: view.redealCount, len }
  }, [view.redealCount, view.hand])

  useEffect(() => {
    setSelected([])
    setHintPick(null)
  }, [view.hand, view.phase, view.landlord])

  const metaOf = (seat: string) => seatsMeta.find((m) => m.seatId === seat)
  const nameOf = (seat: string) => {
    const meta = metaOf(seat)
    if (meta?.type === "bot") return meta.nickname || "Bot"
    return meta?.nickname || seat
  }
  const botPillOf = (seat: string) => {
    const meta = metaOf(seat)
    if (meta?.type !== "bot") return undefined
    return `Bot·${botLevelLabel(meta.botLevel)}`
  }
  const onlineOf = (seat: string) => {
    const meta = metaOf(seat)
    if (!meta || meta.type === "bot") return null
    return meta.online ?? true
  }
  const isThinking = (seat: string) => metaOf(seat)?.type === "bot" && thinkingSeats.includes(seat)
  const numOf = (seat: string) => Math.max(1, seats.indexOf(seat) + 1)
  const activeName = nameOf(activeSeat) || activeSeat || "下一位"

  // 玩家看自己的手牌；观战者只展示后端明确下发的明牌。
  const hideSpectatorHands = !isPlayer && spectatorView === "hidden"
  const revealed = (seat: string): DoudizhuCard[] =>
    hideSpectatorHands || seat === bottomSeat ? [] : (view.hands?.[seat] ?? [])
  const bottomHand = isPlayer ? (view.hand ?? []) : hideSpectatorHands ? [] : (view.hands?.[bottomSeat] ?? [])
  const anyHandRevealed = seats.some((seat) => (view.hands?.[seat]?.length ?? 0) > 0)
  const spectatorModeLabel =
    spectatorView === "landlord"
      ? "地主明牌"
      : spectatorView === "peasants"
        ? "农民明牌"
        : spectatorView === "all"
          ? "全明"
          : spectatorView === "hidden"
            ? "隐藏明牌"
            : "公开明牌"
  const sorted = useMemo(() => sortByRank(bottomHand), [bottomHand])
  const handRows = splitRows(sorted)
  const dealOrder = new Map(sorted.map((c, i) => [c.id, i] as const))

  const allowedBids = hints?.allowedBids ?? [0, 1, 2, 3]
  const selectable = isPlayer && canMove && phase === "playing"
  const toggle = (card: DoudizhuCard) => {
    if (!selectable) return
    playSound("card_select")
    setSelected((prev) => (prev.includes(card.id) ? prev.filter((id) => id !== card.id) : [...prev, card.id]))
  }
  const canPlay = iAmActive && phase === "playing" && selected.length > 0
  const canPass = iAmActive && phase === "playing" && !!hints?.canPass

  const act = (action: DoudizhuAction) => {
    if (action.type === "play") playSound("card_play", { count: Math.max(1, action.cards.length) })
    else if (action.type === "pass") playSound("card_pass")
    else playSound("card_select")
    onAction(action)
  }

  // 本圈每席动作：优先 tablePlays，旧回放缺省时按 lastPlay 兜底。
  const tableActionOf = (seat: string): DoudizhuTableAction | null => {
    const direct = view.tablePlays?.[seat]
    if (direct && (direct.type === "pass" || (direct.cards?.length ?? 0) > 0)) return direct
    if (view.lastPlay?.seat === seat) return { type: "play", cards: view.lastPlay.cards, pattern: view.lastPlay.pattern }
    return null
  }
  const flyFor = (seat: string): { x: string; y: string; key: number } => {
    const rel = (seats.indexOf(seat) - bottomIndex + 3) % 3
    const value = rel === 0 ? { x: "0px", y: "36px" } : rel === 1 ? { x: "44px", y: "0px" } : { x: "-44px", y: "0px" }
    return { ...value, key: popKey }
  }
  const zoneFor = (seat: string) => (
    <SeatPlayZone
      seat={seat}
      action={tableActionOf(seat)}
      isLeading={view.lastPlay?.seat === seat}
      fly={view.lastPlay?.seat === seat ? flyFor(seat) : null}
    />
  )

  const panelFor = (seat: string, compact = false) => (
    <SeatPanel
      seatId={seat}
      seatNumber={numOf(seat)}
      isLandlord={!!landlord && seat === landlord}
      roleKnown={!!landlord}
      name={nameOf(seat)}
      botPill={botPillOf(seat)}
      count={view.handCounts?.[seat] ?? revealed(seat).length}
      isMe={seat === mySeatId && isPlayer}
      active={view.activePlayers.includes(seat)}
      thinking={isThinking(seat)}
      online={onlineOf(seat)}
      bid={view.bids?.[seat]}
      showBid={phase === "bidding"}
      revealed={revealed(seat)}
      compact={compact}
    />
  )

  // ---- 已出牌总览 ----
  const baseHistory = view.playHistory ?? []
  const history =
    baseHistory.length > 0
      ? baseHistory
      : view.lastPlay
        ? [{ seat: view.lastPlay.seat, cards: view.lastPlay.cards, pattern: view.lastPlay.pattern }]
        : []
  const totalPlayed = history.reduce((n, item) => n + item.cards.length, 0)
  const playedCounts: Record<number, number> = {}
  for (const item of history) for (const card of item.cards) playedCounts[card.rank] = (playedCounts[card.rank] ?? 0) + 1
  const rankLedger = [16, 15, 2, 14, 13, 12, 11, 10, 9, 8, 7, 6, 5, 4, 3].map((rank) => ({
    rank,
    total: rank >= 15 ? 1 : 4,
    played: playedCounts[rank] ?? 0,
  }))

  const tagList: string[] = []
  if (view.bombsPlayed > 0) tagList.push(`💣 炸弹 ×2${view.bombsPlayed > 1 ? `（${view.bombsPlayed} 次）` : ""}`)
  if (view.spring) tagList.push("春天 ×2")
  if (view.antiSpring) tagList.push("反春天 ×2")
  const shuffle = shuffleTag(view.shuffleMode)
  if (shuffle) tagList.push(shuffle)
  if (view.redealCount > 0) tagList.push(`重发 ${view.redealCount} 次`)

  const kittyRevealed = !!landlord && (view.kitty?.length ?? 0) > 0
  const outcome = outcomeOf(view, seats)

  // ---- 引擎耳语（关闭战辅时整条 DOM 都不存在） ----
  const hintLines = (engineHint?.lines ?? []).slice(0, 3)
  const hintAction = hintPick !== null ? engineHint?.lines[hintPick]?.action : undefined
  const hintScore = hintAction && hintAction.type === "bid" ? Number(hintAction.score) : null
  const hintPass = hintAction?.type === "pass"
  const applyHint = (line: EngineHintLine, index: number) => {
    setHintPick(index)
    if (line.action.type === "play" && Array.isArray(line.action.cards)) {
      const ids = line.action.cards.map(Number).filter((n) => Number.isFinite(n))
      if (ids.length > 0) setSelected(ids)
    } else if (line.action.type === "pass") {
      setSelected([])
    }
  }

  return (
    <div className="mx-auto flex w-full max-w-[1180px] flex-col gap-3" data-phase={phase} data-game="doudizhu">
      {/* 顶部 HUD：底牌 + 底分倍数 + 牌局标签 */}
      <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-[#5c3d28]/40 bg-[#fbf7ef] px-4 py-2 text-sm shadow">
        <div className="flex flex-wrap items-center gap-3">
          <span className="flex items-center gap-2" data-kitty="true" data-kitty-revealed={kittyRevealed ? "true" : "false"}>
            <span className="text-xs font-semibold text-gray-700">底牌</span>
            <span className="flex gap-1">
              {kittyRevealed
                ? view.kitty.map((card) => (
                    <span key={card.id} className="animate-card-pop">
                      <PlayingCardFace card={card} size="mini" />
                    </span>
                  ))
                : [0, 1, 2].map((i) => <PlayingCardBack key={i} size="mini" />)}
            </span>
            <span className="text-[11px] text-gray-500">{kittyRevealed ? "已明牌" : "待揭晓"}</span>
          </span>
          <span
            className="inline-flex items-center gap-1.5 rounded-full bg-gradient-to-r from-amber-300 via-amber-400 to-yellow-500 px-3 py-1 font-semibold text-amber-950 shadow-[inset_0_1px_0_rgba(255,255,255,0.55),0_2px_10px_rgba(245,158,11,0.45)] ring-1 ring-amber-200"
            data-score-pill="true"
          >
            底分 <b className="font-mono">{view.baseScore}</b>
            <span className="text-amber-700/70">·</span>
            倍数 <b className="font-mono text-base">×{view.multiplier}</b>
          </span>
          <span className="rounded bg-gray-200/70 px-2 py-0.5 text-xs text-gray-700">{PHASE_LABELS[phase] ?? phase}</span>
          {tagList.map((tag) => (
            <span key={tag} className="rounded-full border border-rose-400/40 bg-rose-50 px-2 py-0.5 text-[11px] text-rose-800">
              {tag}
            </span>
          ))}
        </div>
        <div className="flex items-center gap-2 text-xs">
          {landlord ? (
            <span className="flex items-center gap-1 text-gray-800">
              <span aria-hidden>👑</span>地主 <b>{nameOf(landlord)}</b>
            </span>
          ) : (
            <span className="text-gray-500">尚未确定地主</span>
          )}
          <span className="text-gray-300">|</span>
          <span className="text-gray-500">
            {seats.length} 人 · {view.highestBid > 0 ? `最高叫 ${view.highestBid} 分` : "尚无人叫分"}
          </span>
        </div>
      </div>

      {/* 3 人绒布牌桌 */}
      <div
        className={`relative rounded-2xl border-4 p-3 shadow-xl transition-colors duration-300 sm:p-6 ${bombFx ? "animate-bomb-shake" : ""}`}
        style={{ borderColor: theme.rim, backgroundImage: theme.bg }}
      >
        {bombFx && (
          <div key={bombFx.key} className="pointer-events-none absolute inset-x-0 top-2 z-30 flex justify-center">
            <span className="animate-card-pop rounded-full bg-gradient-to-r from-rose-600 via-amber-500 to-rose-600 px-5 py-2 text-lg font-black tracking-wider text-white shadow-[0_0_28px_rgba(251,191,36,0.85)] ring-2 ring-amber-200/80">
              {bombFx.label}
            </span>
          </div>
        )}

        <div className="flex min-h-[420px] flex-col justify-between gap-3">
          {/* 左对手 / 中央 / 右对手 */}
          <div className="flex flex-col gap-3 sm:grid sm:grid-cols-[auto_minmax(0,1fr)_auto] sm:items-center">
            <div className="order-2 flex flex-wrap items-center justify-center gap-2 sm:order-1">
              {panelFor(leftSeat)}
              {zoneFor(leftSeat)}
            </div>

            <div
              className="order-1 mx-auto flex min-h-[11rem] w-full max-w-[34rem] flex-col items-center justify-center gap-2 rounded-xl bg-black/25 px-3 py-3 text-center text-teal-50 ring-1 ring-white/10 sm:order-2"
              data-center-hub="true"
            >
              {phase === "bidding" && (
                <>
                  <div className="text-sm font-semibold text-amber-200" data-bidding-status="true">
                    {view.highestBid > 0 ? `当前最高 ${view.highestBid} 分` : "尚无人叫分"}
                  </div>
                  <div className="text-xs text-teal-50/85">轮到 <b className="text-amber-200">{activeName}</b> 叫分</div>
                  {canMove && (
                    <div className="mt-1 flex flex-wrap justify-center gap-2" data-bid-controls="true">
                      {[0, 1, 2, 3].map((score) => {
                        const allowed = allowedBids.includes(score)
                        const highlighted = hintScore === score || (score === 0 && hintPass)
                        return (
                          <button
                            key={score}
                            type="button"
                            disabled={!iAmActive || !allowed}
                            onClick={() => act({ type: "bid", score: score as 0 | 1 | 2 | 3 })}
                            className={`rounded-lg border px-4 py-1.5 text-sm font-semibold shadow-sm transition-all active:scale-95 disabled:cursor-not-allowed disabled:opacity-40 ${
                              score === 0
                                ? "border-gray-300 bg-white text-gray-700 hover:bg-gray-50"
                                : "border-amber-400 bg-gradient-to-b from-amber-300 to-amber-500 text-amber-950 hover:from-amber-200"
                            } ${highlighted ? "ring-2 ring-emerald-500 ring-offset-2 ring-offset-transparent" : ""}`}
                          >
                            {score === 0 ? "不叫" : `${score} 分`}
                          </button>
                        )
                      })}
                    </div>
                  )}
                </>
              )}

              {phase === "playing" && (
                <>
                  {view.lastPlay ? (
                    <div className="text-center text-xs text-teal-50/85">
                      当前最大：<b className="text-amber-200">{nameOf(view.lastPlay.seat) || view.lastPlay.seat}</b>
                      <span className="ml-1 rounded bg-teal-400/25 px-1.5 py-0.5 font-semibold">{patternLabel(view.lastPlay.pattern)}</span>
                    </div>
                  ) : (
                    <div className="text-center text-xs text-teal-50/80">
                      新一圈领出 · 轮到 <b className="text-amber-200">{activeName}</b>
                    </div>
                  )}
                  {view.passCount > 0 && <div className="text-xs text-teal-50/70">已不出 {view.passCount} 家</div>}
                  {canMove && (
                    <div className="mt-1 flex flex-wrap justify-center gap-2" data-play-controls="true">
                      <Button size="sm" onClick={() => act({ type: "play", cards: selected })} disabled={!canPlay}>
                        出牌{selected.length > 0 ? `（${selected.length} 张）` : ""}
                      </Button>
                      <Button size="sm" variant="secondary" onClick={() => act({ type: "pass" })} disabled={!canPass}>
                        不出
                      </Button>
                      <Button size="sm" variant="ghost" onClick={() => setSelected([])} disabled={selected.length === 0}>
                        清空选中
                      </Button>
                    </div>
                  )}
                </>
              )}

              {phase === "finished" && outcome && (
                <div data-outcome="true">
                  <p className="text-xl font-black tracking-wide text-amber-200">{outcome.title}</p>
                  <p className="mt-1 text-xs text-teal-50/85">{outcome.detail}</p>
                </div>
              )}

              {!iAmActive && phase !== "finished" && (
                <div className="text-xs text-teal-50/70">等待 {activeName} 行动…</div>
              )}
            </div>

            <div className="order-3 flex flex-wrap items-center justify-center gap-2">
              {zoneFor(rightSeat)}
              {panelFor(rightSeat)}
            </div>
          </div>

          {/* 下：我 / 视角席位 */}
          <div className="flex flex-col items-center gap-2">
            {zoneFor(bottomSeat)}
            {panelFor(bottomSeat)}
          </div>
        </div>
      </div>

      {/* 战术耳语条：仅在辅助开启且本人是玩家时出现 */}
      {assistEnabled && isPlayer && (
        <div className="flex flex-wrap items-center gap-2 rounded-full border border-emerald-200/70 bg-emerald-50/80 px-3 py-1.5 text-[11px] text-emerald-900 shadow-sm" data-assist="engine-whisper">
          <span className="rounded-full bg-white/80 px-2 py-0.5 font-mono text-emerald-800 ring-1 ring-emerald-200" data-engine-meta="true">
            {engineHint?.engine || "引擎"}
            {engineHint?.depth ? ` · d${engineHint.depth}` : ""}
          </span>
          {hintLoading && <span className="text-emerald-800/75">提示计算中…</span>}
          {!hintLoading && hintLines.length === 0 && <span className="text-emerald-800/70">暂无引擎提示</span>}
          {hintLines.map((line, i) => (
            <button
              key={i}
              type="button"
              onClick={() => applyHint(line, i)}
              data-assist-option={i}
              className={`inline-flex max-w-full items-center gap-1 truncate rounded-full border border-emerald-200/80 bg-white/85 px-2.5 py-0.5 text-left transition hover:border-emerald-400 hover:bg-white ${
                hintPick === i ? "ring-2 ring-emerald-500" : ""
              }`}
            >
              <span className="font-medium">{line.label || hintActionText(line.action)}</span>
              {line.reason && <span className="truncate text-emerald-800/70">· {line.reason}</span>}
            </button>
          ))}
        </div>
      )}

      {/* 手牌坞 */}
      <div className="rounded-2xl border border-[#5c3d28]/40 bg-[#fbf7ef] p-3 shadow" data-hand-dock="true">
        <div className="mb-2 flex flex-wrap items-center justify-between gap-1 text-xs text-gray-500">
          <span>
            {isPlayer ? "我的手牌" : `${nameOf(bottomSeat)} 的手牌 · ${spectatorModeLabel}`}
            <b className="ml-1 font-mono text-gray-700">{sorted.length}</b> 张
            {selected.length > 0 && <span> · 已选 {selected.length}</span>}
          </span>
          <span>
            {isPlayer
              ? phase === "bidding"
                ? "叫分结束后才能出牌"
                : phase === "finished"
                  ? "本局已结束"
                  : "点击选牌，再点取消；每次选牌都有轻响"
              : hideSpectatorHands
                ? "当前观战视角已隐藏明牌，可切换为全明视角"
                : `观战视角：${spectatorModeLabel}，仅展示后端公开的明牌`}
          </span>
        </div>
        {sorted.length === 0 ? (
          <p className="py-3 text-center text-sm text-gray-500">
            {isPlayer
              ? "无手牌"
              : hideSpectatorHands
                ? "当前观战视角已隐藏明牌"
                : anyHandRevealed
                  ? `当前视角（${spectatorModeLabel}）未展示该席位的手牌`
                  : "该席位暂无可展示的手牌"}
          </p>
        ) : (
          <div className={`flex flex-col gap-1 ${handRows.length === 2 ? "pb-5 pt-5" : "pt-5"} overflow-x-auto px-1`}>
            {handRows.map((row, rowIndex) => (
              <div key={rowIndex} className="flex items-end [&>*:not(:first-child)]:-ml-6 sm:[&>*:not(:first-child)]:-ml-7">
                {row.map((card) => {
                  const index = dealOrder.get(card.id) ?? 0
                  return (
                    <PlayingCardFace
                      key={`${dealKey}-${card.id}`}
                      card={card}
                      size="hand"
                      selected={selected.includes(card.id)}
                      spring
                      dealDelay={Math.min(index * 18, 360)}
                      className="animate-card-deal"
                      onClick={selectable ? () => toggle(card) : undefined}
                    />
                  )
                })}
              </div>
            ))}
          </div>
        )}
      </div>

      {/* 本局已出牌总览（始终展开，无折叠） */}
      <div className="rounded-2xl border border-[#5c3d28]/40 bg-[#fbf7ef] p-3 shadow" data-played-panel="true">
        <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
          <h3 className="text-sm font-semibold text-gray-900">本局已出牌总览</h3>
          <span className="text-[11px] text-gray-500">
            本局已出 <b className="font-mono text-gray-700">{totalPlayed}</b> 张 · 共 <b className="font-mono text-gray-700">{history.length}</b> 手
          </span>
        </div>

        {/* 54 张记牌盘：15 列 */}
        <div className="overflow-x-auto pb-1">
          <div className="grid min-w-[600px] grid-cols-[repeat(15,minmax(0,1fr))] gap-1">
            {rankLedger.map((col) => {
              const remain = Math.max(0, col.total - col.played)
              const exhausted = remain === 0
              const tone =
                col.rank === 16
                  ? "border-rose-300 bg-rose-50 text-rose-800"
                  : col.rank === 15
                    ? "border-indigo-300 bg-indigo-50 text-indigo-800"
                    : "border-gray-200 bg-white text-gray-700"
              return (
                <div key={col.rank} data-rank-col={col.rank} className={`rounded-lg border px-1 py-1 text-center ${tone} ${exhausted ? "opacity-50" : ""}`}>
                  <div className="text-[11px] font-semibold leading-tight">{rankLabel(col.rank)}</div>
                  <div className={`mt-0.5 font-mono text-[10px] ${exhausted ? "line-through" : ""}`}>出 {col.played}</div>
                  <div className={`font-mono text-[10px] ${exhausted ? "line-through" : "font-semibold"}`}>余 {remain}</div>
                </div>
              )
            })}
          </div>
        </div>

        <div className="mt-3 flex flex-wrap items-center justify-between gap-2">
          <span className="text-[11px] text-gray-500">本局全部已出牌池</span>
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
              按三家分组
            </button>
          </div>
        </div>

        {history.length === 0 ? (
          <p className="mt-2 rounded-lg border border-dashed border-gray-300 px-3 py-2 text-center text-[11px] text-gray-500">
            本局尚未出牌，打出后的每一张牌都会实时显示在这里
          </p>
        ) : playView === "order" ? (
          <div className="mt-2 max-h-[260px] overflow-y-auto rounded-lg border border-gray-200 bg-white" data-play-view="order">
            {[...history].reverse().map((item, reverseIndex) => {
              const n = history.length - reverseIndex
              const bomb = isBombPattern(item.pattern)
              return (
                <div key={`${n}-${item.seat}`} className="flex flex-wrap items-center gap-2 border-b border-gray-100 px-3 py-1.5 last:border-0" data-history-row={n}>
                  <span className="font-mono text-[10px] text-gray-400">#{n}</span>
                  <span className={`h-2 w-2 rounded-full ${item.seat === landlord ? "bg-amber-500" : "bg-emerald-500"}`} />
                  <span className="text-[11px] text-gray-700">{nameOf(item.seat)}</span>
                  <span className={`rounded px-1.5 py-0.5 text-[10px] font-semibold ${bomb ? "bg-gradient-to-r from-amber-500 to-red-500 text-white shadow" : "bg-stone-100 text-stone-700"}`}>
                    {patternLabel(item.pattern)}
                  </span>
                  <div className="ml-auto">
                    <PlayingCardRow cards={item.cards} size="mini" overlap="[&>*:not(:first-child)]:-ml-3" />
                  </div>
                </div>
              )
            })}
          </div>
        ) : (
          <div className="mt-2 grid grid-cols-1 gap-2 md:grid-cols-3" data-play-view="grouped">
            {seats.map((seat) => {
              const played = history.filter((item) => item.seat === seat).flatMap((item) => item.cards)
              const isLandlord = seat === landlord
              return (
                <div
                  key={seat}
                  className={`rounded-xl border-2 bg-white p-2 ${isLandlord ? "border-amber-400/70" : "border-emerald-600/40"}`}
                  data-grouped-seat={seat}
                >
                  <div className="mb-1 flex items-center gap-1.5 text-[11px] font-semibold text-gray-800">
                    <span className={`rounded px-1.5 py-0.5 text-[10px] text-white ${isLandlord ? "bg-amber-600" : "bg-emerald-600"}`}>
                      {isLandlord ? "地主" : "农民"}
                    </span>
                    {numOf(seat)} 号 · {nameOf(seat)}
                    <span className="ml-auto font-mono text-gray-500">{played.length} 张</span>
                  </div>
                  {played.length === 0 ? (
                    <p className="py-1 text-[11px] text-gray-400">尚未出牌</p>
                  ) : (
                    <div className="overflow-x-auto pb-1">
                      <PlayingCardRow cards={sortByRank(played)} size="mini" overlap="[&>*:not(:first-child)]:-ml-3" />
                    </div>
                  )}
                </div>
              )
            })}
          </div>
        )}
      </div>
    </div>
  )
}
