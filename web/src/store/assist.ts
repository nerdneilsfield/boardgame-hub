import { create } from "zustand"

interface AssistState {
  enabled: boolean
  toggle: () => void
  disable: () => void
  enable: () => void
}

const storageKey = "__bgh_k"

function readEnabled(): boolean {
  try {
    return window.sessionStorage.getItem(storageKey) === "1"
  } catch {
    return false
  }
}

export const useAssist = create<AssistState>((set, get) => {
  const update = (enabled: boolean) => {
    set({ enabled })
    try {
      if (enabled) window.sessionStorage.setItem(storageKey, "1")
      else window.sessionStorage.removeItem(storageKey)
    } catch {
      // The in-memory setting still works when storage is unavailable.
    }
  }

  return {
    enabled: readEnabled(),
    toggle: () => update(!get().enabled),
    disable: () => update(false),
    enable: () => update(true),
  }
})

let knocks: number[] = []

export function recordVersionKnock(): boolean {
  const now = performance.now()
  knocks = knocks.filter((time) => now - time <= 2000)
  knocks.push(now)
  if (knocks.length < 5) return false
  knocks = []
  useAssist.getState().toggle()
  return true
}

const keys = [
  "ArrowUp", "ArrowUp", "ArrowDown", "ArrowDown",
  "ArrowLeft", "ArrowRight", "ArrowLeft", "ArrowRight",
]

export function attachSecretAssistListener(): () => void {
  let recent: string[] = []
  const onKeyDown = (event: KeyboardEvent) => {
    if (event.repeat) return
    if (
      event.isComposing || event.altKey || event.ctrlKey || event.metaKey ||
      event.composedPath().some((target) =>
        target instanceof Element &&
        (target.matches("input, textarea, select") || (target instanceof HTMLElement && target.isContentEditable)),
      )
    ) {
      recent = []
      return
    }

    recent.push(event.key.length === 1 ? event.key.toLowerCase() : event.key)
    if (recent.length > keys.length) recent.shift()
    if (recent.join("").endsWith("assist") || keys.every((key, i) => key === recent[i])) {
      recent = []
      useAssist.getState().toggle()
    }
  }

  window.addEventListener("keydown", onKeyDown)
  return () => window.removeEventListener("keydown", onKeyDown)
}
