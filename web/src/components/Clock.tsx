import { useEffect, useState } from "react"
import type { GameClock } from "../net/types"

interface ClockProps {
  /** 服务端 game.state.payload.clock 快照；每次收到新快照时重新作为基准。 */
  clock: GameClock | null
  seatId: string
  label: string
}

/** 低于此阈值进入红色低时警告。 */
export const LOW_TIME_MS = 30_000

export function formatClock(ms: number): string {
  const total = Math.max(0, Math.floor(ms / 1000))
  const m = Math.floor(total / 60)
  const s = total % 60
  const tenths = Math.max(0, Math.floor((ms % 1000) / 100))
  return total >= 60 ? `${m}:${String(s).padStart(2, "0")}` : `${s}.${tenths}`
}

/**
 * 基于 performance.now() + requestAnimationFrame 的本地棋钟，不依赖墙钟。
 * 仅当 clock.enabled && !clock.paused && clock.activePlayers.includes(seatId) 时本地递减。
 * 外观为数字棋钟徽章：行棋方带发光描边，低于 30s 脉冲红色警告。
 */
export function Clock({ clock, seatId, label }: ClockProps) {
  const remainingMs = clock?.enabled ? (clock.remainingMs?.[seatId] ?? null) : null
  const active = !!clock && clock.enabled && !clock.paused && clock.activePlayers.includes(seatId)
  const [display, setDisplay] = useState<number>(() => remainingMs ?? 0)

  useEffect(() => {
    if (remainingMs === null) return
    if (!active) {
      setDisplay(remainingMs)
      return
    }
    const start = performance.now()
    let raf = 0
    const tick = (now: number) => {
      setDisplay(Math.max(0, remainingMs - (now - start)))
      raf = requestAnimationFrame(tick)
    }
    raf = requestAnimationFrame(tick)
    return () => cancelAnimationFrame(raf)
  }, [remainingMs, active])

  if (remainingMs === null) {
    return (
      <span className="inline-flex items-center gap-1.5 rounded-full border border-gray-200 bg-white/60 px-2.5 py-1 text-xs text-gray-500">
        <span>{label}</span>
        <span className="font-sans">不限时</span>
      </span>
    )
  }

  const low = active && display < LOW_TIME_MS
  const critical = active && display < 10_000
  const time = formatClock(display)

  return (
    <span
      className={`relative inline-flex items-center gap-2 rounded-lg px-3 py-1.5 font-mono text-base tabular-nums tracking-wide shadow-md transition-all duration-200 ${
        active
          ? low
            ? "animate-pulse border-2 border-red-500 bg-gradient-to-b from-red-600 to-red-800 text-white ring-2 ring-red-300/70"
            : "border-2 border-amber-400 bg-gradient-to-b from-gray-900 to-black text-amber-50 ring-2 ring-amber-300/60 shadow-amber-200/40"
          : "border border-gray-300 bg-gradient-to-b from-gray-100 to-gray-200 text-gray-700"
      } ${critical ? "[animation-duration:0.6s]" : ""}`}
      data-testid="clock-badge"
      data-active={active ? "true" : "false"}
      data-low={low ? "true" : "false"}
    >
      <span className={`font-sans text-xs ${active ? "opacity-90" : "opacity-70"}`}>{label}</span>
      <span className={`inline-block ${active ? "text-lg font-semibold" : "font-medium"}`} style={{ fontVariantNumeric: "tabular-nums" }}>
        {time}
      </span>
      {active && <span className="absolute -right-1 -top-1 h-2.5 w-2.5 rounded-full bg-amber-400 shadow-[0_0_8px_2px_rgba(251,191,36,0.6)]" aria-hidden />}
    </span>
  )
}
