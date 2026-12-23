import { BoardTools } from "../PlayTools"
import { useEffect, useMemo, useRef, useState, type CSSProperties, type ReactNode } from "react"
import { analyzeXiangqiTactics } from "../../assist/xiangqiTactics"
import { useAssist } from "../../store/assist"
import { XIANGQI_THEMES, usePrefs, type XiangqiThemeSpec } from "../../store/prefs"
import type { EngineHintPayload } from "../../net/types"
import { EngineBadge, hintScoreText } from "../chess/ChessBoard"
import {
  parseXiangqiSquare,
  pieceAt,
  pieceGlyph,
  xiangqiSquareName,
  type XiangqiColor,
  type XiangqiPiece,
  type XiangqiView,
} from "./model"

export type { XiangqiView } from "./model"

interface XiangqiBoardProps {
  view: XiangqiView
  /** UCI 走法数组；后端在无合法动作时可能下发 null 或对象，这里安全收窄。 */
  legalActions: unknown
  mySeatId: string
  canMove: boolean
  onSubmit: (uci: string) => void
  /** 服务端引擎分析；缺省或关闭战辅时为 null。 */
  engineHint?: EngineHintPayload | null
  hintLoading?: boolean
}

const COLS = 9
const ROWS = 10
const CELL = 10
const PAD = 4
const WIDTH = COLS * CELL + PAD * 2
const HEIGHT = ROWS * CELL + PAD * 2
const PIECE_R = 4.3

interface Square {
  file: number
  rank: number
}

function sameSquare(a: Square | null, b: Square | null): boolean {
  return !!a && !!b && a.file === b.file && a.rank === b.rank
}

/**
 * 棋盘坐标 -> 屏幕坐标（唯一真源，棋子/高亮/命中区/Grid 全部走这里）。
 * 红方视角：rank 9（黑方底线）在屏幕顶部，rank 0（红方底线）在底部，列 a..i 从左到右。
 * 黑方视角：rank 0 在屏幕顶部，rank 9 在底部，列 i..a 从左到右。
 */
export function screenCell(file: number, rank: number, flipped: boolean): { col: number; row: number } {
  return {
    col: flipped ? COLS - 1 - file : file,
    row: flipped ? rank : ROWS - 1 - rank,
  }
}

/** 屏幕 (col, row) -> 棋盘 (file, rank)，与 screenCell 互逆。 */
export function boardCell(col: number, row: number, flipped: boolean): { file: number; rank: number } {
  return {
    file: flipped ? COLS - 1 - col : col,
    rank: flipped ? row : ROWS - 1 - row,
  }
}

/** 交叉点中心像素坐标。 */
function point(file: number, rank: number, flipped: boolean): { x: number; y: number } {
  const { col, row } = screenCell(file, rank, flipped)
  return { x: col * CELL + PAD, y: row * CELL + PAD }
}

/** 以 pieceBg 为基色生成瓷质径向渐变的三个色阶。 */
function pieceFace(pieceBg: string): { inner: string; mid: string; edge: string } {
  return { inner: "#ffffff", mid: pieceBg, edge: shade(pieceBg, -0.18) }
}

/** 把 hex 颜色按比例变暗（amount 为负）或提亮。 */
function shade(hex: string, amount: number): string {
  const m = /^#?([0-9a-f]{6})$/i.exec(hex.trim())
  if (!m) return hex
  const n = parseInt(m[1]!, 16)
  const ch = [(n >> 16) & 255, (n >> 8) & 255, n & 255].map((v) => {
    const out = amount < 0 ? v * (1 + amount) : v + (255 - v) * amount
    return Math.round(Math.min(255, Math.max(0, out)))
  })
  return `#${ch.map((v) => v.toString(16).padStart(2, "0")).join("")}`
}

/** 棋盘上非空棋子数，用于判定吃子。 */
function boardPieceCount(board: readonly (readonly string[])[]): number {
  let n = 0
  for (const row of board) for (const cell of row) if (cell && cell !== ".") n += 1
  return n
}

function Piece({ piece }: { piece: XiangqiPiece }) {
  const red = piece.color === "r"
  const ink = red ? "#b91c1c" : "#111827"
  return (
    <g filter="url(#xq-piece-shadow)">
      {/* 底座 + 径向高光模拟瓷质棋子 */}
      <circle r={PIECE_R} fill={`url(#xq-${red ? "red" : "black"}-face)`} stroke={ink} strokeWidth={0.5} />
      <circle r={PIECE_R - 0.9} fill="none" stroke={ink} strokeWidth={0.22} />
      {/* 顶部弧形高光 */}
      <path d={`M ${-PIECE_R * 0.7} ${-PIECE_R * 0.35} Q 0 ${-PIECE_R * 1.05} ${PIECE_R * 0.7} ${-PIECE_R * 0.35}`} fill="none" stroke="rgba(255,255,255,0.75)" strokeWidth={0.35} strokeLinecap="round" />
      <text
        textAnchor="middle"
        dominantBaseline="central"
        fontSize={5.4}
        fontWeight={700}
        fill={ink}
        style={{ fontFamily: '"Noto Serif SC", "Songti SC", "STKaiti", "KaiTi", serif', paintOrder: "stroke", stroke: "rgba(255,255,255,0.35)", strokeWidth: 0.15 }}
      >
        {pieceGlyph(piece)}
      </text>
    </g>
  )
}

/** 传统星位十字标记：炮位（rank 2/7 的 b、h 列）与兵卒位（rank 3/6 的 a、c、e、g、i 列）。 */
function StarMarks({ flipped, theme }: { flipped: boolean; theme: XiangqiThemeSpec }) {
  const marks: ReactNode[] = []
  const gap = 0.55
  const len = 1.1
  const stroke = theme.line
  const sw = 0.18
  const draw = (file: number, rank: number) => {
    const { x, y } = point(file, rank, flipped)
    const arms: ReactNode[] = []
    if (file > 0) {
      arms.push(<line key="l1" x1={x - gap - len} y1={y - len} x2={x - gap} y2={y - len} stroke={stroke} strokeWidth={sw} />)
      arms.push(<line key="l2" x1={x - gap} y1={y - len} x2={x - gap} y2={y - gap} stroke={stroke} strokeWidth={sw} />)
      arms.push(<line key="l3" x1={x - gap - len} y1={y + len} x2={x - gap} y2={y + len} stroke={stroke} strokeWidth={sw} />)
      arms.push(<line key="l4" x1={x - gap} y1={y + gap} x2={x - gap} y2={y + len} stroke={stroke} strokeWidth={sw} />)
    }
    if (file < COLS - 1) {
      arms.push(<line key="r1" x1={x + gap} y1={y - len} x2={x + gap + len} y2={y - len} stroke={stroke} strokeWidth={sw} />)
      arms.push(<line key="r2" x1={x + gap} y1={y - len} x2={x + gap} y2={y - gap} stroke={stroke} strokeWidth={sw} />)
      arms.push(<line key="r3" x1={x + gap} y1={y + len} x2={x + gap + len} y2={y + len} stroke={stroke} strokeWidth={sw} />)
      arms.push(<line key="r4" x1={x + gap} y1={y + gap} x2={x + gap} y2={y + len} stroke={stroke} strokeWidth={sw} />)
    }
    marks.push(<g key={`star-${file}-${rank}`}>{arms}</g>)
  }
  for (const r of [2, 7]) for (const f of [1, 7]) draw(f, r)
  for (const r of [3, 6]) for (const f of [0, 2, 4, 6, 8]) draw(f, r)
  return <g>{marks}</g>
}

/** 纯 SVG 9x10 棋盘：楚河汉界、九宫斜线、交叉点落子。 */
function Grid({ flipped, theme }: { flipped: boolean; theme: XiangqiThemeSpec }) {
  const lines: ReactNode[] = []
  const stroke = theme.line
  const strokeWidth = 0.22
  const px = (file: number) => point(file, 0, flipped).x
  const py = (rank: number) => point(0, rank, flipped).y

  // 横线 10 条
  for (let r = 0; r < ROWS; r += 1) {
    lines.push(<line key={`h${r}`} x1={px(0)} y1={py(r)} x2={px(COLS - 1)} y2={py(r)} stroke={stroke} strokeWidth={strokeWidth} />)
  }
  // 竖线：中间被楚河汉界断开（除两侧边线）
  for (let c = 0; c < COLS; c += 1) {
    const x = px(c)
    if (c === 0 || c === COLS - 1) {
      lines.push(<line key={`v${c}`} x1={x} y1={py(0)} x2={x} y2={py(ROWS - 1)} stroke={stroke} strokeWidth={strokeWidth} />)
    } else {
      lines.push(<line key={`vt${c}`} x1={x} y1={py(0)} x2={x} y2={py(4)} stroke={stroke} strokeWidth={strokeWidth} />)
      lines.push(<line key={`vb${c}`} x1={x} y1={py(5)} x2={x} y2={py(9)} stroke={stroke} strokeWidth={strokeWidth} />)
    }
  }
  // 九宫斜线（红方 rank 0–2，黑方 rank 7–9，列 3–5）
  for (const [r0, r1] of [
    [0, 2],
    [7, 9],
  ]) {
    lines.push(<line key={`p1-${r0}`} x1={px(3)} y1={py(r0)} x2={px(5)} y2={py(r1)} stroke={stroke} strokeWidth={strokeWidth} />)
    lines.push(<line key={`p2-${r0}`} x1={px(5)} y1={py(r0)} x2={px(3)} y2={py(r1)} stroke={stroke} strokeWidth={strokeWidth} />)
  }
  // 外框（翻转后 px(0)/py(0) 不再是左上角，用极值定位）
  const left = Math.min(px(0), px(COLS - 1))
  const top = Math.min(py(0), py(ROWS - 1))
  lines.push(
    <rect x={left - 0.6} y={top - 0.6} width={(COLS - 1) * CELL + 1.2} height={(ROWS - 1) * CELL + 1.2} fill="none" stroke={stroke} strokeWidth={0.5} />,
  )
  // 楚河汉界（rank 4 与 5 之间，居中于第 4.5 行）
  const riverY = (py(4) + py(5)) / 2
  lines.push(
    <text key="river-l" x={px(2) + 0.5} y={riverY} textAnchor="middle" dominantBaseline="central" fontSize={4.2} fill={theme.river} letterSpacing={1.5} style={{ fontFamily: '"Noto Serif SC", "Songti SC", "STKaiti", serif' }}>
      楚 河
    </text>,
  )
  lines.push(
    <text key="river-r" x={px(6) + 0.5} y={riverY} textAnchor="middle" dominantBaseline="central" fontSize={4.2} fill={theme.river} letterSpacing={1.5} style={{ fontFamily: '"Noto Serif SC", "Songti SC", "STKaiti", serif' }}>
      汉 界
    </text>,
  )
  return <g>{lines}</g>
}

export function XiangqiBoard({ view, legalActions, mySeatId, canMove, onSubmit, engineHint = null, hintLoading = false }: XiangqiBoardProps) {
  const themeKey = usePrefs((s) => s.xiangqiBoardTheme)
  const theme = XIANGQI_THEMES[themeKey] ?? XIANGQI_THEMES.wood
  const face = pieceFace(theme.pieceBg)
  const assistEnabled = useAssist((s) => s.enabled)
  const [rotated, rotate] = useState(false)
  const flipped = (mySeatId === view.blackSeat) !== rotated
  const myColor: XiangqiColor = mySeatId === view.blackSeat ? "b" : "r"
  const turnColor: XiangqiColor = view.turn === view.blackSeat ? "b" : "r"
  const legal: string[] = Array.isArray(legalActions) ? (legalActions as string[]) : []
  const [selected, setSelected] = useState<Square | null>(null)
  const [inspectEnemy, setInspectEnemy] = useState<string | null>(null)
  const [showFireNet, setShowFireNet] = useState(false)
  // 耳语条里当前关注的引擎线路；悬停/点击切换箭头。
  const [hoveredLineIdx, setHoveredLineIdx] = useState(0)
  const board = view.board ?? []

  // ---- 服务端引擎线路：只接受合法 UCI，优先于本地推荐 ----
  const engineLines = useMemo(() => {
    if (!assistEnabled || !canMove || !engineHint?.lines?.length) return []
    const seen = new Set<string>()
    return engineHint.lines
      .map((line) => {
        const raw = line.uci ?? (typeof line.action?.uci === "string" ? line.action.uci : "")
        const from = parseXiangqiSquare(raw.slice(0, 2))
        const to = parseXiangqiSquare(raw.slice(2, 4))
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
    const from = parseXiangqiSquare(ponder.slice(0, 2))
    const to = parseXiangqiSquare(ponder.slice(2, 4))
    return from && to ? { from, to } : null
  }, [activeLine])

  // ---- 落子动效：首帧 / 重连只建基线 ----
  const animRef = useRef<{ moves: number; pieces: number; inCheck: boolean } | null>(null)
  const [moveFx, setMoveFx] = useState<{ key: number; to: Square; dx: number; dy: number; capture: boolean } | null>(null)
  const [checkFx, setCheckFx] = useState<number | null>(null)

  useEffect(() => {
    setSelected(null)
    setInspectEnemy(null)
  }, [view.fen, view.moves.length])

  const lastFrom = view.lastMove ? parseXiangqiSquare(view.lastMove.slice(0, 2)) : null
  const lastTo = view.lastMove ? parseXiangqiSquare(view.lastMove.slice(2, 4)) : null

  useEffect(() => {
    const pieces = boardPieceCount(board)
    const prev = animRef.current
    if (!prev) {
      animRef.current = { moves: view.moves.length, pieces, inCheck: view.inCheck }
      return
    }
    if (view.moves.length === prev.moves + 1 && lastFrom && lastTo) {
      const a = point(lastFrom.file, lastFrom.rank, flipped)
      const b = point(lastTo.file, lastTo.rank, flipped)
      setMoveFx({ key: view.moves.length, to: lastTo, dx: a.x - b.x, dy: a.y - b.y, capture: pieces < prev.pieces })
    }
    if (view.inCheck && !prev.inCheck) setCheckFx(Date.now())
    animRef.current = { moves: view.moves.length, pieces, inCheck: view.inCheck }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [view.moves.length, view.fen, view.inCheck])

  useEffect(() => {
    if (checkFx === null) return
    const timer = window.setTimeout(() => setCheckFx(null), 1300)
    return () => window.clearTimeout(timer)
  }, [checkFx])

  // 被将军一方的将/帅所在点。
  const kingSq: Square | null = (() => {
    if (!view.inCheck) return null
    for (let r = 0; r < ROWS; r += 1) {
      for (let c = 0; c < COLS; c += 1) {
        const p = pieceAt(board, c, r)
        if (p && p.kind === "k" && p.color === turnColor) return { file: c, rank: r }
      }
    }
    return null
  })()

  const movesFrom = (from: Square): string[] => {
    const fromName = xiangqiSquareName(from.file, from.rank)
    return legal.filter((uci) => uci.slice(0, 2) === fromName)
  }

  // ---- 战术辅助分析（未开启时恒为 null） ----
  const analysis = useMemo(
    () => (assistEnabled ? analyzeXiangqiTactics(board, myColor, canMove ? legal : []) : null),
    [assistEnabled, board, myColor, canMove, legal],
  )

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

  const handleClick = (sq: Square) => {
    const name = xiangqiSquareName(sq.file, sq.rank)
    if (assistEnabled) {
      const piece = pieceAt(board, sq.file, sq.rank)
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
    const piece = pieceAt(board, sq.file, sq.rank)
    const isMine = !!piece && piece.color === myColor

    if (selected && !isMine) {
      const candidates = movesFrom(selected).filter((uci) => uci.slice(2, 4) === name)
      if (candidates.length === 0) {
        setSelected(null)
        return
      }
      onSubmit(candidates[0]!)
      setSelected(null)
      return
    }
    if (isMine && movesFrom(sq).length > 0) {
      setSelected(selected && sameSquare(selected, sq) ? null : sq)
    } else {
      setSelected(null)
    }
  }

  const targetSet = new Set(selected ? movesFrom(selected).map((uci) => uci.slice(2, 4)) : [])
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
      }
    }}>
      <BoardTools selected={selected ? xiangqiSquareName(selected.file, selected.rank) : ""}
        targets={targetSet.size} last={view.lastMove} canMove={canMove} rotated={rotated}
        flip={() => rotate(!rotated)} clear={() => setSelected(null)} />
    <div className="relative mx-auto w-full max-w-[min(76vh,720px)] rounded-xl p-2 shadow-lg ring-1 ring-black/30 sm:p-3" style={{ background: `linear-gradient(160deg, ${theme.frame}, ${shade(theme.frame, -0.25)})` }}>
      {/* 双线金边 */}
      <div className="pointer-events-none absolute inset-1.5 z-10 rounded-lg border border-amber-300/60 sm:inset-2" aria-hidden />
      <div className="pointer-events-none absolute inset-2.5 z-10 rounded-md border border-amber-200/25 sm:inset-3" aria-hidden />
      <svg viewBox={`0 0 ${WIDTH} ${HEIGHT}`} className="block h-auto w-full select-none rounded-md" role="img" aria-label="中国象棋棋盘">
        <defs>
          <filter id="xq-halo-glow" x="-50%" y="-50%" width="200%" height="200%">
            <feGaussianBlur stdDeviation="0.9" result="blur" />
            <feMerge>
              <feMergeNode in="blur" />
              <feMergeNode in="SourceGraphic" />
            </feMerge>
          </filter>
          <radialGradient id="xq-red-face" cx="38%" cy="32%" r="70%">
            <stop offset="0%" stopColor={face.inner} />
            <stop offset="70%" stopColor={face.mid} />
            <stop offset="100%" stopColor={face.edge} />
          </radialGradient>
          <radialGradient id="xq-black-face" cx="38%" cy="32%" r="70%">
            <stop offset="0%" stopColor={face.inner} />
            <stop offset="70%" stopColor={shade(face.mid, -0.03)} />
            <stop offset="100%" stopColor={face.edge} />
          </radialGradient>
          <filter id="xq-piece-shadow" x="-20%" y="-20%" width="140%" height="160%">
            <feDropShadow dx="0.25" dy="0.45" stdDeviation="0.3" floodColor="#3b2a1a" floodOpacity="0.45" />
          </filter>
          <marker id="xq-assist-arrow-head" viewBox="0 0 10 10" refX="7" refY="5" markerWidth="3.6" markerHeight="3.6" orient="auto-start-reverse">
            <path d="M 0 0 L 10 5 L 0 10 z" fill="#10b981" />
          </marker>
          <marker id="xq-assist-arrow-head-2" viewBox="0 0 10 10" refX="7" refY="5" markerWidth="3.6" markerHeight="3.6" orient="auto-start-reverse">
            <path d="M 0 0 L 10 5 L 0 10 z" fill="#34d399" opacity="0.6" />
          </marker>
          <marker id="xq-ponder-head" viewBox="0 0 10 10" refX="7" refY="5" markerWidth="3.6" markerHeight="3.6" orient="auto-start-reverse">
            <path d="M 0 0 L 10 5 L 0 10 z" fill="#f97316" />
          </marker>
        </defs>
        <rect x={0} y={0} width={WIDTH} height={HEIGHT} rx={1.5} fill={theme.board} />
        <Grid flipped={flipped} theme={theme} />
        <StarMarks flipped={flipped} theme={theme} />
        {/* 命中区域：按屏幕 (col,row) 遍历，经 boardCell 反查棋盘格，与 point() 同一套翻转 */}
        {Array.from({ length: ROWS }, (_, row) =>
          Array.from({ length: COLS }, (_, col) => {
            const { file, rank } = boardCell(col, row, flipped)
            const { x, y } = point(file, rank, flipped)
            const piece = pieceAt(board, file, rank)
            const sq = { file, rank }
            const name = xiangqiSquareName(file, rank)
            const isLast = sameSquare(sq, lastFrom) || sameSquare(sq, lastTo)
            const isSelected = sameSquare(sq, selected)
            const isTarget = targetSet.has(name)
            const isCheck = sameSquare(sq, kingSq)
            const isGlideTarget = !!moveFx && sameSquare(sq, moveFx.to)
            const threatened = !!analysis && analysis.myThreatenedPieces.has(name)
            const fireNet = showFireNet && !!analysis && analysis.enemyAttacked.has(name)
            const inspected = inspectedSquares.has(name)
            return (
              <g
                key={`${file}-${rank}`}
                onClick={() => handleClick(sq)}
                className={canMove ? "cursor-pointer" : undefined}
                data-square={name}
              >
                <rect x={x - CELL / 2} y={y - CELL / 2} width={CELL} height={CELL} fill="transparent" />
                {isLast && <rect x={x - CELL / 2 + 0.4} y={y - CELL / 2 + 0.4} width={CELL - 0.8} height={CELL - 0.8} fill="#f6f669" opacity={0.55} rx={0.8} />}
                {isCheck && <rect x={x - CELL / 2 + 0.4} y={y - CELL / 2 + 0.4} width={CELL - 0.8} height={CELL - 0.8} fill="#dc2626" opacity={0.5} rx={0.8} />}
                {fireNet && <rect x={x - CELL / 2 + 0.3} y={y - CELL / 2 + 0.3} width={CELL - 0.6} height={CELL - 0.6} fill="#ef4444" opacity={0.16} rx={1} data-assist="firenet" />}
                {piece && (
                  <g transform={`translate(${x} ${y})`}>
                    <g
                      key={isGlideTarget ? `glide-${moveFx!.key}` : undefined}
                      className={isGlideTarget ? "animate-piece-glide" : undefined}
                      style={isGlideTarget ? ({ "--glide-x": `${moveFx!.dx}px`, "--glide-y": `${moveFx!.dy}px` } as CSSProperties) : undefined}
                    >
                      <g transform={isSelected ? "scale(1.1)" : undefined}>
                        <Piece piece={piece} />
                      </g>
                    </g>
                  </g>
                )}
                {isTarget && (
                  <circle
                    cx={x}
                    cy={y}
                    r={piece ? PIECE_R + 0.5 : 1.3}
                    fill={assistEnabled ? safetyColor(name) : piece ? "rgba(20,184,166,0.35)" : "#14b8a6"}
                    fillOpacity={piece && !assistEnabled ? 1 : assistEnabled ? 0.55 : 1}
                    stroke={piece ? (assistEnabled ? safetyColor(name) : "#0f766e") : "none"}
                    strokeWidth={0.3}
                    className="animate-legal-pulse"
                  />
                )}
                {isSelected && (
                  <circle cx={x} cy={y} r={PIECE_R + 0.7} fill="none" stroke="#f59e0b" strokeWidth={0.7} filter="url(#xq-halo-glow)" />
                )}
                {threatened && (
                  <circle
                    cx={x}
                    cy={y}
                    r={PIECE_R + 0.35}
                    fill="none"
                    stroke="#ef4444"
                    strokeWidth={0.5}
                    className="animate-assist-glow pointer-events-none"
                    data-assist="threat"
                  />
                )}
                {inspected && <circle cx={x} cy={y} r={1.9} fill="#ef4444" fillOpacity={0.55} className="pointer-events-none" data-assist="inspect" />}
              </g>
            )
          }),
        )}

        {/* 落点涟漪 + 吃子爆闪 */}
        {moveFx && lastTo && (() => {
          const { x, y } = point(lastTo.file, lastTo.rank, flipped)
          return (
            <g key={`fx-${moveFx.key}`} className="pointer-events-none">
              <circle cx={x} cy={y} r={PIECE_R + 0.6} fill="none" stroke="#fbbf24" strokeWidth={0.6} className="animate-land-ripple" data-fx="ripple" />
              {moveFx.capture && <circle cx={x} cy={y} r={PIECE_R + 1} fill="none" stroke="#f87171" strokeWidth={1} className="animate-capture-burst" data-fx="burst" />}
            </g>
          )
        })()}

        {/* 战术推荐箭头：有引擎线路时画主/次箭头 + 对策虚线，否则退回本地分析 */}
        {assistEnabled && canMove && engineLines.length > 0 && (
          <g className="pointer-events-none">
            {engineLines.map((entry, i) => {
              const a = point(entry.from!.file, entry.from!.rank, flipped)
              const b = point(entry.to!.file, entry.to!.rank, flipped)
              const primary = i === activeLineIdx
              return (
                <line
                  key={`engine-${i}-${entry.uci}`}
                  x1={a.x}
                  y1={a.y}
                  x2={b.x}
                  y2={b.y}
                  stroke={primary ? "#10b981" : "#34d399"}
                  strokeWidth={primary ? 1.3 : 0.9}
                  strokeOpacity={primary ? 0.9 : 0.4}
                  strokeLinecap="round"
                  markerEnd={`url(#${primary ? "xq-assist-arrow-head" : "xq-assist-arrow-head-2"})`}
                  data-assist="arrow"
                  data-assist-primary={primary ? "true" : "false"}
                />
              )
            })}
            {ponderMove && (() => {
              const a = point(ponderMove.from.file, ponderMove.from.rank, flipped)
              const b = point(ponderMove.to.file, ponderMove.to.rank, flipped)
              return (
                <line
                  x1={a.x}
                  y1={a.y}
                  x2={b.x}
                  y2={b.y}
                  stroke="#f97316"
                  strokeWidth={1}
                  strokeOpacity={0.85}
                  strokeDasharray="2 1.5"
                  strokeLinecap="round"
                  markerEnd="url(#xq-ponder-head)"
                  data-assist="ponder-arrow"
                />
              )
            })()}
          </g>
        )}
        {assistEnabled && canMove && engineLines.length === 0 && analysis && analysis.recommendations[0] && (() => {
          const rec = analysis.recommendations[0]
          const from = parseXiangqiSquare(rec.from)
          const to = parseXiangqiSquare(rec.to)
          if (!from || !to) return null
          const a = point(from.file, from.rank, flipped)
          const b = point(to.file, to.rank, flipped)
          return (
            <line
              x1={a.x}
              y1={a.y}
              x2={b.x}
              y2={b.y}
              stroke="#10b981"
              strokeWidth={1.1}
              strokeOpacity={0.85}
              strokeLinecap="round"
              markerEnd="url(#xq-assist-arrow-head)"
              className="pointer-events-none"
              data-assist="arrow"
            />
          )
        })()}
      </svg>

      {/* 将军印章 */}
      {checkFx !== null && (
        <div key={checkFx} className="animate-check-stamp pointer-events-none absolute left-1/2 top-3 z-20 -translate-x-1/2">
          <span className="rounded-sm border-2 border-rose-300/80 bg-gradient-to-br from-rose-700 to-red-900 px-3 py-1 text-base font-black tracking-[0.25em] text-amber-50 shadow-lg" style={{ fontFamily: '"Noto Serif SC", "Songti SC", "STKaiti", serif' }}>
            将 军 !
          </span>
        </div>
      )}

      {/* 战术耳语条 */}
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
                    const from = parseXiangqiSquare(rec.from)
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
    </div>
    </div>
  )
}
