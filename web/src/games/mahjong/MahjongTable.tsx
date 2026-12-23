import { useEffect, useMemo, useRef, useState, type ReactNode } from "react"
import { playSound } from "../../audio/sound"
import { Button } from "../../components/Button"
import { useAssist } from "../../store/assist"
import { GUANDAN_THEMES, usePrefs } from "../../store/prefs"
import type { EngineHintPayload, SpectatorViewMode } from "../../net/types"
import { botLevelLabel } from "../../utils/botLevels"
import { MahjongTile, MahjongTileBack, type MahjongTileSize } from "./MahjongTile"
import {
  LENGTH_LABELS,
  MELD_LABELS,
  PHASE_LABELS,
  SUIT_MAN,
  SUIT_PIN,
  SUIT_SOU,
  VARIANT_LABELS,
  WIND_LABELS,
  lengthLabel,
  nextDoraKind,
  reasonLabel,
  selfDrawLabel,
  suitOf,
  tileName,
  type MahjongAction,
  type MahjongActionHints,
  type MahjongDiscard,
  type MahjongHandResult,
  type MahjongMeld,
  type MahjongTile as MahjongTileData,
  type MahjongView,
  type MahjongWaitPreview,
  type MahjongWinRecord,
} from "./model"

export type { MahjongView } from "./model"

export interface MahjongTableSeatMeta {
  seatId: string
  nickname: string
  type?: "human" | "bot"
  online?: boolean
  botLevel?: number
}

interface MahjongTableProps {
  view: MahjongView
  legalActions: unknown
  mySeatId: string
  canMove: boolean
  seatsMeta?: MahjongTableSeatMeta[]
  spectatorView?: SpectatorViewMode
  thinkingSeats?: string[]
  engineHint?: EngineHintPayload | null
  hintLoading?: boolean
  onAction: (action: MahjongAction) => void
}

const SUIT_BIG = [
  { suit: SUIT_MAN, label: "万", glyph: "萬", tone: "text-rose-700" },
  { suit: SUIT_PIN, label: "筒", glyph: "筒", tone: "text-emerald-700" },
  { suit: SUIT_SOU, label: "索", glyph: "索", tone: "text-sky-700" },
] as const

// ---------------------------------------------------------------------------
// 席位 / 牌河 / 副露
// ---------------------------------------------------------------------------

function SeatBadge({
  seatId,
  wind,
  isDealer,
  name,
  botPill,
  score,
  handCount,
  riichi,
  voidSuit,
  won,
  active,
  thinking,
  isMe,
  online,
  compact,
}: {
  seatId: string
  wind: string
  isDealer: boolean
  name: string
  botPill?: string
  score: number
  handCount: number
  riichi: boolean
  voidSuit: number
  won: boolean
  active: boolean
  thinking: boolean
  isMe: boolean
  online: boolean | null
  compact?: boolean
}) {
  return (
    <div
      data-mahjong-seat={seatId}
      data-active={active ? "true" : "false"}
      className={`relative rounded-xl border px-2.5 py-1.5 shadow-md backdrop-blur ${compact ? "min-w-[7.5rem]" : "min-w-[9rem]"} ${
        active ? "border-amber-300 bg-amber-50/95 ring-2 ring-amber-300" : "border-white/25 bg-white/90"
      } ${isMe ? "outline outline-2 outline-blue-400" : ""} ${won ? "opacity-90" : ""}`}
    >
      <div className="flex items-center gap-1.5">
        <span className="inline-flex h-5 w-5 items-center justify-center rounded-full bg-stone-800 font-semibold text-white" data-seat-wind={wind}>
          {wind}
        </span>
        {isDealer && <span className="rounded bg-rose-600 px-1 text-[10px] font-bold text-white" data-dealer="true">庄</span>}
        {riichi && <span className="rounded bg-sky-600 px-1 text-[10px] font-bold text-white" data-riichi="true">立直</span>}
        {isMe && <span className="rounded bg-blue-100 px-1 text-[10px] text-blue-700">我</span>}
        {won && <span className="rounded bg-amber-500 px-1 text-[10px] font-bold text-white" data-won="true">已胡</span>}
        {online !== null && <span className={`ml-auto text-[9px] ${online ? "text-emerald-700" : "text-gray-400"}`}>{online ? "在线" : "离线"}</span>}
      </div>
      <div className="mt-0.5 flex items-baseline gap-1.5">
        <span className="truncate text-sm font-medium text-gray-900">{name}</span>
        {botPill && <span className="shrink-0 rounded bg-stone-200/80 px-1.5 py-px text-[10px] text-stone-600">{botPill}</span>}
      </div>
      <div className="mt-0.5 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[11px] text-gray-600">
        <span className="inline-flex items-center gap-0.5 rounded bg-amber-900/10 px-1.5 py-0.5 font-mono font-semibold text-amber-900" data-score="true">
          {score.toLocaleString("zh-CN")}
        </span>
        <span>手牌 {handCount}</span>
        {voidSuit >= 0 && voidSuit <= 2 && (
          <span className="rounded bg-slate-200 px-1.5 py-0.5 font-semibold text-slate-700" data-void-suit="true">
            缺{["万", "筒", "索"][voidSuit]}
          </span>
        )}
      </div>
      {thinking && (
        <span className="absolute -top-2.5 right-2 animate-pulse rounded-full bg-amber-400 px-2 py-0.5 text-[10px] font-semibold text-amber-950 shadow">思考中…</span>
      )}
    </div>
  )
}

function River({ discards, latestId }: { discards: MahjongDiscard[]; latestId: number | null }) {
  if (discards.length === 0) return <div className="h-6" aria-hidden />
  return (
    <div className="flex flex-wrap gap-[3px]" style={{ width: 6 * 36 + 5 * 3 }} data-river="true">
      {discards.map((d, i) => (
        <MahjongTile
          key={`${d.tile.id}-${i}`}
          tile={d.tile}
          size="river"
          sideways={d.riichi === true}
          claimed={d.claimed === true}
          latest={d.tile.id === latestId}
        />
      ))}
    </div>
  )
}

function MeldTiles({ meld }: { meld: MahjongMeld }) {
  const size: MahjongTileSize = "meld"
  if (meld.type === "angang") {
    return (
      <span className="flex items-end [&>*:not(:first-child)]:-ml-2" data-meld-tiles="angang">
        {meld.tiles.map((t, i) => (i === 0 || i === meld.tiles.length - 1 ? <MahjongTileBack key={t.id} size={size} /> : <MahjongTile key={t.id} tile={t} size={size} />))}
      </span>
    )
  }
  return (
    <span className="flex items-end [&>*:not(:first-child)]:-ml-2" data-meld-tiles={meld.type}>
      {meld.tiles.map((t, i) => {
        const isSource = meld.claimedId === t.id
        const kakanTop = meld.type === "kagang" && i === meld.tiles.length - 1
        return <MahjongTile key={t.id} tile={t} size={size} sideways={isSource || kakanTop} />
      })}
    </span>
  )
}

function MeldRow({ melds, flowers }: { melds: MahjongMeld[]; flowers: MahjongTileData[] }) {
  if (melds.length === 0 && flowers.length === 0) return null
  return (
    <div className="flex flex-wrap items-center justify-center gap-x-2 gap-y-1" data-meld-row="true">
      {melds.map((m, i) => (
        <span key={i} className="inline-flex items-center gap-1 rounded-md bg-black/15 px-1 py-0.5" data-meld-type={m.type} title={MELD_LABELS[m.type] ?? m.type}>
          <MeldTiles meld={m} />
        </span>
      ))}
      {flowers.length > 0 && (
        <span className="inline-flex items-center gap-0.5 rounded-md bg-black/15 px-1 py-0.5" data-flowers="true">
          {flowers.map((f) => (
            <MahjongTile key={f.id} tile={f} size="mini" />
          ))}
        </span>
      )}
    </div>
  )
}

// ---------------------------------------------------------------------------
// 牌桌
// ---------------------------------------------------------------------------

export function MahjongTable({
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
}: MahjongTableProps) {
  const themeKey = usePrefs((s) => s.guandanTableTheme)
  const theme = GUANDAN_THEMES[themeKey] ?? GUANDAN_THEMES.emerald
  const assistEnabled = useAssist((s) => s.enabled)

  const seats = view.seats ?? []
  const rules = view.rules
  const hints: MahjongActionHints | null = legalActions && typeof legalActions === "object" && !Array.isArray(legalActions) ? (legalActions as MahjongActionHints) : null
  const isPlayer = seats.indexOf(mySeatId) >= 0
  const bottomIndex = isPlayer ? seats.indexOf(mySeatId) : 0
  const bottomSeat = seats[bottomIndex] ?? ""
  const rightSeat = seats[(bottomIndex + 1) % 4] ?? ""
  const topSeat = seats[(bottomIndex + 2) % 4] ?? ""
  const leftSeat = seats[(bottomIndex + 3) % 4] ?? ""

  const dealerIdx = Math.max(0, seats.indexOf(view.dealerSeat))
  const seatIndex = (seat: string) => seats.indexOf(seat)
  const windOf = (seat: string) => WIND_LABELS[(seatIndex(seat) - dealerIdx + 4) % 4] ?? "东"

  const hand = view.hand ?? []
  const riichiMap = view.riichi ?? {}
  const voidMap = view.voidSuits ?? {}
  const wonMap = view.wonSeats ?? {}

  const discardSet = useMemo(() => new Set(hints?.canDiscardIds ?? []), [hints])
  const riichiSet = useMemo(() => new Set(hints?.riichiDiscardIds ?? []), [hints])

  const [selectedId, setSelectedId] = useState<number | null>(null)
  const [riichiMode, setRiichiMode] = useState(false)
  const [swapSelected, setSwapSelected] = useState<number[]>([])
  const [kanOpen, setKanOpen] = useState(false)
  const [chosenKan, setChosenKan] = useState<number[] | null>(null)
  const [hintPick, setHintPick] = useState(0)

  useEffect(() => {
    setSelectedId(null)
    setRiichiMode(false)
    setSwapSelected([])
    setKanOpen(false)
    setChosenKan(null)
  }, [view.phase, view.handNumber, view.turnSeat])

  // 最近弃牌高亮：对比两帧牌河长度找出刚出牌的一席。
  const discardSig = seats.map((s) => `${s}:${(view.discards?.[s] ?? []).map((d) => d.tile.id).join(",")}`).join("|")
  const prevDiscards = useRef<Record<string, number> | null>(null)
  const [latestDiscard, setLatestDiscard] = useState<number | null>(null)
  useEffect(() => {
    const counts: Record<string, number> = {}
    for (const s of seats) counts[s] = view.discards?.[s]?.length ?? 0
    const prev = prevDiscards.current
    prevDiscards.current = counts
    if (!prev) return
    for (const s of seats) {
      if ((prev[s] ?? 0) < (counts[s] ?? 0)) {
        const arr = view.discards[s] ?? []
        const tile = arr[arr.length - 1]?.tile
        if (tile) setLatestDiscard(tile.id)
      }
    }
  }, [discardSig, seats, view.discards])
  useEffect(() => {
    if (view.phase === "claim" && view.claimTile) setLatestDiscard(view.claimTile.id)
  }, [view.phase, view.claimTile])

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
  const onlineOf = (seat: string) => {
    const m = metaOf(seat)
    if (!m || m.type === "bot") return null
    return m.online ?? true
  }
  const isThinking = (seat: string) => metaOf(seat)?.type === "bot" && thinkingSeats.includes(seat)

  const canAct = canMove
  const phase = view.phase

  // 隐藏模式只在未终局时隐藏对手手牌；all 模式显示 view.hands。
  const revealAll = !isPlayer && spectatorView === "all"
  const visibleHand = (seat: string): MahjongTileData[] => {
    if (seat === mySeatId && isPlayer) return hand
    return view.hands?.[seat] ?? []
  }

  const selectedWaits: MahjongWaitPreview[] = selectedId !== null ? (view.tenpaiHints?.[selectedId] ?? []) : []

  // 观战者看视角席位的明牌；玩家看自己的手牌。
  const dockHand = isPlayer ? hand : (view.hands?.[bottomSeat] ?? [])
  const pickedTile = dockHand.find(t => t.id === selectedId)
  const dockDrawn = isPlayer && view.lastDrawnId >= 0 ? dockHand.find((t) => t.id === view.lastDrawnId) : undefined
  const dockRest = dockDrawn ? dockHand.filter((t) => t.id !== view.lastDrawnId) : dockHand

  const pendingSwap = phase === "swap_three" && canAct
  const pendingVoid = phase === "choose_void" && canAct

  const suitCounts = [0, 0, 0]
  for (const t of hand) {
    const s = suitOf(t.kind)
    if (s >= 0 && s < 3) suitCounts[s] = (suitCounts[s] ?? 0) + 1
  }

  const clickHandTile = (t: MahjongTileData) => {
    if (pendingSwap) {
      if (!(hints?.swapSuits ?? []).includes(suitOf(t.kind))) return
      playSound("card_select")
      setSwapSelected((prev) => {
        if (prev.includes(t.id)) return prev.filter((id) => id !== t.id)
        const sameSuit = prev.length === 0 || suitOf(hand.find((h) => h.id === prev[0])!.kind) === suitOf(t.kind)
        if (!sameSuit || prev.length >= 3) return prev
        return [...prev, t.id]
      })
      return
    }
    if (!canAct || phase !== "playing" || !discardSet.has(t.id)) return
    if (riichiMode) {
      if (riichiSet.has(t.id)) onAction({ type: "riichi", tile: t.id })
      return
    }
    playSound("card_select")
    if (selectedId === t.id) {
      onAction({ type: "discard", tile: t.id })
      setSelectedId(null)
    } else {
      setSelectedId(t.id)
    }
  }

  const chiLabel = (option: number[]): ReactNode => (
    <span className="inline-flex items-center gap-0.5">
      {option.map((id) => {
        const tile = hand.find((h) => h.id === id)
        return tile ? <MahjongTile key={id} tile={tile} size="mini" /> : null
      })}
      {view.claimTile && <MahjongTile tile={view.claimTile} size="mini" />}
    </span>
  )

  const assistLines = engineHint?.lines?.slice(0, 3) ?? []
  useEffect(() => {
    setHintPick(0)
  }, [engineHint])
  const applyAssist = (index: number) => {
    setHintPick(index)
    const action = assistLines[index]?.action as { type?: string; tile?: number; tiles?: number[] } | undefined
    if (!action) return
    if (action.type === "discard" && typeof action.tile === "number") setSelectedId(action.tile)
  }

  const panelFor = (seat: string, compact = false) => (
    <SeatBadge
      seatId={seat}
      wind={windOf(seat)}
      isDealer={seat === view.dealerSeat}
      name={nameOf(seat)}
      botPill={botPillOf(seat)}
      score={view.scores[seat] ?? 0}
      handCount={view.handCounts[seat] ?? visibleHand(seat).length}
      riichi={riichiMap[seat] === true}
      voidSuit={voidMap[seat] ?? -1}
      won={wonMap[seat] === true}
      active={view.activePlayers.includes(seat)}
      thinking={isThinking(seat)}
      isMe={seat === mySeatId && isPlayer}
      online={onlineOf(seat)}
      compact={compact}
    />
  )
  const zoneFor = (seat: string) => (
    <div className="flex flex-col items-center gap-1.5" data-seat-zone={seat}>
      {panelFor(seat, seat !== bottomSeat)}
      <River discards={view.discards?.[seat] ?? []} latestId={latestDiscard} />
      <MeldRow melds={view.melds?.[seat] ?? []} flowers={view.flowers?.[seat] ?? []} />
      {revealAll && seat !== bottomSeat && visibleHand(seat).length > 0 && (
        <div className="flex flex-wrap justify-center gap-[2px]" data-revealed-hand={seat}>
          {visibleHand(seat).map((t) => (
            <MahjongTile key={t.id} tile={t} size="mini" />
          ))}
        </div>
      )}
    </div>
  )

  const ruleTags: string[] = []
  if (rules) {
    const v = VARIANT_LABELS[rules.variant] ?? rules.variant
    if (v) ruleTags.push(v)
    if (rules.variant === "riichi") {
      ruleTags.push(rules.redDora ? "赤宝牌" : "无赤牌")
      ruleTags.push(rules.kuitan ? "食断" : "无食断")
      ruleTags.push(rules.multiRon ? "多响" : "头跳")
    } else if (rules.variant === "sichuan") {
      ruleTags.push(rules.swapThree ? "换三张" : "免换三张")
      ruleTags.push(`封顶 ${rules.maxFan} 番`)
      ruleTags.push(selfDrawLabel(rules.selfDrawBonus))
    } else if (rules.variant === "mcr") {
      ruleTags.push(rules.flowersEnabled ? "花牌" : "无花牌")
      ruleTags.push(`起和 ${rules.minFan} 番`)
    }
  }

  const showResult = (phase === "hand_result" || phase === "finished") && !!view.lastResult

  return (
    <div className="mx-auto flex w-full max-w-[1180px] flex-col gap-3" data-phase={phase} data-game="mahjong">
      {/* 顶部 HUD */}
      <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[#5c3d28]/40 bg-[#fbf7ef] px-4 py-2 text-sm shadow" data-mahjong-hud="true">
        <div className="flex flex-wrap items-center gap-3">
          <span className="inline-flex items-center gap-1 rounded-md bg-gradient-to-r from-stone-800 to-stone-700 px-2.5 py-0.5 font-semibold text-amber-50 shadow-sm" data-variant-badge="true">
            {VARIANT_LABELS[rules?.variant] ?? rules?.variant}
          </span>
          <span>
            <b className="font-mono text-base">{view.handNumber}</b> 手 · {WIND_LABELS[Math.max(0, Math.min(3, view.roundWind))]}风
            {view.honba > 0 && <span className="ml-1 text-rose-700">{view.honba} 本场</span>}
          </span>
          <span className="rounded bg-gray-200/70 px-2 py-0.5 text-xs text-gray-700">{LENGTH_LABELS[rules?.matchLength ?? ""] ?? lengthLabel(rules?.matchLength)}</span>
          <span className="rounded bg-sky-100 px-2 py-0.5 text-xs font-semibold text-sky-800" data-phase-pill="true">
            {PHASE_LABELS[phase] ?? phase}
          </span>
          {ruleTags.slice(1).map((tag) => (
            <span key={tag} className="rounded-full border border-amber-500/40 bg-amber-50 px-2 py-0.5 text-[11px] text-amber-800">
              {tag}
            </span>
          ))}
        </div>
        <div className="flex flex-wrap items-center gap-3 text-sm">
          <span className="inline-flex items-center gap-1 rounded-full bg-black/10 px-2 py-0.5 font-mono text-xs text-gray-700" data-wall-remaining="true">
            余牌 <b>{view.wallRemaining}</b>
          </span>
          <span className="inline-flex items-center gap-1 rounded-full bg-amber-100 px-2 py-0.5 font-mono text-xs text-amber-900" data-pot="true">
            供托 <b>{view.pot}</b>
          </span>
        </div>
      </div>

      {/* 牌桌 */}
      <div className="relative rounded-2xl border-4 p-3 shadow-xl transition-colors duration-300 sm:p-5" style={{ borderColor: theme.rim, backgroundImage: theme.bg }} data-mahjong-table="true">
        <div className="flex min-h-[420px] flex-col justify-between gap-3 xl:min-h-[480px]">
          {/* 上家（对家） */}
          <div className="flex justify-center">{zoneFor(topSeat)}</div>

          {/* 中排：左 / 中央信息盘 / 右 */}
          <div className="grid grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-3">
            <div className="flex justify-start">{zoneFor(leftSeat)}</div>
            <CenterPlate view={view} turnWind={view.turnSeat ? windOf(view.turnSeat) : ""} />
            <div className="flex justify-end">{zoneFor(rightSeat)}</div>
          </div>

          {/* 下家（我 / 视角席） */}
          <div className="flex justify-center">{zoneFor(bottomSeat)}</div>
        </div>

        {showResult && <ResultOverlay view={view} seats={seats} nameOf={nameOf} windLabel={(i) => WIND_LABELS[Math.max(0, Math.min(3, i))]} onNext={() => onAction({ type: "next_hand" })} isPlayer={isPlayer} />}
      </div>

      {/* 战术辅助条：关闭时整段 DOM 都不存在 */}
      {assistEnabled && isPlayer && (assistLines.length > 0 || hintLoading) && (
        <div className="flex flex-wrap items-center gap-2 rounded-full border border-emerald-200/70 bg-emerald-50/80 px-3 py-1.5 text-[11px] text-emerald-900 shadow-sm" data-assist="whisper">
          <span className="rounded-full bg-white/80 px-2 py-0.5 font-mono text-emerald-800 ring-1 ring-emerald-200">{engineHint?.engine || "麻将引擎"}</span>
          {hintLoading && assistLines.length === 0 && <span className="animate-pulse text-emerald-800/75">推演中…</span>}
          {assistLines.map((line, i) => (
            <button
              key={i}
              type="button"
              onClick={() => applyAssist(i)}
              aria-pressed={i === hintPick}
              className={`inline-flex max-w-full items-center gap-1 truncate rounded-full border px-2.5 py-0.5 transition ${
                i === hintPick ? "border-emerald-600 bg-emerald-700 text-white shadow" : "border-emerald-200/80 bg-white/85 hover:border-emerald-400 hover:bg-white"
              }`}
            >
              <span className="font-medium">{line.label || hintActionText(line.action)}</span>
              {line.reason && <span className={`ml-1 ${i === hintPick ? "text-emerald-100" : "text-emerald-800/70"}`}>· {line.reason}</span>}
            </button>
          ))}
          {hintLoading && assistLines.length > 0 && <span className="text-emerald-800/70">可点选上方推荐</span>}
        </div>
      )}

      {/* 四川麻将专属面板 */}
      {pendingSwap && <SwapPanel hand={hand} swapSuits={hints?.swapSuits ?? []} selected={swapSelected} submitted={view.swapSubmitted?.[mySeatId] === true} onToggle={(id) => clickHandTile(hand.find((h) => h.id === id)!)} onSubmit={() => onAction({ type: "swap_three", tiles: swapSelected })} />}
      {pendingVoid && <VoidPanel counts={suitCounts} onPick={(suit) => onAction({ type: "choose_void", suit })} />}
      {view.phase === "swap_three" && !pendingSwap && <WaitingNote text="已提交换三张，等待其他玩家…" />}
      {view.phase === "choose_void" && !pendingVoid && <WaitingNote text="已定缺，等待其他玩家…" />}

      {/* 手牌坞 */}
      <div className="rounded-2xl border border-[#5c3d28]/40 bg-[#fbf7ef] p-3 shadow" data-player-dock="true">
        <div className="mb-2 flex flex-wrap items-center justify-between gap-2 text-xs text-gray-500">
          <span className="flex flex-wrap items-center gap-2">
            <span>
              {isPlayer ? "我的手牌" : `${nameOf(bottomSeat)} 的手牌`}
              <b className="ml-1 font-mono text-gray-700">{dockHand.length}</b> 张
            </span>
            {riichiMode && <span className="rounded-full bg-sky-100 px-2 py-0.5 font-medium text-sky-800" data-riichi-mode="true">立直模式：点选宣言牌</span>}
          </span>
          {phase === "playing" && canAct && <span>点击选牌，再点一次或按「出牌」打出</span>}
          {phase === "claim" && <span>等待鸣牌结算…</span>}
        </div>

        {canAct && phase === "playing" && (pickedTile || dockDrawn) && (
          <div className="play-tools">
            <span role="status">{pickedTile ? `待打出 · ${tileName(pickedTile.kind)}` : dockDrawn && `刚摸到 · ${tileName(dockDrawn.kind)}`}</span>
            {pickedTile && <button onClick={() => setSelectedId(null)}>取消选牌</button>}
          </div>
        )}
        {/* 报听浮窗 */}
        {selectedId !== null && selectedWaits.length > 0 && (
          <div className="mb-2 flex flex-wrap items-center gap-2 rounded-lg border border-amber-300 bg-amber-50/90 px-3 py-1.5 text-xs text-amber-900" data-tenpai-popover="true">
            <span className="font-semibold">打出此牌听：</span>
            {selectedWaits.map((w) => (
              <span key={w.kind} className={`inline-flex items-center gap-1 rounded-full px-1.5 py-0.5 ring-1 ${w.valid ? "bg-white ring-emerald-300" : "bg-rose-50 ring-rose-300"}`} data-wait-kind={w.kind} data-wait-valid={w.valid ? "true" : "false"}>
                <MahjongTile kind={w.kind} size="mini" />
                <span className="font-mono">余 {w.remain}</span>
                {!w.valid && <span className="font-semibold text-rose-700">{rules?.variant === "mcr" ? "不足起和番" : rules?.variant === "sichuan" ? "牌型不足" : "无役"}</span>}
              </span>
            ))}
          </div>
        )}

        {dockHand.length === 0 ? (
          <p className="py-3 text-center text-sm text-gray-500">{isPlayer ? "无手牌" : "该席位暂无可展示的手牌"}</p>
        ) : (
          <div className="overflow-x-auto px-1 pt-4">
            <div className="flex items-end">
              {dockRest.map((t) => (
                <span key={t.id} className="[&:not(:first-child)]:-ml-1">
                  <HandTile
                    tile={t}
                    selected={selectedId === t.id}
                    disabled={!canAct || phase !== "playing" || !discardSet.has(t.id)}
                    riichiHighlight={riichiMode && riichiSet.has(t.id)}
                    recommended={recommendedIds(assistLines, hintPick).has(t.id)}
                    onClick={() => clickHandTile(t)}
                  />
                </span>
              ))}
              {dockDrawn && (
                <span className="ml-4">
                  <HandTile
                    tile={dockDrawn}
                    selected={selectedId === dockDrawn.id}
                    disabled={!canAct || phase !== "playing" || !discardSet.has(dockDrawn.id)}
                    riichiHighlight={riichiMode && riichiSet.has(dockDrawn.id)}
                    recommended={recommendedIds(assistLines, hintPick).has(dockDrawn.id)}
                    onClick={() => clickHandTile(dockDrawn)}
                  />
                </span>
              )}
            </div>
          </div>
        )}

        {/* 动态快捷操作条 */}
        <ActionBar
          hints={hints}
          phase={phase}
          canAct={canAct}
          isPlayer={isPlayer}
          riichiMode={riichiMode}
          selectedId={selectedId}
          kanOpen={kanOpen}
          chosenKan={chosenKan}
          hand={hand}
          chiLabel={chiLabel}
          onAction={onAction}
          onToggleRiichi={() => setRiichiMode((v) => !v)}
          onToggleKan={() => {
            setKanOpen((v) => !v)
            setChosenKan(null)
          }}
          onPickKan={(ids) => {
            setChosenKan(ids)
            setKanOpen(false)
          }}
        />
      </div>

      {/* 中央信息盘（放在底部的宝牌指示与流局说明） */}
      <div className="rounded-2xl border border-[#5c3d28]/40 bg-[#fbf7ef] p-3 shadow" data-info-plate="true">
        <div className="flex flex-wrap items-center gap-x-4 gap-y-2 text-xs text-gray-600">
          <span>风圈局名：<b className="text-gray-800">{roundName(view.roundWind, view.handNumber)}</b></span>
          <span>本场：<b className="font-mono text-gray-800">{view.honba}</b></span>
          <span>供托：<b className="font-mono text-gray-800">{view.pot}</b></span>
          <span>余牌：<b className="font-mono text-gray-800">{view.wallRemaining}</b></span>
          {view.doraIndicators && view.doraIndicators.length > 0 && (
            <span className="inline-flex items-center gap-1.5" data-dora-indicators="true">
              宝牌指示牌：
              {view.doraIndicators.map((d) => (
                <MahjongTile key={d.id} tile={d} size="mini" title={`指示 ${tileName(d.kind)} → 宝牌 ${tileName(nextDoraKind(d.kind))}`} />
              ))}
              <span className="text-[11px] text-gray-500">（宝牌 {view.doraIndicators.map((d) => tileName(nextDoraKind(d.kind))).join("、")}）</span>
            </span>
          )}
          {view.claimTile && phase === "claim" && (
            <span className="inline-flex items-center gap-1.5" data-claim-tile="true">
              被鸣牌：
              <MahjongTile tile={view.claimTile} size="mini" />
              {view.claimRobKan && <span className="text-rose-700">抢杠</span>}
            </span>
          )}
        </div>
      </div>
    </div>
  )
}

/** 推荐牌 id：取当前选中的引擎线路（discard 动作）。 */
function recommendedIds(lines: EngineHintPayload["lines"], pick: number): Set<number> {
  const line = lines[Math.min(pick, Math.max(0, lines.length - 1))]
  const action = line?.action as { type?: string; tile?: number } | undefined
  if (action?.type === "discard" && typeof action.tile === "number") return new Set([action.tile])
  return new Set<number>()
}

function HandTile({
  tile,
  selected,
  disabled,
  riichiHighlight,
  recommended,
  onClick,
}: {
  tile: MahjongTileData
  selected: boolean
  disabled: boolean
  riichiHighlight: boolean
  recommended: boolean
  onClick: () => void
}) {
  return (
    <span className={riichiHighlight ? "rounded-md ring-2 ring-sky-500" : undefined}>
      <MahjongTile tile={tile} size="hand" selected={selected} dimmed={disabled} recommended={recommended} onClick={disabled ? undefined : onClick} />
    </span>
  )
}

function WaitingNote({ text }: { text: string }) {
  return <div className="rounded-lg border border-dashed border-amber-400/70 bg-amber-50/70 px-3 py-2 text-center text-xs text-amber-900">{text}</div>
}

function SwapPanel({
  hand,
  swapSuits,
  selected,
  submitted,
  onToggle,
  onSubmit,
}: {
  hand: MahjongTileData[]
  swapSuits: number[]
  selected: number[]
  submitted: boolean
  onToggle: (id: number) => void
  onSubmit: () => void
}) {
  const label = ["万", "筒", "索"]
  return (
    <div className="rounded-2xl border border-teal-300 bg-teal-50/80 p-3 shadow" data-swap-panel="true">
      <div className="mb-2 flex flex-wrap items-center justify-between gap-2 text-sm text-teal-900">
        <span className="font-semibold">四川血战·换三张</span>
        <span className="text-xs">选择 3 张同花色的牌交给下家（可选花色：{swapSuits.map((s) => label[s]).join(" / ") || "无"}）</span>
      </div>
      <div className="flex flex-wrap items-end gap-1">
        {hand.map((t) => (
          <span key={t.id} className="[&:not(:first-child)]:-ml-1">
            <span className={selected.includes(t.id) ? "rounded-md ring-2 ring-teal-500" : undefined}>
              <MahjongTile
                tile={t}
                size="hand"
                selected={selected.includes(t.id)}
                dimmed={!swapSuits.includes(suitOf(t.kind))}
                onClick={submitted ? undefined : () => onToggle(t.id)}
              />
            </span>
          </span>
        ))}
      </div>
      <div className="mt-2 flex items-center gap-3">
        <Button size="sm" disabled={selected.length !== 3 || submitted} onClick={onSubmit}>
          {submitted ? "已提交" : `确认换三张（${selected.length}/3）`}
        </Button>
      </div>
    </div>
  )
}

function VoidPanel({ counts, onPick }: { counts: number[]; onPick: (suit: number) => void }) {
  return (
    <div className="rounded-2xl border border-teal-300 bg-teal-50/80 p-3 shadow" data-void-panel="true">
      <div className="mb-2 text-sm font-semibold text-teal-900">四川血战·定缺（选一门花色本局不能胡）</div>
      <div className="grid grid-cols-3 gap-3">
        {SUIT_BIG.map((s) => (
          <button
            key={s.suit}
            type="button"
            onClick={() => onPick(s.suit)}
            data-void-suit={s.suit}
            className="flex flex-col items-center gap-1 rounded-xl border-2 border-teal-400 bg-white/90 px-4 py-3 shadow-sm transition active:scale-[0.98] hover:bg-white"
          >
            <span className={`text-3xl font-bold ${s.tone}`}>{s.glyph}</span>
            <span className="text-xs text-gray-600">手牌 {counts[s.suit] ?? 0} 张</span>
            <span className="text-[11px] text-teal-700">定缺 {s.label}</span>
          </button>
        ))}
      </div>
    </div>
  )
}

function ActionBar({
  hints,
  phase,
  canAct,
  isPlayer,
  riichiMode,
  selectedId,
  kanOpen,
  chosenKan,
  hand,
  chiLabel,
  onAction,
  onToggleRiichi,
  onToggleKan,
  onPickKan,
}: {
  hints: MahjongActionHints | null
  phase: string
  canAct: boolean
  isPlayer: boolean
  riichiMode: boolean
  selectedId: number | null
  kanOpen: boolean
  chosenKan: number[] | null
  hand: MahjongTileData[]
  chiLabel: (option: number[]) => ReactNode
  onAction: (action: MahjongAction) => void
  onToggleRiichi: () => void
  onToggleKan: () => void
  onPickKan: (ids: number[]) => void
}) {
  const ankanGroups = hints?.ankanGroups ?? []
  const kakanIds = hints?.kakanIds ?? []
  const kanAvailable = (ankanGroups.length > 0 || kakanIds.length > 0) && phase === "playing"
  const byId = (id: number) => hand.find((h) => h.id === id)
  const showDiscard = phase === "playing" && canAct && hints?.canDiscardIds !== undefined
  const hasAny =
    canAct &&
    (hints?.canTsumo || hints?.canRon || (hints?.riichiDiscardIds?.length ?? 0) > 0 || kanAvailable || hints?.canPon || (hints?.chiOptions?.length ?? 0) > 0 || hints?.canKyushu || hints?.canPass || hints?.canNextHand || showDiscard)
  if (!isPlayer || !hasAny) return null

  return (
    <div className="mt-3 border-t border-gray-200/80 pt-3" data-action-bar="true">
      <div className="flex flex-wrap items-center gap-2">
        {hints?.canTsumo && canAct && (
          <button type="button" onClick={() => onAction({ type: "tsumo" })} data-action="tsumo" className="rounded-lg bg-gradient-to-r from-rose-500 to-amber-500 px-4 py-1.5 text-sm font-bold text-white shadow ring-1 ring-amber-200/60 transition active:scale-95">
            自摸
          </button>
        )}
        {hints?.canRon && canAct && (
          <button type="button" onClick={() => onAction({ type: "ron" })} data-action="ron" className="rounded-lg bg-gradient-to-r from-rose-600 to-rose-500 px-4 py-1.5 text-sm font-bold text-white shadow ring-1 ring-rose-200/60 transition active:scale-95">
            荣和
          </button>
        )}
        {(hints?.riichiDiscardIds?.length ?? 0) > 0 && canAct && (
          <button
            type="button"
            onClick={onToggleRiichi}
            aria-pressed={riichiMode}
            data-action="riichi"
            className={`rounded-lg border px-3 py-1.5 text-sm font-semibold transition active:scale-95 ${riichiMode ? "border-sky-600 bg-sky-600 text-white shadow" : "border-sky-300 bg-white text-sky-800 hover:bg-sky-50"}`}
          >
            {riichiMode ? "取消立直" : "立直"}
          </button>
        )}
        {kanAvailable && canAct && (
          <button type="button" onClick={onToggleKan} data-action="kan" className="rounded-lg border border-amber-400 bg-white px-3 py-1.5 text-sm font-semibold text-amber-800 transition active:scale-95 hover:bg-amber-50">
            杠
          </button>
        )}
        {hints?.canPon && canAct && (
          <button type="button" onClick={() => onAction({ type: "pon" })} data-action="pon" className="rounded-lg border border-emerald-400 bg-white px-3 py-1.5 text-sm font-semibold text-emerald-800 transition active:scale-95 hover:bg-emerald-50">
            碰
          </button>
        )}
        {(hints?.chiOptions ?? []).map((option, i) => (
          <button
            key={i}
            type="button"
            onClick={() => onAction({ type: "chi", tiles: option })}
            data-action="chi"
            className="inline-flex items-center gap-1 rounded-lg border border-emerald-400 bg-white px-2 py-1 text-xs font-semibold text-emerald-800 transition active:scale-95 hover:bg-emerald-50"
          >
            吃 {chiLabel(option)}
          </button>
        ))}
        {hints?.canMinggang && canAct && (
          <button type="button" onClick={() => onAction({ type: "minggang" })} data-action="minggang" className="rounded-lg border border-amber-400 bg-white px-3 py-1.5 text-sm font-semibold text-amber-800 transition active:scale-95 hover:bg-amber-50">
            明杠
          </button>
        )}
        {hints?.canKyushu && canAct && (
          <button type="button" onClick={() => onAction({ type: "kyushu" })} data-action="kyushu" className="rounded-lg border border-gray-300 bg-white px-3 py-1.5 text-sm text-gray-700 transition active:scale-95 hover:bg-gray-50">
            九种九牌
          </button>
        )}
        {hints?.canPass && canAct && (
          <button type="button" onClick={() => onAction({ type: "pass" })} data-action="pass" className="rounded-lg border border-gray-300 bg-white px-3 py-1.5 text-sm text-gray-700 transition active:scale-95 hover:bg-gray-50">
            过
          </button>
        )}
        {hints?.canNextHand && phase === "hand_result" && (
          <button type="button" onClick={() => onAction({ type: "next_hand" })} data-action="next_hand" className="rounded-lg bg-gradient-to-r from-emerald-600 to-amber-500 px-4 py-1.5 text-sm font-bold text-white shadow ring-1 ring-amber-200/60 transition active:scale-95">
            下一局 →
          </button>
        )}
        {showDiscard && (
          <button
            type="button"
            onClick={() => selectedId !== null && onAction({ type: "discard", tile: selectedId })}
            disabled={selectedId === null}
            data-action="discard"
            className="rounded-lg bg-gradient-to-r from-amber-500 to-amber-600 px-4 py-1.5 text-sm font-bold text-white shadow ring-1 ring-amber-200/60 transition active:scale-95 disabled:cursor-not-allowed disabled:from-gray-300 disabled:to-gray-300"
          >
            出牌
          </button>
        )}
        {!hasAny && isPlayer && phase === "playing" && <span className="text-xs text-gray-500">等待其他玩家行动…</span>}
      </div>

      {kanOpen && (
        <div className="mt-2 flex flex-wrap items-center gap-2 rounded-xl border border-amber-300 bg-white/85 p-2" data-kan-chooser="true">
          {ankanGroups.map((group, i) => (
            <button
              key={`a-${i}`}
              type="button"
              onClick={() => onPickKan(group)}
              data-kan-option="angang"
              className="inline-flex items-center gap-0.5 rounded-lg border border-amber-300 bg-white px-1.5 py-1 transition hover:bg-amber-50"
            >
              {group.map((id) => {
                const t = byId(id)
                return t ? <MahjongTile key={id} tile={t} size="mini" /> : null
              })}
              <span className="ml-1 text-xs font-semibold text-amber-800">暗杠</span>
            </button>
          ))}
          {kakanIds.map((id) => {
            const t = byId(id)
            return (
              <button
                key={`k-${id}`}
                type="button"
                onClick={() => onPickKan([id])}
                data-kan-option="kagang"
                className="inline-flex items-center gap-0.5 rounded-lg border border-amber-300 bg-white px-1.5 py-1 transition hover:bg-amber-50"
              >
                {t ? <MahjongTile tile={t} size="mini" /> : null}
                <span className="ml-1 text-xs font-semibold text-amber-800">加杠</span>
              </button>
            )
          })}
          {chosenKan && (
            <span className="flex items-center gap-1 text-xs text-gray-600">
              已选：
              {chosenKan.map((id) => {
                const t = byId(id)
                return t ? <MahjongTile key={id} tile={t} size="mini" /> : null
              })}
              <button
                type="button"
                onClick={() => (chosenKan.length === 1 ? onAction({ type: "kagang", tile: chosenKan[0]! }) : onAction({ type: "angang", tiles: chosenKan }))}
                className="ml-1 rounded-md bg-amber-600 px-2 py-0.5 text-xs font-semibold text-white hover:bg-amber-700"
              >
                确认杠
              </button>
            </span>
          )}
        </div>
      )}
    </div>
  )
}

function hintActionText(action: Record<string, unknown> | undefined): string {
  const type = String(action?.type ?? "")
  const map: Record<string, string> = {
    discard: "建议出牌",
    riichi: "立直",
    tsumo: "自摸",
    ron: "荣和",
    pon: "碰",
    chi: "吃",
    minggang: "明杠",
    angang: "暗杠",
    kagang: "加杠",
    kyushu: "九种九牌",
    pass: "过",
    swap_three: "换三张",
    choose_void: "定缺",
  }
  return map[type] ?? "建议"
}

function roundName(roundWind: number, handNumber: number): string {
  const wind = WIND_LABELS[Math.max(0, Math.min(3, roundWind))] ?? "东"
  const seatHand = ((handNumber - 1) % 4) + 1
  const num = ["一", "二", "三", "四"][seatHand - 1] ?? String(seatHand)
  return `${wind}${num}局`
}

function CenterPlate({ view, turnWind }: { view: MahjongView; turnWind: string }) {
  return (
    <div className="flex min-h-[8rem] flex-col items-center justify-center gap-1 rounded-xl bg-black/20 px-3 py-3 text-teal-50 ring-1 ring-white/10" data-center-hub="true">
      <div className="text-sm font-semibold text-amber-100">{roundName(view.roundWind, view.handNumber)}</div>
      <div className="flex flex-wrap items-center justify-center gap-x-3 gap-y-1 text-[11px] text-teal-50/85">
        <span>余牌 {view.wallRemaining}</span>
        <span>本场 {view.honba}</span>
        <span>供托 {view.pot}</span>
      </div>
      {view.doraIndicators && view.doraIndicators.length > 0 && (
        <div className="mt-1 flex items-center gap-1" data-center-dora="true">
          <span className="text-[10px] text-teal-50/70">宝牌</span>
          {view.doraIndicators.map((d) => (
            <MahjongTile key={d.id} tile={d} size="mini" />
          ))}
        </div>
      )}
      {turnWind && view.phase === "playing" && <div className="text-[11px] text-teal-50/70">轮到 {turnWind} 家</div>}
    </div>
  )
}

// ---------------------------------------------------------------------------
// 局末结算浮层
// ---------------------------------------------------------------------------

const RESULT_CARD: React.CSSProperties = {
  background: "linear-gradient(135deg, #fffdf7 0%, #fdf6e3 55%, #f4ecd8 100%)",
  color: "#1f2937",
  borderColor: "#d97706",
  boxShadow: "0 18px 44px rgba(0,0,0,0.55)",
}

function ResultOverlay({
  view,
  seats,
  nameOf,
  windLabel,
  onNext,
  isPlayer,
}: {
  view: MahjongView
  seats: string[]
  nameOf: (seat: string) => string
  windLabel: (wind: number) => string
  onNext: () => void
  isPlayer: boolean
}) {
  const result: MahjongHandResult | undefined = view.lastResult
  if (!result) return null
  const wins = result.wins ?? []
  const finished = view.phase === "finished"
  return (
    <div className="absolute inset-0 z-40 flex items-center justify-center rounded-2xl bg-black/55 p-3" data-mahjong-result="true">
      <div className="max-h-full w-full max-w-3xl overflow-y-auto rounded-2xl border-2 p-4" style={RESULT_CARD}>
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <div className="text-lg font-bold" style={{ color: "#92400e" }}>
              {wins.length > 0 ? `${wins.map((w) => nameOf(w.seat)).join("、")} 和牌` : "流局"}
              {finished && <span className="ml-2 text-sm" style={{ color: "#0f766e" }}>· 比赛结束</span>}
            </div>
            <div className="text-xs" style={{ color: "#57534e" }}>
              {reasonLabel(result.reason)} · {windLabel(result.roundWind)}风 · {result.handNumber} 手
              {result.honba > 0 && ` · ${result.honba} 本场`}
            </div>
          </div>
          {!finished && isPlayer && (
            <button
              type="button"
              onClick={onNext}
              data-next-hand="true"
              className="rounded-lg px-4 py-1.5 text-sm font-bold text-white shadow-md transition active:scale-95"
              style={{ background: "linear-gradient(90deg, #059669, #f59e0b)" }}
            >
              下一局 →
            </button>
          )}
        </div>

        {wins.map((w, i) => (
          <WinCard key={`${w.seat}-${i}`} win={w} nameOf={nameOf} />
        ))}

        {wins.length === 0 && (
          <div className="mt-3 rounded-xl border p-3 text-sm" style={{ borderColor: "#e7e5e4", background: "rgba(255,255,255,0.6)" }}>
            <div className="flex flex-wrap items-center gap-3">
              <span className="font-semibold" style={{ color: "#0f766e" }}>听牌</span>
              {(result.tenpaiSeats ?? []).length === 0 ? <span style={{ color: "#78716c" }}>无人听牌</span> : (result.tenpaiSeats ?? []).map((s) => <span key={s} style={{ color: "#1f2937" }}>{nameOf(s)}</span>)}
            </div>
            {(result.flowerPigSeats ?? []).length > 0 && (
              <div className="mt-1 flex flex-wrap items-center gap-3">
                <span className="font-semibold" style={{ color: "#b91c1c" }}>花猪</span>
                {(result.flowerPigSeats ?? []).map((s) => <span key={s} style={{ color: "#1f2937" }}>{nameOf(s)}</span>)}
              </div>
            )}
            {result.uraIndicators && result.uraIndicators.length > 0 && (
              <div className="mt-2 flex flex-wrap items-center gap-1.5">
                <span className="text-xs" style={{ color: "#78716c" }}>里宝牌指示牌：</span>
                {result.uraIndicators.map((t) => (
                  <span key={t.id} className="inline-flex">
                    <span className="[&_svg]:block"><MahjongTile tile={t} size="mini" /></span>
                  </span>
                ))}
              </div>
            )}
          </div>
        )}

        {/* 四家分差 */}
        <div className="mt-3 grid grid-cols-2 gap-2 sm:grid-cols-4">
          {seats.map((seat) => {
            const delta = result.scoreDeltas?.[seat] ?? 0
            const after = result.scoresAfter?.[seat]
            return (
              <div key={seat} className="rounded-lg border px-2.5 py-1.5 text-center" style={{ borderColor: "#e7e5e4", background: "rgba(255,255,255,0.7)" }}>
                <div className="truncate text-xs" style={{ color: "#57534e" }}>{nameOf(seat)}</div>
                <div className="font-mono text-sm font-semibold" style={{ color: after !== undefined ? "#1f2937" : "#1f2937" }}>
                  {after !== undefined ? after.toLocaleString("zh-CN") : "—"}
                </div>
                <div className="font-mono text-xs font-semibold" style={{ color: delta > 0 ? "#047857" : delta < 0 ? "#be123c" : "#78716c" }}>
                  {delta > 0 ? "+" : ""}
                  {delta}
                </div>
              </div>
            )
          })}
        </div>
      </div>
    </div>
  )
}

function WinCard({ win, nameOf }: { win: MahjongWinRecord; nameOf: (seat: string) => string }) {
  const score = win.score
  const hand = win.hand ?? []
  return (
    <div className="mt-3 rounded-xl border p-3" style={{ borderColor: "#fcd34d", background: "rgba(255,251,235,0.85)" }}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="text-sm font-bold" style={{ color: "#b45309" }}>
          {nameOf(win.seat)}
          <span className="ml-2 text-xs font-normal" style={{ color: "#57534e" }}>
            {win.tsumo ? "自摸" : "荣和"}
            {win.robbingKan ? "·抢杠" : ""}
            {win.fromSeat ? ` · 放铳 ${nameOf(win.fromSeat)}` : ""}
          </span>
        </div>
        <div className="font-mono text-sm font-bold" style={{ color: "#047857" }}>
          +{win.points}
        </div>
      </div>

      <div className="mt-2 flex flex-wrap items-center gap-1">
        {hand.map((t) => (
          <span key={t.id} className={t.id === win.winTile.id ? "rounded-md ring-2 ring-rose-500" : undefined}>
            <MahjongTile tile={t} size="mini" />
          </span>
        ))}
        {win.winTile && !hand.some((t) => t.id === win.winTile.id) && <MahjongTile tile={win.winTile} size="mini" />}
        {(win.melds ?? []).map((m, i) => (
          <span key={i} className="ml-1 inline-flex items-center rounded bg-black/10 px-0.5" data-result-meld={m.type}>
            {m.tiles.map((t) => (
              <span key={t.id} className="[&:not(:first-child)]:-ml-1.5">
                <MahjongTile tile={t} size="mini" />
              </span>
            ))}
          </span>
        ))}
        {(win.flowers ?? []).map((t) => (
          <MahjongTile key={t.id} tile={t} size="mini" />
        ))}
      </div>

      <div className="mt-2 flex flex-wrap items-center gap-1.5">
        {score.items.map((item, i) => (
          <span key={`${item.name}-${i}`} className="rounded-full border px-2 py-0.5 text-[11px]" style={{ borderColor: "#fcd34d", background: "#fffbeb", color: "#92400e" }} data-fan-item={item.name}>
            {item.name} {item.fan > 0 ? `${item.fan}番` : ""}
          </span>
        ))}
      </div>

      <div className="mt-2 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs" style={{ color: "#44403c" }}>
        {score.label && <span className="rounded px-1.5 py-0.5 font-semibold" style={{ background: "#fde68a", color: "#7c2d12" }}>{score.label}</span>}
        <span>总番 <b className="font-mono">{score.totalFan}</b></span>
        {score.baseFan !== undefined && score.baseFan > 0 && <span>底番 <b className="font-mono">{score.baseFan}</b></span>}
        {score.fu !== undefined && score.fu > 0 && <span>符数 <b className="font-mono">{score.fu}</b></span>}
        {score.dora !== undefined && score.dora > 0 && <span>宝牌 <b className="font-mono">{score.dora}</b></span>}
        {score.redDora !== undefined && score.redDora > 0 && <span style={{ color: "#be123c" }}>赤宝牌 <b className="font-mono">{score.redDora}</b></span>}
        {score.uraDora !== undefined && score.uraDora > 0 && <span>里宝牌 <b className="font-mono">{score.uraDora}</b></span>}
        {score.yakuman !== undefined && score.yakuman > 0 && <span style={{ color: "#be123c" }}>役满 ×{score.yakuman}</span>}
        {score.basePoint !== undefined && score.basePoint > 0 && <span>点数 <b className="font-mono">{score.basePoint}</b></span>}
      </div>
    </div>
  )
}
