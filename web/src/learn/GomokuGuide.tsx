import { useState } from "react"
import { GomokuBoard } from "../games/gomoku/GomokuBoard"

const moves = [110, 109, 111, 95, 112, 96, 113, 97]

export function GomokuGuide() {
  const [choice, setChoice] = useState<number>()
  const won = choice === 114
  return (
    <section className="space-y-3 text-sm leading-6">
      <h3 className="text-lg font-semibold">自由五子棋</h3>
      <p>黑先白后，轮流在 15×15 棋盘的空交叉点落一子。落子后不能移动。横、竖或斜向连续五子及以上即获胜，无禁手。下满仍未分胜负则和棋。</p>
      <h4 className="font-semibold">轮到黑方，找出一步取胜的位置</h4>
      <div className="max-w-md">
        <GomokuBoard view={{ seats: ["black", "white"], moves: won ? [...moves, 114] : moves,
          winning: won ? [110, 111, 112, 113, 114] : undefined }} canMove={!won} onPlay={setChoice} />
      </div>
      <p role="status">{won ? "答对了！黑棋在横线上连成五子。" : choice !== undefined ? "再试试，黑棋四连的一端已被白棋封住。" : "点击棋盘试一试。"}</p>
      {won && <button className="text-(--accent) underline" onClick={() => setChoice(undefined)}>再练一次</button>}
    </section>
  )
}
