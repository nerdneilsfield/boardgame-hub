import { useEffect, useMemo, useState } from "react"
import { Button } from "../components/Button"
import { Clock } from "../components/Clock"
import { GameStage } from "../components/GameStage"
import type { ChessView } from "../games/chess/ChessBoard"
import type { XiangqiView } from "../games/xiangqi/XiangqiBoard"
import { getRoom } from "../net/api"
import type { GameResult, Role, RoomSummary, Seat } from "../net/types"
import { useRoom } from "../store/room"
import { useSession } from "../store/session"
import { GAME_LABELS, navigate } from "./Lobby"

const STATUS_LABELS: Record<RoomSummary["status"], string> = {
  waiting: "等待中",
  playing: "对局中",
  finished: "已结束",
  aborted: "已中止",
}

const WS_LABELS: Record<string, string> = {
  idle: "未连接",
  connecting: "连接中…",
  open: "已连接",
  reconnecting: "重连中…",
  closed: "已断开",
}

const BOT_LEVELS = [1, 2, 3]
const BOT_LEVEL_LABELS: Record<number, string> = { 1: "简单", 2: "普通", 3: "困难" }

export function Room({ roomId, role }: { roomId: string; role: Role }) {
  const guest = useSession((s) => s.guest)
  const ready = useSession((s) => s.ready)
  const init = useSession((s) => s.init)
  const status = useRoom((s) => s.status)
  const room = useRoom((s) => s.room)
  const game = useRoom((s) => s.game)
  const lastError = useRoom((s) => s.lastError)
  const connect = useRoom((s) => s.connect)
  const disconnect = useRoom((s) => s.disconnect)
  const setReady = useRoom((s) => s.setReady)
  const setSeat = useRoom((s) => s.setSeat)
  const start = useRoom((s) => s.start)
  const pause = useRoom((s) => s.pause)
  const resume = useRoom((s) => s.resume)
  const takeover = useRoom((s) => s.takeover)
  const resign = useRoom((s) => s.resign)
  const submitAction = useRoom((s) => s.submitAction)

  const [summary, setSummary] = useState<RoomSummary | null>(null)

  useEffect(() => {
    if (!ready) void init()
  }, [ready, init])

  useEffect(() => {
    getRoom(roomId).then(setSummary).catch(() => setSummary(null))
  }, [roomId])

  useEffect(() => {
    if (!guest) return
    connect(roomId, guest.token, role)
    return () => disconnect()
  }, [roomId, role, guest, connect, disconnect])

  const isHost = !!guest && !!room && room.hostId === guest.userId
  const mySeat: Seat | undefined = room?.seats.find((s) => s.seatId === room.mySeatId)
  const isPlaying = room?.status === "playing"
  const finished = game?.result?.finished === true
  const canControl = isHost && !!room && room.status !== "finished" && room.status !== "aborted"
  const chessView = game?.view as ChessView | undefined
  const xiangqiView = game?.view as XiangqiView | undefined
  const iAmActive = !!game && !!room && game.activePlayers.includes(room.mySeatId)
  const mySeatId = room?.mySeatId ?? ""
  // 双人棋类（国象/中象）的对手席位。
  const twoSeatView = chessView ? { me: chessView.whiteSeat, other: chessView.blackSeat } : xiangqiView ? { me: xiangqiView.redSeat, other: xiangqiView.blackSeat } : null
  const oppSeatId = twoSeatView ? (mySeatId === twoSeatView.me ? twoSeatView.other : twoSeatView.me) : null

  const canMove = !!room && !!game && room.myRole === "player" && iAmActive && !room.paused && !finished

  const copyLink = async () => {
    const url = `${window.location.origin}/rooms/${roomId}`
    try {
      await navigator.clipboard.writeText(url)
    } catch {
      window.prompt("复制下面的链接分享给好友", url)
    }
  }

  const board = useMemo(() => {
    if (!room) return null
    if (!game?.view) return <div className="rounded-lg border border-dashed border-gray-300 p-10 text-center text-sm text-gray-500">等待开局…</div>
    return (
      <GameStage
        gameId={room.gameId}
        view={game.view}
        legalActions={game.legalActions}
        mySeatId={mySeatId}
        canMove={canMove}
        seatNames={Object.fromEntries(room.seats.map((s) => [s.seatId, s.nickname]))}
        onSubmit={(payload) => void submitAction(payload)}
      />
    )
  }, [room, game, mySeatId, canMove, submitAction])

  const gameClock = game?.clock ?? null
  // 棋类行棋方席位 ID；掼蛋没有单一行棋方概念。
  const turnSeat = chessView?.turn ?? xiangqiView?.turn ?? null
  const isTwoSeatGame = !!chessView || !!xiangqiView
  const turnLabel = (() => {
    if (!turnSeat) return ""
    if (chessView) return turnSeat === chessView.whiteSeat ? "白方" : "黑方"
    if (xiangqiView) return turnSeat === xiangqiView.redSeat ? "红方" : "黑方"
    return ""
  })()
  // 棋类步数：国象 moves 为半步数，中象 moves 为完整着数。
  const moveNumber = chessView ? Math.floor(chessView.moves.length / 2) + 1 : xiangqiView ? xiangqiView.moves.length + 1 : 0

  return (
    <div className="mx-auto max-w-6xl px-4 py-6">
      <header className="mb-4 flex flex-wrap items-center gap-3">
        <Button size="sm" variant="ghost" onClick={() => navigate("/")}>
          ← 返回大厅
        </Button>
        <h1 className="text-lg font-semibold text-gray-900">
          房间 <span className="font-mono">{roomId}</span>
        </h1>
        {summary && (
          <span className="rounded bg-gray-100 px-2 py-0.5 text-xs text-gray-700">{GAME_LABELS[summary.gameId] ?? summary.gameId}</span>
        )}
        <span
          className={`inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-xs ${
            status === "open" ? "bg-green-100 text-green-800" : status === "closed" || status === "idle" ? "bg-gray-100 text-gray-600" : "bg-yellow-100 text-yellow-800"
          }`}
        >
          <span
            className={`h-2 w-2 rounded-full ${
              status === "open" ? "bg-green-500" : status === "reconnecting" || status === "connecting" ? "bg-yellow-500" : "bg-gray-400"
            }`}
          />
          {WS_LABELS[status] ?? status}
        </span>
        <div className="ml-auto flex items-center gap-2">
          <span className="text-sm text-gray-500">{room ? STATUS_LABELS[room.status] : ""}</span>
          <Button size="sm" variant="secondary" onClick={() => void copyLink()}>
            复制分享链接
          </Button>
        </div>
      </header>

      {lastError && (
        <div className="mb-3 rounded-md bg-red-50 px-3 py-2 text-sm text-red-700">
          {lastError.message}
          <span className="ml-2 text-xs text-red-500">{lastError.code}</span>
        </div>
      )}

      {!room && status !== "open" && (
        <div className="mb-3 rounded-md bg-yellow-50 px-3 py-2 text-sm text-yellow-800">
          正在连接房间…若长时间未连接，请确认服务端已启动。
        </div>
      )}

      <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_320px]">
        <div>
          {finished && game && room && (
            <div className="mb-4 rounded-lg bg-gray-900 px-4 py-3 text-white">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div>
                  <div className="text-lg font-semibold">{resultTitle(game.result, room)}</div>
                  <div className="text-sm text-gray-300">{game.result.reason}</div>
                </div>
                <Button size="sm" variant="secondary" onClick={() => navigate(`/replay/${room.id}`)}>
                  查看回放
                </Button>
              </div>
            </div>
          )}
          {room?.paused && (
            <div className="mb-4 rounded-lg bg-yellow-100 px-4 py-2 text-sm text-yellow-900">对局已暂停</div>
          )}
          {board}
          <div className="mt-3 flex flex-wrap items-center justify-between gap-2 text-sm text-gray-600">
            <div className="flex items-center gap-3">
              {isTwoSeatGame && room && (
                <>
                  <Clock clock={gameClock} seatId={mySeatId} label="我" />
                  {oppSeatId && <Clock clock={gameClock} seatId={oppSeatId} label="对手" />}
                </>
              )}
            </div>
            {isTwoSeatGame && !finished && moveNumber > 0 && (
              <span className="text-xs text-gray-500">
                第 {moveNumber} 回合 · {turnLabel}行棋
              </span>
            )}
          </div>
        </div>

        <aside className="space-y-4">
          <section className="rounded-lg border border-gray-200 bg-white p-4 shadow-sm">
            <h2 className="mb-3 text-sm font-semibold text-gray-900">席位</h2>
            {room ? (
              <ul className="space-y-2">
                {room.seats.map((seat) => (
                  <SeatRow
                    key={seat.seatId}
                    seat={seat}
                    gameId={room.gameId}
                    gameStarted={isPlaying}
                    canControl={canControl}
                    myUserId={guest?.userId ?? ""}
                    onSetSeat={setSeat}
                    onTakeover={takeover}
                  />
                ))}
              </ul>
            ) : (
              <p className="text-sm text-gray-500">加载中…</p>
            )}
            {room && room.spectatorCount > 0 && (
              <p className="mt-3 text-xs text-gray-500">观战 {room.spectatorCount} 人</p>
            )}
          </section>

          {room && room.myRole === "player" && (
            <section className="rounded-lg border border-gray-200 bg-white p-4 shadow-sm">
              <h2 className="mb-3 text-sm font-semibold text-gray-900">操作</h2>
              <div className="flex flex-wrap gap-2">
                {room.status === "waiting" && (
                  <Button
                    onClick={() => setReady(!mySeat?.ready)}
                    disabled={!mySeat || mySeat.type === "bot"}
                  >
                    {mySeat?.ready ? "取消准备" : "准备"}
                  </Button>
                )}
                {isHost && room.status === "waiting" && (
                  <Button onClick={start} disabled={!allReady(room)}>
                    开始对局
                  </Button>
                )}
                {isHost && isPlaying && (
                  <>
                    <Button variant="secondary" onClick={pause} disabled={room.paused}>
                      暂停
                    </Button>
                    <Button variant="secondary" onClick={resume} disabled={!room.paused}>
                      继续
                    </Button>
                  </>
                )}
                {isPlaying && !finished && room.myRole === "player" && (
                  <Button variant="danger" onClick={resign}>
                    投降
                  </Button>
                )}
              </div>
              {room.status === "waiting" && !isHost && (
                <p className="mt-2 text-xs text-gray-500">等待房主开始对局</p>
              )}
            </section>
          )}

          {room && room.myRole === "spectator" && (
            <section className="rounded-lg border border-gray-200 bg-white p-4 text-sm text-gray-600 shadow-sm">
              <h2 className="mb-3 text-sm font-semibold text-gray-900">操作</h2>
              <p>你正在观战。</p>
              {isHost && room.status === "waiting" && (
                <>
                  <div className="mt-2">
                    <Button onClick={start} disabled={!allReady(room)}>
                      开始对局
                    </Button>
                  </div>
                  <p className="mt-2 text-xs text-gray-500">房主可将全部席位设为 Bot 后开始 AI 自我对战。</p>
                </>
              )}
              {isHost && isPlaying && (
                <div className="mt-2 flex gap-2">
                  <Button variant="secondary" onClick={pause} disabled={room.paused}>
                    暂停
                  </Button>
                  <Button variant="secondary" onClick={resume} disabled={!room.paused}>
                    继续
                  </Button>
                </div>
              )}
            </section>
          )}
        </aside>
      </div>
    </div>
  )
}

function allReady(room: { seats: Seat[] }): boolean {
  return room.seats.every((s) => s.type === "bot" || s.ready)
}

function resultTitle(result: GameResult, room: { seats: Seat[]; mySeatId: string; gameId: string } | null): string {
  if (result.winners.length === 0) return room?.gameId === "guandan" ? "对局结束" : "和棋"
  if (room && result.winners.includes(room.mySeatId)) return "你赢了"
  const names = result.winners.map((id) => room?.seats.find((s) => s.seatId === id)?.nickname || id)
  return `${names.join("、")} 获胜`
}

interface SeatRowProps {
  seat: Seat
  gameId: string
  gameStarted: boolean
  canControl: boolean
  myUserId: string
  onSetSeat: (seatId: string, type: "human" | "bot", botLevel: number) => void
  onTakeover: (seatId: string) => void
}

function seatLabel(gameId: string, index: number): string {
  if (gameId === "chess") return index === 0 ? "白方" : "黑方"
  if (gameId === "xiangqi") return index === 0 ? "红方" : "黑方"
  if (gameId === "guandan") return index % 2 === 0 ? `红队 ${index + 1} 号` : `蓝队 ${index + 1} 号`
  return `席位 ${index + 1}`
}

function SeatRow({ seat, gameId, gameStarted, canControl, myUserId, onSetSeat, onTakeover }: SeatRowProps) {
  const isMine = seat.type === "human" && seat.userId === myUserId
  const colorLabel = seatLabel(gameId, seat.index)
  return (
    <li className={`rounded-md border p-3 ${isMine ? "border-blue-400 bg-blue-50" : "border-gray-200"}`}>
      <div className="flex items-center justify-between gap-2">
        <div className="min-w-0">
          <div className="truncate text-sm font-medium text-gray-900">
            {colorLabel}
            <span className="ml-2 text-gray-600">{seat.type === "bot" ? `Bot（${BOT_LEVEL_LABELS[seat.botLevel] ?? seat.botLevel}）` : seat.nickname || seat.userId || "空位"}</span>
          </div>
          <div className="mt-0.5 flex gap-2 text-xs text-gray-500">
            {seat.type === "human" && <span>{seat.online ? "在线" : "离线"}</span>}
            {seat.ready && <span className="text-green-700">已准备</span>}
            {isMine && <span className="text-blue-700">我</span>}
          </div>
        </div>
      </div>
      {canControl && !gameStarted && (
        <div className="mt-2 flex flex-wrap items-center gap-2 text-xs">
          <select
            value={seat.type}
            onChange={(e) => onSetSeat(seat.seatId, e.target.value as "human" | "bot", seat.botLevel || 1)}
            className="rounded border border-gray-300 px-2 py-1"
            aria-label={`${seat.seatId} 类型`}
          >
            <option value="human">人类</option>
            <option value="bot">Bot</option>
          </select>
          {seat.type === "bot" && (
            <select
              value={seat.botLevel || 1}
              onChange={(e) => onSetSeat(seat.seatId, "bot", Number(e.target.value))}
              className="rounded border border-gray-300 px-2 py-1"
              aria-label={`${seat.seatId} Bot 难度`}
            >
              {BOT_LEVELS.map((lv) => (
                <option key={lv} value={lv}>
                  {BOT_LEVEL_LABELS[lv]}
                </option>
              ))}
            </select>
          )}
        </div>
      )}
      {canControl && gameStarted && seat.type === "bot" && (
        <div className="mt-2">
          <Button size="sm" variant="secondary" onClick={() => onTakeover(seat.seatId)}>
            接管
          </Button>
        </div>
      )}
      {gameStarted && seat.type === "human" && !isMine && seat.userId === "" && (
        <div className="mt-2">
          <Button size="sm" variant="secondary" onClick={() => onTakeover(seat.seatId)}>
            接管
          </Button>
        </div>
      )}
    </li>
  )
}
