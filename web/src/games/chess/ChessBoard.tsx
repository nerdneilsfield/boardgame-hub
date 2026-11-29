import { useEffect, useState } from "react"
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
}

const SIZE = 8
const CELL = 12.5
const PROMO: PieceKind[] = ["q", "r", "b", "n"]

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

export function ChessBoard({ view, legalActions, mySeatId, canMove, onSubmit }: ChessBoardProps) {
  const flipped = mySeatId === view.blackSeat
  const myColor: PieceColor = mySeatId === view.blackSeat ? "b" : "w"
  const turnColor: PieceColor = view.turn === view.blackSeat ? "b" : "w"
  const legal: string[] = Array.isArray(legalActions) ? legalActions : []
  const [selected, setSelected] = useState<Square | null>(null)
  const [pendingPromo, setPendingPromo] = useState<{ from: string; to: string } | null>(null)
  const board = parseFen(view.fen)

  // 局面变化（对方走子、重连快照）时清掉本地选中态。
  useEffect(() => {
    setSelected(null)
    setPendingPromo(null)
  }, [view.fen, view.moves.length])

  const lastFrom = view.lastMove ? parseSquare(view.lastMove.slice(0, 2)) : null
  const lastTo = view.lastMove ? parseSquare(view.lastMove.slice(2, 4)) : null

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

  const handleSquareClick = (sq: Square) => {
    if (!canMove) return
    const name = squareName(sq.file, sq.rank)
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

  return (
    <div className="relative mx-auto w-full max-w-[640px]">
      <svg viewBox="0 0 100 100" className="block h-auto w-full select-none" role="img" aria-label="国际象棋棋盘">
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
            return (
              <g
                key={name}
                onClick={() => handleSquareClick({ file, rank })}
                className={canMove ? "cursor-pointer" : undefined}
              >
                <rect x={col * CELL} y={row * CELL} width={CELL} height={CELL} fill={light ? "#f0d9b5" : "#b58863"} />
                {isLast && (
                  <rect x={col * CELL} y={row * CELL} width={CELL} height={CELL} fill="#f6f669" opacity={0.55} />
                )}
                {isCheck && (
                  <rect x={col * CELL} y={row * CELL} width={CELL} height={CELL} fill="#dc2626" opacity={0.55} />
                )}
                {piece && (
                  <g transform={`translate(${col * CELL} ${row * CELL}) scale(${CELL / 45})`}>
                    <Piece kind={piece.kind} color={piece.color} />
                  </g>
                )}
                {isTarget && (
                  <circle
                    cx={col * CELL + CELL / 2}
                    cy={row * CELL + CELL / 2}
                    r={piece ? CELL * 0.46 : CELL * 0.16}
                    fill={piece ? "rgba(20,184,166,0.35)" : "#14b8a6"}
                  />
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
              </g>
            )
          }),
        )}
      </svg>
      {pendingPromo && (
        <div className="absolute inset-0 flex items-center justify-center rounded-sm bg-black/50">
          <div className="rounded-lg bg-white p-4 shadow-xl">
            <p className="mb-2 text-center text-sm font-medium text-gray-700">选择升变棋子</p>
            <div className="flex gap-2">
              {PROMO.map((kind) => (
                <button
                  key={kind}
                  type="button"
                  onClick={() => confirmPromo(kind)}
                  className="rounded-md border border-gray-300 p-1 hover:bg-gray-100 active:scale-95"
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
  )
}
