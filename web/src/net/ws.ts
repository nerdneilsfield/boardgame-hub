import type { ClientFrame, Role, ServerFrame } from "./types"

export type WsStatus = "idle" | "connecting" | "open" | "reconnecting" | "closed"

export interface WsHandlers {
  onFrame: (frame: ServerFrame) => void
  onStatus: (status: WsStatus) => void
  onClosed?: (code: number, reason: string) => void
}

export interface WsConnectOptions {
  roomId: string
  token: string
  role: Role
}

const MIN_BACKOFF_MS = 500
const MAX_BACKOFF_MS = 10_000
const MAX_BACKOFF_EXPONENT = Math.ceil(Math.log2(MAX_BACKOFF_MS / MIN_BACKOFF_MS))

/** 生成幂等 actionId；无 randomUUID 时退回 getRandomValues。 */
export function newActionId(): string {
  if (typeof crypto.randomUUID === "function") return crypto.randomUUID()
  const bytes = new Uint8Array(16)
  crypto.getRandomValues(bytes)
  const hex = Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("")
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`
}

/** 单房间 WebSocket 客户端：首帧 room.join 鉴权，断线后指数退避重连并自动重发 room.join。 */
export class RoomWs {
  private url: string
  private handlers: WsHandlers
  private ws: WebSocket | null = null
  private join: WsConnectOptions | null = null
  private attempts = 0
  private retryTimer: ReturnType<typeof setTimeout> | null = null
  private closedByUser = false

  constructor(handlers: WsHandlers, url?: string) {
    this.url = url ?? defaultWsUrl()
    this.handlers = handlers
  }

  connect(opts: WsConnectOptions): void {
    this.join = opts
    this.closedByUser = false
    this.open()
  }

  private open(): void {
    if (this.retryTimer !== null) {
      clearTimeout(this.retryTimer)
      this.retryTimer = null
    }
    if (!this.join) return
    this.handlers.onStatus(this.attempts > 0 ? "reconnecting" : "connecting")
    let ws: WebSocket
    try {
      ws = new WebSocket(this.url)
    } catch {
      this.scheduleRetry()
      return
    }
    this.ws = ws
    ws.onopen = () => {
      if (this.ws !== ws) return
      this.attempts = 0
      this.handlers.onStatus("open")
      // token 只走首帧，不进 URL。
      this.send({ type: "room.join", roomId: this.join!.roomId, token: this.join!.token, role: this.join!.role })
    }
    ws.onmessage = (ev: MessageEvent<string>) => {
      if (this.ws !== ws) return
      let frame: ServerFrame
      try {
        frame = JSON.parse(ev.data as string) as ServerFrame
      } catch {
        return
      }
      this.handlers.onFrame(frame)
    }
    ws.onclose = (ev: CloseEvent) => {
      if (this.ws !== ws) return
      this.teardown(ws)
      if (ev.code === 4002 || ev.code === 4001 || ev.code === 1008) {
        this.closedByUser = true
        this.handlers.onStatus("closed")
        this.handlers.onClosed?.(ev.code, ev.reason)
        return
      }
      this.scheduleRetry()
    }
  }

  private teardown(ws: WebSocket): void {
    ws.onopen = null
    ws.onmessage = null
    ws.onclose = null
    if (this.ws === ws) this.ws = null
  }

  private scheduleRetry(): void {
    if (this.closedByUser || this.retryTimer !== null) return
    this.handlers.onStatus("reconnecting")
    const delay = Math.min(MAX_BACKOFF_MS, MIN_BACKOFF_MS * 2 ** Math.min(this.attempts, MAX_BACKOFF_EXPONENT))
    this.attempts += 1
    this.retryTimer = setTimeout(() => {
      this.retryTimer = null
      this.open()
    }, delay)
  }

  send(frame: ClientFrame): boolean {
    if (!this.ws || this.ws.readyState !== WebSocket.OPEN) return false
    this.ws.send(JSON.stringify(frame))
    return true
  }

  close(): void {
    this.closedByUser = true
    if (this.retryTimer !== null) {
      clearTimeout(this.retryTimer)
      this.retryTimer = null
    }
    const ws = this.ws
    this.ws = null
    if (ws) {
      this.teardown(ws)
      ws.close()
    }
    this.handlers.onStatus("closed")
  }
}

function defaultWsUrl(): string {
  const proto = location.protocol === "https:" ? "wss" : "ws"
  return `${proto}://${location.host}/ws`
}
