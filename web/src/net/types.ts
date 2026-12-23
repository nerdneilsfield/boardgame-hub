// 前后端共享契约（与 internal/protocol/messages.go 对齐）。

export type GameId = "chess" | "gomoku" | "reversi" | "jungle" | "xiangqi" | "guandan" | "doudizhu" | "texas_holdem" | "mahjong"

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
  startedAt?: number
}

export interface TimeControl {
  initialMs: number
  incrementMs: number
}

export interface CreateRoomRequest {
  gameId: GameId
  /** 游戏私有配置：掼蛋 GuandanConfig、斗地主 DoudizhuConfig、德州 HoldemConfig、麻将 MahjongConfig。 */
  config?: GuandanConfig | DoudizhuConfig | HoldemConfig | MahjongConfig
  timeControl?: TimeControl | null
}

export interface GuandanConfig {
  preset?: string
  roundsMode: "upgrade" | "single"
  startLevel?: number
  shuffleMode?: string
  tributeEnabled?: boolean
  returnMaxRank?: number
  wildcardEnabled?: boolean
  passAMode?: string
  mustPlayLevels?: number[]
  firstLeadMode?: string
}

export interface DoudizhuConfig {
  shuffleMode?: "standard" | "no_shuffle"
  firstBidMode?: "random" | "seat0"
}

export interface HoldemConfig {
  startingStack?: number
  smallBlind?: number
  bigBlind?: number
  blindEscalation?: boolean
}

/** 麻将规则预设，对齐 internal/engine/mahjong.RuleConfig。 */
export interface MahjongConfig {
  variant?: "riichi" | "sichuan" | "mcr"
  matchLength?: "single" | "east" | "south"
  redDora?: boolean
  kuitan?: boolean
  multiRon?: boolean
  startScore?: number
  swapThree?: boolean
  maxFan?: number
  selfDrawBonus?: "add_base" | "add_fan"
  flowersEnabled?: boolean
  minFan?: number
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

/** 掼蛋 team0/team1；斗地主 landlord/peasants；通用 hidden / all。 */
export type SpectatorViewMode = "team0" | "team1" | "landlord" | "peasants" | "hidden" | "all"

export interface RoomStatePayload {
  createdAt: number
  startedAt?: number
  id: string
  gameId: GameId
  status: RoomStatus
  hostId: string
  paused: boolean
  mySeatId: string
  myRole: Role
  seats: Seat[]
  spectatorCount: number
  /** 对局落库的 match ID，回放链接优先使用。 */
  matchId?: string
  /** 观战者当前的手牌可见模式；掼蛋缺省视为 team0，其余缺省视为 hidden。 */
  spectatorView?: SpectatorViewMode
  /** 开局所需最少占座数（德州 2 人即可开局）；缺省等于 seats.length。 */
  minPlayers?: number
  maxPlayers?: number
}

/** 引擎单行提示（与 internal/bot.HintLine 对齐）。 */
export interface EngineHintLine {
  /** 引擎建议的动作，形状与各游戏 game.action payload 一致。 */
  action: Record<string, unknown>
  uci?: string
  /** 对方最强的应手（UCI），用于画对策箭头。 */
  ponder?: string
  pv?: string[]
  scoreCp?: number
  mateIn?: number
  label?: string
  reason?: string
}

/** game.hint.payload；version 与对应 game.state.version 一致。 */
export interface EngineHintPayload {
  version: number
  engine: string
  depth?: number
  lines: EngineHintLine[]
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
  | { type: "room.close"; roomId: string }
  | { type: "room.pause"; roomId: string }
  | { type: "room.resume"; roomId: string }
  | { type: "seat.takeover"; roomId: string; payload: { seatId: string } }
  | { type: "seat.claim"; roomId: string; payload: { seatId: string } }
  | { type: "room.rematch"; roomId: string; payload: { autoStart: boolean } }
  | { type: "spectator.view"; roomId: string; payload: { mode: SpectatorViewMode } }
  | { type: "game.action"; roomId: string; actionId: string; expectedVersion: number; payload: Record<string, unknown> }
  | { type: "game.resign"; roomId: string }
  /** 仅行棋方可用；服务端把分析结果单播给请求者。 */
  | { type: "game.hint"; roomId: string; expectedVersion: number }

export type ServerFrame =
  | { type: "room.state"; roomId: string; payload: RoomStatePayload }
  | { type: "game.state"; roomId: string; payload: GameStatePayload }
  | { type: "action.ack"; roomId: string; actionId: string; currentVersion: number }
  | { type: "error"; roomId: string; actionId: string; currentVersion: number; code: string; message: string }
  /** 单播：只有请求 game.hint 的行棋玩家会收到。 */
  | { type: "game.hint"; roomId: string; payload: EngineHintPayload }

// ---- 历史对局 / 回放 ----

export type MatchStatus = "playing" | "finished" | "aborted"

export interface MatchPlayer {
  seatId: string
  index: number
  type: SeatType
  userId: string
  nickname: string
  botLevel: number
  online: boolean
  ready: boolean
}

export interface MatchSummary {
  id: string
  gameId: GameId
  status: MatchStatus
  /** 最后一步的 version，即步数。 */
  version: number
  createdAt: number
  finishedAt?: number
  /** 真实后端字段名为 players（不是 seats）。 */
  players?: MatchPlayer[]
  result?: GameResult | null
}

export interface ReplayFrame {
  version: number
  seatId?: string
  action?: unknown
  event?: unknown
  view: unknown
  result?: GameResult
}

export interface ReplayResponse {
  match: MatchSummary
  frames: ReplayFrame[]
}

// ---- 服务版本 ----

/** GET /api/version；字段由 Go 侧 -ldflags 注入，dev 构建下为占位值。 */
export interface VersionInfo {
  version: string
  commit: string
  builtAt: string
  goVersion: string
}
