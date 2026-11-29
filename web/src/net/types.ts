// 前后端共享契约（与 internal/protocol/messages.go 对齐）。

export type GameId = "chess" | "xiangqi" | "guandan"

export type RoomStatus = "waiting" | "playing" | "finished" | "aborted"

export interface RoomSummary {
  id: string
  gameId: GameId
  status: RoomStatus
  hostId: string
  seatCount: number
  humanCount: number
  botCount: number
  spectatorCount: number
  /** Unix 毫秒时间戳（后端 int64）。 */
  createdAt: number
}

export interface TimeControl {
  initialMs: number
  incrementMs: number
}

export interface CreateRoomRequest {
  gameId: GameId
  config?: object
  timeControl?: TimeControl | null
}

export interface GuestIdentity {
  userId: string
  nickname: string
  token: string
}

export interface MeResponse {
  userId: string
  nickname: string
}

export type Role = "player" | "spectator"

export type SeatType = "human" | "bot"

export interface Seat {
  seatId: string
  index: number
  type: SeatType
  userId: string
  nickname: string
  botLevel: number
  online: boolean
  ready: boolean
}

export interface RoomStatePayload {
  id: string
  gameId: GameId
  status: RoomStatus
  hostId: string
  paused: boolean
  mySeatId: string
  myRole: Role
  seats: Seat[]
  spectatorCount: number
}

/** game.state.payload.clock，对齐 internal/clock.Snapshot；remainingMs 按席位 ID 索引。 */
export interface GameClock {
  enabled: boolean
  paused: boolean
  activePlayers: string[]
  remainingMs: Record<string, number>
  serverNowMs: number
}

/** 始终存在；以 finished 判断终局，winners 为空数组表示和棋。 */
export interface GameResult {
  finished: boolean
  winners: string[]
  reason: string
  meta?: unknown
}

export interface GameStatePayload<V = unknown> {
  version: number
  lastActionId: string
  activePlayers: string[]
  view: V
  /** 后端在非象棋游戏或无合法动作时可能下发 null 或对象，消费方用 Array.isArray 收窄。 */
  legalActions: unknown
  event: unknown
  clock: GameClock | null
  result: GameResult
}

// ---- WebSocket 帧 ----

export type ClientFrame =
  | { type: "room.join"; roomId: string; token: string; role: Role }
  | { type: "room.ready"; roomId: string; payload: { ready: boolean } }
  | { type: "room.seat_config"; roomId: string; payload: { seatId: string; type: SeatType; botLevel: number } }
  | { type: "room.start"; roomId: string }
  | { type: "room.pause"; roomId: string }
  | { type: "room.resume"; roomId: string }
  | { type: "seat.takeover"; roomId: string; payload: { seatId: string } }
  | { type: "game.action"; roomId: string; actionId: string; expectedVersion: number; payload: Record<string, unknown> }
  | { type: "game.resign"; roomId: string }

export type ServerFrame =
  | { type: "room.state"; roomId: string; payload: RoomStatePayload }
  | { type: "game.state"; roomId: string; payload: GameStatePayload }
  | { type: "action.ack"; roomId: string; actionId: string; currentVersion: number }
  | { type: "error"; roomId: string; actionId: string; currentVersion: number; code: string; message: string }
