import { BoardTools } from "../PlayTools"
import { useEffect, useMemo, useRef, useState, type CSSProperties } from "react"
import { analyzeChessTactics } from "../../assist/chessTactics"
import { useAssist } from "../../store/assist"
import { CHESS_THEMES, usePrefs } from "../../store/prefs"
import type { EngineHintLine, EngineHintPayload } from "../../net/types"
import { Piece, type PieceColor, type PieceKind } from "./Piece"

export interface ChessView {
  fen: string
  /** 行棋方席位 ID（whiteSeat 或 blackSeat），不是 "w" | "b"。 */
  turn: string
  whiteSeat: string
  blackSeat: string
  inCheck: boolean
  lastMove: string
  moves: string[]
}

interface ChessBoardProps {
  view: ChessView
  /** 后端在非象棋游戏或无合法动作时可能下发 null 或对象，这里安全收窄。 */
  legalActions: unknown
  mySeatId: string
  canMove: boolean
  onSubmit: (uci: string) => void
  /** 服务端引擎 MultiPV 分析；缺省或关闭战辅时为 null。 */
  engineHint?: EngineHintPayload | null
  hintLoading?: boolean
}

const SIZE = 8
const CELL = 12.5
const PROMO: PieceKind[] = ["q", "r", "b", "n"]

/** 把引擎评分整理成一句短文案。 */
export function hintScoreText(line: EngineHintLine): string {
  if (line.reason) return line.reason
  if (typeof line.mateIn === "number") return line.mateIn > 0 ? `${line.mateIn}步将杀!` : `防${-line.mateIn}步被杀`
  if (typeof line.scoreCp === "number") return `${line.scoreCp >= 0 ? "+" : ""}${(line.scoreCp / 100).toFixed(2)}`
  return ""
}

interface Square {
  file: number
  rank: number
}

/** "e2" -> {file: 4, rank: 1}，rank 0 是白方底线。 */
function parseSquare(sq: string): Square | null {
  if (sq.length !== 2) return null
  const file = sq.charCodeAt(0) - 97
  const rank = Number(sq[1]) - 1
  if (file < 0 || file > 7 || rank < 0 || rank > 7) return null
  return { file, rank }
}

function squareName(file: number, rank: number): string {
  return `${String.fromCharCode(97 + file)}${rank + 1}`
}

function sameSquare(a: Square | null, b: Square | null): boolean {
  return !!a && !!b && a.file === b.file && a.rank === b.rank
}

interface PieceEntry {
  kind: PieceKind
  color: PieceColor
}

function parseFen(fen: string): Map<string, PieceEntry> {
  const board = new Map<string, PieceEntry>()
  const rows = fen.split(" ")[0]?.split("/") ?? []
  for (let r = 0; r < rows.length && r < SIZE; r += 1) {
    const rank = 7 - r
    let file = 0
    for (const ch of rows[r]) {
      if (ch >= "1" && ch <= "8") {
        file += Number(ch)
      } else {
        const lower = ch.toLowerCase() as PieceKind
        if (file < SIZE) board.set(squareName(file, rank), { kind: lower, color: ch === lower ? "b" : "w" })
        file += 1
      }
    }
  }
  return board
}

/** FEN 里的子数，用于判定是否发生吃子。 */
function pieceCount(fen: string): number {
  return (fen.split(" ")[0] ?? "").replace(/[^a-zA-Z]/g, "").length
}

export function ChessBoard({ view, legalActions, mySeatId, canMove, onSubmit, engineHint = null, hintLoading = false }: ChessBoardProps) {
  const themeKey = usePrefs((s) => s.chessBoardTheme)
  const theme = CHESS_THEMES[themeKey] ?? CHESS_THEMES.wood
  const assistEnabled = useAssist((s) => s.enabled)
  const [rotated, rotate] = useState(false)
  const flipped = (mySeatId === view.blackSeat) !== rotated
  const myColor: PieceColor = mySeatId === view.blackSeat ? "b" : "w"
  const turnColor: PieceColor = view.turn === view.blackSeat ? "b" : "w"
  const legal: string[] = Array.isArray(legalActions) ? legalActions : []
  const [selected, setSelected] = useState<Square | null>(null)
  const [pendingPromo, setPendingPromo] = useState<{ from: string; to: string } | null>(null)
  const [inspectEnemy, setInspectEnemy] = useState<string | null>(null)
  const [showFireNet, setShowFireNet] = useState(false)
  // 耳语条里当前关注的引擎线路；悬停/点击切换箭头。
  const [hoveredLineIdx, setHoveredLineIdx] = useState(0)
  const board = parseFen(view.fen)
  // 可移动的己方棋子：用于悬停提示。
  const movableFrom = new Set<string>()
  if (canMove) {
    for (const uci of legal) movableFrom.add(uci.slice(0, 2))
  }

  // ---- 服务端引擎线路：只接受合法的 4 字符 UCI，优先于本地推荐 ----
  const engineLines = useMemo(() => {
    if (!assistEnabled || !canMove || !engineHint?.lines?.length) return []
    const seen = new Set<string>()
    return engineHint.lines
      .map((line) => {
        const raw = line.uci ?? (typeof line.action?.uci === "string" ? line.action.uci : "")
        const from = parseSquare(raw.slice(0, 2))
        const to = parseSquare(raw.slice(2, 4))
        return { line, uci: raw, from, to }
      })
      .filter((entry) => {
        if (!entry.from || !entry.to || seen.has(entry.uci)) return false
        seen.add(entry.uci)
        return legal.length === 0 || legal.includes(entry.uci)
      })
      .slice(0, 3)
  }, [assistEnabled, canMove, engineHint, legal])
  const activeLineIdx = engineLines.length > 0 ? Math.min(hoveredLineIdx, engineLines.length - 1) : 0
  const activeLine = engineLines[activeLineIdx]
  // 对策：对方最强的应手（虚线箭头）。
  const ponderMove = useMemo(() => {
    const ponder = activeLine?.line.ponder
    if (!ponder || ponder.length < 4) return null
    const from = parseSquare(ponder.slice(0, 2))
    const to = parseSquare(ponder.slice(2, 4))
    return from && to ? { from, to } : null
  }, [activeLine])

  // ---- 落子动效：首帧 / 重连只建基线，绝不重放旧动画 ----
  const animRef = useRef<{ moves: number; pieces: number; inCheck: boolean } | null>(null)
  const [moveFx, setMoveFx] = useState<{ key: number; to: Square; dx: number; dy: number; capture: boolean } | null>(null)
  const [checkFx, setCheckFx] = useState<number | null>(null)

  // 局面变化（对方走子、重连快照）时清掉本地选中态。
  useEffect(() => {
    setSelected(null)
    setPendingPromo(null)
    setInspectEnemy(null)
  }, [view.fen, view.moves.length])

  const lastFrom = view.lastMove ? parseSquare(view.lastMove.slice(0, 2)) : null
  const lastTo = view.lastMove ? parseSquare(view.lastMove.slice(2, 4)) : null

  useEffect(() => {
    const pieces = pieceCount(view.fen)
    const prev = animRef.current
    if (!prev) {
      animRef.current = { moves: view.moves.length, pieces, inCheck: view.inCheck }
      return
    }
    if (view.moves.length === prev.moves + 1 && lastFrom && lastTo) {
      const fromCell = { col: flipped ? 7 - lastFrom.file : lastFrom.file, row: flipped ? lastFrom.rank : 7 - lastFrom.rank }
      const toCell = { col: flipped ? 7 - lastTo.file : lastTo.file, row: flipped ? lastTo.rank : 7 - lastTo.rank }
      setMoveFx({
        key: view.moves.length,
        to: lastTo,
        dx: (fromCell.col - toCell.col) * CELL,
        dy: (fromCell.row - toCell.row) * CELL,
        capture: pieces < prev.pieces,
      })
    }
    if (view.inCheck && !prev.inCheck) setCheckFx(Date.now())
    animRef.current = { moves: view.moves.length, pieces, inCheck: view.inCheck }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [view.moves.length, view.fen, view.inCheck])

  // 将军印章 1.3s 自动消失。
  useEffect(() => {
    if (checkFx === null) return
    const timer = window.setTimeout(() => setCheckFx(null), 1300)
    return () => window.clearTimeout(timer)
  }, [checkFx])

  // 被将军的一方：行棋方的王所在格。
  const kingSq: Square | null = (() => {
    if (!view.inCheck) return null
    for (const [name, piece] of board) {
      if (piece.kind === "k" && piece.color === turnColor) return parseSquare(name)
    }
    return null
  })()

  const movesFrom = (from: Square): string[] => {
    const fromName = squareName(from.file, from.rank)
    return legal.filter((uci) => uci.slice(0, 2) === fromName)
  }

  // ---- 战术辅助分析（未开启时恒为 null，不产生任何额外节点） ----
  const analysis = useMemo(
    () => (assistEnabled ? analyzeChessTactics(view.fen, myColor, canMove ? legal : []) : null),
    [assistEnabled, view.fen, myColor, canMove, legal],
  )

  // 当前选中棋子的每个落点安全度。
  const targetSafety = useMemo(() => {
    const map = new Map<string, "capture" | "unsafe" | "safe">()
    if (!analysis || !selected) return map
    for (const uci of movesFrom(selected)) {
      const safety = analysis.moveSafety[uci]
      if (safety) map.set(uci.slice(2, 4), safety)
    }
    return map
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [analysis, selected, legal])

  const inspectedSquares = new Set<string>(analysis && inspectEnemy ? (analysis.enemyPieceAttacks[inspectEnemy] ?? []) : [])

  const handleSquareClick = (sq: Square) => {
    const name = squareName(sq.file, sq.rank)
    if (assistEnabled) {
      const piece = board.get(name)
      const isMine = !!piece && piece.color === myColor
      const isCaptureTarget = !!selected && movesFrom(selected).some((uci) => uci.slice(2, 4) === name)
      if (piece && !isMine && !isCaptureTarget) {
        setSelected(null)
        setInspectEnemy((cur) => (cur === name ? null : name))
        return
      }
      if (!piece || isMine) setInspectEnemy(null)
    }

    if (!canMove) return
    const piece = board.get(name)
    const isMine = !!piece && piece.color === myColor

    if (selected && !isMine) {
      const candidates = movesFrom(selected).filter((uci) => uci.slice(2, 4) === name)
      if (candidates.length === 0) {
        setSelected(null)
        return
      }
      if (candidates.length === 1 && candidates[0].length === 4) {
        onSubmit(candidates[0])
      } else {
        // 同一起点终点有多条走法 = 升变，让用户选子。
        setPendingPromo({ from: squareName(selected.file, selected.rank), to: name })
      }
      setSelected(null)
      return
    }
    if (isMine && movesFrom(sq).length > 0) {
      setSelected(selected && sameSquare(selected, sq) ? null : sq)
    } else {
      setSelected(null)
    }
  }

  const confirmPromo = (kind: PieceKind) => {
    if (!pendingPromo) return
    onSubmit(`${pendingPromo.from}${pendingPromo.to}${kind}`)
    setPendingPromo(null)
  }

  const targetSet = new Set(selected ? movesFrom(selected).map((uci) => uci.slice(2, 4)) : [])

  const centerOf = (file: number, rank: number) => {
    const col = flipped ? 7 - file : file
    const row = flipped ? rank : 7 - rank
    return { x: col * CELL + CELL / 2, y: row * CELL + CELL / 2 }
  }

  const safetyColor = (name: string): string => {
    const safety = targetSafety.get(name)
    if (safety === "capture") return "#f59e0b"
    if (safety === "unsafe") return "#ef4444"
    if (safety === "safe") return "#10b981"
    return "#14b8a6"
  }

  return (
    <div className="board-frame" onKeyDown={event => {
      if (event.key === "Escape") {
        setSelected(null)
        setPendingPromo(null)
      }
    }}>
      <BoardTools selected={selected ? squareName(selected.file, selected.rank) : ""}
        targets={targetSet.size} last={view.lastMove} canMove={canMove} rotated={rotated}
        flip={() => rotate(!rotated)} clear={() => setSelected(null)} />
    <div className="relative mx-auto w-full max-w-[min(78vh,780px)] rounded-xl p-2 shadow-lg ring-1 ring-black/30 sm:p-3" style={{ background: theme.frame }}>
      {/* 黄铜细线内框 */}
      <div className="pointer-events-none absolute inset-1.5 z-10 rounded-lg border border-amber-300/50 sm:inset-2" aria-hidden />
      <div className="pointer-events-none absolute inset-2.5 z-10 rounded-md border border-amber-200/20 sm:inset-3" aria-hidden />
      <svg viewBox="0 0 100 100" className="block h-auto w-full select-none rounded-md" role="img" aria-label="国际象棋棋盘">
        <defs>
          <filter id="chess-piece-shadow" x="-20%" y="-20%" width="140%" height="160%">
            <feDropShadow dx="0.6" dy="0.9" stdDeviation="0.7" floodColor="#000" floodOpacity="0.35" />
          </filter>
          <radialGradient id="chess-check-glow">
            <stop offset="0%" stopColor="#ef4444" stopOpacity="0.85" />
            <stop offset="60%" stopColor="#dc2626" stopOpacity="0.45" />
            <stop offset="100%" stopColor="#dc2626" stopOpacity="0" />
          </radialGradient>
          <marker id="assist-arrow-head" viewBox="0 0 10 10" refX="7" refY="5" markerWidth="4" markerHeight="4" orient="auto-start-reverse">
            <path d="M 0 0 L 10 5 L 0 10 z" fill="#10b981" />
          </marker>
          <marker id="assist-arrow-head-2" viewBox="0 0 10 10" refX="7" refY="5" markerWidth="4" markerHeight="4" orient="auto-start-reverse">
            <path d="M 0 0 L 10 5 L 0 10 z" fill="#34d399" opacity="0.6" />
          </marker>
          <marker id="assist-ponder-head" viewBox="0 0 10 10" refX="7" refY="5" markerWidth="4" markerHeight="4" orient="auto-start-reverse">
            <path d="M 0 0 L 10 5 L 0 10 z" fill="#f97316" />
          </marker>
        </defs>
        {Array.from({ length: SIZE }, (_, row) =>
          Array.from({ length: SIZE }, (_, col) => {
            const file = flipped ? 7 - col : col
            const rank = flipped ? row : 7 - row
            const name = squareName(file, rank)
            const light = (file + rank) % 2 === 1
            const piece = board.get(name)
            const isLast = sameSquare({ file, rank }, lastFrom) || sameSquare({ file, rank }, lastTo)
            const isSelected = sameSquare({ file, rank }, selected)
            const isTarget = targetSet.has(name)
            const isCheck = sameSquare({ file, rank }, kingSq)
            const movable = !!piece && piece.color === myColor && movableFrom.has(name)
            const isGlideTarget = !!moveFx && sameSquare({ file, rank }, moveFx.to)
            const threatened = !!analysis && analysis.myThreatenedPieces.has(name)
            const fireNet = showFireNet && !!analysis && analysis.enemyAttacked.has(name)
            const inspected = inspectedSquares.has(name)
            // 坐标标签：列标在最底行（屏幕 row 7），行标在最左列（屏幕 col 0）
            const showFile = row === SIZE - 1
            const showRank = col === 0
            return (
              <g
                key={name}
                onClick={() => handleSquareClick({ file, rank })}
                className={canMove ? "cursor-pointer" : undefined}
                data-square={name}
              >
                <rect x={col * CELL} y={row * CELL} width={CELL} height={CELL} fill={light ? theme.light : theme.dark} />
                {isLast && (
                  <rect x={col * CELL} y={row * CELL} width={CELL} height={CELL} fill="#f6f669" opacity={0.55} />
                )}
                {isCheck && (
                  <>
                    <rect x={col * CELL} y={row * CELL} width={CELL} height={CELL} fill="#dc2626" opacity={0.35} />
                    <circle cx={col * CELL + CELL / 2} cy={row * CELL + CELL / 2} r={CELL * 0.75} fill="url(#chess-check-glow)" />
                  </>
                )}
                {fireNet && (
                  <rect x={col * CELL} y={row * CELL} width={CELL} height={CELL} fill="#ef4444" opacity={0.16} data-assist="firenet" />
                )}
                {movable && (
                  <circle
                    cx={col * CELL + CELL / 2}
                    cy={row * CELL + CELL / 2}
                    r={CELL * 0.42}
                    fill="rgba(251,191,36,0.0)"
                    className="transition-[fill] duration-150 hover:[fill:rgba(251,191,36,0.35)]"
                    style={{ pointerEvents: "all" }}
                  />
                )}
                {piece && (
                  <g transform={`translate(${col * CELL} ${row * CELL})`}>
                    <g
                      key={isGlideTarget ? `glide-${moveFx!.key}` : undefined}
                      className={isGlideTarget ? "animate-piece-glide" : undefined}
                      style={isGlideTarget ? ({ "--glide-x": `${moveFx!.dx}px`, "--glide-y": `${moveFx!.dy}px` } as CSSProperties) : undefined}
                    >
                      <g transform={`scale(${(CELL / 45) * (isSelected ? 1.08 : 1)})`} filter="url(#chess-piece-shadow)" className={movable ? "pointer-events-none" : undefined}>
                        <Piece kind={piece.kind} color={piece.color} />
                      </g>
                    </g>
                  </g>
                )}
                {isTarget && (
                  <circle
                    cx={col * CELL + CELL / 2}
                    cy={row * CELL + CELL / 2}
                    r={piece ? CELL * 0.46 : CELL * 0.16}
                    fill={assistEnabled ? safetyColor(name) : piece ? "rgba(20,184,166,0.35)" : "#14b8a6"}
                    fillOpacity={piece && !assistEnabled ? 0.35 : 1}
                    stroke={piece ? (assistEnabled ? safetyColor(name) : "#0f766e") : "none"}
                    strokeWidth={piece ? 0.5 : 0}
                    className="animate-legal-pulse"
                  />
                )}
                {isTarget && assistEnabled && targetSafety.get(name) === "unsafe" && (
                  <text x={col * CELL + CELL / 2} y={row * CELL + CELL / 2 + 1.1} textAnchor="middle" fontSize={3.4} fontWeight={700} fill="#fff" className="pointer-events-none select-none">
                    !
                  </text>
                )}
                {isSelected && (
                  <rect
                    x={col * CELL}
                    y={row * CELL}
                    width={CELL}
                    height={CELL}
                    fill="none"
                    stroke="#f59e0b"
                    strokeWidth={0.8}
                  />
                )}
                {threatened && (
                  <rect
                    x={col * CELL + 0.9}
                    y={row * CELL + 0.9}
                    width={CELL - 1.8}
                    height={CELL - 1.8}
                    fill="none"
                    stroke="#ef4444"
                    strokeWidth={0.55}
                    rx={1}
                    className="animate-assist-glow pointer-events-none"
                    data-assist="threat"
                  />
                )}
                {inspected && (
                  <circle cx={col * CELL + CELL / 2} cy={row * CELL + CELL / 2} r={CELL * 0.2} fill="#ef4444" fillOpacity={0.55} className="pointer-events-none" data-assist="inspect" />
                )}
                {showRank && (
                  <text x={col * CELL + 1.2} y={row * CELL + 3.6} fontSize={3.2} fontWeight={600} fill={light ? theme.coordLight : theme.coordDark} className="pointer-events-none select-none">
                    {rank + 1}
                  </text>
                )}
                {showFile && (
                  <text x={(col + 1) * CELL - 1.2} y={(row + 1) * CELL - 1.0} fontSize={3.2} fontWeight={600} textAnchor="end" fill={light ? theme.coordLight : theme.coordDark} className="pointer-events-none select-none">
                    {String.fromCharCode(97 + file)}
                  </text>
                )}
              </g>
            )
          }),
        )}

        {/* 落点涟漪 + 吃子爆闪 */}
        {moveFx && lastTo && (() => {
          const { x, y } = centerOf(lastTo.file, lastTo.rank)
          return (
            <g key={`fx-${moveFx.key}`} className="pointer-events-none">
              <circle cx={x} cy={y} r={CELL * 0.42} fill="none" stroke="#fbbf24" strokeWidth={0.7} className="animate-land-ripple" data-fx="ripple" />
              {moveFx.capture && <circle cx={x} cy={y} r={CELL * 0.5} fill="none" stroke="#f87171" strokeWidth={1.2} className="animate-capture-burst" data-fx="burst" />}
            </g>
          )
        })()}

        {/* 战术推荐箭头：有引擎线路时画 MultiPV 主/次箭头 + 对策虚线，否则退回本地分析 */}
        {assistEnabled && canMove && engineLines.length > 0 && (
          <g className="pointer-events-none">
            {engineLines.map((entry, i) => {
              const a = centerOf(entry.from!.file, entry.from!.rank)
              const b = centerOf(entry.to!.file, entry.to!.rank)
              const primary = i === activeLineIdx
              return (
                <line
                  key={`engine-${i}-${entry.uci}`}
                  x1={a.x}
                  y1={a.y}
                  x2={b.x}
                  y2={b.y}
                  stroke={primary ? "#10b981" : "#34d399"}
                  strokeWidth={primary ? 1.8 : 1.1}
                  strokeOpacity={primary ? 0.9 : 0.4}
                  strokeLinecap="round"
                  markerEnd={`url(#${primary ? "assist-arrow-head" : "assist-arrow-head-2"})`}
                  data-assist="arrow"
                  data-assist-primary={primary ? "true" : "false"}
                />
              )
            })}
            {ponderMove && (() => {
              const a = centerOf(ponderMove.from.file, ponderMove.from.rank)
              const b = centerOf(ponderMove.to.file, ponderMove.to.rank)
              return (
                <line
                  x1={a.x}
                  y1={a.y}
                  x2={b.x}
                  y2={b.y}
                  stroke="#f97316"
                  strokeWidth={1.3}
                  strokeOpacity={0.85}
                  strokeDasharray="2 1.5"
                  strokeLinecap="round"
                  markerEnd="url(#assist-ponder-head)"
                  data-assist="ponder-arrow"
                />
              )
            })()}
          </g>
        )}
        {assistEnabled && canMove && engineLines.length === 0 && analysis && analysis.recommendations.slice(0, 2).map((rec, i) => {
          const from = parseSquare(rec.from)
          const to = parseSquare(rec.to)
          if (!from || !to) return null
          const a = centerOf(from.file, from.rank)
          const b = centerOf(to.file, to.rank)
          return (
            <line
              key={`rec-${i}-${rec.uci}`}
              x1={a.x}
              y1={a.y}
              x2={b.x}
              y2={b.y}
              stroke={i === 0 ? "#10b981" : "#34d399"}
              strokeWidth={i === 0 ? 1.6 : 1.1}
              strokeOpacity={i === 0 ? 0.85 : 0.45}
              strokeLinecap="round"
              markerEnd={`url(#${i === 0 ? "assist-arrow-head" : "assist-arrow-head-2"})`}
              className="pointer-events-none"
              data-assist="arrow"
            />
          )
        })}
      </svg>

      {/* 将军印章 */}
      {checkFx !== null && (
        <div key={checkFx} className="animate-check-stamp pointer-events-none absolute left-1/2 top-3 z-20 -translate-x-1/2">
          <span className="rounded-md bg-gradient-to-br from-rose-600 to-red-800 px-4 py-1.5 text-lg font-black tracking-[0.3em] text-amber-50 shadow-lg ring-2 ring-rose-300/70">
            将军！
          </span>
        </div>
      )}

      {/* 战术耳语条（仅在辅助开启时出现） */}
      {assistEnabled && (analysis || engineLines.length > 0 || hintLoading) && (
        <div className="mt-2 flex flex-wrap items-center gap-2 rounded-full border border-emerald-200/70 bg-emerald-50/70 px-3 py-1.5 text-[11px] text-emerald-900" data-assist="whisper">
          <EngineBadge engine={engineHint?.engine} depth={engineHint?.depth} loading={hintLoading && engineLines.length === 0} />
          {engineLines.length > 0 ? (
            <span className="flex flex-wrap items-center gap-1">
              {engineLines.slice(0, 3).map((entry, i) => {
                const active = i === activeLineIdx
                return (
                  <button
                    key={entry.uci}
                    type="button"
                    onMouseEnter={() => setHoveredLineIdx(i)}
                    onFocus={() => setHoveredLineIdx(i)}
                    onClick={() => {
                      setHoveredLineIdx(i)
                      if (entry.from) setSelected(entry.from)
                    }}
                    aria-pressed={active}
                    className={`rounded px-1.5 py-0.5 font-mono transition ${active ? "bg-emerald-700 text-white shadow" : "hover:bg-emerald-100"}`}
                  >
                    {entry.line.label || `${entry.uci.slice(0, 2)}→${entry.uci.slice(2, 4)}`}
                    <span className={`ml-1 font-sans ${active ? "text-emerald-100" : "text-emerald-800/75"}`}>{hintScoreText(entry.line)}</span>
                  </button>
                )
              })}
              {activeLine?.line.ponder && <span className="rounded-full bg-orange-100 px-2 py-0.5 font-mono text-orange-800">对策 {activeLine.line.ponder.slice(0, 2)}→{activeLine.line.ponder.slice(2, 4)}</span>}
            </span>
          ) : analysis && analysis.recommendations.length > 0 ? (
            <span className="truncate">
              推荐：
              {analysis.recommendations.slice(0, 3).map((rec, i) => (
                <button
                  key={rec.uci}
                  type="button"
                  onClick={() => {
                    const from = parseSquare(rec.from)
                    if (from) setSelected(from)
                  }}
                  className="mx-0.5 rounded px-1 font-mono underline-offset-2 hover:underline"
                >
                  {rec.from}→{rec.to}
                  {i === 0 && <span className="ml-0.5 font-sans no-underline">（{rec.reason}）</span>}
                </button>
              ))}
            </span>
          ) : (
            <span className="text-emerald-800/70">暂无可执行的走法</span>
          )}
          {analysis && analysis.myThreatenedPieces.size > 0 && (
            <span className="rounded-full bg-rose-100 px-2 py-0.5 font-medium text-rose-800">⚠ {analysis.myThreatenedPieces.size} 子受威胁</span>
          )}
          <button
            type="button"
            onClick={() => setShowFireNet((v) => !v)}
            className={`ml-auto rounded-full px-2 py-0.5 font-medium ${showFireNet ? "bg-emerald-700 text-white" : "bg-white text-emerald-800 ring-1 ring-emerald-300"}`}
          >
            显示敌方火力网
          </button>
        </div>
      )}

      {pendingPromo && (
        <div className="absolute inset-2 z-20 flex items-center justify-center rounded-lg bg-slate-900/50 backdrop-blur-sm sm:inset-3">
          <div className="rounded-2xl border border-white/40 bg-white/80 p-4 shadow-2xl backdrop-blur-xl">
            <p className="mb-2 text-center text-sm font-medium text-gray-700">选择升变棋子</p>
            <div className="flex gap-2">
              {PROMO.map((kind) => (
                <button
                  key={kind}
                  type="button"
                  onClick={() => confirmPromo(kind)}
                  className="rounded-xl border border-white/60 bg-white/70 p-1 shadow-md backdrop-blur transition-all hover:scale-105 hover:bg-white active:scale-95"
                >
                  <svg viewBox="0 0 45 45" className="h-12 w-12">
                    <Piece kind={kind} color={myColor} />
                  </svg>
                </button>
              ))}
            </div>
          </div>
        </div>
      )}
    </div>
    </div>
  )
}

/** 引擎徽标：有结果时显示「引擎 d深度」，分析中则柔和呼吸。 */
export function EngineBadge({ engine, depth, loading }: { engine?: string; depth?: number; loading: boolean }) {
  if (loading || !engine) {
    return (
      <span className="inline-flex animate-pulse items-center gap-1 rounded-full bg-white/80 px-2 py-0.5 font-medium text-emerald-800 ring-1 ring-emerald-200">
        <span className="h-1.5 w-1.5 rounded-full bg-emerald-500" aria-hidden />
        引擎推演中…
      </span>
    )
  }
  return (
    <span className="rounded-full bg-white/80 px-2 py-0.5 font-medium text-emerald-800 ring-1 ring-emerald-200">
      {engine}
      {depth ? <span className="ml-1 font-mono text-emerald-700/80">d{depth}</span> : null}
    </span>
  )
}
