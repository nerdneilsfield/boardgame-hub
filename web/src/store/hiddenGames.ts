import { create } from "zustand"
import type { GameId } from "../net/types"

interface HiddenGamesState {
  holdemEnabled: boolean
  setHoldemEnabled: (enabled: boolean) => void
  toggleHoldem: () => void
}

const STORAGE_KEY = "__bgh_hg"
const SECRET_WORD = "holdem"

function readStoredHoldem(): boolean {
  try {
    return window.localStorage.getItem(STORAGE_KEY) === "1"
  } catch {
    return false
  }
}

function writeStoredHoldem(enabled: boolean): void {
  try {
    if (enabled) window.localStorage.setItem(STORAGE_KEY, "1")
    else window.localStorage.removeItem(STORAGE_KEY)
  } catch {
    // 浏览器隐私模式或存储受限时退化为内存态。
  }
}

/** 读取并仅删除 URL 中的 holdem=1|0 参数，完整保留其它 query、hash 与 history.state。 */
function consumeHoldemFromUrl(): boolean | null {
  try {
    const params = new URLSearchParams(window.location.search)
    const raw = params.get("holdem")
    if (raw !== "1" && raw !== "0") return null
    params.delete("holdem")
    const qs = params.toString()
    const nextUrl = `${window.location.pathname}${qs ? `?${qs}` : ""}${window.location.hash}`
    window.history.replaceState(window.history.state, "", nextUrl)
    return raw === "1"
  } catch {
    return null
  }
}

function readInitialHoldem(): boolean {
  const fromUrl = consumeHoldemFromUrl()
  if (fromUrl !== null) {
    writeStoredHoldem(fromUrl)
    return fromUrl
  }
  return readStoredHoldem()
}

export const useHiddenGames = create<HiddenGamesState>((set, get) => {
  const update = (enabled: boolean) => {
    set({ holdemEnabled: enabled })
    writeStoredHoldem(enabled)
  }

  return {
    holdemEnabled: readInitialHoldem(),
    setHoldemEnabled: update,
    toggleHoldem: () => update(!get().holdemEnabled),
  }
})

export function isGameVisible(gameId: GameId, holdemEnabled: boolean): boolean {
  return gameId !== "texas_holdem" || holdemEnabled
}

export function syncHiddenGamesFromUrl(): void {
  const fromUrl = consumeHoldemFromUrl()
  if (fromUrl !== null) {
    useHiddenGames.getState().setHoldemEnabled(fromUrl)
  }
}

export function attachHiddenGamesSync(): () => void {
  const onPopState = () => syncHiddenGamesFromUrl()
  const onStorage = (event: StorageEvent) => {
    if (event.key === STORAGE_KEY || event.key === null) {
      useHiddenGames.setState({ holdemEnabled: readStoredHoldem() })
    }
  }
  window.addEventListener("popstate", onPopState)
  window.addEventListener("storage", onStorage)
  return () => {
    window.removeEventListener("popstate", onPopState)
    window.removeEventListener("storage", onStorage)
  }
}

export function attachSecretHoldemListener(): () => void {
  let recent: string[] = []
  const onKeyDown = (event: KeyboardEvent) => {
    if (event.repeat) return
    if (
      event.isComposing ||
      event.altKey ||
      event.ctrlKey ||
      event.metaKey ||
      event.composedPath().some(
        (target) =>
          target instanceof Element &&
          (target.matches("input, textarea, select") || (target instanceof HTMLElement && target.isContentEditable)),
      )
    ) {
      recent = []
      return
    }

    recent.push(event.key.length === 1 ? event.key.toLowerCase() : event.key)
    if (recent.length > SECRET_WORD.length) recent.shift()
    if (recent.join("") === SECRET_WORD) {
      recent = []
      useHiddenGames.getState().toggleHoldem()
    }
  }

  window.addEventListener("keydown", onKeyDown)
  return () => window.removeEventListener("keydown", onKeyDown)
}
