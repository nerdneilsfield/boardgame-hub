import { create } from "zustand"
import type { ClientFrame, GameStatePayload, RoomStatePayload, Role, ServerFrame, SpectatorViewMode } from "../net/types"
import { RoomWs, newActionId, type WsStatus } from "../net/ws"

interface RoomStore {
  roomId: string | null
  status: WsStatus
  room: RoomStatePayload | null
  game: GameStatePayload | null
  lastError: { code: string; message: string } | null

  connect: (roomId: string, token: string, role: Role) => void
  disconnect: () => void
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
  clearError: () => void
}

let ws: RoomWs | null = null

export const useRoom = create<RoomStore>((set, get) => {
  const handleFrame = (frame: ServerFrame) => {
    switch (frame.type) {
      case "room.state":
        // 回到等待状态（如 rematch(false)）时清掉旧对局，避免残留终局棋盘。
        set({ room: frame.payload, lastError: null, game: frame.payload.status === "waiting" ? null : get().game })
        break
      case "game.state":
        set({ game: frame.payload, lastError: null })
        break
      case "action.ack":
        set({ lastError: null })
        break
      case "error":
        set({ lastError: { code: frame.code, message: frame.message } })
        break
    }
  }

  return {
    roomId: null,
    status: "idle",
    room: null,
    game: null,
    lastError: null,

    connect: (roomId, token, role) => {
      if (ws) ws.close()
      set({ roomId, room: null, game: null, lastError: null })
      ws = new RoomWs({ onFrame: handleFrame, onStatus: (status) => set({ status }) })
      ws.connect({ roomId, token, role })
    },
    disconnect: () => {
      ws?.close()
      ws = null
      set({ roomId: null, status: "idle", room: null, game: null, lastError: null })
    },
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
    clearError: () => set({ lastError: null }),
  }
})
