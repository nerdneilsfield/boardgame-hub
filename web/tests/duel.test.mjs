import assert from "node:assert/strict"
import { createRequire } from "node:module"
import { fileURLToPath } from "node:url"
import test from "node:test"
import { buildSync } from "esbuild"
import { createElement as h } from "react"
import { renderToStaticMarkup as render } from "react-dom/server"

// Bundle the production components without browser-only CSS for DOM-free smoke tests.
const bundle = buildSync({
  stdin: {
    contents: `export { extendRange, BoardTools } from "./games/PlayTools"
      export { Lobby } from './pages/Lobby'
      export { GameStage } from './components/GameStage'
      export { DuelGuide } from './learn/DuelGuide'
      export { usePrefs } from './store/prefs'`,
    resolveDir: fileURLToPath(new URL("../src/", import.meta.url)),
  },
  bundle: true, jsx: "automatic", format: "cjs", packages: "external", loader: { ".css": "empty" }, write: false,
})
const mod = {}
new Function("module", "require", bundle.outputFiles[0].text)(mod, createRequire(import.meta.url))
const { Lobby, GameStage, DuelGuide, usePrefs } = mod.exports

test("default lobby has nine cards and a neon theme", () => {
  assert.equal(usePrefs.getState().uiTheme, "cyber")
  const html = render(h(Lobby))
  assert.equal(html.match(/data-game=/g).length, 9)
  for (const id of ["reversi", "jungle", "sudoku", "gomoku"]) assert.ok(html.includes(`data-game="${id}"`))
  assert.ok(!html.includes('data-game="texas_holdem"'))
})

for (const kind of ["reversi", "jungle"]) {
  test(`${kind} practice and spectator boards`, () => {
    const n = kind === "jungle" ? 63 : 64
    const guide = render(h(DuelGuide, { kind }))
    assert.equal(guide.match(/data-land=/g).length, n)
    assert.ok(guide.includes("D6"))
    const board = Array(64).fill(0)
    board[19] = 1
    board[20] = -1
    const view = { kind, seats: ["a", "b"], board, side: 1, ply: 0, quiet: 0 }
    const html = render(h(GameStage, { view, gameId: kind, canMove: false }))
    assert.equal(html.match(/aria-disabled="true"/g).length, n)
  })
}

test("hand selection preserves visual order, includes endpoints and avoids duplicates", () => {
  const { extendRange } = mod.exports
  const ids = [8, 5, 12, 4, 7]
  assert.deepEqual(extendRange(ids, [], 5, 4), [5, 12, 4])
  assert.deepEqual(extendRange(ids, [8, 5], 4, 5), [8, 5, 12, 4])
  assert.deepEqual(extendRange(ids, [8], 4, 4), [8, 4])
  assert.deepEqual(extendRange(ids, [8], 99, 4), [8])
})

test("board controls show selected square, target count and flip state", () => {
  const html = render(h(mod.exports.BoardTools, { selected: "e2", targets: 2, rotated: true }))
  assert.match(html, /已选 e2 · 2 个落点/)
  assert.match(html, /取消选棋/)
  assert.match(html, /aria-pressed="true"/)
})
