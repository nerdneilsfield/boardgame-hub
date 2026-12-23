import { RoomDates } from "../components/GameDates"
import { useEffect, useMemo, useRef, useState } from "react"
import { playSound } from "../audio/sound"
import { Button } from "../components/Button"
import { Clock } from "../components/Clock"
import { GameStage } from "../components/GameStage"
import { PrefsToolbar } from "../components/PrefsToolbar"
import type { ChessView } from "../games/chess/ChessBoard"
import type { DoudizhuView } from "../games/doudizhu/model"
import type { HoldemView } from "../games/holdem/model"
import { PHASE_LABELS as MAHJONG_PHASE_LABELS, WIND_LABELS, type MahjongView } from "../games/mahjong/model"
import type { DuelView } from "../games/duel/DuelBoard"
import type { GomokuView } from "../games/gomoku/GomokuBoard"
import type { XiangqiView } from "../games/xiangqi/XiangqiBoard"
import { LearnContent } from "../learn/LearnContent"
import { deleteRoom, getRoom } from "../net/api"
import type { GameId, GameResult, Role, RoomSummary, Seat, SpectatorViewMode } from "../net/types"
import { useAssist } from "../store/assist"
import { useRoom } from "../store/room"
import { useSession } from "../store/session"
import { GAME_LABELS, gameOverReason, navigate } from "./Lobby"
import { PHASE_LABELS, rankLabel, type GuandanEvent, type GuandanView } from "../games/guandan/model"
import { PHASE_LABELS as DOUDIZHU_PHASE_LABELS } from "../games/doudizhu/model"
import { formatChips } from "../games/holdem/model"
import { BOT_LEVELS, BOT_LEVEL_LABELS, botLevelLabel } from "../utils/botLevels"
import { poeticBotName, poeticRoomName, poeticRoomSubtitle } from "../utils/poeticNames"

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

/** 各游戏观战视角选项；`all` 仅全 Bot 桌可用，由 Room 过滤。 */
const SPECTATOR_VIEW_OPTIONS: Record<string, { mode: SpectatorViewMode; label: string }[]> = {
  guandan: [
    { mode: "team0", label: "红队视角 (1·3号)" },
    { mode: "team1", label: "蓝队视角 (2·4号)" },
    { mode: "hidden", label: "隐藏手牌" },
    { mode: "all", label: "四家明牌" },
  ],
  doudizhu: [
    { mode: "landlord", label: "看地主" },
    { mode: "peasants", label: "看农民" },
    { mode: "hidden", label: "隐藏手牌" },
    { mode: "all", label: "三家明牌" },
  ],
  texas_holdem: [
    { mode: "hidden", label: "隐藏底牌" },
    { mode: "all", label: "全部明牌" },
  ],
  mahjong: [
    { mode: "hidden", label: "隐藏手牌" },
    { mode: "all", label: "四家明牌" },
  ],
}

/** 观战视角缺省值与后端 defaultSpectatorView 对齐。 */
const DEFAULT_SPECTATOR_VIEW: Record<string, SpectatorViewMode> = {
  guandan: "team0",
  doudizhu: "landlord",
  texas_holdem: "hidden",
  mahjong: "hidden",
}

/** 终局原因（斗地主 / 德州 / 麻将的非和棋结果不应显示“和棋”）。 */
const NO_DRAW_GAMES = new Set(["guandan", "doudizhu", "texas_holdem", "mahjong"])

export function Room({ roomId, role }: { roomId: string; role: Role }) {
  const guest = useSession((s) => s.guest)
  const ready = useSession((s) => s.ready)
  const init = useSession((s) => s.init)
  const status = useRoom((s) => s.status)
  const closedByHost = useRoom((s) => s.closedByHost)
  const room = useRoom((s) => s.room)
  const game = useRoom((s) => s.game)
  const lastError = useRoom((s) => s.lastError)
  const hint = useRoom((s) => s.hint)
  const hintLoading = useRoom((s) => s.hintLoading)
  const requestHint = useRoom((s) => s.requestHint)
  const assistEnabled = useAssist((s) => s.enabled)
  const connect = useRoom((s) => s.connect)
  const disconnect = useRoom((s) => s.disconnect)
  const closeRoom = useRoom((s) => s.closeRoom)
  const setReady = useRoom((s) => s.setReady)
  const setSeat = useRoom((s) => s.setSeat)
  const claimSeat = useRoom((s) => s.claimSeat)
  const start = useRoom((s) => s.start)
  const pause = useRoom((s) => s.pause)
  const resume = useRoom((s) => s.resume)
  const takeover = useRoom((s) => s.takeover)
  const rematch = useRoom((s) => s.rematch)
  const setSpectatorView = useRoom((s) => s.setSpectatorView)
  const resign = useRoom((s) => s.resign)
  const submitAction = useRoom((s) => s.submitAction)
  const clearError = useRoom((s) => s.clearError)

  const [learnOpen, setLearnOpen] = useState(false)
  const [summaryGameId, setSummaryGameId] = useState<GameId | undefined>(undefined)
  const [confirmAction, setConfirmAction] = useState<null | "close" | "restart" | "reseat">(null)
  const [closing, setClosing] = useState(false)

  useEffect(() => {
    if (!confirmAction) return
    const timer = window.setTimeout(() => setConfirmAction(null), 4000)
    return () => window.clearTimeout(timer)
  }, [confirmAction])

  const handleCloseRoom = async () => {
    if (confirmAction !== "close") {
      setConfirmAction("close")
      return
    }
    if (closing) return
    setConfirmAction(null)
    setClosing(true)
    try {
      if (guest) {
        await deleteRoom(roomId, guest.token)
      } else {
        closeRoom()
      }
      navigate("/")
    } catch {
      closeRoom()
      navigate("/")
    } finally {
      setClosing(false)
    }
  }

  const handleMidGameRematch = (autoStart: boolean) => {
    const key = autoStart ? "restart" : "reseat"
    if (confirmAction !== key) {
      setConfirmAction(key)
      return
    }
    setConfirmAction(null)
    rematch(autoStart)
  }

  useEffect(() => {
    if (!ready) void init()
  }, [ready, init])

  useEffect(() => {
    getRoom(roomId)
      .then((r) => setSummaryGameId(r.gameId))
      .catch(() => setSummaryGameId(undefined))
  }, [roomId])

  useEffect(() => {
    if (!guest) return
    connect(roomId, guest.token, role)
    return () => disconnect()
  }, [roomId, role, guest, connect, disconnect])

  // Esc 关闭规则教程抽屉；不触碰 WebSocket。
  useEffect(() => {
    if (!learnOpen) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setLearnOpen(false)
    }
    window.addEventListener("keydown", onKey)
    return () => window.removeEventListener("keydown", onKey)
  }, [learnOpen])

  const isHost = !!guest && !!room && room.hostId === guest.userId
  const mySeat: Seat | undefined = room?.seats.find((s) => s.seatId === room.mySeatId)
  const isPlaying = room?.status === "playing"
  const isOver = room?.status === "finished" || room?.status === "aborted"
  const finished = game?.result?.finished === true || isOver
  const canControl = isHost && !!room && !isOver
  const iAmActive = !!game && !!room && game.activePlayers.includes(room.mySeatId)
  const mySeatId = room?.mySeatId ?? ""
  const myUserId = guest?.userId ?? ""

  // 按 gameId 严格分流提取 view，不做跨游戏的类型叠加断言。
  const twoSeat = (() => {
    const gameId = room?.gameId
    if (!game?.view || !gameId) return null
    if (gameId === "chess") {
      const v = game.view as ChessView
      return { sideLabel: (seat: string) => (seat === v.whiteSeat ? "白方" : "黑方"), turnSeat: v.turn, moves: v.moves?.length ?? 0, seats: [v.whiteSeat, v.blackSeat] }
    }
    if (gameId === "reversi" || gameId === "jungle") {
      const { side, seats, ply } = game.view as DuelView
      const colors = gameId === "jungle" ? ["红方", "蓝方"] : ["黑方", "白方"]
      return { seats, moves: ply, turnSeat: seats[side === 1 ? 0 : 1], sideLabel: (id: string) => colors[id === seats[0] ? 0 : 1] }
    }
    if (gameId === "gomoku") {
      const { seats, moves } = game.view as GomokuView
      return { sideLabel: (seat: string) => seat === seats[0] ? "黑方" : "白方", turnSeat: seats[moves.length % 2], moves: moves.length, seats }
    }
    if (gameId === "xiangqi") {
      const v = game.view as XiangqiView
      return { sideLabel: (seat: string) => (seat === v.redSeat ? "红方" : "黑方"), turnSeat: v.turn, moves: v.moves?.length ?? 0, seats: [v.redSeat, v.blackSeat] }
    }
    return null
  })()
  const guandanInfo = room?.gameId === "guandan" && game?.view ? (game.view as GuandanView) : null
  const doudizhuInfo = room?.gameId === "doudizhu" && game?.view ? (game.view as DoudizhuView) : null
  const holdemInfo = room?.gameId === "texas_holdem" && game?.view ? (game.view as HoldemView) : null
  const mahjongInfo = room?.gameId === "mahjong" && game?.view ? (game.view as MahjongView) : null

  const canMove = !!room && !!game && room.myRole === "player" && iAmActive && !room.paused && !finished
  // 接管仅限观战且未占座者：已占座玩家（含房主）点接管会被后端 403。
  const canTakeover = !!room && room.myRole === "spectator" && !room.seats.some((s) => s.userId === myUserId)
  // 正在行棋的 Bot 席位（用于“思考中…”提示）。
  const thinkingSeats = useMemo(
    () => (room && game && isPlaying && !room.paused && !finished ? game.activePlayers.filter((id) => room.seats.find((s) => s.seatId === id)?.type === "bot") : []),
    [room, game, isPlaying, finished],
  )

  // ---- 音效引擎：以 ref 去重，首帧快照与重连绝不误触发 ----
  const soundRef = useRef<{ matchKey: string; version: number; finished: boolean; myActive: boolean; status: string; boardPieces: number; community: number } | null>(null)
  useEffect(() => {
    if (!room || !game) return
    const matchKey = `${room.id}:${room.matchId ?? ""}`
    const version = game.version
    const myActive = !!game.activePlayers.includes(mySeatId) && room.myRole === "player"
    const pieceCount = (() => {
      if (room.gameId === "chess") {
        const v = game.view as ChessView
        return (v.fen?.split(" ")[0] ?? "").replace(/[^a-zA-Z]/g, "").length
      }
      if (room.gameId === "xiangqi") {
        const v = game.view as XiangqiView
        let n = 0
        for (const row of v.board ?? []) for (const cell of row) if (cell && cell !== ".") n += 1
        return n
      }
      return 0
    })()
    const communityCount = room.gameId === "texas_holdem" ? ((game.view as HoldemView).community?.length ?? 0) : 0
    const rawEvent = game.event && typeof game.event === "object" ? (game.event as { type?: unknown; action?: unknown; pattern?: { bombTier?: unknown }; cards?: unknown[] }) : null
    const eventType = typeof rawEvent?.type === "string" ? rawEvent.type : ""
    // 德州事件为 { type: "action", action: "fold" | "check" | ... }。
    const holdemAction = typeof rawEvent?.action === "string" ? rawEvent.action : ""
    const prev = soundRef.current

    if (!prev || prev.matchKey !== matchKey) {
      // 首帧 / 换对局 / 重连：只记录基线，不发声。
      soundRef.current = { matchKey, version, finished: game.result.finished, myActive, status: room.status, boardPieces: pieceCount, community: communityCount }
      return
    }

    // 开局：从非 playing 进入 playing（新局 version 1），或 rematch 后重新开局。
    if (room.status === "playing" && prev.status !== "playing" && !game.result.finished) {
      playSound("game_start")
    } else if (version > prev.version && version === 1 && !game.result.finished) {
      playSound("game_start")
    } else if (!prev.finished && game.result.finished) {
      const winners = game.result.winners
      if (winners.length === 0) playSound("game_draw")
      else if (mySeatId && winners.includes(mySeatId)) playSound("game_win")
      else playSound("game_lose")
    } else if (version > prev.version) {
      // 走子 / 出牌音效
      if (room.gameId === "chess") {
        const v = game.view as ChessView
        if (v.inCheck) playSound("chess_check")
        else if (pieceCount < prev.boardPieces) playSound("chess_capture")
        else playSound("chess_move")
      } else if (room.gameId === "jungle" || room.gameId === "reversi") {
        const last = (game.view as DuelView).last
        playSound(last?.captured || last?.flips?.length ? "chess_capture" : "chess_move")
      } else if (room.gameId === "gomoku") {
        playSound("xiangqi_move")
      } else if (room.gameId === "xiangqi") {
        const v = game.view as XiangqiView
        if (v.inCheck) playSound("xiangqi_check")
        else if (pieceCount < prev.boardPieces) playSound("xiangqi_capture")
        else playSound("xiangqi_move")
      } else if (room.gameId === "guandan") {
        const gev = game.event as GuandanEvent | null
        if (gev && typeof gev === "object" && typeof gev.type === "string") {
          if (gev.type === "play") {
            if ((gev.pattern?.bombTier ?? 0) > 0) playSound("card_bomb")
            else playSound("card_play", { count: gev.cards?.length ?? 1 })
          } else if (gev.type === "pass") {
            playSound("card_pass")
          } else if (gev.type === "tribute" || gev.type === "return_tribute") {
            playSound("card_play", { count: 1 })
          }
        }
      } else if (room.gameId === "doudizhu") {
        if (eventType === "play") {
          if (Number(rawEvent?.pattern?.bombTier ?? 0) > 0) playSound("card_bomb")
          else playSound("card_play", { count: rawEvent?.cards?.length ?? 1 })
        } else if (eventType === "pass") {
          playSound("card_pass")
        } else if (eventType === "bid") {
          playSound("card_select")
        }
      } else if (room.gameId === "texas_holdem") {
        if (holdemAction === "all_in") playSound("chip_allin")
        else if (holdemAction === "call" || holdemAction === "raise") playSound("chip_bet")
        else if (holdemAction === "fold") playSound("card_pass")
        else if (holdemAction === "check") playSound("card_select")
        if (communityCount > prev.community) playSound("card_flip")
      } else if (room.gameId === "mahjong") {
        if (eventType === "discard") playSound("tile_discard")
        else if (eventType === "riichi") playSound("tile_riichi")
        else if (eventType === "tsumo" || eventType === "ron") playSound("tile_hu")
        else if (eventType === "pon" || eventType === "chi" || eventType === "minggang" || eventType === "angang" || eventType === "kagang" || eventType === "kagang_pending") playSound("tile_meld")
        else if (eventType === "swap_complete" || eventType === "void_complete") playSound("card_pass")
        else if (eventType === "kyushu" || eventType === "four_kans") playSound("game_draw")
        else if (eventType === "next_hand") playSound("card_flip")
      }
    } else if (!prev.myActive && myActive && !game.result.finished && room.status === "playing") {
      // 轮到我：轻提示（与走子音效不在同一帧）
      playSound("turn_notify")
    }

    soundRef.current = { matchKey, version, finished: game.result.finished, myActive, status: room.status, boardPieces: pieceCount, community: communityCount }
  }, [room, game, mySeatId])
  const opponentThinking = !!twoSeat && !!room && thinkingSeats.some((id) => id !== mySeatId)
  // 观战：是否允许“全部明牌”（所有已占座席位都是 Bot）。
  const allSeatsAreBots = !!room && room.seats.filter((s) => s.type === "bot" || !!s.userId).every((s) => s.type === "bot")
  const hasSpectatorSwitcher = !!room && (room.gameId === "guandan" || room.gameId === "doudizhu" || room.gameId === "mahjong" || (room.gameId === "texas_holdem" && allSeatsAreBots))
  const showSpectatorSwitcher = hasSpectatorSwitcher && room?.myRole === "spectator" && isPlaying
  const spectatorOptions = room ? (SPECTATOR_VIEW_OPTIONS[room.gameId] ?? []) : []
  const activeSpectatorView: SpectatorViewMode = room?.spectatorView ?? (room ? (DEFAULT_SPECTATOR_VIEW[room.gameId] ?? "hidden") : "hidden")

  // ---- 隐身引擎提示：只在战辅开启、轮到我且未终局时，每个版本请求一次 ----
  const lastRequestedHintVersion = useRef<number | null>(null)
  useEffect(() => {
    if (!assistEnabled || !canMove || !game || finished) {
      lastRequestedHintVersion.current = null
      return
    }
    if (lastRequestedHintVersion.current === game.version) return
    lastRequestedHintVersion.current = game.version
    requestHint()
  }, [assistEnabled, canMove, game, finished, requestHint])
  const engineHint = assistEnabled && game && hint && hint.version === game.version ? hint : null
  const showHintLoading = assistEnabled && canMove && !finished && hintLoading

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
        seatNames={Object.fromEntries(room.seats.map((s) => [s.seatId, s.type === "bot" ? poeticBotName(roomId, s.index) : s.nickname]))}
        seatsMeta={room.seats.map((s) => ({
          seatId: s.seatId,
          nickname: s.type === "bot" ? poeticBotName(roomId, s.index) : s.nickname,
          type: s.type,
          online: s.online,
          botLevel: s.botLevel,
        }))}
        spectatorView={room.spectatorView}
        thinkingSeats={thinkingSeats}
        engineHint={engineHint}
        hintLoading={showHintLoading}
        onSubmit={(payload) => void submitAction(payload)}
      />
    )
  }, [room, game, mySeatId, canMove, thinkingSeats, submitAction, engineHint, showHintLoading])

  const gameClock = game?.clock ?? null
  const turnLabel = twoSeat ? twoSeat.sideLabel(twoSeat.turnSeat) : ""
  // 双人棋类 moves 均为半步数（红/白先行），换算为回合号。
  const moveNumber = twoSeat ? Math.floor(twoSeat.moves / 2) + 1 : 0
  const guandanStatus = guandanInfo ? `第 ${guandanInfo.round} 副 · 打 ${rankLabel(guandanInfo.levelRank)} · ${PHASE_LABELS[guandanInfo.phase] ?? guandanInfo.phase}` : ""
  const doudizhuStatus = doudizhuInfo
    ? `${DOUDIZHU_PHASE_LABELS[doudizhuInfo.phase] ?? doudizhuInfo.phase} · 底分 ${doudizhuInfo.baseScore} · 倍数 ×${doudizhuInfo.multiplier}`
    : ""
  const holdemStatus = holdemInfo
    ? `第 ${holdemInfo.handNumber} 手 · 盲注 ${formatChips(holdemInfo.smallBlind)}/${formatChips(holdemInfo.bigBlind)} · 底池 ${formatChips(holdemInfo.pot)}`
    : ""
  const mahjongStatus = mahjongInfo
    ? `${WIND_LABELS[Math.max(0, Math.min(3, mahjongInfo.roundWind))] ?? "东"}风 ${mahjongInfo.handNumber} 手 · 余牌 ${mahjongInfo.wallRemaining} · ${MAHJONG_PHASE_LABELS[mahjongInfo.phase] ?? mahjongInfo.phase}`
    : ""
  const cardStatus = doudizhuStatus || holdemStatus

  const replayPath = `/replay/${room?.matchId || room?.id || roomId}`
  const showRematch = isOver && !!room
  // 开局门槛：占座数达到 minPlayers（缺省 = 全部席位）即可，不再要求坐满。
  const minNeed = room?.minPlayers ?? room?.seats.length ?? 0
  const maxSeats = room?.maxPlayers ?? room?.seats.length ?? 0
  const occupiedCount = room ? room.seats.filter((s) => s.type === "bot" || !!s.userId).length : 0
  const belowMin = occupiedCount < minNeed
  const variableSeats = !!room && minNeed < maxSeats

  return (
    <div className="mx-auto max-w-[1440px] px-4 py-6 sm:px-6 lg:px-8">
      <header
        data-surface="room-header"
        className="mb-5 flex flex-wrap items-center gap-3 rounded-2xl border border-amber-900/15 bg-gradient-to-r from-[#fffdf7] via-white to-[#fdf6e8] px-4 py-3 shadow-[0_2px_10px_rgba(120,72,24,0.08)] ring-1 ring-white/70"
      >
        <Button size="sm" variant="ghost" onClick={() => navigate("/")}>
          ← 返回大厅
        </Button>
        <h1 className="flex flex-wrap items-baseline gap-x-2 gap-y-0.5 text-lg font-semibold text-gray-900" data-testid="room-title">
          <span className="bg-gradient-to-r from-amber-900 to-stone-700 bg-clip-text text-transparent">{poeticRoomName(roomId)}</span>
          <span className="text-[11px] font-normal tracking-widest text-amber-800/60">{poeticRoomSubtitle(roomId)}</span>
          <span className="font-mono text-[11px] font-normal text-gray-400" title="房间号">{roomId}</span>
        </h1>
        {room && (
          <span className="rounded-full bg-gradient-to-r from-amber-100 to-amber-200/70 px-2.5 py-0.5 text-xs font-medium text-amber-900 ring-1 ring-amber-300/60">{GAME_LABELS[room.gameId] ?? room.gameId}</span>
        )}
        <span
          className={`inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-xs ring-1 ${
            status === "open"
              ? "bg-emerald-50 text-emerald-800 ring-emerald-300/70"
              : status === "closed" || status === "idle"
                ? "bg-gray-100 text-gray-600 ring-gray-200"
                : "bg-amber-50 text-amber-800 ring-amber-300/70"
          }`}
        >
          <span
            className={`h-2 w-2 rounded-full ${
              status === "open" ? "bg-emerald-500 shadow-[0_0_6px_rgba(16,185,129,0.8)]" : status === "reconnecting" || status === "connecting" ? "animate-pulse bg-amber-500" : "bg-gray-400"
            }`}
          />
          {WS_LABELS[status] ?? status}
        </span>
        <div className="ml-auto flex flex-wrap items-center gap-2">
          <span className={`rounded-full px-2.5 py-0.5 text-xs font-semibold ${isPlaying ? "bg-amber-100 text-amber-900 ring-1 ring-amber-300" : isOver ? "bg-slate-100 text-slate-700" : "bg-blue-50 text-blue-800"}`}>
            {room ? STATUS_LABELS[room.status] : ""}
          </span>
          {room && (
            <Button size="sm" variant="secondary" onClick={() => setLearnOpen(true)}>
              📖 规则教程
            </Button>
          )}
          <Button size="sm" variant="secondary" onClick={() => void copyLink()}>
            🔗 复制分享链接
          </Button>
          <PrefsToolbar gameId={room?.gameId ?? summaryGameId} />
        </div>
        <div className="basis-full">{room && <RoomDates room={room} />}</div>
      </header>

      {lastError && (
        <div className="mb-3 flex items-start justify-between gap-3 rounded-md bg-red-50 px-3 py-2 text-sm text-red-700">
          <div>
            {lastError.message}
            <span className="ml-2 text-xs text-red-500">{lastError.code}</span>
          </div>
          <button type="button" onClick={clearError} className="text-xs text-red-500 hover:text-red-700" aria-label="关闭错误提示">
            关闭
          </button>
        </div>
      )}

      {closedByHost && (
        <div className="mb-3 flex flex-wrap items-center justify-between gap-3 rounded-lg border border-amber-300 bg-amber-50 px-4 py-3 text-sm text-amber-900">
          <span>该房间已由房主关闭。</span>
          <Button size="sm" onClick={() => navigate("/")}>
            返回大厅
          </Button>
        </div>
      )}

      {!closedByHost && !room && status !== "open" && (
        <div className="mb-3 rounded-md bg-yellow-50 px-3 py-2 text-sm text-yellow-800">
          正在连接房间…若长时间未连接，请确认服务端已启动。
        </div>
      )}

      <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_340px]">
        <div className="min-w-0">
          {showRematch && game && room && (
            <div
              className={`relative mb-4 overflow-hidden rounded-2xl px-5 py-4 text-white shadow-xl ring-1 ${
                mySeatId && game.result.winners.includes(mySeatId)
                  ? "bg-gradient-to-br from-amber-500 via-yellow-600 to-amber-800 ring-amber-300/60"
                  : game.result.winners.length === 0
                    ? "bg-gradient-to-br from-slate-600 via-slate-700 to-slate-900 ring-slate-400/40"
                    : "bg-gradient-to-br from-slate-700 via-slate-800 to-slate-950 ring-slate-500/40"
              }`}
            >
              <div className="pointer-events-none absolute -right-6 -top-6 text-7xl opacity-20 select-none" aria-hidden>
                {mySeatId && game.result.winners.includes(mySeatId) ? "🏆" : game.result.winners.length === 0 ? "🤝" : "🏅"}
              </div>
              <div className="match-result relative flex flex-wrap items-center justify-between gap-3">
                <div>
                  <div className="flex items-center gap-2 text-xl font-bold tracking-wide drop-shadow">
                    {mySeatId && game.result.winners.includes(mySeatId) && <span aria-hidden>🏆</span>}
                    {resultTitle(game.result, room, roomId)}
                  </div>
                  <div className="text-sm text-white/85">{gameOverReason(game.result.reason, room.gameId)}</div>
                </div>
                <div className="flex flex-wrap gap-2">
                  <Button size="sm" variant="secondary" onClick={() => navigate(replayPath)}>
                    查看回放
                  </Button>
                  {isHost && (
                    <>
                      <Button size="sm" onClick={() => rematch(true)} disabled={belowMin}>
                        再来一局
                      </Button>
                      <Button size="sm" variant="secondary" onClick={() => rematch(false)}>
                        重新选座
                      </Button>
                    </>
                  )}
                </div>
              </div>
              {!isHost && <div className="mt-2 text-xs text-gray-400">等待房主开启下一局</div>}
              {isHost && belowMin && <div className="mt-2 text-xs text-gray-400">占座不足 {minNeed} 人时无法直接再来一局，可先“重新选座”补齐。</div>}
            </div>
          )}
          {room?.paused && (
            <div className="mb-4 rounded-lg bg-yellow-100 px-4 py-2 text-sm text-yellow-900">对局已暂停</div>
          )}
          {showSpectatorSwitcher && (
            <div className="mb-3 flex flex-wrap items-center gap-2">
              <div className="flex flex-wrap rounded-lg border border-gray-200 bg-white p-1 text-xs shadow-sm">
                {spectatorOptions.filter((o) => o.mode !== "all" || allSeatsAreBots).map((o) => (
                  <button
                    key={o.mode}
                    type="button"
                    onClick={() => setSpectatorView(o.mode)}
                    aria-pressed={activeSpectatorView === o.mode}
                    className={`rounded-md px-3 py-1.5 transition-colors ${
                      activeSpectatorView === o.mode ? "bg-emerald-700 text-white shadow" : "text-gray-700 hover:bg-gray-100"
                    }`}
                  >
                    {o.label}
                  </button>
                ))}
              </div>
            </div>
          )}
          {board}
          <div className="mt-3 flex flex-wrap items-center justify-between gap-2 text-sm text-gray-600">
            <div className="flex items-center gap-3">
              {twoSeat && (
                <>
                  {mySeatId && twoSeat.seats.includes(mySeatId) ? (
                    <>
                      <Clock clock={gameClock} seatId={mySeatId} label="我" />
                      <Clock clock={gameClock} seatId={twoSeat.seats.find((s) => s !== mySeatId)!} label="对手" />
                    </>
                  ) : (
                    <>
                      <Clock clock={gameClock} seatId={twoSeat.seats[0]!} label={`${twoSeat.sideLabel(twoSeat.seats[0]!)}（先手）`} />
                      <Clock clock={gameClock} seatId={twoSeat.seats[1]!} label={`${twoSeat.sideLabel(twoSeat.seats[1]!)}（后手）`} />
                    </>
                  )}
                </>
              )}
            </div>
            {!finished && twoSeat && moveNumber > 0 && (
              <span className="text-xs text-gray-500">
                第 {moveNumber} 回合 · {turnLabel}行棋
                {opponentThinking && <span className="ml-2 inline-flex items-center gap-1 rounded-full bg-amber-100 px-2 py-0.5 font-medium text-amber-800">对方思考中…</span>}
              </span>
            )}
            {!finished && guandanStatus && <span className="text-xs text-gray-500">{guandanStatus}</span>}
            {!finished && cardStatus && <span className="text-xs text-gray-500">{cardStatus}</span>}
            {!finished && mahjongStatus && <span className="text-xs text-gray-500">{mahjongStatus}</span>}
          </div>
        </div>

        <aside className="space-y-4">
          <section
            data-surface="panel"
            className="rounded-xl border border-amber-900/10 bg-gradient-to-b from-white to-[#fdfaf3] p-4 shadow-[0_2px_12px_rgba(120,72,24,0.06)] ring-1 ring-white/60"
          >
            <h2 className="mb-3 text-sm font-semibold text-gray-900">席位</h2>
            {room ? (
              <ul className="space-y-2">
                {room.seats.map((seat) => (
                  <SeatRow
                    key={seat.seatId}
                    seat={seat}
                    roomId={roomId}
                    gameId={room.gameId}
                    roomStatus={room.status}
                    thinking={thinkingSeats.includes(seat.seatId)}
                    canControl={canControl}
                    canTakeover={canTakeover}
                    myUserId={myUserId}
                    mySeatId={mySeatId}
                    onSetSeat={setSeat}
                    onClaim={claimSeat}
                    onTakeover={takeover}
                  />
                ))}
              </ul>
            ) : (
              <p className="text-sm text-gray-500">加载中…</p>
            )}
            {room && room.spectatorCount > 0 && <p className="mt-3 text-xs text-gray-500">观战 {room.spectatorCount} 人</p>}
          </section>

          <section
            data-surface="panel"
            className="rounded-xl border border-amber-900/10 bg-gradient-to-b from-white to-[#fdfaf3] p-4 shadow-[0_2px_12px_rgba(120,72,24,0.06)] ring-1 ring-white/60"
          >
            <h2 className="mb-3 text-sm font-semibold text-gray-900">操作</h2>
            {room && room.status === "waiting" && (
              <>
                <div className="flex flex-wrap gap-2">
                  {room.myRole === "player" && mySeat?.type !== "bot" && (
                    <Button variant={mySeat?.ready ? "secondary" : "primary"} onClick={() => setReady(!mySeat?.ready)} disabled={!mySeat}>
                      {mySeat?.ready ? "取消准备" : "准备"}
                    </Button>
                  )}
                  {isHost && (
                    <Button onClick={start} disabled={!canStart(room, myUserId)}>
                      开始对局
                    </Button>
                  )}
                </div>
                {!isHost && room.myRole === "player" && <p className="mt-2 text-xs text-gray-500">准备后等待房主开始对局</p>}
                {!isHost && room.myRole === "spectator" && <p className="mt-2 text-xs text-gray-500">点击席位上的“入座”即可加入；或等待房主开始</p>}
                {variableSeats && (
                  <p className="mt-2 text-xs text-gray-500" data-seat-hint="variable">
                    已就座 {occupiedCount}/{maxSeats} 人（满 {minNeed} 人即可开局）
                  </p>
                )}
                {isHost && mySeat && !mySeat.ready && !canStart(room, myUserId) && <p className="mt-2 text-xs text-gray-500">其他玩家准备后即可开始</p>}
                {isHost && belowMin && !variableSeats && <p className="mt-2 text-xs text-gray-500">还需 {minNeed - occupiedCount} 人入座才能开始</p>}
                {isHost && canStart(room, myUserId) && <p className="mt-2 text-xs text-gray-500">所有已入座玩家均已准备，可直接开始</p>}
              </>
            )}
            {room && isPlaying && (
              <>
                <div className="flex flex-wrap gap-2">
                  {isHost && (
                    <>
                      <Button variant="secondary" onClick={pause} disabled={room.paused}>
                        暂停
                      </Button>
                      <Button variant="secondary" onClick={resume} disabled={!room.paused}>
                        继续
                      </Button>
                      <Button variant="secondary" onClick={() => handleMidGameRematch(true)} disabled={belowMin}>
                        {confirmAction === "restart" ? "确认重开？" : "重开一局"}
                      </Button>
                      <Button variant="secondary" onClick={() => handleMidGameRematch(false)}>
                        {confirmAction === "reseat" ? "确认重新选座？" : "重新选座"}
                      </Button>
                    </>
                  )}
                  {room.myRole === "player" && !finished && (
                    <Button variant="danger" onClick={resign}>
                      投降
                    </Button>
                  )}
                </div>
                {!isHost && room.myRole === "spectator" && <p className="mt-2 text-xs text-gray-500">你正在观战</p>}
              </>
            )}
            {room && isOver && (
              <div className="flex flex-wrap gap-2">
                <Button variant="secondary" onClick={() => navigate(replayPath)}>
                  查看回放
                </Button>
                {isHost && (
                  <>
                    <Button onClick={() => rematch(true)} disabled={belowMin}>
                      再来一局
                    </Button>
                    <Button variant="secondary" onClick={() => rematch(false)}>
                      重新选座
                    </Button>
                  </>
                )}
              </div>
            )}
            {room && isHost && !closedByHost && (
              <div className="mt-3 border-t border-gray-200/80 pt-3">
                <Button size="sm" variant="danger" disabled={closing} onClick={() => void handleCloseRoom()}>
                  {closing ? "关闭中…" : confirmAction === "close" ? "确认关闭房间？" : "关闭房间"}
                </Button>
              </div>
            )}
          </section>
        </aside>
      </div>

      {learnOpen && room && (
        <div className="fixed inset-0 z-50 flex justify-end" role="dialog" aria-modal="true" aria-label="规则教程">
          <div className="absolute inset-0 bg-black/40" onClick={() => setLearnOpen(false)} />
          <div className="animate-modal-in relative flex h-full w-full max-w-[560px] flex-col overflow-hidden bg-white shadow-2xl">
            <div className="flex items-center justify-between border-b border-gray-200 px-5 py-3">
              <h2 className="text-base font-semibold text-gray-900">{GAME_LABELS[room.gameId] ?? room.gameId} · 规则教程</h2>
              <Button size="sm" variant="ghost" onClick={() => setLearnOpen(false)}>
                关闭
              </Button>
            </div>
            <div className="flex-1 overflow-y-auto px-5 py-4">
              <LearnContent gameId={room.gameId} compact />
            </div>
          </div>
        </div>
      )}
    </div>
  )
}

/** 开局条件：占座数达到 minPlayers，且除我之外已入座的人类都已准备。 */
function canStart(room: { seats: Seat[]; minPlayers?: number }, myUserId: string): boolean {
  const occupied = room.seats.filter((s) => s.type === "bot" || !!s.userId)
  if (occupied.length < (room.minPlayers ?? room.seats.length)) return false
  return occupied.every((s) => s.type === "bot" || s.userId === myUserId || s.ready)
}

function seatLabel(gameId: string, index: number): string {
  if (gameId === "chess") return index === 0 ? "白方" : "黑方"
  if (gameId === "jungle") return index === 0 ? "红方" : "蓝方"
  if (gameId === "gomoku" || gameId === "reversi") return index === 0 ? "黑方" : "白方"
  if (gameId === "xiangqi") return index === 0 ? "红方" : "黑方"
  if (gameId === "guandan") return index % 2 === 0 ? `红队 ${index + 1} 号` : `蓝队 ${index + 1} 号`
  if (gameId === "doudizhu") return `${index + 1} 号位`
  if (gameId === "texas_holdem") return `座位 ${index + 1}`
  if (gameId === "mahjong") return ["东家", "南家", "西家", "北家"][index] ?? `席位 ${index + 1}`
  return `席位 ${index + 1}`
}

function resultTitle(result: GameResult, room: { seats: Seat[]; mySeatId: string; gameId: string } | null, roomId: string): string {
  if (result.winners.length === 0) return room && NO_DRAW_GAMES.has(room.gameId) ? "对局结束" : "和棋"
  if (room && result.winners.includes(room.mySeatId)) return "你赢了"
  const names = result.winners.map((id) => {
    const seat = room?.seats.find((s) => s.seatId === id)
    if (!seat) return id
    if (seat.type === "bot") return `${poeticBotName(roomId, seat.index)}（${seatLabel(room!.gameId, seat.index)} Bot）`
    return seat.nickname || seatLabel(room!.gameId, seat.index)
  })
  return `${names.join("、")} 获胜`
}

interface SeatRowProps {
  seat: Seat
  roomId: string
  gameId: string
  roomStatus: RoomSummary["status"]
  thinking: boolean
  canControl: boolean
  /** 观战且未占座者可接管 Bot 席（已占座者后端会拒绝）。 */
  canTakeover: boolean
  myUserId: string
  mySeatId: string
  onSetSeat: (seatId: string, type: "human" | "bot", botLevel: number) => void
  onClaim: (seatId: string) => void
  onTakeover: (seatId: string) => void
}

function SeatRow({ seat, roomId, gameId, roomStatus, thinking, canControl, canTakeover, myUserId, mySeatId, onSetSeat, onClaim, onTakeover }: SeatRowProps) {
  const isMine = seat.type === "human" && seat.userId === myUserId
  const colorLabel = seatLabel(gameId, seat.index)
  const botTitle = seat.type === "bot" ? poeticBotName(roomId, seat.index) : ""
  const waiting = roomStatus === "waiting"
  const gameStarted = roomStatus === "playing"
  const isEmptyHuman = seat.type === "human" && !seat.userId
  const iHoldAnotherSeat = !!mySeatId && mySeatId !== seat.seatId
  return (
    <li
      data-surface={isMine ? "seat-mine" : undefined}
      className={`rounded-lg border p-3 shadow-sm transition-shadow hover:shadow-md ${isMine ? "border-amber-400 bg-gradient-to-b from-amber-50 to-amber-100/60 ring-1 ring-amber-300/60" : "border-gray-200 bg-white"}`}
    >
      <div className="flex items-start justify-between gap-2">
        <div className="min-w-0">
          <div className="truncate text-sm font-medium text-gray-900">
            {colorLabel}
            {seat.type === "bot" ? (
              <>
                <span className="ml-2 text-stone-700" data-testid={`bot-name-${seat.seatId}`}>{botTitle}</span>
                <span className="ml-1.5 rounded bg-stone-200/80 px-1.5 py-px text-[10px] font-normal text-stone-600">Bot·{botLevelLabel(seat.botLevel)}</span>
              </>
            ) : (
              <span className="ml-2 text-gray-600">{seat.nickname || seat.userId || "空位"}</span>
            )}
          </div>
          <div className="mt-0.5 flex flex-wrap gap-2 text-xs text-gray-500">
            {seat.type === "human" && !!seat.userId && <span>{seat.online ? "在线" : "离线"}</span>}
            {seat.ready && <span className="text-green-700">已准备</span>}
            {isMine && <span className="text-blue-700">我</span>}
            {thinking && (
              <span className="inline-flex animate-pulse rounded-full bg-amber-300 px-2 py-0.5 font-medium text-amber-950">思考中…</span>
            )}
          </div>
        </div>
        <div className="flex shrink-0 flex-col items-end gap-1.5">
          {waiting && isEmptyHuman && (
            <Button size="sm" onClick={() => onClaim(seat.seatId)}>
              {iHoldAnotherSeat ? "换到此位" : "入座"}
            </Button>
          )}
          {waiting && isMine && (
            <Button size="sm" variant="ghost" onClick={() => onClaim("")}>
              离座观战
            </Button>
          )}
        </div>
      </div>
      {canControl && waiting && (
        <div className="mt-2 flex flex-wrap items-center gap-2 text-xs">
          <select
            value={seat.type}
            onChange={(e) => onSetSeat(seat.seatId, e.target.value as "human" | "bot", seat.botLevel || 2)}
            className="rounded border border-gray-300 px-2 py-1"
            aria-label={`${seat.seatId} 类型`}
          >
            <option value="human">人类</option>
            <option value="bot">Bot</option>
          </select>
          {seat.type === "bot" && (
            <select
              value={seat.botLevel || 2}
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
      {canTakeover && gameStarted && seat.type === "bot" && (
        <div className="mt-2">
          <Button size="sm" variant="secondary" onClick={() => onTakeover(seat.seatId)}>
            接管
          </Button>
        </div>
      )}
    </li>
  )
}
