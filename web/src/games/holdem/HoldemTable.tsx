import { useEffect, useRef, useState } from "react"
import { playSound } from "../../audio/sound"
import { Button } from "../../components/Button"
import { useAssist } from "../../store/assist"
import { GUANDAN_THEMES, usePrefs } from "../../store/prefs"
import { botLevelLabel } from "../../utils/botLevels"
import { PlayingCardBack, PlayingCardFace } from "../doudizhu/DoudizhuTable"
import {
  actionLabel,
  bestHandName,
  formatChips,
  isAllIn,
  isEliminated,
  isFolded,
  phaseLabel,
  playerBet,
  playerChips,
  playerOf,
  potBreakdown,
  showdownWinners,
  streetLabel,
  type EngineHint,
  type EngineHintLine,
  type HoldemAction,
  type HoldemActionRecord,
  type HoldemCard,
  type HoldemHints,
  type HoldemSpectatorView,
  type HoldemTableSeatMeta,
  type HoldemView,
} from "./model"

// 5 人对手位在竖屏也能避开中央公共牌：三上两下，并完全落在椭圆形边框内。
const TOP_LEFT = { left: "19%", top: "20%" }
const TOP_CENTER = { left: "50%", top: "14%" }
const TOP_RIGHT = { left: "81%", top: "20%" }
const LOWER_LEFT = { left: "18%", top: "74%" }
const LOWER_RIGHT = { left: "82%", top: "74%" }
const BOTTOM_SLOT = { left: "50%", top: "88%" }

/** 对手席位分布：1 人坐顶中，2–3 人沿顶弧展开，4 人起补下方两翼。 */
function opponentSlots(count: number): { left: string; top: string }[] {
  if (count <= 0) return []
  if (count === 1) return [TOP_CENTER]
  if (count === 2) return [TOP_LEFT, TOP_RIGHT]
  if (count === 3) return [TOP_LEFT, TOP_CENTER, TOP_RIGHT]
  if (count === 4) return [TOP_LEFT, TOP_RIGHT, LOWER_LEFT, LOWER_RIGHT]
  if (count === 5) return [TOP_LEFT, TOP_CENTER, TOP_RIGHT, LOWER_LEFT, LOWER_RIGHT]
  return Array.from({ length: count }, (_, i) => {
    const angle = ((90 + (i + 1) * 360 / (count + 1)) * Math.PI) / 180
    return { left: `${Math.round(50 + 40 * Math.cos(angle))}%`, top: `${Math.round(48 + 38 * Math.sin(angle))}%` }
  })
}

const QUICK_SIZES = [
  { id: "half", label: "1/2 底池", fraction: 0.5 },
  { id: "twoThirds", label: "2/3 底池", fraction: 2 / 3 },
  { id: "pot", label: "底池", fraction: 1 },
  { id: "double", label: "2x", fraction: -1 },
] as const

function hintActionText(action: Record<string, unknown> | undefined): string {
  const type = String(action?.type ?? "")
  if (type === "fold") return "弃牌"
  if (type === "check") return "过牌"
  if (type === "call") return "跟注"
  if (type === "raise") return "加注"
  if (type === "bet") return "下注"
  if (type === "all_in" || type === "allin") return "全下"
  return type || "提示"
}

function actionTone(action: string): string {
  if (action === "fold" || action === "muck") return "bg-gray-100 text-gray-600"
  if (action === "all_in" || action === "allin") return "bg-rose-100 text-rose-700"
  if (action === "raise" || action === "bet" || action === "post") return "bg-amber-100 text-amber-800"
  if (action === "win") return "bg-emerald-100 text-emerald-800"
  return "bg-sky-100 text-sky-800"
}

interface SeatCardProps {
  seatId: string
  seatNumber: number
  name: string
  botPill?: string
  chips: number
  bet: number
  isMe: boolean
  isDealer: boolean
  isSmallBlind: boolean
  isBigBlind: boolean
  inHand: boolean
  active: boolean
  thinking: boolean
  folded: boolean
  allIn: boolean
  eliminated: boolean
  online: boolean | null
  cards: HoldemCard[]
  faceUp: boolean
}

function SeatCard({
  seatId,
  seatNumber,
  name,
  botPill,
  chips,
  bet,
  isMe,
  isDealer,
  isSmallBlind,
  isBigBlind,
  inHand,
  active,
  thinking,
  folded,
  allIn,
  eliminated,
  online,
  cards,
  faceUp,
}: SeatCardProps) {
  const status = eliminated ? "eliminated" : folded ? "folded" : allIn ? "all_in" : inHand ? "active" : "waiting"
  const dim = eliminated || folded
  return (
    <div
      data-holdem-seat={seatId}
      data-seat-status={status}
      data-allin={allIn ? "true" : "false"}
      data-folded={folded ? "true" : "false"}
      className={`relative w-[6rem] rounded-xl border px-2.5 py-1.5 shadow-md backdrop-blur transition-all sm:w-[9.5rem] ${
        allIn
          ? "border-rose-400 bg-rose-50/95 shadow-[0_0_18px_rgba(244,63,94,0.5)]"
          : active
            ? "border-amber-300 bg-amber-50/95 ring-2 ring-amber-300"
            : "border-white/20 bg-white/90"
      } ${dim ? "opacity-60" : ""} ${eliminated ? "grayscale" : ""} ${isMe ? "outline outline-2 outline-blue-400" : ""}`}
    >
      <div className="flex items-center gap-1">
        {isDealer && (
          <span className="inline-flex h-4 w-4 items-center justify-center rounded-full bg-gray-900 font-mono text-[10px] font-bold text-white shadow" data-dealer="true" title="庄位">
            D
          </span>
        )}
        {isSmallBlind && <span className="rounded bg-sky-100 px-1 text-[9px] font-bold text-sky-700">SB</span>}
        {isBigBlind && <span className="rounded bg-amber-100 px-1 text-[9px] font-bold text-amber-800">BB</span>}
        {isMe && <span className="rounded bg-blue-100 px-1 text-[10px] text-blue-700">我</span>}
        {inHand && !allIn && <span className="h-1.5 w-1.5 rounded-full bg-emerald-500" aria-label="仍在牌局" />}
        {online !== null && <span className={`ml-auto text-[9px] ${online ? "text-emerald-700" : "text-gray-400"}`}>{online ? "在线" : "离线"}</span>}
      </div>
      <div className="mt-0.5 flex items-baseline gap-1">
        <span className="truncate text-xs font-semibold text-gray-900">{name}</span>
        {botPill && <span className="shrink-0 rounded bg-stone-200/80 px-1 py-px text-[9px] text-stone-600">{botPill}</span>}
      </div>
      <div className="mt-0.5 flex flex-wrap items-center gap-x-1.5 gap-y-0.5 text-[10px]">
        <span className="inline-flex items-center gap-0.5 rounded bg-amber-900/10 px-1 py-0.5 font-mono font-semibold text-amber-900" data-chips="true">
          <span aria-hidden>🪙</span>
          {formatChips(chips)}
        </span>
        {bet > 0 && (
          <span className="rounded bg-sky-900/10 px-1 py-0.5 font-mono text-sky-900" data-street-bet="true">
            下注 {formatChips(bet)}
          </span>
        )}
      </div>
      {(folded || allIn || eliminated) && (
        <div className="mt-0.5 flex flex-wrap items-center gap-1">
          {folded && <span className="rounded bg-gray-200 px-1 py-0.5 text-[9px] font-semibold text-gray-600">已弃牌</span>}
          {allIn && <span className="rounded bg-rose-600 px-1.5 py-0.5 text-[9px] font-bold text-white shadow">全下 ALL-IN</span>}
          {eliminated && <span className="rounded bg-gray-700 px-1 py-0.5 text-[9px] text-gray-100">已淘汰</span>}
        </div>
      )}
      <div className="mt-1 flex gap-0.5" data-hole-cards={faceUp ? "revealed" : "hidden"}>
        {faceUp && cards.length > 0
          ? cards.slice(0, 2).map((card, i) => (
              <PlayingCardFace key={card.id ?? `${card.suit}-${card.rank}-${i}`} card={card} size="tiny" />
            ))
          : [0, 1].map((i) => <PlayingCardBack key={i} size="tiny" />)}
      </div>
      {thinking && (
        <span className="absolute -top-2.5 right-2 animate-pulse rounded-full bg-amber-400 px-2 py-0.5 text-[10px] font-semibold text-amber-950 shadow">
          思考中…
        </span>
      )}
      <span className="absolute -left-2 -top-2 flex h-4 w-4 items-center justify-center rounded-full bg-gray-900 text-[9px] font-bold text-white shadow">{seatNumber}</span>
    </div>
  )
}

interface HoldemTableProps {
  view: HoldemView
  /** 后端 legalActions 原值；德州下为 HoldemHints 对象。 */
  legalActions: unknown
  /** 我的席位；观战 / 回放传空串。 */
  mySeatId: string
  canMove: boolean
  seatsMeta?: HoldemTableSeatMeta[]
  /** 观战者明牌模式；all 时若后端提供底牌则全部翻开。 */
  spectatorView?: HoldemSpectatorView
  thinkingSeats?: string[]
  /** Wave 2 引擎接线；关闭战辅时整条提示条不渲染。 */
  engineHint?: EngineHint | null
  hintLoading?: boolean
  onAction: (action: HoldemAction) => void
}

export function HoldemTable({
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
}: HoldemTableProps) {
  const themeKey = usePrefs((s) => s.guandanTableTheme)
  const theme = GUANDAN_THEMES[themeKey] ?? GUANDAN_THEMES.emerald
  const assistEnabled = useAssist((s) => s.enabled)
  const hints: HoldemHints | null =
    legalActions && typeof legalActions === "object" && !Array.isArray(legalActions) ? (legalActions as HoldemHints) : null

  const seats = view.seats ?? []
  const isPlayer = seats.indexOf(mySeatId) >= 0
  const phase = view.phase
  // hidden 观战只在开牌前隐藏；摊牌 / 终局属于公开信息。
  const hideSpectatorHands = !isPlayer && spectatorView === "hidden" && phase !== "showdown" && phase !== "finished"
  const bottomIndex = isPlayer ? seats.indexOf(mySeatId) : 0
  const bottomSeat = seats[bottomIndex] ?? ""
  const opponents = seats.filter((_, index) => index !== bottomIndex)
  const slots = opponentSlots(opponents.length)
  const community = view.community ?? []
  const pot = potBreakdown(view)
  const currentBet = Math.max(0, Math.round(view.currentBet ?? 0))
  const callAmount = Math.max(0, Math.round(hints?.callAmount ?? 0))
  const myPlayer = playerOf(view, bottomSeat)
  const myCards = hideSpectatorHands
    ? []
    : isPlayer
      ? (view.hand ?? [])
      : (view.hands?.[bottomSeat] ?? view.showdown?.revealedHands?.[bottomSeat] ?? myPlayer.holeCards ?? myPlayer.cards ?? [])
  const bestName = bestHandName(view)
  const activeSeat = view.activePlayers[0] ?? ""
  const betting = phase !== "showdown" && phase !== "finished"

  const minTo = Math.max(1, Math.round(hints?.minRaiseTo ?? view.minRaise ?? view.bigBlind ?? 1))
  const maxTo = Math.max(
    minTo,
    Math.round(hints?.maxRaiseTo ?? Math.max(minTo, playerChips(myPlayer) + playerBet(myPlayer))),
  )
  const [raiseTo, setRaiseTo] = useState(minTo)
  const [hintPick, setHintPick] = useState<number | null>(null)
  useEffect(() => {
    setRaiseTo((value) => Math.min(maxTo, Math.max(minTo, value)))
  }, [minTo, maxTo])
  useEffect(() => {
    setHintPick(null)
  }, [view.handNumber, view.phase])

  const clampRaise = (value: number) => Math.min(maxTo, Math.max(minTo, Math.round(value)))
  const sizedRaise = (fraction: number) =>
    fraction < 0 ? clampRaise(Math.max(minTo, currentBet) * 2) : clampRaise(currentBet + Math.round((pot.total + callAmount) * fraction))

  const nameOf = (seat: string) => {
    const meta = seatsMeta.find((m) => m.seatId === seat)
    if (meta?.type === "bot") return meta.nickname || "Bot"
    return meta?.nickname || seat
  }
  const botPillOf = (seat: string) => {
    const meta = seatsMeta.find((m) => m.seatId === seat)
    if (meta?.type !== "bot") return undefined
    return `Bot·${botLevelLabel(meta.botLevel)}`
  }
  const onlineOf = (seat: string) => {
    const meta = seatsMeta.find((m) => m.seatId === seat)
    if (!meta || meta.type === "bot") return null
    return meta.online ?? true
  }
  const isThinking = (seat: string) => {
    const meta = seatsMeta.find((m) => m.seatId === seat)
    return meta?.type === "bot" && thinkingSeats.includes(seat)
  }
  const seatNumber = (seat: string) => Math.max(1, seats.indexOf(seat) + 1)

  const seatCards = (seat: string): { cards: HoldemCard[]; faceUp: boolean } => {
    if (hideSpectatorHands) return { cards: [], faceUp: false }
    const info = playerOf(view, seat)
    const supplied = view.hands?.[seat] ?? view.showdown?.revealedHands?.[seat] ?? info.holeCards ?? info.cards ?? []
    if (seat === bottomSeat) {
      const cards = isPlayer ? (view.hand ?? []) : supplied
      return { cards, faceUp: cards.length > 0 && (phase === "showdown" || phase === "finished" || spectatorView === "all") }
    }
    return { cards: supplied, faceUp: supplied.length > 0 }
  }

  const act = (action: HoldemAction) => {
    if (action.type === "all_in") playSound("chip_allin")
    else if (action.type === "raise" || action.type === "call") playSound("chip_bet")
    else if (action.type === "next_hand") playSound("card_flip")
    onAction(action)
  }

  // 新街发牌：一次轻快的翻牌声。
  const communityKey = `${view.handNumber}:${community.map((c) => c.id ?? `${c.suit}${c.rank}`).join(",")}`
  const prevCommunity = useRef<{ key: string; len: number } | null>(null)
  useEffect(() => {
    const len = community.length
    if (prevCommunity.current === null) {
      prevCommunity.current = { key: communityKey, len }
      return
    }
    if (prevCommunity.current.key === communityKey) return
    const prevLen = prevCommunity.current.len
    prevCommunity.current = { key: communityKey, len }
    if (len > prevLen) playSound("card_flip")
  }, [communityKey, community.length])

  const winners = showdownWinners(view)
  const winByFold = view.showdown?.winByFold === true
  const winnerNames = winners.map((w) => nameOf(w.seat)).filter(Boolean).join("、")
  const winnerWithHand = winners.find((w) => w.handName || w.hand || w.handLabel)
  const winningHand = winByFold
    ? ""
    : winnerWithHand?.handName ?? winnerWithHand?.hand ?? winnerWithHand?.handLabel ?? view.showdown?.handName ?? bestName
  const winAmount = winners.reduce((sum, w) => sum + (w.amount ?? w.won ?? w.pot ?? 0), 0) || view.showdown?.amount || 0
  const showShowdown = phase === "showdown" || (phase === "finished" && (winners.length > 0 || !!view.showdown))
  const canNext = isPlayer && phase === "showdown" && (hints?.canNextHand ?? true)

  const groupedActions: { label: string; items: HoldemActionRecord[] }[] = []
  for (const record of view.handActions ?? []) {
    const label = streetLabel(record.street) || "本手"
    const group = groupedActions.find((g) => g.label === label)
    if (group) group.items.push(record)
    else groupedActions.push({ label, items: [record] })
  }

  const potOdds = callAmount > 0 ? Math.round((callAmount / Math.max(1, pot.total + callAmount)) * 100) : null

  // ---- 引擎耳语（关闭战辅时整条 DOM 都不存在） ----
  const hintLines = (engineHint?.lines ?? []).slice(0, 3)
  const hintAction = hintPick !== null ? engineHint?.lines[hintPick]?.action : undefined
  const hintType = typeof hintAction?.type === "string" ? String(hintAction.type) : ""
  const applyHint = (line: EngineHintLine, index: number) => {
    setHintPick(index)
    const type = String(line.action.type ?? "")
    if (type === "all_in" || type === "allin") {
      setRaiseTo(maxTo)
      return
    }
    if (type === "raise" || type === "bet") {
      const raw = line.action.amount ?? line.action.to ?? line.action.raiseTo
      const amount = Number(raw)
      setRaiseTo(Number.isFinite(amount) ? clampRaise(amount) : maxTo)
    }
  }

  const nextHandButton = (label = "继续下一手 →") => (
    <button
      type="button"
      disabled={!canNext}
      onClick={() => act({ type: "next_hand" })}
      data-next-hand="true"
      className="rounded-lg bg-gradient-to-r from-emerald-600 to-amber-500 px-4 py-1.5 text-sm font-bold text-white shadow-md ring-1 ring-amber-200/60 transition active:scale-95 disabled:cursor-not-allowed disabled:from-gray-300 disabled:to-gray-300"
    >
      {label}
    </button>
  )

  return (
    <div className="mx-auto flex w-full max-w-[1180px] flex-col gap-3" data-phase={phase} data-game="holdem">
      {/* 顶部 HUD */}
      <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[#5c3d28]/40 bg-[#fbf7ef] px-4 py-2 text-sm shadow" data-holdem-hud="true">
        <div className="flex flex-wrap items-center gap-3">
          <span>
            第 <b className="font-mono text-base">{view.handNumber}</b> 手
          </span>
          <span className="rounded bg-gray-200/70 px-2 py-0.5 text-xs text-gray-700">
            盲注 <b className="font-mono">{formatChips(view.smallBlind)}</b>/<b className="font-mono">{formatChips(view.bigBlind)}</b>
          </span>
          <span className="rounded bg-sky-100 px-2 py-0.5 text-xs font-semibold text-sky-800" data-phase-pill="true">
            当前街 {phaseLabel(phase)}
          </span>
          {activeSeat && betting && <span className="text-xs text-gray-500">行动席 {nameOf(activeSeat)}</span>}
        </div>
        <span
          className="inline-flex items-center gap-1.5 rounded-full bg-gradient-to-r from-amber-300 via-amber-400 to-yellow-500 px-3 py-1 font-semibold text-amber-950 shadow-[inset_0_1px_0_rgba(255,255,255,0.55),0_2px_10px_rgba(245,158,11,0.4)] ring-1 ring-amber-200"
          data-total-pot="true"
        >
          总底池 <span aria-hidden>🪙</span>
          <b className="font-mono text-base">{formatChips(pot.total)}</b>
        </span>
      </div>

      {/* 椭圆赌桌 */}
      <div
        className="relative h-[640px] overflow-visible rounded-[48px] border-[8px] shadow-2xl transition-colors duration-300 sm:rounded-[96px]"
        style={{ borderColor: theme.rim, backgroundImage: theme.bg }}
        data-holdem-table="true"
      >
        <div className="pointer-events-none absolute inset-3 rounded-[40px] border border-amber-100/20 sm:rounded-[84px]" aria-hidden />
        <div className="pointer-events-none absolute inset-8 rounded-[32px] bg-black/10 shadow-[inset_0_0_60px_rgba(0,0,0,0.35)] sm:rounded-[72px]" aria-hidden />

        {/* 2–6 个席位：我固定在底部中央，其余沿椭圆外圈分布 */}
        {seats.map((seat, index) => {
          const info = playerOf(view, seat)
          const cards = seatCards(seat)
          const position =
            index === bottomIndex
              ? BOTTOM_SLOT
              : slots[index < bottomIndex ? index : index - 1] ?? BOTTOM_SLOT
          return (
            <div key={seat} className="absolute z-20 -translate-x-1/2 -translate-y-1/2" style={{ left: position.left, top: position.top }}>
              <SeatCard
                seatId={seat}
                seatNumber={seatNumber(seat)}
                name={nameOf(seat)}
                botPill={botPillOf(seat)}
                chips={playerChips(info)}
                bet={playerBet(info)}
                isMe={seat === mySeatId && isPlayer}
                isDealer={seat === view.dealerSeat}
                isSmallBlind={seat === view.smallBlindSeat}
                isBigBlind={seat === view.bigBlindSeat}
                inHand={!isFolded(info) && !isEliminated(info)}
                active={seat === activeSeat && betting}
                thinking={isThinking(seat)}
                folded={isFolded(info)}
                allIn={isAllIn(info)}
                eliminated={isEliminated(info)}
                online={onlineOf(seat)}
                cards={cards.cards}
                faceUp={cards.faceUp}
              />
            </div>
          )
        })}

        {/* 中央：底池、公共牌、摊牌结果 */}
        <div className="relative z-10 mx-auto flex h-full w-full max-w-[430px] flex-col items-center gap-2 px-2 pt-36 sm:pt-40" data-holdem-center="true">
          <div className="flex flex-col items-center rounded-full bg-black/30 px-4 py-1 text-teal-50 ring-1 ring-white/15" data-pot-display="true">
            <span className="text-[11px] text-amber-100/90">
              总底池 <b className="font-mono text-sm text-amber-200">{formatChips(pot.total)}</b>
            </span>
            {pot.sides.length > 0 ? (
              <span className="text-[10px] text-teal-50/75">
                主池 {formatChips(pot.main)} · 边池 {pot.sides.map((amount) => formatChips(amount)).join(" + ")}
              </span>
            ) : (
              <span className="text-[10px] text-teal-50/60">主池 {formatChips(pot.main)}</span>
            )}
          </div>

          <div className="flex items-center justify-center gap-1 sm:gap-1.5" data-community-row="true" data-community-count={community.length}>
            {[0, 1, 2, 3, 4].map((index) => {
              const card = community[index]
              if (card) {
                return (
                  <div key={index} className="animate-card-pop" data-community-card={index}>
                    <PlayingCardFace card={card} size="board" />
                  </div>
                )
              }
              return (
                <div
                  key={index}
                  data-community-slot={index}
                  className="flex h-[72px] w-[48px] items-center justify-center rounded-lg border-2 border-dashed border-amber-200/35 bg-black/10 sm:h-[108px] sm:w-[76px]"
                >
                  <svg viewBox="0 0 24 24" className="h-5 w-5 text-amber-100/25" aria-hidden>
                    <path d="M12 2 L22 12 L12 22 L2 12 Z" fill="none" stroke="currentColor" strokeWidth="1.4" />
                    <path d="M12 6 L18 12 L12 18 L6 12 Z" fill="currentColor" opacity="0.5" />
                  </svg>
                </div>
              )
            })}
          </div>

          <div className="flex flex-wrap items-center justify-center gap-1.5 text-[10px] text-teal-50/80">
            <span className={`rounded-full px-2 py-0.5 ${community.length >= 3 ? "bg-amber-300/30 text-amber-100" : "bg-white/10"}`}>翻牌</span>
            <span className={`rounded-full px-2 py-0.5 ${community.length >= 4 ? "bg-amber-300/30 text-amber-100" : "bg-white/10"}`}>转牌</span>
            <span className={`rounded-full px-2 py-0.5 ${community.length >= 5 ? "bg-amber-300/30 text-amber-100" : "bg-white/10"}`}>河牌</span>
            {currentBet > 0 && <span className="rounded-full bg-sky-300/20 px-2 py-0.5 text-sky-100">本轮下注 {formatChips(currentBet)}</span>}
          </div>

          {showShowdown && (
            <div
              className="animate-modal-in relative z-30 mt-1 w-full rounded-2xl border-2 border-amber-400 bg-gradient-to-br from-amber-100 via-yellow-50 to-emerald-100 p-3 text-center shadow-2xl ring-4 ring-amber-200/50"
              data-showdown="true"
            >
              <div className="text-xl leading-none" aria-hidden>
                🏆
              </div>
              <p className="mt-1 text-sm font-black text-amber-900">{winnerNames ? `${winnerNames} 赢得本手` : "本手摊牌结束"}</p>
              <p className="mt-0.5 text-xs text-emerald-900">
                {winByFold ? "对手全部弃牌，直接收下底池" : winningHand || "摊牌结果"}
                {winAmount > 0 && <> · 赢得 <b className="font-mono">{formatChips(winAmount)}</b> 筹码</>}
              </p>
              {winners.length > 0 && (
                <div className="mt-1 hidden flex-wrap justify-center gap-1 sm:flex">
                  {winners.map((w, i) => (
                    <span key={`${w.seat}-${i}`} className="rounded-full bg-white/75 px-2 py-0.5 text-[10px] text-emerald-900 ring-1 ring-emerald-200" data-showdown-winner={w.seat}>
                      {nameOf(w.seat)}
                      {(w.handName ?? w.hand ?? w.handLabel) ? ` · ${w.handName ?? w.hand ?? w.handLabel}` : ""}
                    </span>
                  ))}
                </div>
              )}
              {isPlayer && phase === "showdown" && <div className="mt-2 flex justify-center">{nextHandButton()}</div>}
            </div>
          )}
        </div>
      </div>

      {/* 战术耳语条：仅在辅助开启且本人是玩家时出现 */}
      {assistEnabled && isPlayer && (
        <div className="flex flex-wrap items-center gap-2 rounded-full border border-emerald-200/70 bg-emerald-50/80 px-3 py-1.5 text-[11px] text-emerald-900 shadow-sm" data-assist="engine-whisper">
          <span className="rounded-full bg-white/80 px-2 py-0.5 font-mono text-emerald-800 ring-1 ring-emerald-200" data-engine-meta="true">
            {engineHint?.engine || "引擎"}
            {engineHint?.depth ? ` · d${engineHint.depth}` : ""}
          </span>
          {potOdds !== null && (
            <span className="rounded-full bg-white/75 px-2 py-0.5 font-mono text-emerald-800 ring-1 ring-emerald-200" data-pot-odds="true">
              底池赔率 {potOdds}%
            </span>
          )}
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

      {/* 底部：我的底牌 + 下注操作 */}
      <div className="rounded-2xl border border-[#5c3d28]/40 bg-[#fbf7ef] p-3 shadow" data-player-dock="true">
        <div className="flex flex-col gap-3 lg:flex-row lg:items-start">
          <div className="flex items-center gap-3">
            <div className="flex gap-1.5">
              {myCards.length > 0
                ? myCards.slice(0, 2).map((card, i) => (
                    <div key={card.id ?? `${card.suit}-${card.rank}-${i}`} className={`${i === 0 ? "-rotate-1" : "rotate-1"} animate-card-pop`} data-hole-card={i}>
                      <PlayingCardFace card={card} size="board" className="shadow-xl" />
                    </div>
                  ))
                : [0, 1].map((i) => <PlayingCardBack key={i} size="board" />)}
            </div>
            <div className="min-w-[7rem]">
              <p className="text-[11px] text-gray-500">{isPlayer ? "我的手牌" : `${nameOf(bottomSeat)} 的底牌`}</p>
              {bestName && (
                <p className="mt-0.5 inline-flex items-center gap-1 rounded-full bg-emerald-100 px-2 py-0.5 text-[11px] font-semibold text-emerald-800 ring-1 ring-emerald-200" data-best-hand="true">
                  当前牌型 <b>{bestName}</b>
                </p>
              )}
              <p className="mt-1 text-xs text-gray-700">
                筹码 <span aria-hidden>🪙</span> <b className="font-mono">{formatChips(playerChips(myPlayer))}</b>
                {playerBet(myPlayer) > 0 && <span className="ml-2 font-mono text-sky-800">本街已下 {formatChips(playerBet(myPlayer))}</span>}
              </p>
            </div>
          </div>

          <div className="flex-1">
            {phase !== "showdown" && phase !== "finished" ? (
              <div data-bet-controls="true">
                <div className="flex flex-wrap items-center gap-2">
                  <span className={hintType === "fold" ? "rounded-md ring-2 ring-emerald-500" : undefined}>
                    <Button variant="danger" size="sm" disabled={!canMove || !hints?.canFold} onClick={() => act({ type: "fold" })}>
                      弃牌
                    </Button>
                  </span>
                  {hints?.canCheck ? (
                    <span className={hintType === "check" ? "rounded-md ring-2 ring-emerald-500" : undefined}>
                      <Button size="sm" disabled={!canMove || !hints?.canCheck} onClick={() => act({ type: "check" })}>
                        过牌
                      </Button>
                    </span>
                  ) : (
                    <span className={hintType === "call" ? "rounded-md ring-2 ring-emerald-500" : undefined}>
                      <Button size="sm" disabled={!canMove || !hints?.canCall} onClick={() => act({ type: "call" })}>
                        跟注 {formatChips(callAmount)}
                      </Button>
                    </span>
                  )}
                  <button
                    type="button"
                    disabled={!canMove || !hints?.canAllIn}
                    onClick={() => act({ type: "all_in" })}
                    data-allin-button="true"
                    className={`rounded-md bg-gradient-to-r from-amber-500 via-orange-500 to-rose-600 px-3 py-1 text-xs font-bold text-white shadow-md ring-1 ring-orange-200/70 transition active:scale-[0.98] disabled:cursor-not-allowed disabled:from-gray-300 disabled:via-gray-300 disabled:to-gray-300 ${
                      hintType === "all_in" || hintType === "allin" ? "ring-2 ring-emerald-500" : ""
                    }`}
                  >
                    全下 ALL-IN
                  </button>
                </div>

                {hints?.canRaise && canMove && (
                  <div className="mt-2 rounded-xl border border-amber-300/80 bg-white/80 p-2" data-raise-panel="true">
                    <div className="flex items-center justify-between text-xs">
                      <span className="text-gray-600">加注至</span>
                      <b className="font-mono text-base text-amber-700" data-raise-readout="true">
                        {formatChips(raiseTo)}
                      </b>
                    </div>
                    <div className="raise-stepper">
                      <button aria-label="加注金额减一" disabled={raiseTo <= minTo} onClick={() => setRaiseTo(clampRaise(raiseTo - 1))}>−</button>
                    <input
                      type="range"
                      min={minTo}
                      max={maxTo}
                      step={1}
                      value={raiseTo}
                      aria-label="加注金额"
                      data-raise-slider="true"
                      onChange={(event) => setRaiseTo(clampRaise(Number(event.target.value)))}
                      className="mt-1 w-full accent-amber-600"
                    />
                      <button aria-label="加注金额加一" disabled={raiseTo >= maxTo} onClick={() => setRaiseTo(clampRaise(raiseTo + 1))}>+</button>
                    </div>
                    <div className="flex justify-between text-xs tabular-nums"><span>最低 {formatChips(minTo)}</span><span>最高 {formatChips(maxTo)}</span></div>
                    <div className="mt-1 flex flex-wrap gap-1">
                      {QUICK_SIZES.map((size) => {
                        const target = sizedRaise(size.fraction)
                        const active = target === raiseTo
                        return (
                          <button
                            key={size.id}
                            type="button"
                            onClick={() => setRaiseTo(target)}
                            data-quick-size={size.id}
                            className={`rounded-full border px-2 py-0.5 text-[10px] font-medium transition ${
                              active ? "border-amber-500 bg-amber-100 text-amber-900" : "border-gray-200 bg-white text-gray-600 hover:border-amber-300"
                            }`}
                          >
                            {size.label}
                          </button>
                        )
                      })}
                    </div>
                    <button
                      type="button"
                      onClick={() => act({ type: "raise", amount: raiseTo })}
                      data-raise-submit="true"
                      className={`mt-1.5 w-full rounded-lg bg-gradient-to-r from-amber-500 to-amber-600 px-3 py-1.5 text-sm font-bold text-white shadow-md transition active:scale-[0.99] hover:from-amber-400 hover:to-amber-500 ${
                        hintType === "raise" || hintType === "bet" ? "ring-2 ring-emerald-500" : ""
                      }`}
                    >
                      加注至 {formatChips(raiseTo)}
                    </button>
                  </div>
                )}

                {!canMove && (
                  <p className="mt-1 text-[11px] text-gray-500">{isPlayer ? "等待其他玩家行动…" : "观战中 · 等待玩家行动…"}</p>
                )}
              </div>
            ) : (
              <div className="flex flex-wrap items-center gap-2">
                {phase === "showdown" && isPlayer && !showShowdown && nextHandButton()}
                {phase === "finished" && <p className="text-xs font-medium text-gray-600">比赛结束 · 冠军已产生</p>}
                {!isPlayer && <p className="text-xs text-gray-500">观战中 · 本手已结束</p>}
                {phase === "showdown" && !isPlayer && <p className="text-xs text-gray-500">摊牌结果已在上方公布</p>}
              </div>
            )}
          </div>
        </div>
      </div>

      {/* 本手行动记录 */}
      <div className="rounded-2xl border border-[#5c3d28]/40 bg-[#fbf7ef] p-3 shadow" data-action-log="true">
        <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
          <h3 className="text-sm font-semibold text-gray-900">本手行动记录</h3>
          <span className="text-[11px] text-gray-500">共 <b className="font-mono text-gray-700">{view.handActions?.length ?? 0}</b> 条</span>
        </div>
        {groupedActions.length === 0 ? (
          <p className="rounded-lg border border-dashed border-gray-300 px-3 py-2 text-center text-[11px] text-gray-500">
            本手还没有下注记录，翻前行动会实时出现在这里
          </p>
        ) : (
          <div className="flex gap-2 overflow-x-auto pb-1">
            {groupedActions.map((group) => (
              <section key={group.label} className="shrink-0 rounded-xl border border-gray-200 bg-white" data-street-log={group.label}>
                <div className="rounded-t-xl bg-stone-800 px-2.5 py-0.5 text-[10px] font-semibold text-white">{group.label}</div>
                <div className="flex min-w-[8.5rem] flex-col gap-1 p-1.5">
                  {group.items.map((record, index) => {
                    const kind = record.type ?? record.action ?? ""
                    return (
                      <span key={`${record.seat}-${index}`} className="flex items-center gap-1 text-[11px]" data-action-entry={kind}>
                        <b className="max-w-[6.5rem] truncate text-gray-800">{nameOf(record.seat)}</b>
                        <span className={`rounded-full px-1.5 py-0.5 font-medium ${actionTone(kind)}`}>{actionLabel(record)}</span>
                      </span>
                    )
                  })}
                </div>
              </section>
            ))}
          </div>
        )}
      </div>
    </div>
  )
}
