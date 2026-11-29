import { ChessBoard, type ChessView } from "../games/chess/ChessBoard"
import { GuandanTable, type GuandanView } from "../games/guandan/GuandanTable"
import { XiangqiBoard, type XiangqiView } from "../games/xiangqi/XiangqiBoard"
import type { GameId } from "../net/types"

interface GameStageProps {
  gameId: GameId
  view: unknown
  /** 棋类：UCI 走法数组；掼蛋：动作提示对象。 */
  legalActions: unknown
  mySeatId: string
  canMove: boolean
  seatNames?: Record<string, string>
  /** 棋类提交 uci；掼蛋提交完整 action 对象。 */
  onSubmit?: (payload: Record<string, unknown>) => void
}

/** 按 gameId 把 view 收窄并挂到对应棋盘/牌桌；view 形状不匹配时显示占位。 */
export function GameStage({ gameId, view, legalActions, mySeatId, canMove, seatNames = {}, onSubmit }: GameStageProps) {
  const submit = onSubmit ?? (() => {})
  switch (gameId) {
    case "chess": {
      const v = view as ChessView | null
      if (!v || typeof v.fen !== "string") return <Placeholder />
      return <ChessBoard view={v} legalActions={legalActions} mySeatId={mySeatId} canMove={canMove} onSubmit={(uci) => submit({ uci })} />
    }
    case "xiangqi": {
      const v = view as XiangqiView | null
      if (!v || !Array.isArray(v.board)) return <Placeholder />
      return <XiangqiBoard view={v} legalActions={legalActions} mySeatId={mySeatId} canMove={canMove} onSubmit={(uci) => submit({ uci })} />
    }
    case "guandan": {
      const v = view as GuandanView | null
      if (!v || !Array.isArray(v.seats)) return <Placeholder />
      const meta = v.seats.map((seatId: string) => ({ seatId, nickname: seatNames[seatId] ?? "", online: true }))
      return <GuandanTable view={v} legalActions={legalActions} mySeatId={mySeatId} canMove={canMove} seatsMeta={meta} onAction={(action) => submit(action as unknown as Record<string, unknown>)} />
    }
    default:
      return <Placeholder />
  }
}

function Placeholder() {
  return <div className="rounded-lg border border-dashed border-gray-300 p-10 text-center text-sm text-gray-500">暂无可展示的局面</div>
}
