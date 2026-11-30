import { parseXiangqiSquare, xiangqiSquareName } from "../games/xiangqi/model.ts"

export interface XiangqiRecommendation {
  uci: string
  from: string
  to: string
  score: number
  reason: string
}

export interface XiangqiTacticalAnalysis {
  enemyAttacked: Set<string>
  myThreatenedPieces: Set<string>
  enemyPieceAttacks: Record<string, string[]>
  moveSafety: Record<string, "capture" | "unsafe" | "safe">
  recommendations: XiangqiRecommendation[]
}

type Color = "r" | "b"
type Board = string[]

const orthogonal = [[1, 0], [-1, 0], [0, 1], [0, -1]]
const diagonal = [[1, 1], [1, -1], [-1, 1], [-1, -1]]
const horse = [[1, 2], [2, 1], [-1, 2], [-2, 1], [1, -2], [2, -1], [-1, -2], [-2, -1]]
const material: Record<string, number> = { r: 900, c: 450, n: 400, b: 200, a: 200, k: 20000 }
const names: Record<string, string> = { r: "车", c: "炮", n: "马", b: "象", a: "士", p: "兵" }

const opposite = (color: Color): Color => color === "r" ? "b" : "r"
const colorOf = (piece: string): Color => piece === piece.toLowerCase() ? "b" : "r"
const kingOf = (color: Color): string => color === "r" ? "K" : "k"
const nameOf = (index: number): string => xiangqiSquareName(index % 9, Math.floor(index / 9))
const crossed = (rank: number, color: Color): boolean => color === "r" ? rank >= 5 : rank <= 4

function indexOf(square: string): number {
  const parsed = parseXiangqiSquare(square)
  return parsed ? parsed.rank * 9 + parsed.file : -1
}

function value(piece: string, square: number): number {
  return piece.toLowerCase() === "p"
    ? crossed(Math.floor(square / 9), colorOf(piece)) ? 200 : 100
    : material[piece.toLowerCase()] ?? 0
}

function* targets(board: Board, from: number): Generator<number> {
  const piece = board[from]
  const kind = piece.toLowerCase(), color = colorOf(piece)
  const file = from % 9, rank = Math.floor(from / 9)
  if (kind === "r" || kind === "c") {
    for (const [dx, dy] of orthogonal) {
      let screen = false
      for (let x = file + dx, y = rank + dy; x >= 0 && x <= 8 && y >= 0 && y <= 9; x += dx, y += dy) {
        const to = y * 9 + x
        if (kind === "r" || screen) {
          yield to
          if (board[to]) break
        } else if (board[to]) {
          screen = true
        }
      }
    }
    return
  }

  if (kind === "k") {
    const direction = color === "r" ? 1 : -1
    for (let y = rank + direction; y >= 0 && y <= 9; y += direction) {
      const to = y * 9 + file
      if (!board[to]) continue
      if (board[to] === kingOf(opposite(color)) && Math.abs(y - rank) > 1) yield to
      break
    }
  }

  const direction = color === "r" ? 1 : -1
  const steps = kind === "n" ? horse : kind === "a" || kind === "b" ? diagonal
    : kind === "k" ? orthogonal : crossed(rank, color) ? [[0, direction], [-1, 0], [1, 0]] : [[0, direction]]
  const stride = kind === "b" ? 2 : 1
  for (const [dx, dy] of steps) {
    const x = file + dx * stride, y = rank + dy * stride
    if (x < 0 || x > 8 || y < 0 || y > 9) continue
    if ((kind === "a" || kind === "k") && (x < 3 || x > 5 || (color === "r" ? y > 2 : y < 7))) continue
    if (kind === "b" && (crossed(y, color) || board[(rank + dy) * 9 + file + dx])) continue
    if (kind === "n") {
      const leg = Math.abs(dx) === 2 ? from + dx / 2 : from + dy / 2 * 9
      if (board[leg]) continue
    }
    yield y * 9 + x
  }
}

function* pieces(board: Board, color: Color): Generator<number> {
  for (let square = 0; square < board.length; square++) {
    if (board[square] && colorOf(board[square]) === color) yield square
  }
}

function attacked(board: Board, square: number, by: Color): boolean {
  if (square < 0) return false
  for (const from of pieces(board, by)) {
    for (const to of targets(board, from)) {
      if (to === square) return true
    }
  }
  return false
}

function play(board: Board, from: number, to: number): Board {
  const next = board.slice()
  next[to] = next[from]
  next[from] = ""
  return next
}

export function analyzeXiangqiTactics(
  board: readonly (string | readonly string[])[],
  myColor: Color,
  legalMoves: string[],
): XiangqiTacticalAnalysis {
  const result: XiangqiTacticalAnalysis = {
    enemyAttacked: new Set(), myThreatenedPieces: new Set(), enemyPieceAttacks: {},
    moveSafety: {}, recommendations: [],
  }
  const position = board.flatMap((row) => typeof row === "string" ? (row.length > 1 ? [...row] : [row]) : [...row])
    .map((cell) => /^[rnbakcp]$/i.test(cell) ? cell : "")
  if (position.length !== 90) return result

  const enemy = opposite(myColor)
  const king = position.indexOf(kingOf(myColor))
  const enemyKing = position.indexOf(kingOf(enemy))
  const threatened = new Set<number>()
  for (const from of pieces(position, enemy)) {
    const squares = Array.from(targets(position, from), nameOf)
    result.enemyPieceAttacks[nameOf(from)] = squares
    for (const square of squares) result.enemyAttacked.add(square)
  }
  for (const square of pieces(position, myColor)) {
    const name = nameOf(square)
    if (result.enemyAttacked.has(name)) {
      threatened.add(square)
      result.myThreatenedPieces.add(name)
    }
  }

  for (const uci of legalMoves) {
    const from = indexOf(uci.slice(0, 2)), to = indexOf(uci.slice(2, 4))
    if (from < 0 || to < 0 || !position[from] || colorOf(position[from]) !== myColor) continue
    const next = play(position, from, to)
    const captured = position[to]
    const gain = value(captured, to)
    const unsafe = attacked(next, to, enemy) && gain < value(next[to], to)
    result.moveSafety[uci] = unsafe ? "unsafe" : captured ? "capture" : "safe"

    let worstLoss = 0
    for (const replyFrom of pieces(next, enemy)) {
      for (const replyTo of targets(next, replyFrom)) {
        const target = next[replyTo]
        if (!target || colorOf(target) !== myColor || target === kingOf(myColor)) continue
        const loss = value(target, replyTo)
        if (loss <= worstLoss) continue
        const after = play(next, replyFrom, replyTo)
        if (attacked(after, replyFrom === enemyKing ? replyTo : enemyKing, myColor)) continue
        const replyValue = value(after[replyTo], replyTo)
        let recapture = 0
        for (const defender of pieces(after, myColor)) {
          if (!Array.from(targets(after, defender)).includes(replyTo)) continue
          const recaptured = play(after, defender, replyTo)
          const kingSquare = king === from ? to : king
          if (attacked(recaptured, defender === kingSquare ? replyTo : kingSquare, enemy)) continue
          recapture = replyValue
          break
        }
        worstLoss = Math.max(worstLoss, loss - recapture)
      }
    }

    const check = attacked(next, enemyKing, myColor)
    const rescue = [...threatened].some((square) => square !== king && !attacked(next, square === from ? to : square, enemy))
    const pawn = next[to].toLowerCase() === "p"
    const advances = pawn && Math.floor(from / 9) !== Math.floor(to / 9)
    const center = (Math.abs(from % 9 - 4) - Math.abs(to % 9 - 4)) * 3
    const score = gain + value(next[to], to) - value(position[from], from) + center
      + (advances ? 8 : 0) + (check ? 35 : 0) + (rescue ? 20 : 0) - worstLoss - (unsafe ? 12 : 0)
    const reason = check ? "将军" : captured ? "吃" + names[captured.toLowerCase()]
      : threatened.has(king) ? "解围" : rescue ? "护子" : advances ? "进兵" : "稳健调度"
    result.recommendations.push({ uci, from: nameOf(from), to: nameOf(to), score, reason })
  }

  result.recommendations.sort((a, b) => b.score - a.score)
  result.recommendations.length = Math.min(3, result.recommendations.length)
  return result
}
