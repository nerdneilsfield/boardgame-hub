import { useState } from "react"
import { DuelBoard, type DuelView } from "../games/duel/DuelBoard"

export function DuelGuide({ kind }: { kind: DuelView["kind"] }) {
  const [done, setDone] = useState(false)
  const jungle = kind === "jungle"
  const board = Array<number>(64).fill(0)
  if (jungle) {
    board[done ? 24 : 21] = 6
    board[6] = -7
  } else {
    for (const i of [28, 35]) board[i] = 1
    board[36] = -1
    board[27] = done ? 1 : -1
    if (done) board[19] = 1
  }
  const move = jungle ? { from: 21, to: 24 } : { from: -1, to: 19 }
  const last = done ? { ...move, flips: jungle ? undefined : [27] } : undefined
  return (
    <section className="space-y-3 text-sm leading-6">
      {jungle ? <>
        <h3 className="text-lg font-semibold">斗兽棋 · 攻入对方兽穴</h3>
        <p>红方先走。每次选一只动物，上下左右走一格，不能进自己的兽穴。攻入敌穴或使对方无棋可走即获胜。连续 100 手未吃子判和。</p>
        <p>数字大的能吃小的，同级互吃。陆地上的鼠能吃象，象不能吃鼠。进入敌方陷阱后，任何守方棋子都能吃掉它。</p>
        <p>只有鼠能下水，水陆之间不能互吃。狮虎可直线跳过整段河面，途中有任意一只鼠就不能跳。</p>
        <h4 className="font-semibold">练习 · 选中红虎，跳到右岸 D6</h4>
      </> : <>
        <h3 className="text-lg font-semibold">黑白棋 · 夹住对手，翻成自己的颜色</h3>
        <p>黑先白后。落子后，沿横、竖、斜八个方向检查。新子与己方棋子之间紧挨着的一串对方棋子会全部翻面。每步至少翻一子。</p>
        <p>无处可下时自动跳过，双方都不能下时数子，多者胜，同数和。角落的棋子无法再被翻转，值得争取。</p>
        <h4 className="font-semibold">练习 · 在 D6 落黑子，夹住 D5 的白子</h4>
      </>}
      <div className="max-w-sm">
        <DuelBoard view={{ kind, board, side: done ? -1 : 1, seats: ["a", "b"], ply: Number(done), quiet: 0, last }}
          canMove={!done} legal={[move]} onPlay={() => setDone(true)} />
      </div>
      {done && <button className="font-bold text-(--accent)" onClick={() => setDone(false)}>
        {jungle ? "跳河成功" : "成功翻转一子"} · 再试一次
      </button>}
    </section>
  )
}
