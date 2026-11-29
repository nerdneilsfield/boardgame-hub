import { useEffect, useState, type ReactNode } from "react"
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

function Piece({ piece }: { piece: XiangqiPiece }) {
  const red = piece.color === "r"
  return (
    <g>
      <circle r={PIECE_R} fill="#f5e6c8" stroke={red ? "#b91c1c" : "#111827"} strokeWidth={0.5} />
      <circle r={PIECE_R - 0.9} fill="none" stroke={red ? "#b91c1c" : "#111827"} strokeWidth={0.25} />
      <text
        textAnchor="middle"
        dominantBaseline="central"
        fontSize={5.4}
        fontWeight={700}
        fill={red ? "#b91c1c" : "#111827"}
        style={{ fontFamily: '"Noto Serif SC", "Songti SC", "STKaiti", "KaiTi", serif' }}
      >
        {pieceGlyph(piece)}
      </text>
    </g>
  )
}

/** 纯 SVG 9x10 棋盘：楚河汉界、九宫斜线、交叉点落子。 */
function Grid({ flipped }: { flipped: boolean }) {
  const lines: ReactNode[] = []
  const stroke = "#5b4636"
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
    <text key="river-l" x={px(2) + 0.5} y={riverY} textAnchor="middle" dominantBaseline="central" fontSize={4.2} fill="#6b5343" letterSpacing={1.5} style={{ fontFamily: '"Noto Serif SC", "Songti SC", "STKaiti", serif' }}>
      楚 河
    </text>,
  )
  lines.push(
    <text key="river-r" x={px(6) + 0.5} y={riverY} textAnchor="middle" dominantBaseline="central" fontSize={4.2} fill="#6b5343" letterSpacing={1.5} style={{ fontFamily: '"Noto Serif SC", "Songti SC", "STKaiti", serif' }}>
      汉 界
    </text>,
  )
  return <g>{lines}</g>
}

export function XiangqiBoard({ view, legalActions, mySeatId, canMove, onSubmit }: XiangqiBoardProps) {
  const flipped = mySeatId === view.blackSeat
  const myColor: XiangqiColor = mySeatId === view.blackSeat ? "b" : "r"
  const turnColor: XiangqiColor = view.turn === view.blackSeat ? "b" : "r"
  const legal: string[] = Array.isArray(legalActions) ? (legalActions as string[]) : []
  const [selected, setSelected] = useState<Square | null>(null)
  const board = view.board ?? []

  useEffect(() => {
    setSelected(null)
  }, [view.fen, view.moves.length])

  const lastFrom = view.lastMove ? parseXiangqiSquare(view.lastMove.slice(0, 2)) : null
  const lastTo = view.lastMove ? parseXiangqiSquare(view.lastMove.slice(2, 4)) : null

  // 被将军一方的将/帅所在点。
  const kingSq: Square | null = (() => {
    if (!view.inCheck) return null
    for (let r = 0; r < ROWS; r += 1) {
      for (let c = 0; c < COLS; c += 1) {
        const p = pieceAt(board, c, r)
        if (p && p.code === "k" && p.color === turnColor) return { file: c, rank: r }
      }
    }
    return null
  })()

  const movesFrom = (from: Square): string[] => {
    const fromName = xiangqiSquareName(from.file, from.rank)
    return legal.filter((uci) => uci.slice(0, 2) === fromName)
  }

  const handleClick = (sq: Square) => {
    if (!canMove) return
    const piece = pieceAt(board, sq.file, sq.rank)
    const isMine = !!piece && piece.color === myColor

    if (selected && !isMine) {
      const name = xiangqiSquareName(sq.file, sq.rank)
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

  return (
    <div className="relative mx-auto w-full max-w-[560px]">
      <svg viewBox={`0 0 ${WIDTH} ${HEIGHT}`} className="block h-auto w-full select-none" role="img" aria-label="中国象棋棋盘">
        <rect x={0} y={0} width={WIDTH} height={HEIGHT} rx={1.5} fill="#f0d9b5" />
        <Grid flipped={flipped} />
        {/* 命中区域：按屏幕 (col,row) 遍历，经 boardCell 反查棋盘格，与 point() 同一套翻转 */}
        {Array.from({ length: ROWS }, (_, row) =>
          Array.from({ length: COLS }, (_, col) => {
            const { file, rank } = boardCell(col, row, flipped)
            const { x, y } = point(file, rank, flipped)
            const piece = pieceAt(board, file, rank)
            const sq = { file, rank }
            const isLast = sameSquare(sq, lastFrom) || sameSquare(sq, lastTo)
            const isSelected = sameSquare(sq, selected)
            const isTarget = targetSet.has(xiangqiSquareName(file, rank))
            const isCheck = sameSquare(sq, kingSq)
            return (
              <g
                key={`${file}-${rank}`}
                onClick={() => handleClick(sq)}
                className={canMove ? "cursor-pointer" : undefined}
              >
                <rect x={x - CELL / 2} y={y - CELL / 2} width={CELL} height={CELL} fill="transparent" />
                {isLast && <rect x={x - CELL / 2 + 0.4} y={y - CELL / 2 + 0.4} width={CELL - 0.8} height={CELL - 0.8} fill="#f6f669" opacity={0.55} rx={0.8} />}
                {isCheck && <rect x={x - CELL / 2 + 0.4} y={y - CELL / 2 + 0.4} width={CELL - 0.8} height={CELL - 0.8} fill="#dc2626" opacity={0.5} rx={0.8} />}
                {piece && (
                  <g transform={`translate(${x} ${y})`}>
                    <Piece piece={piece} />
                  </g>
                )}
                {isTarget && (
                  <circle
                    cx={x}
                    cy={y}
                    r={piece ? PIECE_R + 0.5 : 1.3}
                    fill={piece ? "rgba(20,184,166,0.35)" : "#14b8a6"}
                    stroke={piece ? "#0f766e" : "none"}
                    strokeWidth={0.3}
                  />
                )}
                {isSelected && (
                  <circle cx={x} cy={y} r={PIECE_R + 0.6} fill="none" stroke="#f59e0b" strokeWidth={0.6} />
                )}
              </g>
            )
          }),
        )}
      </svg>
    </div>
  )
}
