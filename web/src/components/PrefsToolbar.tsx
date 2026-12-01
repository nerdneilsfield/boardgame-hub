import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react"
import { createPortal } from "react-dom"
import { playSound } from "../audio/sound"
import type { GameId } from "../net/types"
import {
  CHESS_THEMES,
  CHESS_THEME_KEYS,
  GUANDAN_THEMES,
  GUANDAN_THEME_KEYS,
  UI_THEMES,
  UI_THEME_KEYS,
  XIANGQI_THEMES,
  XIANGQI_THEME_KEYS,
  usePrefs,
  type ChessBoardTheme,
  type GuandanTableTheme,
  type UiTheme,
  type XiangqiBoardTheme,
} from "../store/prefs"

/** 触发按钮所在底色：浅色面板用 light，暗色标题栏用 dark。 */
type Surface = "light" | "dark"

/** 浮层宽度固定，便于在渲染前就把水平位置钳在视口内。 */
const POPOVER_WIDTH = 288
const POPOVER_GAP = 8

const SURFACE_STYLES: Record<Surface, { base: string; active: string; muted: string }> = {
  light: {
    base: "border-gray-200 bg-white text-gray-700 hover:bg-gray-50",
    active: "border-blue-500 bg-blue-50 text-blue-700",
    muted: "border-gray-200 bg-gray-100 text-gray-400 hover:bg-gray-50",
  },
  dark: {
    base: "border-white/20 bg-white/10 text-amber-50 hover:bg-white/20",
    active: "border-amber-400 bg-amber-500/20 text-amber-200",
    muted: "border-white/15 bg-white/5 text-amber-100/50 hover:bg-white/10",
  },
}

interface SwatchOption<T extends string> {
  key: T
  label: string
  /** 色点主色。 */
  dot: string
  /** 可选双色预览的次色（棋盘格用）。 */
  alt?: string
}

function OptionRow<T extends string>({
  title,
  options,
  value,
  onSelect,
}: {
  title: string
  options: SwatchOption<T>[]
  value: T
  onSelect: (key: T) => void
}) {
  return (
    <div className="space-y-1.5">
      <div className="text-[11px] font-medium tracking-wide text-gray-500">{title}</div>
      <div className="flex flex-wrap gap-1.5">
        {options.map((option) => {
          const active = option.key === value
          return (
            <button
              key={option.key}
              type="button"
              onClick={() => onSelect(option.key)}
              aria-pressed={active}
              className={`flex items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs transition-colors ${
                active
                  ? "border-blue-500 bg-blue-50 text-blue-700"
                  : "border-gray-200 bg-white text-gray-700 hover:bg-gray-50"
              }`}
            >
              {option.alt ? (
                <span className="grid h-3.5 w-3.5 grid-cols-2 overflow-hidden rounded-[3px] ring-1 ring-black/10">
                  <span style={{ background: option.dot }} />
                  <span style={{ background: option.alt }} />
                </span>
              ) : (
                <span
                  className="h-3.5 w-3.5 rounded-full ring-1 ring-black/10"
                  style={{ background: option.dot }}
                />
              )}
              <span>{option.label}</span>
            </button>
          )
        })}
      </div>
    </div>
  )
}

function SpeakerIcon({ muted }: { muted: boolean }) {
  return (
    <svg viewBox="0 0 24 24" className="h-4 w-4" fill="none" stroke="currentColor" strokeWidth={1.8} aria-hidden="true">
      <path d="M4 9.5h3l4.2-3.4a.6.6 0 0 1 1 .47v10.86a.6.6 0 0 1-1 .47L7 14.5H4a1 1 0 0 1-1-1v-3a1 1 0 0 1 1-1Z" strokeLinejoin="round" />
      {muted ? (
        <>
          <path d="M16.5 9.5l4 5M20.5 9.5l-4 5" strokeLinecap="round" />
        </>
      ) : (
        <>
          <path d="M16 8.6a4.6 4.6 0 0 1 0 6.8" strokeLinecap="round" />
          <path d="M18.6 6.4a8 8 0 0 1 0 11.2" strokeLinecap="round" />
        </>
      )}
    </svg>
  )
}

function PaletteIcon() {
  return (
    <svg viewBox="0 0 24 24" className="h-4 w-4" fill="none" stroke="currentColor" strokeWidth={1.8} aria-hidden="true">
      <path
        d="M12 3.5c4.7 0 8.5 3.6 8.5 8.1 0 2.6-1.9 4.4-4.4 4.4h-1.4a1.7 1.7 0 0 0-1.2 2.9 1.7 1.7 0 0 1-1.2 2.9C7.4 21.8 3.5 17.6 3.5 12 3.5 7.2 7.3 3.5 12 3.5Z"
        strokeLinejoin="round"
      />
      <circle cx="8" cy="10" r="1.1" fill="currentColor" stroke="none" />
      <circle cx="12" cy="7.6" r="1.1" fill="currentColor" stroke="none" />
      <circle cx="16" cy="10" r="1.1" fill="currentColor" stroke="none" />
    </svg>
  )
}

export function PrefsToolbar({ gameId, surface = "light" }: { gameId?: GameId; surface?: Surface }) {
  const uiTheme = usePrefs((s) => s.uiTheme)
  const chessBoardTheme = usePrefs((s) => s.chessBoardTheme)
  const xiangqiBoardTheme = usePrefs((s) => s.xiangqiBoardTheme)
  const guandanTableTheme = usePrefs((s) => s.guandanTableTheme)
  const soundEnabled = usePrefs((s) => s.soundEnabled)
  const volume = usePrefs((s) => s.volume)
  const setUiTheme = usePrefs((s) => s.setUiTheme)
  const setChessBoardTheme = usePrefs((s) => s.setChessBoardTheme)
  const setXiangqiBoardTheme = usePrefs((s) => s.setXiangqiBoardTheme)
  const setGuandanTableTheme = usePrefs((s) => s.setGuandanTableTheme)
  const setSoundEnabled = usePrefs((s) => s.setSoundEnabled)
  const setVolume = usePrefs((s) => s.setVolume)
  const toggleSound = usePrefs((s) => s.toggleSound)

  const [open, setOpen] = useState(false)
  const [anchor, setAnchor] = useState({ top: 0, left: 0, maxHeight: 0 })
  const wrapRef = useRef<HTMLDivElement | null>(null)
  const triggerRef = useRef<HTMLButtonElement | null>(null)
  const dialogRef = useRef<HTMLDivElement | null>(null)
  const styles = SURFACE_STYLES[surface]

  // 浮层挂在 body 上，位置只能按触发按钮的视口矩形手算：右对齐触发按钮，
  // 水平钳在 [8, 视口宽 - 浮层宽 - 8]，到底部放不下时翻到按钮上方。
  const place = useCallback(() => {
    const trigger = triggerRef.current
    if (!trigger) return
    const rect = trigger.getBoundingClientRect()
    const dialog = dialogRef.current
    const width = dialog?.offsetWidth || POPOVER_WIDTH
    // 窗口本身比浮层还矮时，限制高度并在浮层内滚动，别让底部选项跑到屏幕外。
    const maxHeight = Math.max(160, window.innerHeight - POPOVER_GAP * 2)
    const height = Math.min(dialog?.offsetHeight ?? 0, maxHeight)
    const maxLeft = Math.max(POPOVER_GAP, window.innerWidth - width - POPOVER_GAP)
    const left = Math.min(Math.max(POPOVER_GAP, rect.right - width), maxLeft)
    const below = rect.bottom + POPOVER_GAP
    const above = rect.top - height - POPOVER_GAP
    let top = below
    if (height > 0 && below + height > window.innerHeight - POPOVER_GAP) {
      // 下方放不下就翻到按钮上方；上方也放不下时贴视口顶部并靠内部滚动。
      top = above >= POPOVER_GAP ? above : POPOVER_GAP
    }
    top = Math.min(Math.max(POPOVER_GAP, top), Math.max(POPOVER_GAP, window.innerHeight - height - POPOVER_GAP))
    setAnchor({ top, left, maxHeight })
  }, [])

  // 首次打开时浮层尚未挂载，提交后量到真实高度再定位一次。
  useLayoutEffect(() => {
    if (open) place()
  }, [open, place])

  useEffect(() => {
    if (!open) return
    const onPointerDown = (event: MouseEvent | TouchEvent) => {
      const target = event.target as Node
      // 触发器与浮层分属两棵子树，两边都要放行，点击才算“内部”。
      if (wrapRef.current?.contains(target) || dialogRef.current?.contains(target)) return
      setOpen(false)
    }
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") setOpen(false)
    }
    document.addEventListener("mousedown", onPointerDown)
    document.addEventListener("touchstart", onPointerDown)
    document.addEventListener("keydown", onKeyDown)
    // 捕获阶段监听滚动，页内任何可滚动祖先移动时都能跟上。
    document.addEventListener("scroll", place, true)
    window.addEventListener("resize", place)
    return () => {
      document.removeEventListener("mousedown", onPointerDown)
      document.removeEventListener("touchstart", onPointerDown)
      document.removeEventListener("keydown", onKeyDown)
      document.removeEventListener("scroll", place, true)
      window.removeEventListener("resize", place)
    }
  }, [open, place])

  const showChess = gameId === "chess" || gameId === undefined
  const showXiangqi = gameId === "xiangqi" || gameId === undefined
  // 同一套绒桌配色用于四款牌类游戏。
  const showTable = gameId === undefined || gameId === "guandan" || gameId === "doudizhu" || gameId === "texas_holdem" || gameId === "mahjong"
  const tableTitle = gameId === undefined ? "牌桌配色（掼蛋 / 斗地主 / 德扑 / 麻将）" : "牌桌配色"

  return (
    <div className="flex items-center gap-1.5" ref={wrapRef}>
      <button
        type="button"
        aria-label="切换音效"
        aria-pressed={soundEnabled}
        title={soundEnabled ? "音效已开启" : "音效已关闭"}
        onClick={() => {
          const next = !soundEnabled
          toggleSound()
          if (next) playSound("card_select")
        }}
        className={`inline-flex h-8 w-8 items-center justify-center rounded-md border transition-colors ${
          soundEnabled ? styles.base : styles.muted
        }`}
      >
        <SpeakerIcon muted={!soundEnabled} />
      </button>

      <button
        type="button"
        ref={triggerRef}
        aria-label="外观与配色"
        aria-expanded={open}
        aria-haspopup="dialog"
        title="外观与配色"
        onClick={() => {
          setOpen((value) => !value)
          playSound("card_select")
        }}
        className={`inline-flex h-8 items-center gap-1 rounded-md border px-2 text-xs transition-colors ${open ? styles.active : styles.base}`}
      >
        <PaletteIcon />
        <span className="hidden sm:inline">外观</span>
      </button>

      {open &&
        createPortal(
          <div
            ref={dialogRef}
            role="dialog"
            aria-label="外观与配色"
            style={{ top: anchor.top, left: anchor.left, width: POPOVER_WIDTH, maxHeight: anchor.maxHeight || undefined }}
            className="fixed z-[60] overflow-y-auto rounded-xl border border-gray-200 bg-white p-3 text-left shadow-2xl"
          >
            <div className="space-y-3">
              <OptionRow<UiTheme>
                title="页面主题"
                value={uiTheme}
                onSelect={(key) => {
                  setUiTheme(key)
                  playSound("card_select")
                }}
                options={UI_THEME_KEYS.map((key) => ({
                  key,
                  label: UI_THEMES[key].label,
                  dot: UI_THEMES[key].swatch,
                  alt: UI_THEMES[key].accent,
                }))}
              />

              {showChess && (
                <OptionRow<ChessBoardTheme>
                  title="国际象棋棋盘配色"
                  value={chessBoardTheme}
                  onSelect={(key) => {
                    setChessBoardTheme(key)
                    playSound("chess_move")
                  }}
                  options={CHESS_THEME_KEYS.map((key) => ({
                    key,
                    label: CHESS_THEMES[key].label,
                    dot: CHESS_THEMES[key].light,
                    alt: CHESS_THEMES[key].dark,
                  }))}
                />
              )}

              {showXiangqi && (
                <OptionRow<XiangqiBoardTheme>
                  title="中国象棋棋盘配色"
                  value={xiangqiBoardTheme}
                  onSelect={(key) => {
                    setXiangqiBoardTheme(key)
                    playSound("xiangqi_move")
                  }}
                  options={XIANGQI_THEME_KEYS.map((key) => ({
                    key,
                    label: XIANGQI_THEMES[key].label,
                    dot: XIANGQI_THEMES[key].board,
                    alt: XIANGQI_THEMES[key].line,
                  }))}
                />
              )}

              {showTable && (
                <OptionRow<GuandanTableTheme>
                  title={tableTitle}
                  value={guandanTableTheme}
                  onSelect={(key) => {
                    setGuandanTableTheme(key)
                    playSound("card_play")
                  }}
                  options={GUANDAN_THEME_KEYS.map((key) => ({
                    key,
                    label: GUANDAN_THEMES[key].label,
                    dot: GUANDAN_THEMES[key].swatch,
                    alt: GUANDAN_THEMES[key].rim,
                  }))}
                />
              )}

              <div className="space-y-2 border-t border-gray-100 pt-3">
                <div className="text-[11px] font-medium tracking-wide text-gray-500">音效与音量</div>
                <label className="flex items-center gap-2 text-xs text-gray-700">
                  <input
                    type="checkbox"
                    checked={soundEnabled}
                    onChange={(event) => {
                      setSoundEnabled(event.target.checked)
                      if (event.target.checked) playSound("card_select")
                    }}
                    className="h-3.5 w-3.5 accent-blue-600"
                  />
                  <span>启用音效</span>
                </label>
                <div className="flex items-center gap-2">
                  <input
                    type="range"
                    min={0}
                    max={100}
                    step={1}
                    value={Math.round(volume * 100)}
                    aria-label="音量"
                    onChange={(event) => {
                      const next = Number(event.target.value) / 100
                      setVolume(next)
                    }}
                    onPointerUp={() => {
                      if (soundEnabled) playSound("card_select")
                    }}
                    className="h-1.5 flex-1 cursor-pointer accent-blue-600"
                  />
                  <span className="w-9 text-right text-[11px] tabular-nums text-gray-500">{Math.round(volume * 100)}%</span>
                </div>
                <div className="flex gap-1.5">
                  <button
                    type="button"
                    onClick={() => playSound("chess_move")}
                    className="rounded-md border border-gray-200 bg-white px-2 py-1 text-[11px] text-gray-700 hover:bg-gray-50"
                  >
                    试听落子
                  </button>
                  <button
                    type="button"
                    onClick={() => playSound("card_bomb")}
                    className="rounded-md border border-gray-200 bg-white px-2 py-1 text-[11px] text-gray-700 hover:bg-gray-50"
                  >
                    试听炸弹
                  </button>
                </div>
              </div>
            </div>
          </div>,
          document.body,
        )}
    </div>
  )
}
