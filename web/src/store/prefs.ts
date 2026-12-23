import { create } from "zustand"

/** 页面整体主题（霓虹/茶室/暗夜/青玉），由 `<html data-theme>` 驱动 index.css 变量。 */
export type UiTheme = "cyber" | "warm" | "dark" | "jade"
export type ChessBoardTheme = "cyber" | "wood" | "tournament" | "slate"
export type XiangqiBoardTheme = "cyber" | "wood" | "parchment" | "bamboo"
export type GuandanTableTheme = "cyber" | "emerald" | "royal" | "burgundy"

export interface UiThemeSpec {
  label: string
  swatch: string
  accent: string
}

export interface ChessThemeSpec {
  label: string
  light: string
  dark: string
  frame: string
  coordLight: string
  coordDark: string
}

export interface XiangqiThemeSpec {
  label: string
  board: string
  line: string
  frame: string
  river: string
  pieceBg: string
}

export interface GuandanThemeSpec {
  label: string
  bg: string
  rim: string
  swatch: string
}

export const UI_THEMES: Record<UiTheme, UiThemeSpec> = {
  cyber: { label: "赛博霓虹", swatch: "#091420", accent: "#50f5e1" },
  warm: { label: "经典茶室", swatch: "#f7f3eb", accent: "#92400e" },
  dark: { label: "深海暗夜", swatch: "#0f172a", accent: "#38bdf8" },
  jade: { label: "雅致青玉", swatch: "#eef6f3", accent: "#0f766e" },
}

export const CHESS_THEMES: Record<ChessBoardTheme, ChessThemeSpec> = {
  cyber: { label: "极光", light: "#aadfe4", dark: "#37617a", frame: "#162b45", coordLight: "#18394d", coordDark: "#b8f6fc" },
  wood: {
    label: "胡桃木",
    light: "#f0d9b5",
    dark: "#b58863",
    frame: "#6b4c35",
    coordLight: "#b58863",
    coordDark: "#f0d9b5",
  },
  tournament: {
    label: "锦标赛绿",
    light: "#eeeed2",
    dark: "#769656",
    frame: "#3d532b",
    coordLight: "#769656",
    coordDark: "#eeeed2",
  },
  slate: {
    label: "蓝灰现代",
    light: "#e2e8f0",
    dark: "#64748b",
    frame: "#334155",
    coordLight: "#64748b",
    coordDark: "#e2e8f0",
  },
}

export const XIANGQI_THEMES: Record<XiangqiBoardTheme, XiangqiThemeSpec> = {
  cyber: { label: "电光", board: "#102337", line: "#58b9cc", frame: "#1c5066", river: "#7ff5e4", pieceBg: "#d7eef1" },
  wood: {
    label: "古典原木",
    board: "#f0d9b5",
    line: "#5b4636",
    frame: "#7c5638",
    river: "#6b5343",
    pieceBg: "#f8ebd2",
  },
  parchment: {
    label: "宣纸古韵",
    board: "#f5efe0",
    line: "#4b433a",
    frame: "#5e503f",
    river: "#5b5145",
    pieceBg: "#fcf8ee",
  },
  bamboo: {
    label: "竹青雅居",
    board: "#dce8d5",
    line: "#35513c",
    frame: "#36533e",
    river: "#3b5b43",
    pieceBg: "#f3f7ee",
  },
}

export const GUANDAN_THEMES: Record<GuandanTableTheme, GuandanThemeSpec> = {
  cyber: { label: "夜场", bg: "radial-gradient(ellipse at center, #154252 0%, #102439 70%, #09152a 100%)", rim: "#298291", swatch: "#103e54" },
  emerald: {
    label: "墨绿绒桌",
    bg: "radial-gradient(ellipse at center, #157363 0%, #0c4d42 72%, #07332c 100%)",
    rim: "#5c3d28",
    swatch: "#0f6254",
  },
  royal: {
    label: "皇家宝蓝",
    bg: "radial-gradient(ellipse at center, #1d4ed8 0%, #172554 75%, #0b1330 100%)",
    rim: "#3b2f4a",
    swatch: "#1e40af",
  },
  burgundy: {
    label: "典雅酒红",
    bg: "radial-gradient(ellipse at center, #881337 0%, #581028 75%, #340818 100%)",
    rim: "#5c3d28",
    swatch: "#7f1d3a",
  },
}

export const UI_THEME_KEYS = ["cyber", "warm", "dark", "jade"] as const satisfies readonly UiTheme[]
export const CHESS_THEME_KEYS = ["cyber", "wood", "tournament", "slate"] as const satisfies readonly ChessBoardTheme[]
export const XIANGQI_THEME_KEYS = ["cyber", "wood", "parchment", "bamboo"] as const satisfies readonly XiangqiBoardTheme[]
export const GUANDAN_THEME_KEYS = ["cyber", "emerald", "royal", "burgundy"] as const satisfies readonly GuandanTableTheme[]

interface PrefsState {
  uiTheme: UiTheme
  chessBoardTheme: ChessBoardTheme
  xiangqiBoardTheme: XiangqiBoardTheme
  guandanTableTheme: GuandanTableTheme
  soundEnabled: boolean
  volume: number
  setUiTheme: (theme: UiTheme) => void
  setChessBoardTheme: (theme: ChessBoardTheme) => void
  setXiangqiBoardTheme: (theme: XiangqiBoardTheme) => void
  setGuandanTableTheme: (theme: GuandanTableTheme) => void
  setSoundEnabled: (enabled: boolean) => void
  toggleSound: () => void
  setVolume: (volume: number) => void
}

type PersistedPrefs = Pick<PrefsState, "uiTheme" | "chessBoardTheme" | "xiangqiBoardTheme" | "guandanTableTheme" | "soundEnabled" | "volume">

const STORAGE_KEY = "boardgame-hub-prefs-v1"

const DEFAULTS: PersistedPrefs = {
  uiTheme: "cyber",
  chessBoardTheme: "cyber",
  xiangqiBoardTheme: "cyber",
  guandanTableTheme: "cyber",
  soundEnabled: true,
  volume: 0.7,
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null
}

/** 只在键名与取值都合法时采用；未知或损坏的数据一律退回默认值。 */
function loadPrefs(): PersistedPrefs {
  const loaded: PersistedPrefs = { ...DEFAULTS }
  try {
    if (typeof window === "undefined") return loaded
    const raw = window.localStorage.getItem(STORAGE_KEY)
    if (!raw) return loaded
    const parsed: unknown = JSON.parse(raw)
    if (!isRecord(parsed)) return loaded
    if (typeof parsed.uiTheme === "string" && (UI_THEME_KEYS as readonly string[]).includes(parsed.uiTheme)) {
      loaded.uiTheme = parsed.uiTheme as UiTheme
    }
    if (typeof parsed.chessBoardTheme === "string" && (CHESS_THEME_KEYS as readonly string[]).includes(parsed.chessBoardTheme)) {
      loaded.chessBoardTheme = parsed.chessBoardTheme as ChessBoardTheme
    }
    if (typeof parsed.xiangqiBoardTheme === "string" && (XIANGQI_THEME_KEYS as readonly string[]).includes(parsed.xiangqiBoardTheme)) {
      loaded.xiangqiBoardTheme = parsed.xiangqiBoardTheme as XiangqiBoardTheme
    }
    if (typeof parsed.guandanTableTheme === "string" && (GUANDAN_THEME_KEYS as readonly string[]).includes(parsed.guandanTableTheme)) {
      loaded.guandanTableTheme = parsed.guandanTableTheme as GuandanTableTheme
    }
    if (typeof parsed.soundEnabled === "boolean") loaded.soundEnabled = parsed.soundEnabled
    if (typeof parsed.volume === "number" && Number.isFinite(parsed.volume)) {
      loaded.volume = Math.min(1, Math.max(0, parsed.volume))
    }
  } catch {
    // 隐私模式 / SSR / 存储配额异常：静默退回默认值。
  }
  return loaded
}

function persistPrefs(state: PersistedPrefs): void {
  try {
    if (typeof window === "undefined") return
    const payload: PersistedPrefs = {
      uiTheme: state.uiTheme,
      chessBoardTheme: state.chessBoardTheme,
      xiangqiBoardTheme: state.xiangqiBoardTheme,
      guandanTableTheme: state.guandanTableTheme,
      soundEnabled: state.soundEnabled,
      volume: state.volume,
    }
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(payload))
  } catch {
    // 写入失败不影响本次会话内的偏好切换。
  }
}

/** 把主题写到 `<html data-theme>`，index.css 依据该属性切换背景与文字。 */
export function applyUiTheme(theme: UiTheme): void {
  if (typeof document === "undefined") return
  document.documentElement.dataset.theme = theme
}

const initial = loadPrefs()

export const usePrefs = create<PrefsState>((set, get) => {
  const commit = (patch: Partial<PersistedPrefs>) => {
    set(patch)
    persistPrefs(get())
  }
  return {
    ...initial,
    setUiTheme: (theme) => {
      applyUiTheme(theme)
      commit({ uiTheme: theme })
    },
    setChessBoardTheme: (theme) => commit({ chessBoardTheme: theme }),
    setXiangqiBoardTheme: (theme) => commit({ xiangqiBoardTheme: theme }),
    setGuandanTableTheme: (theme) => commit({ guandanTableTheme: theme }),
    setSoundEnabled: (enabled) => commit({ soundEnabled: enabled }),
    toggleSound: () => commit({ soundEnabled: !get().soundEnabled }),
    setVolume: (volume) =>
      commit({ volume: Math.min(1, Math.max(0, Number.isFinite(volume) ? volume : DEFAULTS.volume)) }),
  }
})

// 模块加载即应用一次主题，避免首屏闪烁。
applyUiTheme(initial.uiTheme)
