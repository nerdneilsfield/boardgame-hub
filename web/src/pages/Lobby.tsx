import { useEffect, useState } from "react"
import { createRoom, ensureGuest, listMatches, listRooms } from "../net/api"
import { ApiError } from "../net/api"
import type { GameId, GuandanConfig, MatchSummary, RoomSummary, TimeControl } from "../net/types"
import { useSession } from "../store/session"
import { Button } from "../components/Button"

export const GAME_LABELS: Record<GameId, string> = {
  chess: "国际象棋",
  xiangqi: "中国象棋",
  guandan: "掼蛋",
}

const MATCH_STATUS_LABELS: Record<MatchSummary["status"], string> = {
  playing: "进行中",
  finished: "已结束",
  aborted: "已中止",
}

/** 终局原因中文；stalemate 在象棋为"困毙"，国象为"逼和"，由 gameOverReason 处理。 */
const REASON_LABELS: Record<string, string> = {
  checkmate: "将死",
  resign: "投降",
  timeout: "超时",
  stalemate: "逼和",
  threefold_repetition: "三次重复和棋",
  fivefold_repetition: "五次重复和棋",
  sixty_move_rule: "六十回合和棋",
  seventy_five_move_rule: "七十五回合和棋",
  insufficient_material: "子力不足和棋",
  guandan_win: "掼蛋完赛",
  aborted: "中止",
}

export function gameOverReason(reason: string | undefined, gameId?: string): string {
  if (!reason) return ""
  if (reason === "stalemate" && gameId === "xiangqi") return "困毙"
  return REASON_LABELS[reason] ?? reason
}

const STATUS_LABELS: Record<RoomSummary["status"], string> = {
  waiting: "等待中",
  playing: "对局中",
  finished: "已结束",
  aborted: "已中止",
}

const PRESETS: { label: string; value: TimeControl | null }[] = [
  { label: "不限时", value: null },
  { label: "3+2", value: { initialMs: 180_000, incrementMs: 2_000 } },
  { label: "10+5", value: { initialMs: 600_000, incrementMs: 5_000 } },
  { label: "30+0", value: { initialMs: 1_800_000, incrementMs: 0 } },
]

function sameTimeControl(a: TimeControl | null, b: TimeControl | null): boolean {
  if (a === null || b === null) return a === b
  return a.initialMs === b.initialMs && a.incrementMs === b.incrementMs
}

function formatTime(createdAt: number | undefined): string {
  if (!createdAt) return ""
  const d = new Date(createdAt)
  return Number.isNaN(d.getTime()) ? "" : d.toLocaleTimeString("zh-CN", { hour: "2-digit", minute: "2-digit" })
}

export function navigate(path: string): void {
  window.history.pushState(null, "", path)
  window.dispatchEvent(new PopStateEvent("popstate"))
}

export function Lobby() {
  const guest = useSession((s) => s.guest)
  const ready = useSession((s) => s.ready)
  const init = useSession((s) => s.init)
  const setNickname = useSession((s) => s.setNickname)
  const [nickname, setNicknameInput] = useState(guest?.nickname ?? "")
  const [rooms, setRooms] = useState<RoomSummary[]>([])
  const [listError, setListError] = useState<string | null>(null)
  const [matches, setMatches] = useState<MatchSummary[]>([])
  const [matchesError, setMatchesError] = useState<string | null>(null)
  const [gameId, setGameId] = useState<GameId>("chess")
  const [roundsMode, setRoundsMode] = useState<GuandanConfig["roundsMode"]>("upgrade")
  const [timeControl, setTimeControl] = useState<TimeControl | null>(PRESETS[0]!.value)
  const [creating, setCreating] = useState(false)
  const [createError, setCreateError] = useState<string | null>(null)

  useEffect(() => {
    if (!ready) void init()
  }, [ready, init])

  useEffect(() => {
    if (guest) setNicknameInput((prev) => prev || guest.nickname)
  }, [guest])

  const refresh = async () => {
    try {
      setRooms(await listRooms())
      setListError(null)
    } catch (err) {
      setListError(err instanceof Error ? err.message : String(err))
    }
  }

  const refreshMatches = async () => {
    try {
      setMatches(await listMatches())
      setMatchesError(null)
    } catch (err) {
      setMatchesError(err instanceof Error ? err.message : String(err))
    }
  }

  useEffect(() => {
    void refresh()
    void refreshMatches()
    const timer = window.setInterval(() => {
      void refresh()
      void refreshMatches()
    }, 5000)
    return () => window.clearInterval(timer)
  }, [])

  const buildRequest = () => ({
    gameId,
    config: gameId === "guandan" ? { roundsMode } : undefined,
    timeControl: gameId === "guandan" ? null : timeControl,
  })

  const handleCreate = async () => {
    if (!guest || creating) return
    setCreating(true)
    setCreateError(null)
    try {
      const room = await createRoom(buildRequest(), guest.token)
      navigate(`/rooms/${room.id}`)
    } catch (err) {
      if (err instanceof ApiError && err.status === 401) {
        // token 失效：重建访客后再试一次
        try {
          const g = await ensureGuest()
          const room = await createRoom(buildRequest(), g.token)
          navigate(`/rooms/${room.id}`)
          return
        } catch (err2) {
          setCreateError(err2 instanceof Error ? err2.message : String(err2))
          return
        }
      }
      setCreateError(err instanceof Error ? err.message : String(err))
    } finally {
      setCreating(false)
    }
  }

  return (
    <div className="mx-auto max-w-4xl px-4 py-6">
      <header className="mb-6 flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-2xl font-bold text-gray-900">Boardgame Hub</h1>
        <div className="flex items-center gap-2">
          <input
            value={nickname}
            onChange={(e) => setNicknameInput(e.target.value)}
            maxLength={24}
            placeholder="昵称"
            aria-label="昵称"
            className="w-36 rounded-md border border-gray-300 px-3 py-1.5 text-sm focus:border-blue-500 focus:outline-none"
          />
          <Button
            size="sm"
            variant="secondary"
            disabled={!nickname.trim() || nickname.trim() === guest?.nickname}
            onClick={() => void setNickname(nickname)}
          >
            保存昵称
          </Button>
        </div>
      </header>

      <section className="mb-8 rounded-lg border border-gray-200 bg-white p-4 shadow-sm">
        <h2 className="mb-3 text-lg font-semibold text-gray-900">创建房间</h2>
        <div className="grid gap-3 sm:grid-cols-3">
          <label className="text-sm text-gray-700">
            游戏
            <select
              value={gameId}
              onChange={(e) => setGameId(e.target.value as GameId)}
              className="mt-1 block w-full rounded-md border border-gray-300 px-3 py-2"
            >
              <option value="chess">国际象棋</option>
              <option value="xiangqi">中国象棋</option>
              <option value="guandan">掼蛋</option>
            </select>
          </label>
          {gameId === "guandan" ? (
            <div className="text-sm text-gray-700 sm:col-span-2">
              赛制
              <div className="mt-1 flex flex-wrap gap-2">
                {(
                  [
                    ["upgrade", "升级赛（2→A）"],
                    ["single", "单局快速"],
                  ] as const
                ).map(([mode, label]) => (
                  <button
                    key={mode}
                    type="button"
                    onClick={() => setRoundsMode(mode)}
                    className={`rounded-md border px-3 py-2 text-sm ${
                      roundsMode === mode ? "border-blue-600 bg-blue-50 text-blue-700" : "border-gray-300 hover:bg-gray-50"
                    }`}
                  >
                    {label}
                  </button>
                ))}
              </div>
            </div>
          ) : (
            <div className="text-sm text-gray-700 sm:col-span-2">
              时间控制
              <div className="mt-1 flex flex-wrap gap-2">
                {PRESETS.map((p) => (
                  <button
                    key={p.label}
                    type="button"
                    onClick={() => setTimeControl(p.value)}
                    className={`rounded-md border px-3 py-2 text-sm ${
                      sameTimeControl(timeControl, p.value) ? "border-blue-600 bg-blue-50 text-blue-700" : "border-gray-300 hover:bg-gray-50"
                    }`}
                  >
                    {p.label}
                  </button>
                ))}
              </div>
            </div>
          )}
        </div>
        {createError && <p className="mt-2 text-sm text-red-600">{createError}</p>}
        <div className="mt-4">
          <Button disabled={!guest || creating} onClick={() => void handleCreate()}>
            {creating ? "创建中…" : "创建并进入房间"}
          </Button>
        </div>
      </section>

      <section>
        <div className="mb-3 flex items-center justify-between">
          <h2 className="text-lg font-semibold text-gray-900">房间列表</h2>
          <Button size="sm" variant="ghost" onClick={() => void refresh()}>
            刷新
          </Button>
        </div>
        {listError && <p className="mb-2 text-sm text-red-600">{listError}</p>}
        {rooms.length === 0 ? (
          <p className="text-sm text-gray-500">暂无房间，创建一个开始对局吧。</p>
        ) : (
          <ul className="divide-y divide-gray-200 rounded-lg border border-gray-200 bg-white">
            {rooms.map((room) => (
              <li key={room.id} className="flex flex-wrap items-center gap-3 px-4 py-3">
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-2 text-sm">
                    <span className="font-mono text-gray-900">{room.id}</span>
                    <span className="rounded bg-gray-100 px-1.5 py-0.5 text-xs text-gray-700">
                      {GAME_LABELS[room.gameId] ?? room.gameId}
                    </span>
                    <span
                      className={`rounded px-1.5 py-0.5 text-xs ${
                        room.status === "playing"
                          ? "bg-green-100 text-green-800"
                          : room.status === "waiting"
                            ? "bg-yellow-100 text-yellow-800"
                            : "bg-gray-100 text-gray-600"
                      }`}
                    >
                      {STATUS_LABELS[room.status] ?? room.status}
                    </span>
                  </div>
                  <div className="mt-0.5 text-xs text-gray-500">
                    人类 {room.humanCount} · Bot {room.botCount} · 观战 {room.spectatorCount} · {formatTime(room.createdAt)}
                  </div>
                </div>
                <Button
                  size="sm"
                  disabled={room.status !== "waiting" || room.humanCount + room.botCount >= room.seatCount}
                  onClick={() => navigate(`/rooms/${room.id}?role=player`)}
                >
                  加入对局
                </Button>
                <Button size="sm" variant="secondary" onClick={() => navigate(`/rooms/${room.id}?role=spectator`)}>
                  观战
                </Button>
              </li>
            ))}
          </ul>
        )}
      </section>

      <section className="mt-8">
        <div className="mb-3 flex items-center justify-between">
          <h2 className="text-lg font-semibold text-gray-900">历史对局 / 回放</h2>
          <Button size="sm" variant="ghost" onClick={() => void refreshMatches()}>
            刷新
          </Button>
        </div>
        {matchesError && <p className="mb-2 text-sm text-red-600">{matchesError}</p>}
        {matches.length === 0 ? (
          <p className="text-sm text-gray-500">暂无历史对局。</p>
        ) : (
          <ul className="divide-y divide-gray-200 rounded-lg border border-gray-200 bg-white">
            {matches.map((m) => {
              const replayable = m.status !== "playing"
              return (
                <li key={m.id} className="flex flex-wrap items-center gap-3 px-4 py-3" data-match-id={m.id}>
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-2 text-sm">
                      <span className="font-mono text-gray-900">{m.id}</span>
                      <span className="rounded bg-gray-100 px-1.5 py-0.5 text-xs text-gray-700">{GAME_LABELS[m.gameId] ?? m.gameId}</span>
                      <span
                        className={`rounded px-1.5 py-0.5 text-xs ${
                          m.status === "playing" ? "bg-green-100 text-green-800" : m.status === "finished" ? "bg-gray-100 text-gray-600" : "bg-yellow-100 text-yellow-800"
                        }`}
                      >
                        {MATCH_STATUS_LABELS[m.status] ?? m.status}
                      </span>
                    </div>
                    <div className="mt-0.5 text-xs text-gray-500">
                      第 {m.version} 手
                      {gameOverReason(m.result?.reason, m.gameId) && <span> · {gameOverReason(m.result?.reason, m.gameId)}</span>}
                      {m.createdAt && <span> · {formatTime(m.createdAt)}</span>}
                    </div>
                  </div>
                  <Button size="sm" disabled={!replayable} onClick={() => navigate(`/replay/${m.id}`)}>
                    回放
                  </Button>
                </li>
              )
            })}
          </ul>
        )}
      </section>
    </div>
  )
}
