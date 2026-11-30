import type {
  CreateRoomRequest,
  GameId,
  GuestIdentity,
  MatchSummary,
  MeResponse,
  ReplayResponse,
  RoomSummary,
  VersionInfo,
} from "./types"
import { randomPoeticNickname } from "../utils/poeticNames"

const GUEST_KEY = "boardgame-hub.guest"

export class ApiError extends Error {
  readonly status: number
  readonly code: string

  constructor(status: number, code: string, message: string) {
    super(message)
    this.name = "ApiError"
    this.status = status
    this.code = code
  }
}

export function loadGuest(): GuestIdentity | null {
  try {
    const raw = localStorage.getItem(GUEST_KEY)
    if (!raw) return null
    const parsed = JSON.parse(raw) as Partial<GuestIdentity>
    if (typeof parsed.userId !== "string" || typeof parsed.nickname !== "string" || typeof parsed.token !== "string") {
      return null
    }
    return { userId: parsed.userId, nickname: parsed.nickname, token: parsed.token }
  } catch {
    return null
  }
}

export function saveGuest(guest: GuestIdentity): void {
  localStorage.setItem(GUEST_KEY, JSON.stringify(guest))
}

export function clearGuest(): void {
  localStorage.removeItem(GUEST_KEY)
}

async function request<T>(method: string, path: string, body?: unknown, token?: string): Promise<T> {
  const headers: Record<string, string> = { Accept: "application/json" }
  if (body !== undefined) headers["Content-Type"] = "application/json"
  if (token) headers.Authorization = `Bearer ${token}`
  const res = await fetch(path, { method, headers, body: body === undefined ? undefined : JSON.stringify(body) })
  if (res.status === 204) return undefined as T
  const text = await res.text()
  let data: unknown = null
  if (text) {
    try {
      data = JSON.parse(text)
    } catch {
      data = null
    }
  }
  if (!res.ok) {
    const err = (data ?? {}) as { code?: string; message?: string }
    throw new ApiError(res.status, err.code ?? "", err.message ?? `HTTP ${res.status}`)
  }
  return data as T
}

async function createGuest(nickname: string): Promise<GuestIdentity> {
  const guest = await request<GuestIdentity>("POST", "/api/guest", { nickname })
  saveGuest(guest)
  return guest
}

/** 确保本地有一个仍被服务端认可的访客身份；401 时自动重建并保留原昵称。 */
export async function ensureGuest(): Promise<GuestIdentity> {
  const stored = loadGuest()
  if (stored) {
    try {
      await request<MeResponse>("GET", "/api/me", undefined, stored.token)
      return stored
    } catch (err) {
      if (!(err instanceof ApiError) || err.status !== 401) throw err
    }
  }
  return createGuest(stored?.nickname ?? randomNickname())
}

export async function updateNickname(nickname: string): Promise<GuestIdentity> {
  const stored = loadGuest()
  return createGuest(nickname.trim() || stored?.nickname || randomNickname())
}

export async function listRooms(): Promise<RoomSummary[]> {
  // 列表接口不强制鉴权，但带上 token 以兼容要求鉴权的部署。
  const data = await request<{ rooms: RoomSummary[] }>("GET", "/api/rooms", undefined, loadGuest()?.token)
  return data.rooms ?? []
}

export async function createRoom(req: CreateRoomRequest, token: string): Promise<RoomSummary> {
  return request<RoomSummary>("POST", "/api/rooms", req, token)
}

export async function getRoom(id: string): Promise<RoomSummary> {
  return request<RoomSummary>("GET", `/api/rooms/${encodeURIComponent(id)}`, undefined, loadGuest()?.token)
}

export async function deleteRoom(roomId: string, token: string): Promise<void> {
  await request<void>("DELETE", `/api/rooms/${encodeURIComponent(roomId)}`, undefined, token)
}

export async function listMatches(): Promise<MatchSummary[]> {
  const data = await request<{ matches: MatchSummary[] }>("GET", "/api/matches", undefined, loadGuest()?.token)
  return data.matches ?? []
}

/** 403 表示对局仍在进行，服务端不允许查看回放。 */
export async function getReplay(id: string): Promise<ReplayResponse> {
  return request<ReplayResponse>("GET", `/api/matches/${encodeURIComponent(id)}/replay`, undefined, loadGuest()?.token)
}

/** 服务版本信息；无需鉴权。 */
export async function getVersion(): Promise<VersionInfo> {
  return request<VersionInfo>("GET", "/api/version")
}

function randomNickname(): string {
  return randomPoeticNickname(loadGuest()?.nickname)
}

export type { CreateRoomRequest, GameId, GuestIdentity, MatchSummary, MeResponse, ReplayResponse, RoomSummary, VersionInfo }
