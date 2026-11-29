import { create } from "zustand"
import type { ClientFrame, GameStatePayload, RoomStatePayload, Role, ServerFrame } from "../net/types"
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
  start: () => void
  pause: () => void
  resume: () => void
  takeover: (seatId: string) => void
  resign: () => void
  submitAction: (payload: Record<string, unknown>) => boolean
}

let ws: RoomWs | null = null

export const useRoom = create<RoomStore>((set, get) => {
  const handleFrame = (frame: ServerFrame) => {
    switch (frame.type) {
      case "room.state":
        set({ room: frame.payload })
        break
      case "game.state":
        set({ game: frame.payload })
        break
      case "action.ack":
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
    start: () => void get().send({ type: "room.start", roomId: get().roomId ?? "" }),
    pause: () => void get().send({ type: "room.pause", roomId: get().roomId ?? "" }),
    resume: () => void get().send({ type: "room.resume", roomId: get().roomId ?? "" }),
    setSeat: (seatId, type, botLevel) =>
      void get().send({ type: "room.seat_config", roomId: get().roomId ?? "", payload: { seatId, type, botLevel } }),
    takeover: (seatId) => void get().send({ type: "seat.takeover", roomId: get().roomId ?? "", payload: { seatId } }),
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
  }
})
