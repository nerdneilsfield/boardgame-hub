/** 中国象棋对局视图（与 internal/engine/xiangqi 的 playerView 对齐）。 */
export interface XiangqiView {
  fen: string
  /** 10 行 x 9 列；board[0] 为红方底线(rank 0)，board[9] 为黑方底线(rank 9)。 */
  board: string[][]
  /** 行棋方席位 ID（redSeat 或 blackSeat）。 */
  turn: string
  redSeat: string
  blackSeat: string
  inCheck: boolean
  /** 如 "h2e2"：列 a–i 对应 0..8，行 0–9 对应 rank 0..9。 */
  lastMove: string
  moves: string[]
  halfMoveClock: number
}

export type XiangqiColor = "r" | "b"

export type XiangqiPieceKind = "r" | "n" | "b" | "a" | "k" | "c" | "p"

export interface XiangqiPiece {
  /** 棋子代号（r/n/b/a/k/c/p），与 ChessBoard 的 PieceKind 同义。 */
  kind: XiangqiPieceKind
  color: XiangqiColor
}

/** 列 a–i → 0..8，行 "0"–"9" → 0..9。 */
export function parseXiangqiSquare(sq: string): { file: number; rank: number } | null {
  if (sq.length !== 2) return null
  const file = sq.charCodeAt(0) - 97
  const rank = Number(sq[1])
  if (file < 0 || file > 8 || rank < 0 || rank > 9 || Number.isNaN(rank)) return null
  return { file, rank }
}

export function xiangqiSquareName(file: number, rank: number): string {
  return `${String.fromCharCode(97 + file)}${rank}`
}

/** 空位 "" 或 "."；红方大写、黑方小写。 */
export function pieceAt(board: string[][], file: number, rank: number): XiangqiPiece | null {
  const ch = board[rank]?.[file] ?? ""
  if (!ch || ch === ".") return null
  const code = ch.toLowerCase() as XiangqiPieceKind
  return { kind: code, color: ch === ch.toLowerCase() ? "b" : "r" }
}

const RED_GLYPH: Record<string, string> = { r: "車", n: "馬", b: "相", a: "仕", k: "帥", c: "炮", p: "兵" }
const BLACK_GLYPH: Record<string, string> = { r: "车", n: "马", b: "象", a: "士", k: "将", c: "炮", p: "卒" }

export function pieceGlyph(piece: XiangqiPiece): string {
  const table = piece.color === "r" ? RED_GLYPH : BLACK_GLYPH
  return table[piece.kind] ?? piece.kind.toUpperCase()
}
