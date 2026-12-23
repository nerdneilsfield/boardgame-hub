import { useEffect, useMemo, useState, type KeyboardEvent } from "react"
import { PrefsToolbar } from "../../components/PrefsToolbar"
import { useAssist } from "../../store/assist"
import { navigate } from "../../pages/Lobby"
import { conflict, digits, generate, levels, peers, solve, validSave, type Game, type Level } from "./model"
import "./sudoku.css"

const key = "sudoku.v1"
function load(): Game {
  try {
    const saved = JSON.parse(localStorage.getItem(key) ?? "null")
    if (validSave(saved)) return saved
  } catch {
    // 存储不可用或旧存档损坏时仍可开局。
  }
  return generate("简单")
}

export function Sudoku() {
  const [game, setGame] = useState(load)
  const { puzzle, cells, level } = game
  const [selected, select] = useState(() => Math.max(0, cells.indexOf(0)))
  const [future, setFuture] = useState<number[][]>([])
  const [history, setHistory] = useState<number[][]>([])
  const [saved, setSaved] = useState(false)
  const [next, setNext] = useState(level)
  const assist = useAssist(s => s.enabled)
  const answer = useMemo(() => assist ? solve(puzzle) : null, [assist, puzzle])
  const [preview, setPreview] = useState(false)
  useEffect(() => { if (!assist) setPreview(false) }, [assist])
  const showing = preview && !!answer
  const board = showing ? answer : cells
  const errors = cells.map((n, i) => answer ? !!n && n !== answer[i] : conflict(cells, i))
  const mistakes = errors.filter(Boolean).length
  const blanks = puzzle.filter(n => !n).length
  const empty = cells.filter(n => !n).length
  const solved = !empty && !errors.includes(true)
  const locked = showing || solved || !!puzzle[selected]

  useEffect(() => {
    try {
      localStorage.setItem(key, JSON.stringify(game))
      setSaved(true)
    } catch {
      setSaved(false)
    }
  }, [game])

  function fill(n: number) {
    if (locked || cells[selected] === n) return
    const updated = cells.slice()
    updated[selected] = n
    setFuture([])
    setHistory([...history, cells])
    setGame({ ...game, cells: updated })
  }

  function undo() {
    const previous = history.at(-1)
    if (!previous) return
    select(previous.findIndex((n, i) => n !== cells[i]))
    setGame({ ...game, cells: previous })
    setFuture([...future, cells])
    setHistory(history.slice(0, -1))
  }

  function redo() {
    const restored = future.at(-1)
    if (!restored) return
    select(restored.findIndex((n, i) => n !== cells[i]))
    setGame({ ...game, cells: restored })
    setHistory([...history, cells])
    setFuture(future.slice(0, -1))
  }

  function start(reset: boolean) {
    const changed = cells.some((n, i) => n !== puzzle[i])
    if (changed && !solved && !window.confirm("当前填写的数字将被清除，继续吗？")) return
    const fresh = reset ? { ...game, cells: puzzle.slice() } : generate(next)
    setPreview(false)
    setGame(fresh)
    setFuture([])
    setHistory([])
    select(fresh.cells.indexOf(0))
  }

  function onKey(event: KeyboardEvent<HTMLDivElement>) {
    if (!showing && (event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "z") {
      event.preventDefault()
      if (event.shiftKey) redo()
      else undo()
      return
    }
    if (event.ctrlKey || event.metaKey || event.altKey) return
    const k = event.key
    const offsets: Record<string, number> = {
      ArrowLeft: selected % 9 ? -1 : 0, ArrowRight: selected % 9 === 8 ? 0 : 1,
      ArrowUp: -9, ArrowDown: 9,
    }
    if (/^[1-9]$/.test(k)) fill(Number(k))
    else if (["0", "Backspace", "Delete"].includes(k)) fill(0)
    else if (Object.hasOwn(offsets, k)) {
      const target = selected + offsets[k]
      event.currentTarget.querySelectorAll<HTMLButtonElement>(".sudoku-cell")[target]?.focus()
    } else return
    event.preventDefault()
  }

  const status = showing ? "答案预览 · 进度已保留" : solved ? "全部正确，恭喜通关！"
    : mistakes ? (answer ? `有 ${mistakes} 格填错了` : "红色格内有重复数字") : `还剩 ${empty} 格`

  return (
    <main className="sudoku mx-auto px-4 py-5">
      <header className="mb-5 flex flex-wrap items-center justify-between gap-2">
        <button onClick={() => navigate("/")}>← 返回大厅</button>
        <PrefsToolbar />
      </header>
      <div className="sudoku-layout" onKeyDown={onKey}>
        <section>
          <div className="mb-3 flex items-baseline justify-between">
            <h1 className="font-serif text-3xl font-bold tracking-widest">数独
              <span className="ml-3 text-base text-(--accent)">{level}</span>
            </h1>
            <span role="status" className="text-sm font-medium">{status}</span>
          </div>
          <div className="sudoku-grid grid grid-cols-9">
            {board.map((n, i) => (
              <button key={i} tabIndex={selected === i ? 0 : -1}
                className="sudoku-cell aspect-square"
                aria-label={`第${Math.floor(i / 9) + 1}行第${i % 9 + 1}列，${puzzle[i] ? "题目" : ""}${n || "空"}`}
                aria-pressed={selected === i} aria-invalid={!showing && errors[i]}
                data-fixed={!!puzzle[i]} data-peer={peers[selected].includes(i)} data-match={!!n && n === board[selected]}
                onFocus={() => select(i)} onClick={() => select(i)}>{n || ""}</button>
            ))}
          </div>
        </section>
        <aside className="sudoku-tools">
          <div className="flex items-center gap-3 text-sm tabular-nums">
            已填 {blanks - empty} / {blanks}
            <progress className="h-2 w-0 flex-1 accent-(--accent)" max={blanks || 1} value={blanks - empty} />
          </div>
          <div className="sudoku-pad grid grid-cols-9 gap-1 md:grid-cols-3 md:gap-2">
            {digits.map(n => <button key={n} disabled={locked} onClick={() => fill(n)}>{n}</button>)}
          </div>
          <div className="grid grid-cols-4 gap-1 text-sm">
            <button disabled={locked || !cells[selected]} onClick={() => fill(0)}>擦除</button>
            <button disabled={showing || !history.length} onClick={undo}>撤销</button>
            <button disabled={showing || !future.length} onClick={redo}>重做</button>
            <button disabled={showing} onClick={() => start(true)}>重填</button>
          </div>
          {answer && !solved && (
            <section className="grid grid-cols-2 gap-2 text-sm">
              <p className="col-span-2 font-medium text-(--accent)">辅助模式 · 自动标出错格</p>
              <button disabled={locked || cells[selected] === answer[selected]}
                onClick={() => fill(answer[selected])}>填对当前格</button>
              <button aria-pressed={showing} onClick={() => setPreview(!preview)}>
                {showing ? "返回作答" : "查看答案"}
              </button>
            </section>
          )}
          <div className="flex gap-2 border-t border-current/20 pt-4">
            <select aria-label="下一题难度" className="min-w-0 flex-1 px-2 text-sm" value={next}
              onKeyDown={e => e.stopPropagation()} onChange={e => setNext(e.target.value as Level)}>
              {(Object.keys(levels) as Level[]).map(l => <option key={l} value={l}>{l} · {levels[l]} 提示</option>)}
            </select>
            <button className="sudoku-new px-5" onClick={() => start(false)}>换一题</button>
          </div>
          <p className="text-xs opacity-80">{saved ? "进度已保存在此浏览器" : "无法保存进度，离开页面后可能丢失"}</p>
        </aside>
      </div>
      <details className="mt-5 text-sm leading-7">
        <summary className="cursor-pointer font-medium">规则与键盘操作</summary>
        每行、每列和每个九宫格都要填入 1–9，数字不能重复。选格后点按数字或用键盘输入，方向键移动，退格键擦除。Ctrl 或 ⌘ + Z 撤销，加 Shift 重做。
      </details>
    </main>
  )
}
