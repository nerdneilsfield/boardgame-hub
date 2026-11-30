import { ChessBoard, type ChessView } from "../games/chess/ChessBoard"
import { GuandanTable, type GuandanTableSeatMeta, type GuandanView } from "../games/guandan/GuandanTable"
import { XiangqiBoard, type XiangqiView } from "../games/xiangqi/XiangqiBoard"
import type { GameId, SpectatorViewMode } from "../net/types"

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
  /** 以下仅房间页使用，回放页无需传入。 */
  seatsMeta?: GuandanTableSeatMeta[]
  spectatorView?: SpectatorViewMode
  /** 正在行棋的 Bot 席位，用于“思考中…”提示。 */
  thinkingSeats?: string[]
}

/** 按 gameId 把 view 收窄并挂到对应棋盘/牌桌；view 形状不匹配时显示占位。 */
export function GameStage({
  gameId,
  view,
  legalActions,
  mySeatId,
  canMove,
  seatNames = {},
  onSubmit,
  seatsMeta,
  spectatorView,
  thinkingSeats = [],
}: GameStageProps) {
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
      const meta: GuandanTableSeatMeta[] =
        seatsMeta && seatsMeta.length > 0 ? seatsMeta : v.seats.map((seatId: string) => ({ seatId, nickname: seatNames[seatId] ?? "", type: "human" as const, online: true }))
      return (
        <GuandanTable
          view={v}
          legalActions={legalActions}
          mySeatId={mySeatId}
          canMove={canMove}
          seatsMeta={meta}
          spectatorView={spectatorView}
          thinkingSeats={thinkingSeats}
          onAction={(action) => submit(action as unknown as Record<string, unknown>)}
        />
      )
    }
    default:
      return <Placeholder />
  }
}

function Placeholder() {
  return <div className="rounded-lg border border-dashed border-gray-300 p-10 text-center text-sm text-gray-500">暂无可展示的局面</div>
}
