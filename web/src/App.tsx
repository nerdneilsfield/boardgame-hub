import { useEffect, useState } from "react"
import type { Role } from "./net/types"
import { Lobby } from "./pages/Lobby"
import { Room } from "./pages/Room"

function usePathname(): string {
  const [path, setPath] = useState(() => window.location.pathname)
  useEffect(() => {
    const onChange = () => setPath(window.location.pathname)
    window.addEventListener("popstate", onChange)
    return () => window.removeEventListener("popstate", onChange)
  }, [])
  return path
}

/** 轻量路径匹配：/ 、/rooms/:id、/replay/:id（预留）。 */
function matchRoute(path: string) {
  const rooms = /^\/rooms\/([^/]+)$/.exec(path)
  if (rooms) return { page: "room" as const, id: decodeURIComponent(rooms[1]!) }
  const replay = /^\/replay\/([^/]+)$/.exec(path)
  if (replay) return { page: "replay" as const, id: decodeURIComponent(replay[1]!) }
  return { page: "lobby" as const, id: "" }
}

export function App() {
  const path = usePathname()
  const route = matchRoute(path)
  const role: Role = new URLSearchParams(window.location.search).get("role") === "spectator" ? "spectator" : "player"

  if (route.page === "room") return <Room roomId={route.id} role={role} />
  if (route.page === "replay") {
    return (
      <div className="mx-auto max-w-4xl px-4 py-6">
        <h1 className="text-xl font-semibold text-gray-900">对局回放</h1>
        <p className="mt-2 text-sm text-gray-500">回放功能即将上线（对局 {route.id}）。</p>
      </div>
    )
  }
  return <Lobby />
}
