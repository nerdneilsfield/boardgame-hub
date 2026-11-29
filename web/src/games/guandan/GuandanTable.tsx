import { useEffect, useMemo, useState } from "react"
import { Button } from "../../components/Button"
import {
  isRedSuit,
  isWild,
  patternLabel,
  PHASE_LABELS,
  rankLabel,
  sortByRank,
  sortByStrength,
  suitGlyph,
  type GuandanAction,
  type GuandanCard,
  type GuandanHints,
  type GuandanView,
} from "./model"

export type { GuandanView } from "./model"

interface GuandanTableProps {
  view: GuandanView
  /** 后端 legalActions 原值；掼蛋下为 GuandanHints 对象，非对象时视为无提示。 */
  legalActions: unknown
  /** 我的席位；观战 / 回放传空串，此时固定 s0 在下。 */
  mySeatId: string
  /** 仅控制按钮是否可点（非本人回合、暂停时为 false），不影响座位朝向。 */
  canMove: boolean
  seatsMeta?: { seatId: string; nickname: string; online: boolean }[]
  onAction: (action: GuandanAction) => void
}

function CardFace({ card, levelRank, selected, onClick, dimmed, small }: { card: GuandanCard; levelRank: number; selected: boolean; onClick?: () => void; dimmed?: boolean; small?: boolean }) {
  const red = isRedSuit(card.suit)
  const wild = isWild(card, levelRank)
  const label = rankLabel(card.rank)
  return (
    <button
      type="button"
      onClick={onClick}
      disabled={!onClick}
      aria-pressed={onClick ? selected : undefined}
      className={`relative shrink-0 rounded-md border bg-white text-left shadow-sm transition-transform ${
        small ? "h-12 w-9" : "h-20 w-14"
      } ${selected ? "-translate-y-4 border-amber-500 ring-2 ring-amber-400" : "border-gray-300"} ${
        onClick ? "cursor-pointer hover:-translate-y-1" : "cursor-default"
      } ${dimmed ? "opacity-50" : ""} ${red ? "text-red-600" : "text-gray-900"}`}
    >
      <span className={`absolute left-1 top-0.5 font-semibold leading-none ${small ? "text-xs" : "text-sm"}`}>
        {suitGlyph(card.suit)}
      </span>
      <span className={`absolute left-1 top-1/2 -translate-y-1/2 font-bold leading-none ${small ? "text-sm" : "text-lg"}`}>{label}</span>
      {wild && (
        <span className={`absolute right-0.5 top-0.5 rounded-sm bg-red-600 font-bold text-white ${small ? "px-0.5 text-[9px]" : "px-1 text-[10px]"}`}>配</span>
      )}
    </button>
  )
}

function CardStack({ cards, levelRank, small }: { cards: GuandanCard[]; levelRank: number; small?: boolean }) {
  return (
    <div className="flex flex-wrap gap-1">
      {cards.map((c) => (
        <CardFace key={c.id} card={c} levelRank={levelRank} selected={false} small={small} />
      ))}
    </div>
  )
}

function SeatPanel({
  title,
  subtitle,
  seatId,
  nickname,
  count,
  finishRank,
  online,
  active,
  team,
  isMe,
}: {
  title: string
  subtitle?: string
  seatId: string
  nickname: string
  count: number
  finishRank: number | null
  online: boolean | null
  active: boolean
  team: 0 | 1
  isMe: boolean
}) {
  return (
    <div
      className={`min-w-[9rem] rounded-lg border px-3 py-2 shadow-sm ${
        active ? "border-amber-400 bg-amber-50 ring-1 ring-amber-300" : "border-gray-200 bg-white"
      } ${isMe ? "outline outline-2 outline-blue-400" : ""}`}
      data-seat={seatId}
      data-active={active ? "true" : "false"}
    >
      <div className="flex items-center gap-2 text-sm">
        <span className={`h-2.5 w-2.5 rounded-full ${team === 0 ? "bg-red-500" : "bg-blue-600"}`} />
        <span className="font-semibold text-gray-900">{title}</span>
        {isMe && <span className="text-xs text-blue-700">我</span>}
        {active && <span className="text-xs text-amber-700">行棋中</span>}
      </div>
      <div className="mt-0.5 truncate text-xs text-gray-600">{nickname || seatId}</div>
      <div className="mt-0.5 flex gap-2 text-xs text-gray-500">
        <span>余 {count} 张</span>
        {finishRank !== null && <span className="text-amber-700">第 {finishRank} 名</span>}
        {online !== null && <span>{online ? "在线" : "离线"}</span>}
      </div>
      {subtitle && <div className="mt-0.5 text-xs text-gray-500">{subtitle}</div>}
    </div>
  )
}

export function GuandanTable({ view, legalActions, mySeatId, canMove, seatsMeta = [], onAction }: GuandanTableProps) {
  const hints: GuandanHints | null = legalActions && typeof legalActions === "object" && !Array.isArray(legalActions) ? (legalActions as GuandanHints) : null
  const [sort, setSort] = useState<"strength" | "rank">("strength")
  const [selected, setSelected] = useState<number[]>([])
  const seats = view.seats ?? []
  const levelRank = view.levelRank

  // 座位朝向只由"我是否在座"决定：玩家（即使非本人回合 / 暂停）自己永远在下；观战 / 回放固定 s0 在下。
  const myIndex = seats.indexOf(mySeatId)
  const isPlayer = myIndex >= 0
  const bottomIndex = isPlayer ? myIndex : 0
  const bottomSeat = seats[bottomIndex] ?? mySeatId
  const topSeat = seats[(bottomIndex + 2) % 4] ?? ""
  const rightSeat = seats[(bottomIndex + 1) % 4] ?? ""
  const leftSeat = seats[(bottomIndex + 3) % 4] ?? ""
  const teamOf = (seat: string): 0 | 1 => (Math.max(0, seats.indexOf(seat)) % 2 === 0 ? 0 : 1)

  // 牌序或手牌变化时清掉选中。
  useEffect(() => {
    setSelected([])
  }, [view.hand, view.round, view.phase])

  const sorted = useMemo(() => (sort === "strength" ? sortByStrength(view.hand ?? [], levelRank) : sortByRank(view.hand ?? [])), [view.hand, sort, levelRank])

  const eligible = new Set(hints?.eligibleCards ?? [])
  const selectable = (card: GuandanCard): boolean => {
    if (!canMove) return false
    if (view.phase === "tribute" || view.phase === "return_tribute") return eligible.size === 0 || eligible.has(card.id)
    return true
  }

  const toggle = (card: GuandanCard) => {
    if (!selectable(card)) return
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

  const finishRankOf = (seat: string) => {
    const i = view.finishOrder.indexOf(seat)
    return i === -1 ? null : i + 1
  }
  const metaOf = (seat: string) => seatsMeta.find((m) => m.seatId === seat)
  const nameOf = (seat: string) => metaOf(seat)?.nickname ?? ""
  const onlineOf = (seat: string) => (metaOf(seat) ? (metaOf(seat)!.online ?? true) : null)

  const lastPlay = view.lastPlay
  const lastPlaySeatIdx = lastPlay ? seats.indexOf(lastPlay.seat) : -1
  const lastPlayPos = lastPlaySeatIdx === -1 ? "" : (["下", "右", "上", "左"] as const)[(lastPlaySeatIdx - bottomIndex + 4) % 4]

  const [teamRed, teamBlue] = view.teamLevels
  const showAllHands = !!view.hands && Object.keys(view.hands).length > 0

  return (
    <div className="mx-auto flex w-full max-w-[1100px] flex-col gap-3" data-phase={view.phase}>
      {/* 顶部信息 */}
      <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-gray-200 bg-white px-4 py-2 text-sm shadow-sm">
        <div className="flex flex-wrap items-center gap-3">
          <span>
            第 <b className="font-mono">{view.round}</b> 副
          </span>
          <span>
            {view.roundsMode === "upgrade" ? "升级赛" : "单局"}
          </span>
          <span className="rounded bg-red-50 px-2 py-0.5 font-semibold text-red-700">
            打 {rankLabel(levelRank)} · <span className="font-normal">红桃{rankLabel(levelRank)} 逢人配</span>
          </span>
          <span className="text-xs text-gray-500">{PHASE_LABELS[view.phase] ?? view.phase}</span>
        </div>
        <div className="flex items-center gap-4 text-sm">
          <span className="flex items-center gap-1">
            <span className="h-2.5 w-2.5 rounded-full bg-red-500" />
            红队 <b className="font-mono">{rankLabel(teamRed)}</b>
          </span>
          <span className="flex items-center gap-1">
            <span className="h-2.5 w-2.5 rounded-full bg-blue-600" />
            蓝队 <b className="font-mono">{rankLabel(teamBlue)}</b>
          </span>
        </div>
      </div>

      {/* 牌桌 */}
      <div className="relative rounded-xl border border-gray-800 bg-[#0f766e] p-4 shadow-inner">
        <div className="flex justify-center">
          <SeatPanel
            title="队友"
            seatId={topSeat}
            nickname={nameOf(topSeat)}
            count={view.handCounts[topSeat] ?? 0}
            finishRank={finishRankOf(topSeat)}
            online={onlineOf(topSeat)}
            active={view.activePlayers.includes(topSeat)}
            team={teamOf(topSeat)}
            isMe={topSeat === mySeatId && isPlayer}
          />
        </div>

        <div className="mt-3 grid grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-3">
          <SeatPanel
            title="左对手"
            seatId={leftSeat}
            nickname={nameOf(leftSeat)}
            count={view.handCounts[leftSeat] ?? 0}
            finishRank={finishRankOf(leftSeat)}
            online={onlineOf(leftSeat)}
            active={view.activePlayers.includes(leftSeat)}
            team={teamOf(leftSeat)}
            isMe={leftSeat === mySeatId && isPlayer}
          />

          {/* 中央：上一手 / 按钮 */}
          <div className="flex min-h-[9rem] flex-col items-center justify-center gap-2 rounded-lg bg-teal-900/40 px-3 py-3 text-teal-50">
            {lastPlay ? (
              <div className="text-center">
                <div className="mb-1 text-xs text-teal-100/80">
                  {lastPlayPos}家出牌 · {patternLabel(lastPlay.pattern)}
                </div>
                <CardStack cards={lastPlay.cards} levelRank={levelRank} small />
              </div>
            ) : (
              <div className="text-xs text-teal-100/70">{view.phase === "playing" ? "本圈无人出牌" : ""}</div>
            )}
            {view.passCount > 0 && <div className="text-xs text-teal-100/70">已不出 {view.passCount} 家</div>}
            {view.phase === "playing" && canMove && (
              <div className="mt-1 flex flex-wrap justify-center gap-2">
                <Button size="sm" onClick={() => onAction({ type: "play", cards: selected })} disabled={!canPlay}>
                  出牌
                </Button>
                <Button size="sm" variant="secondary" onClick={() => onAction({ type: "pass" })} disabled={!canPass}>
                  不出
                </Button>
                <Button size="sm" variant="ghost" onClick={() => setSelected([])} disabled={selected.length === 0}>
                  清空选中
                </Button>
              </div>
            )}
            {(view.phase === "tribute" || view.phase === "return_tribute") && canMove && (
              <div className="mt-1 flex flex-wrap justify-center gap-2">
                <Button size="sm" onClick={() => selected[0] !== undefined && onAction(view.phase === "tribute" ? { type: "tribute", card: selected[0] } : { type: "return_tribute", card: selected[0] })} disabled={!canConfirmTribute}>
                  {view.phase === "tribute" ? "确认进贡" : "确认还贡"}
                </Button>
              </div>
            )}
            {!iAmActive && canMove && view.phase !== "finished" && (
              <div className="text-xs text-teal-100/70">等待其他玩家…</div>
            )}
          </div>

          <SeatPanel
            title="右对手"
            seatId={rightSeat}
            nickname={nameOf(rightSeat)}
            count={view.handCounts[rightSeat] ?? 0}
            finishRank={finishRankOf(rightSeat)}
            online={onlineOf(rightSeat)}
            active={view.activePlayers.includes(rightSeat)}
            team={teamOf(rightSeat)}
            isMe={rightSeat === mySeatId && isPlayer}
          />
        </div>

        <div className="mt-3 grid grid-cols-[minmax(0,1fr)_auto] items-end gap-3">
          <SeatPanel
            title={isPlayer ? "我" : "s0（视角）"}
            seatId={bottomSeat}
            nickname={nameOf(bottomSeat)}
            count={view.handCounts[bottomSeat] ?? (view.hand?.length ?? 0)}
            finishRank={finishRankOf(bottomSeat)}
            online={onlineOf(bottomSeat)}
            active={view.activePlayers.includes(bottomSeat)}
            team={teamOf(bottomSeat)}
            isMe={bottomSeat === mySeatId && isPlayer}
          />
          <div className="flex items-center gap-1 text-xs text-teal-50/90">
            <button
              type="button"
              onClick={() => setSort("strength")}
              className={`rounded px-2 py-1 ${sort === "strength" ? "bg-teal-50 text-teal-900" : "hover:bg-teal-800"}`}
            >
              按级牌
            </button>
            <button
              type="button"
              onClick={() => setSort("rank")}
              className={`rounded px-2 py-1 ${sort === "rank" ? "bg-teal-50 text-teal-900" : "hover:bg-teal-800"}`}
            >
              按点数
            </button>
          </div>
        </div>
      </div>

      {/* 手牌 */}
      <div className="rounded-lg border border-gray-200 bg-white p-3 shadow-sm">
        <div className="mb-2 flex items-center justify-between text-xs text-gray-500">
          <span>
            {isPlayer ? "我的手牌" : "s0 手牌"} <b className="font-mono text-gray-700">{sorted.length}</b> 张{selected.length > 0 && <span> · 已选 {selected.length}</span>}
          </span>
          <span>点击选牌，再点取消；红桃级牌为“配”</span>
        </div>
        {sorted.length === 0 ? (
          <p className="text-sm text-gray-500">{isPlayer ? "无手牌" : "观战视角不展示手牌"}</p>
        ) : (
          <div className="flex flex-wrap gap-1.5 pt-4">
            {sorted.map((c) => (
              <CardFace
                key={c.id}
                card={c}
                levelRank={levelRank}
                selected={selected.includes(c.id)}
                onClick={selectable(c) ? () => toggle(c) : undefined}
                dimmed={canMove && (view.phase === "tribute" || view.phase === "return_tribute") && eligible.size > 0 && !eligible.has(c.id)}
              />
            ))}
          </div>
        )}
      </div>

      {/* 终局回放：四家明牌 */}
      {showAllHands && view.hands && (
        <div className="grid grid-cols-2 gap-3 md:grid-cols-4">
          {seats.map((seat) => (
            <div key={seat} className="rounded-lg border border-gray-200 bg-white p-3 shadow-sm">
              <div className="mb-2 text-sm font-semibold text-gray-900">
                {seat}
                {finishRankOf(seat) !== null && <span className="ml-2 text-xs text-amber-700">第 {finishRankOf(seat)} 名</span>}
              </div>
              <CardStack cards={sortByStrength(view.hands?.[seat] ?? [], levelRank)} levelRank={levelRank} small />
            </div>
          ))}
        </div>
      )}
    </div>
  )
}
