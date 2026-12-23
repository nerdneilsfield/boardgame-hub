import type { MatchSummary, RoomSummary } from "../net/types"

function LocalTime({ label, value }: { label: string; value?: number }) {
  if (!value) return null
  const d = new Date(value)
  if (Number.isNaN(d.getTime())) return null
  const pad = (n: number) => String(n).padStart(2, "0")
  const date = `${d.getFullYear()}年${pad(d.getMonth() + 1)}月${pad(d.getDate())}日`
  const clock = [d.getHours(), d.getMinutes(), d.getSeconds()].map(pad).join(":")
  return <time dateTime={d.toISOString()}>{label} {date} {clock}</time>
}

const layout = "flex flex-wrap gap-x-4 gap-y-1 text-xs text-gray-500 tabular-nums"

export function RoomDates({ room }: { room: Pick<RoomSummary, "createdAt" | "startedAt"> }) {
  return (
    <div className={layout}>
      <LocalTime label="建房" value={room.createdAt} />
      <LocalTime label="开局" value={room.startedAt} />
    </div>
  )
}

export function MatchDates({ match }: { match: MatchSummary }) {
  return (
    <div className={layout}>
      <LocalTime label="对局创建" value={match.createdAt} />
      <LocalTime label="结束" value={match.finishedAt} />
    </div>
  )
}
