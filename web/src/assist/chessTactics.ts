export interface ChessRecommendation {
  uci: string
  from: string
  to: string
  score: number
  reason: string
}

export interface ChessTacticalAnalysis {
  enemyAttacked: Set<string>
  myThreatenedPieces: Set<string>
  enemyPieceAttacks: Record<string, string[]>
  moveSafety: Record<string, "capture" | "unsafe" | "safe">
  recommendations: ChessRecommendation[]
}

type Color = "w" | "b"
type Board = string[]
type Move = { from: number; to: number; promotion?: string }

const material: Record<string, number> = { p: 100, n: 320, b: 330, r: 500, q: 900, k: 20000 }
const names: Record<string, string> = { p: "兵", n: "马", b: "象", r: "车", q: "后" }
const orthogonal = [[1, 0], [-1, 0], [0, 1], [0, -1]]
const diagonal = [[1, 1], [1, -1], [-1, 1], [-1, -1]]
const adjacent = [...orthogonal, ...diagonal]
const knight = [[1, 2], [2, 1], [-1, 2], [-2, 1], [1, -2], [2, -1], [-1, -2], [-2, -1]]

const opposite = (c: Color): Color => c === "w" ? "b" : "w"
const colorOf = (piece: string): Color => piece === piece.toLowerCase() ? "b" : "w"
const value = (piece: string): number => material[piece.toLowerCase()] ?? 0
const kingOf = (color: Color): string => color === "w" ? "K" : "k"
const nameOf = (square: number): string => String.fromCharCode(97 + square % 8, 49 + (square >> 3))

function indexOf(square: string): number {
  if (!/^[a-h][1-8]$/.test(square)) return -1
  return square.charCodeAt(0) - 97 + 8 * (Number(square[1]) - 1)
}

function parseBoard(placement: string): Board | null {
  const ranks = placement.split("/")
  if (ranks.length !== 8) return null
  const board: Board = []
  for (const rank of ranks.reverse()) {
    let files = 0
    for (const piece of rank) {
      if (/^[1-8]$/.test(piece)) {
        files += Number(piece)
        for (let n = Number(piece); n > 0; n--) board.push("")
      } else if (/^[pnbrqk]$/i.test(piece)) {
        files++
        board.push(piece)
      } else {
        return null
      }
    }
    if (files !== 8) return null
  }
  return board
}

function* targets(board: Board, from: number, color: Color, kind: string): Generator<number> {
  const file = from % 8, rank = from >> 3
  const directions = kind === "p" ? (color === "w" ? [[-1, 1], [1, 1]] : [[-1, -1], [1, -1]])
    : kind === "n" ? knight : kind === "b" ? diagonal : kind === "r" ? orthogonal : adjacent
  const range = kind === "b" || kind === "r" || kind === "q" ? 7 : 1
  for (const [dx, dy] of directions) {
    for (let step = 1; step <= range; step++) {
      const x = file + step * dx, y = rank + step * dy
      if (x < 0 || x > 7 || y < 0 || y > 7) break
      const to = y * 8 + x
      yield to
      if (board[to]) break
    }
  }
}

function attacked(board: Board, to: number, by: Color): boolean {
  if (to < 0) return false
  for (const kind of ["p", "n", "k", "b", "r"]) {
    for (const square of targets(board, to, opposite(by), kind)) {
      const piece = board[square]
      if (piece && colorOf(piece) === by && (
        piece.toLowerCase() === kind ||
        (piece.toLowerCase() === "q" && (kind === "b" || kind === "r"))
      )) return true
    }
  }
  return false
}

function play(board: Board, { from, to, promotion }: Move, enPassant: number): Board {
  const next = board.slice()
  const piece = board[from]
  next[from] = ""
  next[to] = promotion ? (colorOf(piece) === "w" ? promotion.toUpperCase() : promotion) : piece
  if (piece.toLowerCase() === "p" && to === enPassant && !board[to]) {
    next[(from & ~7) + to % 8] = ""
  }
  if (piece.toLowerCase() === "k" && Math.abs(to - from) === 2) {
    const rook = to > from ? from + 3 : from - 4
    next[(from + to) / 2] = board[rook]
    next[rook] = ""
  }
  return next
}

function* replies(board: Board, color: Color, enPassant: number, check: boolean): Generator<Move> {
  const step = color === "w" ? 8 : -8
  for (let from = 0; from < 64; from++) {
    const piece = board[from]
    if (!piece || colorOf(piece) !== color) continue
    const kind = piece.toLowerCase()
    for (const to of targets(board, from, color, kind)) {
      const target = board[to]
      if (target ? colorOf(target) === color : kind === "p" ? to !== enPassant : !check) continue
      if (target.toLowerCase() === "k") continue
      yield { from, to, promotion: kind === "p" && (to < 8 || to >= 56) ? "q" : undefined }
    }
    if (check && kind === "p" && !board[from + step]) {
      yield { from, to: from + step, promotion: from + step < 8 || from + step >= 56 ? "q" : undefined }
      if ((from >> 3) === (color === "w" ? 1 : 6) && !board[from + 2 * step]) {
        yield { from, to: from + 2 * step }
      }
    }
  }
}

function canRecapture(board: Board, to: number, color: Color): boolean {
  for (const move of replies(board, color, -1, false)) {
    if (move.to !== to) continue
    const next = play(board, move, -1)
    if (!attacked(next, next.indexOf(kingOf(color)), opposite(color))) return true
  }
  return false
}

function positionBonus(piece: string, square: number): number {
  const rank = square >> 3
  const distance = Math.abs(square % 8 - 3.5) + Math.abs(rank - 3.5)
  switch (piece.toLowerCase()) {
    case "p": return (colorOf(piece) === "w" ? rank : 7 - rank) * 5 - distance * 3
    case "n":
    case "b": return -distance * 5
    default: return 0
  }
}

export function analyzeChessTactics(fen: string, myColor: Color, legalMoves: string[]): ChessTacticalAnalysis {
  const result: ChessTacticalAnalysis = {
    enemyAttacked: new Set(), myThreatenedPieces: new Set(), enemyPieceAttacks: {},
    moveSafety: {}, recommendations: [],
  }
  const [placement = "", , , ep = "-"] = fen.trim().split(/\s+/)
  const board = parseBoard(placement)
  if (!board) return result
  const enemy = opposite(myColor)
  const enPassant = indexOf(ep)
  const king = board.indexOf(kingOf(myColor))
  const enemyKing = board.indexOf(kingOf(enemy))

  for (let from = 0; from < 64; from++) {
    const piece = board[from]
    if (!piece || colorOf(piece) !== enemy) continue
    const squares = Array.from(targets(board, from, enemy, piece.toLowerCase()), nameOf)
    result.enemyPieceAttacks[nameOf(from)] = squares
    for (const square of squares) result.enemyAttacked.add(square)
  }
  const threatened = new Set<number>()
  for (let square = 0; square < 64; square++) {
    if (board[square] && colorOf(board[square]) === myColor && result.enemyAttacked.has(nameOf(square))) {
      threatened.add(square)
      result.myThreatenedPieces.add(nameOf(square))
    }
  }

  let forced: ChessRecommendation | undefined
  for (const uci of legalMoves) {
    const from = indexOf(uci.slice(0, 2)), to = indexOf(uci.slice(2, 4))
    if (from < 0 || to < 0 || !board[from] || colorOf(board[from]) !== myColor) continue
    const pawn = board[from].toLowerCase() === "p"
    const captured = board[to] || (pawn && to === enPassant ? "p" : "")
    const next = play(board, { from, to, promotion: uci[4] }, enPassant)
    const immediateGain = value(captured) + value(next[to]) - value(board[from])
    const nextEP = pawn && Math.abs(to - from) === 16 ? (from + to) / 2 : -1
    const check = attacked(next, enemyKing, myColor)
    let unsafe = attacked(next, to, enemy) && (
      value(captured) < value(next[to]) || !attacked(next, to, myColor)
    )

    let worstLoss = 0
    let dropsMajor = false
    let hasReply = false
    for (const reply of replies(next, enemy, nextEP, check)) {
      const after = play(next, reply, nextEP)
      const replyKing = reply.from === enemyKing ? reply.to : enemyKing
      if (attacked(after, replyKing, myColor)) continue
      hasReply = true
      const epCapture = reply.to === nextEP && next[reply.from].toLowerCase() === "p"
      if (epCapture) unsafe = true
      const target = next[reply.to] || (epCapture ? "p" : "")
      if (!target) continue
      const gain = value(target) + value(after[reply.to]) - value(next[reply.from])
      const major = target.toLowerCase() === "q" || target.toLowerCase() === "r"
      if (gain <= worstLoss && (!major || gain <= immediateGain)) continue
      const exchange = canRecapture(after, reply.to, myColor) ? value(after[reply.to]) : 0
      const loss = gain - exchange
      worstLoss = Math.max(worstLoss, loss)
      if (major && loss > immediateGain) dropsMajor = true
    }
    result.moveSafety[uci] = unsafe ? "unsafe" : captured ? "capture" : "safe"

    const mate = check && !hasReply
    let rescue = false
    for (const square of threatened) {
      const movedSquare = square === from ? to : square
      if (square !== king && !attacked(next, movedSquare, enemy)) rescue = true
    }
    const development = positionBonus(next[to], to) - positionBonus(board[from], from)
    const score = mate ? 100000 : immediateGain + development + (check ? 35 : 0)
      + (rescue ? 20 : 0) - worstLoss - (unsafe ? 12 : 0)
    const reason = mate ? "将死" : uci.length === 5 ? "升变" : check ? "将军"
      : captured ? "吃" + names[captured.toLowerCase()] : rescue || threatened.has(king) ? "解危"
        : development > 8 ? "抢中心" : "稳健出子"
    const recommendation = { uci, from: nameOf(from), to: nameOf(to), score, reason }
    if (dropsMajor) {
      if (!forced || forced.score < score) forced = recommendation
    } else {
      result.recommendations.push(recommendation)
    }
  }

  if (!result.recommendations.length && forced) result.recommendations.push(forced)
  result.recommendations.sort((a, b) => b.score - a.score)
  result.recommendations.length = Math.min(3, result.recommendations.length)
  return result
}
