import { useState } from "react"

export function BoardTools({ selected, targets, last, canMove, rotated, flip, clear }: {
  selected: string
  targets: number
  last?: string | null
  canMove: boolean
  rotated: boolean
  flip: () => void
  clear: () => void
}) {
  return (
    <div className="play-tools">
      <span role="status">{selected ? `已选 ${selected} · ${targets} 个落点` : canMove ? "轮到你 · 选择棋子" : last ? `上一步 ${last.slice(0, 2)} → ${last.slice(2, 4)}` : "等待落子"}</span>
      {selected && <button onClick={clear}>取消选棋</button>}
      <button aria-pressed={rotated} onClick={flip}>翻转棋盘</button>
    </div>
  )
}

// Select a contiguous range by its endpoints. This also works across wrapped rows.
export function useHandRange(ids: number[], selected: number[], change: (ids: number[]) => void) {
  const [range, setRange] = useState(false)
  const [anchor, setAnchor] = useState<number | null>(null)
  function reset() {
    setRange(false)
    setAnchor(null)
  }
  function pick(id: number, toggle: () => void) {
    if (!range) return toggle()
    if (anchor === null || !ids.includes(anchor)) return setAnchor(id)
    change(extendRange(ids, selected, anchor, id))
    reset()
  }
  const tools = (
    <div className="play-tools">
      <span role="status">{range ? anchor === null ? "点第一张牌" : "点最后一张牌" : `轮到你 · 已选 ${selected.length} 张`}</span>
      <button aria-pressed={range} onClick={() => range ? reset() : setRange(true)}>{range ? "取消连选" : "连续选牌"}</button>
      {selected.length > 0 && <button onClick={() => { reset(); change([]) }}>清空</button>}
    </div>
  )
  return { pick, tools, anchor, reset }
}

export function extendRange(ids: number[], selected: number[], start: number, end: number) {
  const a = ids.indexOf(start)
  const b = ids.indexOf(end)
  if (a < 0 || b < 0) return selected
  return [...new Set([...selected, ...ids.slice(Math.min(a, b), Math.max(a, b) + 1)])]
}
