import { DuelBoard, type DuelView } from "../games/duel/DuelBoard"
import { GomokuBoard, type GomokuView } from "../games/gomoku/GomokuBoard"
import { ChessBoard, type ChessView } from "../games/chess/ChessBoard"
import { DoudizhuTable } from "../games/doudizhu/DoudizhuTable"
import type { DoudizhuView } from "../games/doudizhu/model"
import { GuandanTable, type GuandanTableSeatMeta, type GuandanView } from "../games/guandan/GuandanTable"
import { HoldemTable } from "../games/holdem/HoldemTable"
import type { HoldemTableSeatMeta, HoldemView } from "../games/holdem/model"
import { MahjongTable } from "../games/mahjong/MahjongTable"
import type { MahjongTableSeatMeta, MahjongView } from "../games/mahjong/model"
import { XiangqiBoard, type XiangqiView } from "../games/xiangqi/XiangqiBoard"
import type { EngineHintPayload, GameId, SpectatorViewMode } from "../net/types"

interface GameStageProps {
  gameId: GameId
  view: unknown
  /** 棋类：UCI 走法数组；牌类：动作提示对象。 */
  legalActions: unknown
  mySeatId: string
  canMove: boolean
  seatNames?: Record<string, string>
  /** 棋类提交 uci；牌类提交完整 action 对象。 */
  onSubmit?: (payload: Record<string, unknown>) => void
  /** 以下仅房间页使用，回放页无需传入。 */
  seatsMeta?: GuandanTableSeatMeta[]
  spectatorView?: SpectatorViewMode
  /** 正在行棋的 Bot 席位，用于“思考中…”提示。 */
  thinkingSeats?: string[]
  /** 引擎分析（game.hint 单播）；关闭战辅时传 null，棋盘不渲染任何辅助节点。 */
  engineHint?: EngineHintPayload | null
  hintLoading?: boolean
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
  engineHint = null,
  hintLoading = false,
}: GameStageProps) {
  const submit = onSubmit ?? (() => {})
  // 房间页未传席位元数据（回放页）时按人类在线补齐，昵称取 seatNames。
  const meta = seatsMeta && seatsMeta.length > 0 ? seatsMeta : null
  const fallbackMeta = (seats: string[]) =>
    seats.map((seatId) => ({ seatId, nickname: seatNames[seatId] ?? "", type: "human" as const, online: true }))
  switch (gameId) {
    case "jungle":
    case "reversi": {
      const v = view as DuelView | null
      if (v?.kind !== gameId || !Array.isArray(v.board)) return <Placeholder />
      return <DuelBoard key={gameId} view={v} legal={Array.isArray(legalActions) ? legalActions : []}
        canMove={canMove} onPlay={move => submit(move)} hint={engineHint?.lines[0]} loading={hintLoading} />
    }
    case "gomoku": {
      const v = view as GomokuView | null
      if (!Array.isArray(v?.moves)) return <Placeholder />
      return <GomokuBoard view={v} canMove={canMove} hint={engineHint?.lines[0]?.action.point}
        onPlay={point => submit({ point })} />
    }
    case "chess": {
      const v = view as ChessView | null
      if (!v || typeof v.fen !== "string") return <Placeholder />
      return (
        <ChessBoard
          view={v}
          legalActions={legalActions}
          mySeatId={mySeatId}
          canMove={canMove}
          onSubmit={(uci) => submit({ uci })}
          engineHint={engineHint}
          hintLoading={hintLoading}
        />
      )
    }
    case "xiangqi": {
      const v = view as XiangqiView | null
      if (!v || !Array.isArray(v.board)) return <Placeholder />
      return (
        <XiangqiBoard
          view={v}
          legalActions={legalActions}
          mySeatId={mySeatId}
          canMove={canMove}
          onSubmit={(uci) => submit({ uci })}
          engineHint={engineHint}
          hintLoading={hintLoading}
        />
      )
    }
    case "guandan": {
      const v = view as GuandanView | null
      if (!v || !Array.isArray(v.seats)) return <Placeholder />
      return (
        <GuandanTable
          view={v}
          legalActions={legalActions}
          mySeatId={mySeatId}
          canMove={canMove}
          seatsMeta={meta ?? fallbackMeta(v.seats)}
          spectatorView={spectatorView}
          thinkingSeats={thinkingSeats}
          engineHint={engineHint}
          hintLoading={hintLoading}
          onAction={(action) => submit(action as unknown as Record<string, unknown>)}
        />
      )
    }
    case "doudizhu": {
      const v = view as DoudizhuView | null
      if (!v || !Array.isArray(v.seats)) return <Placeholder />
      return (
        <DoudizhuTable
          view={v}
          legalActions={legalActions}
          mySeatId={mySeatId}
          canMove={canMove}
          seatsMeta={meta ?? fallbackMeta(v.seats)}
          spectatorView={spectatorView}
          thinkingSeats={thinkingSeats}
          engineHint={engineHint}
          hintLoading={hintLoading}
          onAction={(action) => submit(action as unknown as Record<string, unknown>)}
        />
      )
    }
    case "texas_holdem": {
      const v = view as HoldemView | null
      if (!v || !Array.isArray(v.seats)) return <Placeholder />
      return (
        <HoldemTable
          view={v}
          legalActions={legalActions}
          mySeatId={mySeatId}
          canMove={canMove}
          seatsMeta={(meta ?? fallbackMeta(v.seats)) as HoldemTableSeatMeta[]}
          spectatorView={spectatorView}
          thinkingSeats={thinkingSeats}
          engineHint={engineHint}
          hintLoading={hintLoading}
          onAction={(action) => submit(action as unknown as Record<string, unknown>)}
        />
      )
    }
    case "mahjong": {
      const v = view as MahjongView | null
      if (!v || !Array.isArray(v.seats)) return <Placeholder />
      return (
        <MahjongTable
          view={v}
          legalActions={legalActions}
          mySeatId={mySeatId}
          canMove={canMove}
          seatsMeta={(meta ?? fallbackMeta(v.seats)) as MahjongTableSeatMeta[]}
          spectatorView={spectatorView}
          thinkingSeats={thinkingSeats}
          engineHint={engineHint}
          hintLoading={hintLoading}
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
