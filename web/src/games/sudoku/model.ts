export const levels = { 入门: 50, 简单: 42, 普通: 34, 困难: 28, 专家: 26, 大师: 24 }
export type Level = keyof typeof levels
export type Game = { level: Level; puzzle: number[]; cells: number[] }
const indices = Array.from({ length: 81 }, (_, i) => i)
const row = (i: number) => Math.floor(i / 9)
const col = (i: number) => i % 9
const box = (i: number) => Math.floor(row(i) / 3) * 3 + Math.floor(col(i) / 3)
export const peers = indices.map(i => indices.filter(j => i !== j &&
  (row(i) === row(j) || col(i) === col(j) || box(i) === box(j))))

export function conflict(cells: number[], i: number) {
  return cells[i] !== 0 && peers[i].some(j => cells[i] === cells[j])
}

function shuffle(values: number[]) {
  const result = values.slice()
  for (let i = result.length - 1; i > 0; i--) {
    const j = Math.floor(Math.random() * (i + 1))
    ;[result[i], result[j]] = [result[j], result[i]]
  }
  return result
}

// 每次先填候选数最少的格子，找到第二个解即可停止。
function searchPuzzle(puzzle: number[], answer?: number[]): number {
  if (puzzle.some((_, i) => conflict(puzzle, i))) return 0
  const cells = puzzle.slice()
  function search(): number {
    let next = -1
    let candidates: number[] = []
    for (const i of indices) {
      if (cells[i]) continue
      let mask = 0
      for (const j of peers[i]) mask |= 1 << cells[j]
      const options = digits.filter(n => !(mask & (1 << n)))
      if (!options.length) return 0
      if (next < 0 || options.length < candidates.length) {
        next = i
        candidates = options
        if (options.length === 1) break
      }
    }
    if (next < 0) {
      answer?.push(...cells)
      return 1
    }
    let total = 0
    for (const n of candidates) {
      cells[next] = n
      total += search()
      cells[next] = 0
      if (answer && total) return 1
      if (total >= 2) return 2
    }
    return total
  }
  return search()
}

export function countSolutions(puzzle: number[]) {
  return searchPuzzle(puzzle)
}

export function solve(puzzle: number[]) {
  const answer: number[] = []
  return searchPuzzle(puzzle, answer) ? answer : null
}

export const digits = [1, 2, 3, 4, 5, 6, 7, 8, 9]
function axis() {
  return shuffle([0, 1, 2]).flatMap(group => shuffle([0, 1, 2]).map(i => 3 * group + i))
}

export function generate(level: Level): Game {
  let puzzle: number[]
  do {
    puzzle = carve(levels[level])
  } while (puzzle.filter(Boolean).length > levels[level])
  return { level, puzzle, cells: puzzle.slice() }
}

function carve(target: number) {
  const rows = axis(), cols = axis(), symbols = shuffle(digits)
  const puzzle = indices.map(i => {
    const r = rows[row(i)]
    return symbols[(3 * r + Math.floor(r / 3) + cols[col(i)]) % 9]
  })
  let remaining = 81
  for (const i of shuffle(indices)) {
    const saved = puzzle[i]
    puzzle[i] = 0
    if (countSolutions(puzzle) !== 1) puzzle[i] = saved
    else if (--remaining === target) break
  }
  return puzzle
}

export function validSave(game: Game) {
  const grid = (a: number[]) => Array.isArray(a) && a.length === 81 &&
    a.every(n => Number.isInteger(n) && n >= 0 && n <= 9)
  return !!game && Object.hasOwn(levels, game.level) && grid(game.puzzle) && grid(game.cells) &&
    game.puzzle.filter(Boolean).length >= 24 && game.puzzle.every((n, i) => !n || n === game.cells[i]) &&
    countSolutions(game.puzzle) === 1
}
