import { useState } from "react"
import "./gomoku.css"

export interface GomokuView {
  seats: [string, string]
  moves: number[]
  winning?: number[]
}

const points = Array.from({ length: 225 }, (_, i) => i)
const stars = [48, 56, 112, 168, 176]
export const gomokuCoord = (p: number) => `${String.fromCharCode(65 + p % 15)}${15 - Math.floor(p / 15)}`

interface Props {
  view: GomokuView
  canMove: boolean
  hint?: unknown
  onPlay: (point: number) => void
}

export function GomokuBoard({ view, canMove, hint, onPlay }: Props) {
  const { moves, winning } = view
  const stones = new Map(moves.map((p, i) => [p, i % 2 === 0 ? "黑" : "白"]))
  const last = moves.at(-1)
  const side = moves.length % 2 === 0 ? "黑" : "白"
  const [confirm, setConfirm] = useState(false)
  const [pending, setPending] = useState<{ point: number; ply: number }>()
  const preview = canMove && pending?.ply === moves.length ? pending.point : undefined
  const [cursor, setCursor] = useState(112)
  return (
    <div className="mx-auto max-w-[640px]">
      <div className="gomoku" data-color={side} role="group" aria-label="五子棋棋盘">
        {points.map(p => {
          const stone = stones.get(p)
          const suggested = canMove && p === hint && !stone
          return (
            <button key={p} type="button" aria-disabled={!canMove || !!stone}
              aria-label={`${gomokuCoord(p)} ${stone ? `${stone}子` : "空位"}${last === p ? " 最后一手" : ""}${suggested ? " 推荐" : ""}`}
              tabIndex={canMove && cursor === p ? 0 : -1}
              onFocus={() => setCursor(p)}
              onKeyDown={event => {
                const offsets: Record<string, number> = {
                  ArrowLeft: p % 15 ? -1 : 0, ArrowRight: p % 15 === 14 ? 0 : 1, ArrowUp: -15, ArrowDown: 15,
                }
                if (!canMove || !Object.hasOwn(offsets, event.key)) return
                event.preventDefault()
                const target = event.currentTarget.parentElement?.children[p + offsets[event.key]]
                if (target instanceof HTMLButtonElement) target.focus()
              }}
              onClick={() => { if (!canMove || stone) return
                if (confirm) setPending({ point: p, ply: moves.length })
                else onPlay(p) }}>
              {stars.includes(p) && <span className="gomoku-star" />}
              <span className="gomoku-stone" data-stone={stone} data-win={winning?.includes(p)} />
              {last === p && <span className="gomoku-last" />}
              {preview === p && <span className="pending-stone" />}
              {suggested && <span className="gomoku-hint" />}
            </button>
          )
        })}
      </div>
      {canMove && <div className="play-tools">
        <label><input type="checkbox" checked={confirm} onChange={e => { setConfirm(e.target.checked); setPending(undefined) }} /> 落子前确认</label>
        {confirm && <button disabled={preview === undefined} onClick={() => {
          if (preview !== undefined) onPlay(preview)
          setPending(undefined)
        }}>{preview === undefined ? "请选择落点" : `确认落子 ${gomokuCoord(preview)}`}</button>}
      </div>}
      <div className="mt-2 flex flex-wrap justify-between gap-2 text-sm" aria-live="polite">
        <span>{last === undefined ? "黑先白后 · 五子连珠获胜" : `第 ${moves.length} 手 · ${stones.get(last)} ${gomokuCoord(last)}`}</span>
        {canMove && <strong className="text-(--accent)">请落{side}子{typeof hint === "number" && ` · 推荐 ${gomokuCoord(hint)}`}</strong>}
      </div>
    </div>
  )
}
