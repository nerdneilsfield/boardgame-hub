import { useState, type CSSProperties } from "react"
import type { EngineHintLine } from "../../net/types"
import "./duel.css"

export type Move = { from: number; to: number }
export interface DuelView {
  kind: "reversi" | "jungle"
  seats: [string, string]
  side: number
  board: number[]
  ply: number
  quiet: number
  last?: Move & { flips?: number[]; captured?: number; passed?: boolean }
  end?: string
}

const beasts = " 鼠猫狗狼豹虎狮象"
export function square(i: number, width: number) {
  return `${String.fromCharCode(65 + i % width)}${16 - width - Math.floor(i / width)}`
}
function terrain(i: number) {
  if (i === 3 || i === 59) return "穴"
  if ([2, 4, 10, 52, 58, 60].includes(i)) return "陷"
  if (i >= 21 && i < 42 && [1, 2, 4, 5].includes(i % 7)) return "河"
  return ""
}

interface Props {
  view: DuelView
  legal: Move[]
  canMove: boolean
  onPlay: (move: Move) => void
  hint?: EngineHintLine
  loading?: boolean
}

export function DuelBoard({ view, legal, canMove, onPlay, hint, loading }: Props) {
  const { board, side, last, ply } = view
  const jungle = view.kind === "jungle"
  const width = jungle ? 7 : 8
  const [selected, select] = useState(-1)
  const [cursor, focus] = useState(jungle ? 56 : 19)
  const names = jungle ? ["红", "蓝"] : ["黑", "白"]
  const counts = [1, -1].map(sign => board.filter(c => sign * c > 0).length)
  const to = hint?.action.to
  const from = hint?.action.from
  const coord = (i: number) => square(i, width)
  const label = (c: number) => c ? names[c > 0 ? 0 : 1] + (jungle ? beasts[Math.abs(c)] : "子") : ""
  const dx = (i: number) => last ? last.from % width - i % width : 0
  const dy = (i: number) => last ? Math.floor(last.from / width) - Math.floor(i / width) : 0
  const feedback = last?.passed ? "对方无棋可下，原方继续" : last?.flips ? `翻转 ${last.flips.length} 子`
    : last?.captured ? `吃掉${label(last.captured)}` : last && Math.abs(dx(last.to)) + Math.abs(dy(last.to)) > 1 ? "跳河" : ""

  return (
    <div className={`duel ${view.kind}`}>
      <div className="duel-score">
        <span>{names[0]}方 <b>{counts[0]}</b></span>
        <div className="duel-meter"><div style={{ width: `${100 * counts[0] / (counts[0] + counts[1])}%` }} /></div>
        <span><b>{counts[1]}</b> {names[1]}方</span>
      </div>
      <div className="duel-grid" role="group" aria-label={jungle ? "斗兽棋" : "黑白棋"}>
        {board.slice(0, jungle ? 63 : 64).map((c, i) => {
          const land = jungle ? terrain(i) : ""
          const available = canMove && jungle && legal.some(m => m.from === i)
          const move = canMove && legal.find(m => m.to === i && m.from === selected)
          const target = last?.to === i
          const flip = last?.flips?.includes(i)
          const recommended = canMove && (to === i || from === i)
          const active = selected === i && available
          return (
            <button type="button" key={i} data-land={land} data-last={target} data-hint={recommended}
              data-selected={active} data-target={!!move} aria-disabled={!available && !move}
              aria-label={`${coord(i)} ${label(c)} ${land}${move ? " 可落子" : ""}${recommended ? " 推荐" : ""}`}
              tabIndex={canMove && cursor === i ? 0 : -1} onFocus={() => focus(i)}
              onKeyDown={e => {
                if (!canMove) return
                const offset: Record<string, number> = { ArrowUp: -width, ArrowDown: width,
                  ArrowLeft: i % width ? -1 : 0, ArrowRight: i % width === width - 1 ? 0 : 1 }
                if (e.key === "Escape") select(-1)
                if (!Object.hasOwn(offset, e.key)) return
                e.preventDefault()
                const next = e.currentTarget.parentElement?.children[i + offset[e.key]]
                if (next instanceof HTMLButtonElement) next.focus()
              }}
              onClick={() => {
                if (!canMove) return
                if (move) onPlay(move)
                select(available && !active ? i : -1)
              }}>
              {land && land !== "河" && <span className="duel-land">{land}</span>}
              {c !== 0 && <span key={target || flip ? ply : "still"} data-team={Math.sign(c)}
                className={`duel-token ${target ? "arrive" : flip ? "flip" : ""}`}
                style={{ "--dx": `${dx(i) * 100}%`, "--dy": `${dy(i) * 100}%`,
                  animationDelay: flip && last ? `${Math.max(Math.abs(i % 8 - last.to % 8), Math.abs(Math.floor(i / 8) - Math.floor(last.to / 8))) * 46}ms` : undefined } as CSSProperties}>
                <span className="duel-face">{jungle && <>{beasts[Math.abs(c)]}<small>{Math.abs(c)}</small></>}</span>
                {flip && <span className="duel-back" />}
              </span>}
              {target && !!last?.captured && <span key={`hit${ply}`} className="duel-hit" />}
            </button>
          )
        })}
      </div>
      <div className="duel-info" role="status">
        <span>{last ? `第 ${ply} 手 · ${coord(last.to)} ${feedback}` : jungle ? "红先 · 选棋后点击目标格" : "黑先 · 点击光点落子"}</span>
        {canMove && <strong>请走{names[side === 1 ? 0 : 1]}方</strong>}
      </div>
      {jungle && <p className="mt-1 text-xs">象 8 › 狮 7 › 虎 6 › 豹 5 › 狼 4 › 狗 3 › 猫 2 › 鼠 1　鼠可吃象 · {view.quiet}/100 手未吃子</p>}
      {canMove && loading && <p>推演中…</p>}
      {canMove && typeof to === "number" && <p className="mt-2 text-sm font-semibold text-(--accent)">
        推荐 {jungle && typeof from === "number" && `${coord(from)} → `}{coord(to)} · {hint?.reason}
      </p>}
    </div>
  )
}
