import { create } from "zustand"
import type { ClientFrame, EngineHintPayload, GameStatePayload, RoomStatePayload, Role, ServerFrame, SpectatorViewMode } from "../net/types"
import { RoomWs, newActionId, type WsStatus } from "../net/ws"

interface RoomStore {
  roomId: string | null
  status: WsStatus
  closedByHost: boolean
  room: RoomStatePayload | null
  game: GameStatePayload | null
  lastError: { code: string; message: string } | null
  /** 最近一次 game.hint 单播；仅与 game.version 一致时才有意义。 */
  hint: EngineHintPayload | null
  hintLoading: boolean

  connect: (roomId: string, token: string, role: Role) => void
  disconnect: () => void
  closeRoom: () => void
  send: (frame: ClientFrame) => boolean

  setReady: (ready: boolean) => void
  setSeat: (seatId: string, type: "human" | "bot", botLevel: number) => void
  /** 入座 / 换座；seatId 传空串表示离座观战。 */
  claimSeat: (seatId: string) => void
  start: () => void
  pause: () => void
  resume: () => void
  takeover: (seatId: string) => void
  resign: () => void
  /** 房主在终局后：autoStart=false 回到等待选座，true 直接用当前席位开新局。 */
  rematch: (autoStart: boolean) => void
  setSpectatorView: (mode: SpectatorViewMode) => void
  submitAction: (payload: Record<string, unknown>) => boolean
  /** 向服务端请求当前局面 的引擎分析（仅行棋方会得到单播回复）。 */
  requestHint: () => void
  clearError: () => void
}

/** 这些错误码只表示后台分析没有结果，不属于玩家操作失败。 */
const SILENT_HINT_ERRORS = new Set(["not_your_turn", "hint_unavailable"])

const HINT_IDLE = { hint: null, hintLoading: false }

let ws: RoomWs | null = null

export const useRoom = create<RoomStore>((set, get) => {
  const handleFrame = (frame: ServerFrame) => {
    switch (frame.type) {
      case "room.state":
        // 回到等待状态（如 rematch(false)）时清掉旧对局，避免残留终局棋盘。
        set({
          room: frame.payload,
          lastError: null,
          game: frame.payload.status === "waiting" ? null : get().game,
          ...(frame.payload.status === "waiting" ? HINT_IDLE : null),
        })
        break
      case "game.state": {
        const prev = get().game
        // 只有真正推进到新版本才清掉旧提示；重连重发的同一版本快照保留提示。
        const advanced = !prev || frame.payload.version !== prev.version
        set({ game: frame.payload, lastError: null, ...(advanced ? HINT_IDLE : null) })
        break
      }
      case "game.hint": {
        const game = get().game
        // 迟到的旧版本分析直接丢弃。
        if (!game || frame.payload.version !== game.version) break
        set({ hint: frame.payload, hintLoading: false })
        break
      }
      case "action.ack":
        set({ lastError: null })
        break
      case "error": {
        const { hintLoading } = get()
        if (hintLoading && SILENT_HINT_ERRORS.has(frame.code)) {
          // 后台分析的竞态（轮到别人 / 没有结果）不打扰玩家。
          set({ hintLoading: false })
          break
        }
        set({ lastError: { code: frame.code, message: frame.message }, ...(hintLoading ? { hintLoading: false } : null) })
        break
      }
    }
  }

  return {
    roomId: null,
    status: "idle",
    closedByHost: false,
    room: null,
    game: null,
    lastError: null,
    hint: null,
    hintLoading: false,

    connect: (roomId, token, role) => {
      if (ws) ws.close()
      set({ roomId, room: null, game: null, lastError: null, closedByHost: false, ...HINT_IDLE })
      ws = new RoomWs({
        onFrame: handleFrame,
        onStatus: (status) => set({ status }),
        onClosed: (code) => {
          if (code === 4002) set({ closedByHost: true, ...HINT_IDLE })
        },
      })
      ws.connect({ roomId, token, role })
    },
    disconnect: () => {
      ws?.close()
      ws = null
      set({ roomId: null, status: "idle", room: null, game: null, lastError: null, closedByHost: false, ...HINT_IDLE })
    },
    closeRoom: () => void get().send({ type: "room.close", roomId: get().roomId ?? "" }),
    send: (frame) => (ws ? ws.send(frame) : false),

    setReady: (ready) => void get().send({ type: "room.ready", roomId: get().roomId ?? "", payload: { ready } }),
    setSeat: (seatId, type, botLevel) =>
      void get().send({ type: "room.seat_config", roomId: get().roomId ?? "", payload: { seatId, type, botLevel } }),
    claimSeat: (seatId) => void get().send({ type: "seat.claim", roomId: get().roomId ?? "", payload: { seatId } }),
    start: () => void get().send({ type: "room.start", roomId: get().roomId ?? "" }),
    pause: () => void get().send({ type: "room.pause", roomId: get().roomId ?? "" }),
    resume: () => void get().send({ type: "room.resume", roomId: get().roomId ?? "" }),
    takeover: (seatId) => void get().send({ type: "seat.takeover", roomId: get().roomId ?? "", payload: { seatId } }),
    rematch: (autoStart) => void get().send({ type: "room.rematch", roomId: get().roomId ?? "", payload: { autoStart } }),
    setSpectatorView: (mode) => void get().send({ type: "spectator.view", roomId: get().roomId ?? "", payload: { mode } }),
    resign: () => void get().send({ type: "game.resign", roomId: get().roomId ?? "" }),
    submitAction: (payload) => {
      const { roomId, game } = get()
      if (!roomId || !game) return false
      return get().send({
        type: "game.action",
        roomId,
        actionId: newActionId(),
        expectedVersion: game.version,
        payload,
      })
    },
    requestHint: () => {
      const { roomId, game, send } = get()
      if (!roomId || !game) return
      set({ hintLoading: true })
      send({ type: "game.hint", roomId, expectedVersion: game.version })
    },
    clearError: () => set({ lastError: null }),
  }
})
