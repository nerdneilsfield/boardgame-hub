import { useEffect, useState } from "react"
import type { GameClock } from "../net/types"

interface ClockProps {
  /** 服务端 game.state.payload.clock 快照；每次收到新快照时重新作为基准。 */
  clock: GameClock | null
  seatId: string
  label: string
}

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

  if (remainingMs === null) return <span className="text-sm text-gray-500">{label} · 不限时</span>

  const low = display < 10_000
  return (
    <span
      className={`inline-flex items-center gap-2 rounded-md px-2.5 py-1 font-mono text-sm tabular-nums ${
        active ? (low ? "bg-red-600 text-white" : "bg-gray-900 text-white") : "bg-gray-100 text-gray-700"
      }`}
    >
      <span className="font-sans text-xs opacity-80">{label}</span>
      {formatClock(display)}
    </span>
  )
}
