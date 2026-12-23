import { useEffect, useState, type ReactNode } from "react"
import type { GameId } from "../net/types"
import { navigate } from "../pages/Lobby"
import { isGameVisible, useHiddenGames } from "../store/hiddenGames"
import { DuelGuide } from "./DuelGuide"
import { GomokuGuide } from "./GomokuGuide"
import { ChessGuide } from "./ChessGuide"
import { DoudizhuGuide } from "./DoudizhuGuide"
import { GuandanGuide } from "./GuandanGuide"
import { HoldemGuide } from "./HoldemGuide"
import { MahjongGuide } from "./MahjongGuide"
import { XiangqiGuide } from "./XiangqiGuide"

export const LEARN_GAMES: { id: GameId; label: string }[] = [
  { id: "chess", label: "国际象棋" },
  { id: "xiangqi", label: "中国象棋" },
  { id: "gomoku", label: "五子棋" },
  { id: "reversi", label: "黑白棋" },
  { id: "jungle", label: "斗兽棋" },
  { id: "guandan", label: "掼蛋" },
  { id: "doudizhu", label: "斗地主" },
  { id: "texas_holdem", label: "德州扑克" },
  { id: "mahjong", label: "麻将" },
]

/** 可折叠的小节标题；compact 时字号与间距更紧凑。 */
export function Section({
  title,
  compact,
  children,
  aside,
}: {
  title: ReactNode
  compact?: boolean
  children: ReactNode
  aside?: ReactNode
}) {
  return (
    <section className={compact ? "mb-4" : "mb-8"}>
      <div className="mb-2 flex flex-wrap items-baseline justify-between gap-2">
        <h3 className={`font-semibold text-gray-900 ${compact ? "text-sm" : "text-lg"}`}>{title}</h3>
        {aside}
      </div>
      {children}
    </section>
  )
}

/** 一条规则要点。 */
export function Rule({ children, compact }: { children: ReactNode; compact?: boolean }) {
  return (
    <li className={`flex gap-2 text-gray-700 ${compact ? "text-xs leading-5" : "text-sm leading-6"}`}>
      <span className="mt-[0.55em] size-1.5 shrink-0 rounded-full bg-teal-500" aria-hidden />
      <span>{children}</span>
    </li>
  )
}

export function Rules({ items, compact }: { items: ReactNode[]; compact?: boolean }) {
  return (
    <ul className={`space-y-1 ${compact ? "" : "space-y-1.5"}`}>
      {items.map((item, i) => (
        <Rule key={i} compact={compact}>
          {item}
        </Rule>
      ))}
    </ul>
  )
}

/** 棋盘图例中的色块说明。 */
export function Legend({ items }: { items: { color: string; label: string }[] }) {
  return (
    <div className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-gray-600">
      {items.map((it) => (
        <span key={it.label} className="inline-flex items-center gap-1.5">
          <span className={`inline-block size-3 rounded-sm ${it.color}`} aria-hidden />
          {it.label}
        </span>
      ))}
    </div>
  )
}

/** 通用卡片容器。 */
export function Card({ children, className = "", compact }: { children: ReactNode; className?: string; compact?: boolean }) {
  return (
    <div className={`rounded-lg border border-gray-200 bg-white ${compact ? "p-3" : "p-4"} shadow-sm ${className}`}>{children}</div>
  )
}

/** 棋子切换按钮组。 */
export function PiecePicker<T extends string>({
  options,
  value,
  onChange,
  compact,
}: {
  options: { id: T; label: ReactNode }[]
  value: T
  onChange: (id: T) => void
  compact?: boolean
}) {
  return (
    <div className="flex flex-wrap gap-1.5" role="tablist" aria-label="选择棋子">
      {options.map((opt) => {
        const active = opt.id === value
        return (
          <button
            key={opt.id}
            type="button"
            role="tab"
            aria-selected={active}
            onClick={() => onChange(opt.id)}
            className={`inline-flex items-center gap-1 rounded-md border font-medium transition-colors ${
              compact ? "px-2 py-0.5 text-xs" : "px-2.5 py-1 text-sm"
            } ${
              active ? "border-teal-600 bg-teal-50 text-teal-800" : "border-gray-300 bg-white text-gray-700 hover:bg-gray-50"
            }`}
          >
            {opt.label}
          </button>
        )
      })}
    </div>
  )
}

export function LearnContent({
  gameId,
  onSelectGame,
  compact,
}: {
  gameId: GameId
  onSelectGame?: (id: GameId) => void
  compact?: boolean
}) {
  const holdemEnabled = useHiddenGames((s) => s.holdemEnabled)
  // 直达德扑房间内打开规则抽屉时保留德扑标签，允许切去其它标签后再切回。
  const allowHoldem = holdemEnabled || Boolean(compact && gameId === "texas_holdem")
  const visibleGames = LEARN_GAMES.filter((g) => isGameVisible(g.id, allowHoldem))

  const [tab, setTab] = useState<GameId>(gameId)
  useEffect(() => setTab(gameId), [gameId])
  const effectiveTab: GameId = isGameVisible(tab, allowHoldem) ? tab : "chess"
  useEffect(() => {
    if (tab !== effectiveTab) setTab(effectiveTab)
  }, [tab, effectiveTab])

  const pick = (id: GameId) => {
    setTab(id)
    if (onSelectGame) onSelectGame(id)
  }

  return (
    <div className={compact ? "text-sm" : ""}>
      {onSelectGame && (
        <div className={`flex flex-wrap gap-1.5 ${compact ? "mb-3" : "mb-5"}`} role="tablist" aria-label="选择游戏">
          {visibleGames.map((g) => (
            <button
              key={g.id}
              type="button"
              role="tab"
              aria-selected={g.id === effectiveTab}
              onClick={() => pick(g.id)}
              className={`rounded-md border px-3 py-1.5 text-sm font-medium transition-colors ${
                g.id === effectiveTab ? "border-blue-600 bg-blue-50 text-blue-700" : "border-gray-300 bg-white text-gray-700 hover:bg-gray-50"
              }`}
            >
              {g.label}
            </button>
          ))}
        </div>
      )}

      {effectiveTab === "chess" && <ChessGuide compact={compact} />}
      {effectiveTab === "xiangqi" && <XiangqiGuide compact={compact} />}
      {effectiveTab === "gomoku" && <GomokuGuide />}
      {(effectiveTab === "reversi" || effectiveTab === "jungle") && <DuelGuide key={effectiveTab} kind={effectiveTab} />}
      {effectiveTab === "guandan" && <GuandanGuide compact={compact} />}
      {effectiveTab === "doudizhu" && <DoudizhuGuide compact={compact} />}
      {effectiveTab === "texas_holdem" && <HoldemGuide compact={compact} />}
      {effectiveTab === "mahjong" && <MahjongGuide compact={compact} />}

      {!compact && (
        <div className="mt-10 flex flex-wrap items-center justify-between gap-3 rounded-lg border border-teal-200 bg-teal-50 p-4">
          <div>
            <p className="font-semibold text-teal-900">看懂了？去大厅开一局实战</p>
            <p className="text-sm text-teal-800">可以先和 Bot 练手，再邀请朋友对局。</p>
          </div>
          <button
            type="button"
            onClick={() => navigate("/")}
            className="inline-flex items-center gap-1 rounded-md bg-teal-600 px-4 py-2 text-sm font-medium text-white hover:bg-teal-700"
          >
            去大厅开一局实战 →
          </button>
        </div>
      )}
    </div>
  )
}
