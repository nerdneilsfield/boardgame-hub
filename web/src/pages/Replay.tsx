import { square } from "../games/duel/DuelBoard"
import { gomokuCoord } from "../games/gomoku/GomokuBoard"
import { MatchDates } from "../components/GameDates"
import { useEffect, useState } from "react"
import { Button } from "../components/Button"
import { GameStage } from "../components/GameStage"
import { patternLabel, type GuandanView } from "../games/guandan/model"
import { meldLabel, tileName } from "../games/mahjong/model"
import { ApiError, getReplay } from "../net/api"
import type { GameResult, ReplayFrame, ReplayResponse } from "../net/types"
import { poeticRoomName, poeticRoomSubtitle } from "../utils/poeticNames"
import { GAME_LABELS, gameOverReason, navigate } from "./Lobby"

const STEP_MS = 800

/** 对局 ID → 亭名所用的基础房间号：`R-xxxx-M1` 与 `R-xxxx-M2` 归入同一座亭。 */
function pavilionKey(matchId: string): string {
  const parts = matchId.split("-")
  return parts.length > 2 ? parts.slice(0, 2).join("-") : matchId
}

interface ReplayProps {
  matchId: string
}

/** 德州扑克动作的中文说法；事件里带 label 时优先用服务端的措辞。 */
const HOLDEM_ACTION_LABELS: Record<string, string> = {
  fold: "弃牌",
  check: "过牌",
  call: "跟注",
  raise: "加注",
  all_in: "全下",
  next_hand: "开始下一手",
}

/** 斗地主叫分：0 分即不叫。 */
function bidText(score: number | undefined): string {
  return score && score > 0 ? `叫 ${score} 分` : "不叫"
}

function holdemText(action: string | undefined, label?: string): string {
  if (label) return label
  return (action ? HOLDEM_ACTION_LABELS[action] : "") || action || "行动"
}

type Load =
  | { kind: "loading" }
  | { kind: "forbidden" }
  | { kind: "error"; message: string }
  | { kind: "ready"; data: ReplayResponse }

/** 把当前帧的 action / event 转成一句话描述；席位 ID 尽量替换为昵称。 */
export function describeFrame(frame: ReplayFrame, seatNames: Record<string, string> = {}): string {
  const who = frame.seatId ? `${seatNames[frame.seatId] ?? frame.seatId} ` : ""
  const nameOf = (seat: string | undefined) => (seat ? seatNames[seat] ?? seat : "")
  const ev = frame.event
  if (ev && typeof ev === "object") {
    const e = ev as {
      type?: string
      cards?: unknown[]
      fromSeat?: string
      toSeat?: string
      from?: number
      to?: number
      flips?: number[]
      captured?: number
      point?: number
      uci?: string
      score?: number
      action?: string
      label?: string
      pattern?: { type?: string; bombTier?: number; length?: number; mainRank?: number }
      tile?: { kind: number; red?: boolean }
      tiles?: Array<{ kind: number; red?: boolean }>
      meldType?: string
      swapDir?: number
    }
    switch (e.type) {
      case "play":
        return `${who}出牌（${e.cards?.length ?? 0} 张${e.pattern ? `，${patternLabel(e.pattern)}` : ""}）`
      case "pass":
        return `${who}不出`
      case "bid":
        return `${who}${bidText(e.score)}`
      case "action":
        // 德州扑克的每个动作都走这里，label 由服务端给出更具体的说法。
        return `${who}${holdemText(e.action, e.label)}`
      case "next_hand":
        return `${who}${holdemText("next_hand", e.label)}`
      case "tribute":
        return `${nameOf(e.fromSeat)} 向 ${nameOf(e.toSeat)} 进贡`
      case "return_tribute":
        return `${nameOf(e.fromSeat)} 向 ${nameOf(e.toSeat)} 还贡`
      case "discard":
        return `${who}打出${e.tile ? `「${tileName(e.tile.kind, e.tile.red)}」` : ""}`
      case "riichi":
        return `${who}立直宣言${e.tile ? `，打出「${tileName(e.tile.kind, e.tile.red)}」` : ""}`
      case "tsumo":
        return `${who}自摸和牌`
      case "ron":
        return `${nameOf(e.fromSeat)} 放铳，${who}荣和`
      case "pon":
      case "chi":
      case "minggang":
      case "angang":
      case "kagang":
      case "kagang_pending":
        return `${who}${meldLabel(e.meldType ?? e.type)}`
      case "swap_complete":
        return `换三张完成（${e.swapDir === 2 ? "对家换" : e.swapDir === 3 ? "逆时针换" : "顺时针换"}）`
      case "void_complete":
        return "定缺完成，进入出牌"
      case "swap_submit":
        return `${who}已提交换三张`
      case "void_submit":
        return `${who}已定缺`
      case "kyushu":
        return `${who}宣告九种九牌流局`
      case "four_kans":
        return "四杠散了，本局流局"
      case "claim_pass":
        return `${nameOf(e.fromSeat)} 的牌无人鸣牌`
      case "match_finished":
        return "本场对局结束"
      case "move":
        return `${who}走子 ${e.uci ?? ""}`
      case "resign":
        return `${who}投降`
      case "timeout":
        return `${who}超时`
    }
    if (typeof e.to === "number" && typeof e.from === "number") {
      if (e.flips) return `${who}落子 ${square(e.to, 8)} · 翻转 ${e.flips.length} 子`
      if (e.from >= 0) return `${who}${square(e.from, 7)} → ${square(e.to, 7)}${e.captured ? " · 吃子" : ""}`
    }
    if (typeof e.point === "number") return `${who}落子 ${gomokuCoord(e.point)}`
    if (e.uci) return `${who}走子 ${e.uci}`
  }
  const action = frame.action
  if (action && typeof action === "object") {
    const a = action as { type?: string; uci?: string; cards?: unknown[]; score?: number }
    switch (a.type) {
      case "play":
        return `${who}出牌（${a.cards?.length ?? 0} 张）`
      case "pass":
        return `${who}不出`
      case "tribute":
        return `${who}进贡`
      case "return_tribute":
        return `${who}还贡`
      case "bid":
        return `${who}${bidText(a.score)}`
      case "fold":
      case "check":
      case "call":
      case "raise":
      case "all_in":
      case "next_hand":
        return `${who}${holdemText(a.type)}`
      case "resign":
        return `${who}投降`
      case "timeout":
        return `${who}超时`
    }
    if (a.uci) return `${who}走子 ${a.uci}`
  }
  if (typeof action === "string") return `${who}${action}`
  return `${who}第 ${frame.version} 手`
}

function describeResult(result: GameResult | undefined, gameId?: string, seatNames: Record<string, string> = {}): string {
  if (!result?.finished) return ""
  if (result.winners.length === 0) return "和棋"
  const names = result.winners.map((id) => seatNames[id] ?? id).join("、")
  return `${names} 获胜 · ${gameOverReason(result.reason, gameId)}`
}

export function Replay({ matchId }: ReplayProps) {
  const [load, setLoad] = useState<Load>({ kind: "loading" })
  const [index, setIndex] = useState(0)
  const [playing, setPlaying] = useState(false)

  useEffect(() => {
    let cancelled = false
    setLoad({ kind: "loading" })
    setIndex(0)
    setPlaying(false)
    getReplay(matchId)
      .then((data) => {
        if (!cancelled) setLoad({ kind: "ready", data })
      })
      .catch((err: unknown) => {
        if (cancelled) return
        if (err instanceof ApiError && err.status === 403) {
          setLoad({ kind: "forbidden" })
          return
        }
        setLoad({ kind: "error", message: err instanceof Error ? err.message : String(err) })
      })
    return () => {
      cancelled = true
    }
  }, [matchId])

  const frames = load.kind === "ready" ? load.data.frames : []
  const total = frames.length

  // 自动播放：每 800ms 步进一格；到末尾自动停。
  useEffect(() => {
    if (!playing) return
    if (total === 0 || index >= total - 1) {
      setPlaying(false)
      return
    }
    const timer = window.setInterval(() => setIndex((i) => Math.min(total - 1, i + 1)), STEP_MS)
    return () => window.clearInterval(timer)
  }, [playing, total, index])

  const current: ReplayFrame | null = total > 0 ? (frames[Math.min(index, total - 1)] ?? null) : null
  // 终局横幅只在走到末步时展示。
  const finalResult = current?.result?.finished ? current.result : undefined

  if (load.kind === "loading") {
    return (
      <div className="mx-auto max-w-6xl px-4 py-6">
        <p className="text-sm text-gray-500">正在加载回放…</p>
      </div>
    )
  }
  if (load.kind === "forbidden") {
    return (
      <div className="mx-auto max-w-4xl px-4 py-6">
        <Button size="sm" variant="ghost" onClick={() => navigate("/")}>
          ← 返回大厅
        </Button>
        <div className="mt-6 rounded-lg border border-yellow-300 bg-yellow-50 px-4 py-6 text-center text-yellow-900">对局进行中，暂不可查看回放</div>
      </div>
    )
  }
  if (load.kind === "error") {
    return (
      <div className="mx-auto max-w-4xl px-4 py-6">
        <Button size="sm" variant="ghost" onClick={() => navigate("/")}>
          ← 返回大厅
        </Button>
        <div className="mt-6 rounded-lg border border-red-300 bg-red-50 px-4 py-6 text-center text-red-700">加载回放失败：{load.message}</div>
      </div>
    )
  }

  const { match } = load.data
  const seatNames = Object.fromEntries((match.players ?? []).map((p) => [p.seatId, p.nickname || (p.type === "bot" ? "Bot" : p.seatId)]))
  const canPrev = index > 0
  const canNext = index < total - 1
  const showGuandanHands =
    match.gameId === "guandan" && !!current?.view && typeof current.view === "object" && !!(current.view as GuandanView).hands

  return (
    <div className="mx-auto max-w-6xl px-4 py-6" data-replay-index={index} data-replay-total={total}>
      <header className="mb-4 flex flex-wrap items-center gap-3">
        <Button size="sm" variant="ghost" onClick={() => navigate("/")}>
          ← 返回大厅
        </Button>
        <h1 className="flex flex-wrap items-baseline gap-2 text-lg font-semibold text-gray-900">
          <span>{poeticRoomName(pavilionKey(match.id))}</span>
          <span className="text-xs font-normal text-gray-500">{poeticRoomSubtitle(pavilionKey(match.id))}</span>
          <span className="text-xs font-normal text-gray-500">对局回放</span>
          <span className="text-[11px] font-mono font-normal text-gray-600 opacity-60">{match.id}</span>
        </h1>
        <span className="rounded bg-gray-100 px-2 py-0.5 text-xs text-gray-700">{GAME_LABELS[match.gameId] ?? match.gameId}</span>
        <span className="text-sm text-gray-500">
          第 {total === 0 ? 0 : index + 1} / {total} 手
        </span>
        <div className="basis-full"><MatchDates match={match} /></div>
      </header>

      {finalResult && (
        <div className="mb-4 rounded-lg bg-gray-900 px-4 py-3 text-white">
          <div className="text-lg font-semibold">{describeResult(finalResult, match.gameId, seatNames)}</div>
        </div>
      )}

      <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_300px]">
        <div>
          {current ? (
            <GameStage
              key={`${match.id}-${index}`}
              gameId={match.gameId}
              view={current.view}
              legalActions={null}
              mySeatId=""
              canMove={false}
              seatNames={seatNames}
            />
          ) : (
            <div className="rounded-lg border border-dashed border-gray-300 p-10 text-center text-sm text-gray-500">该对局没有可回放的步骤</div>
          )}
        </div>

        <aside className="space-y-4">
          <section className="rounded-lg border border-gray-200 bg-white p-4 shadow-sm">
            <h2 className="mb-3 text-sm font-semibold text-gray-900">回放控制</h2>
            <input
              type="range"
              min={0}
              max={Math.max(0, total - 1)}
              value={index}
              onChange={(e) => {
                setPlaying(false)
                setIndex(Number(e.target.value))
              }}
              disabled={total === 0}
              className="w-full"
              aria-label="回放进度"
            />
            <div className="mt-3 flex flex-wrap gap-2">
              <Button size="sm" variant="secondary" onClick={() => { setPlaying(false); setIndex(0) }} disabled={!canPrev}>
                ⏮ 首步
              </Button>
              <Button size="sm" variant="secondary" onClick={() => { setPlaying(false); setIndex((i) => Math.max(0, i - 1)) }} disabled={!canPrev}>
                ◀ 上一步
              </Button>
              <Button size="sm" onClick={() => setPlaying((p) => !p)} disabled={total === 0}>
                {playing ? "⏸ 暂停" : "▶ 播放"}
              </Button>
              <Button size="sm" variant="secondary" onClick={() => { setPlaying(false); setIndex((i) => Math.min(total - 1, i + 1)) }} disabled={!canNext}>
                下一步 ▶
              </Button>
              <Button size="sm" variant="secondary" onClick={() => { setPlaying(false); setIndex(Math.max(0, total - 1)) }} disabled={!canNext}>
                末步 ⏭
              </Button>
            </div>
          </section>

          <section className="rounded-lg border border-gray-200 bg-white p-4 text-sm text-gray-700 shadow-sm">
            <h2 className="mb-2 text-sm font-semibold text-gray-900">当前手</h2>
            {current ? (
              <>
                <div className="font-mono text-xs text-gray-500">version {current.version}</div>
                <div className="mt-1">{describeFrame(current, seatNames)}</div>
              </>
            ) : (
              <p className="text-gray-500">—</p>
            )}
          </section>

          {showGuandanHands && (
            <p className="text-xs text-gray-500">终局回放：四家手牌已明牌显示。</p>
          )}
        </aside>
      </div>
    </div>
  )
}
