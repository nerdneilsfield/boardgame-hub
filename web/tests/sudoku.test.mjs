import assert from "node:assert/strict"
import test from "node:test"
import { conflict, solve, countSolutions, generate, levels, validSave } from "../src/games/sudoku/model.ts"

for (const [level, clues] of Object.entries(levels)) {
  test(`${level} · ${clues} 提示`, () => {
    for (let i = 0; i < 10; i++) {
      const game = generate(level)
      assert.equal(game.puzzle.filter(Boolean).length, clues)
      assert.equal(countSolutions(game.puzzle), 1)
      assert.deepEqual(game.cells, game.puzzle)
      assert.ok(validSave(JSON.parse(JSON.stringify(game))))
      game.cells[game.puzzle.findIndex(Boolean)] = 0
      assert.equal(validSave(game), false)
    }
  })
}

test("区分行、列、宫冲突与多解", () => {
  const cells = Array(81).fill(0)
  assert.equal(countSolutions(cells), 2)
  cells[0] = 1
  for (const i of [8, 72, 20]) {
    cells[i] = 1
    assert.ok(conflict(cells, 0))
    assert.equal(countSolutions(cells), 0)
    cells[i] = 0
  }
  cells[80] = 1
  assert.equal(conflict(cells, 0), false)
})

test("辅助答案保留所有题目数字且不修改原题", () => {
  for (const level of Object.keys(levels)) {
    const { puzzle, cells } = generate(level)
    const answer = solve(puzzle)
    assert.deepEqual(puzzle, cells)
    assert.equal(answer.length, 81)
    assert.ok(answer.every((n, i) => n && (!puzzle[i] || puzzle[i] === n) && !conflict(answer, i)))
  }
  assert.equal(solve(Array(81).fill(1)), null)
})
