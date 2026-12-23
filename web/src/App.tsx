import { useEffect, useState, type ReactNode } from "react"
import "./store/prefs"
import { attachHiddenGamesSync, attachSecretHoldemListener } from "./store/hiddenGames"
import { VersionFooter } from "./components/VersionFooter"
import type { Role } from "./net/types"
import { Lobby } from "./pages/Lobby"
import { Learn, parseLearnGame } from "./pages/Learn"
import { Replay } from "./pages/Replay"
import { Sudoku } from "./games/sudoku/Sudoku"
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

/** 轻量路径匹配：/ 、/sudoku、/learn、/learn/:gameId、/rooms/:id、/replay/:id；gameId 取值见 pages/Learn 的 VALID。 */
function matchRoute(path: string) {
  if (path === "/sudoku") return { page: "sudoku" as const }
  const learn = /^\/learn(?:\/([^/]+))?$/.exec(path)
  if (learn) return { page: "learn" as const, id: learn[1] ? parseLearnGame(decodeURIComponent(learn[1])) : "chess" as const }
  const rooms = /^\/rooms\/([^/]+)$/.exec(path)
  if (rooms) return { page: "room" as const, id: decodeURIComponent(rooms[1]!) }
  const replay = /^\/replay\/([^/]+)$/.exec(path)
  if (replay) return { page: "replay" as const, id: decodeURIComponent(replay[1]!) }
  return { page: "lobby" as const, id: "" }
}

export function App() {
  useEffect(() => {
    const detachSync = attachHiddenGamesSync()
    const detachSecret = attachSecretHoldemListener()
    return () => {
      detachSync()
      detachSecret()
    }
  }, [])

  const path = usePathname()
  const route = matchRoute(path)
  const role: Role = new URLSearchParams(window.location.search).get("role") === "spectator" ? "spectator" : "player"

  let page: ReactNode
  if (route.page === "room") page = <Room roomId={route.id} role={role} />
  else if (route.page === "replay") page = <Replay matchId={route.id} />
  else if (route.page === "learn") page = <Learn gameId={route.id} />
  else if (route.page === "sudoku") page = <Sudoku />
  else page = <Lobby />

  return (
    <div className="flex min-h-screen flex-col">
      <div className="flex-1">{page}</div>
      <VersionFooter />
    </div>
  )
}
