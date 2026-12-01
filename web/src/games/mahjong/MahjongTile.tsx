import { useId, type ReactNode } from "react"
import {
  KIND_EAST,
  KIND_FLOWER_BASE,
  KIND_GREEN,
  KIND_NORTH,
  KIND_RED,
  KIND_WHITE,
  SUIT_HONOR,
  SUIT_MAN,
  SUIT_PIN,
  SUIT_SOU,
  isFlower,
  numOf,
  suitOf,
  tileName,
  type MahjongTile as MahjongTileData,
} from "./model"

/** 牌面尺寸：手牌 / 牌河 / 副露 / 迷你（教程与浮窗）。 */
export type MahjongTileSize = "hand" | "river" | "meld" | "mini"

const PX: Record<MahjongTileSize, { w: number; h: number }> = {
  hand: { w: 58, h: 81 },
  river: { w: 36, h: 50 },
  meld: { w: 32, h: 45 },
  mini: { w: 24, h: 33 },
}

const RADIUS: Record<MahjongTileSize, number> = { hand: 6, river: 4, meld: 4, mini: 3 }

const CN_DIGITS = ["一", "二", "三", "四", "五", "六", "七", "八", "九"]
const HONOR_CHARS: Record<number, string> = {
  [KIND_EAST]: "东",
  [KIND_EAST + 1]: "南",
  [KIND_EAST + 2]: "西",
  [KIND_NORTH]: "北",
  [KIND_WHITE]: "白",
  [KIND_GREEN]: "發",
  [KIND_RED]: "中",
}
const FLOWER_CHARS = ["春", "夏", "秋", "冬", "梅", "兰", "菊", "竹"]
const FLOWER_TONES = ["#15803d", "#dc2626", "#d97706", "#2563eb", "#db2777", "#7c3aed", "#b45309", "#047857"]

const SERIF = '"Noto Serif SC", "Songti SC", "STKaiti", "KaiTi", serif'
const PIN_TONES = ["#dc2626", "#15803d", "#1d4ed8"]

interface FaceProps {
  tile?: MahjongTileData | null
  kind?: number
  red?: boolean
  size?: MahjongTileSize
  /** 横置旋转（立直宣言牌 / 鸣牌来源牌）。 */
  sideways?: boolean
  /** 半透明灰显（不可选或不合法）。 */
  dimmed?: boolean
  /** 选中抬起。 */
  selected?: boolean
  /** 最近弃牌高亮框。 */
  latest?: boolean
  /** 已被鸣走的弃牌，弱化区分。 */
  claimed?: boolean
  /** 战术辅助小圆点。 */
  recommended?: boolean
  onClick?: () => void
  className?: string
  title?: string
}

/** 纯内联 SVG 的精致麻将牌面：零外部图片、离线高清、任何主题不反色。 */
export function MahjongTile({
  tile,
  kind: kindProp,
  red: redProp,
  size = "hand",
  sideways = false,
  dimmed = false,
  selected = false,
  latest = false,
  claimed = false,
  recommended = false,
  onClick,
  className = "",
  title,
}: FaceProps) {
  const uid = useId().replace(/[^a-zA-Z0-9]/g, "")
  const kind = tile ? tile.kind : (kindProp ?? 0)
  const red = tile ? tile.red === true : redProp === true
  const label = tileName(kind, red)
  const dims = PX[size]
  const interactive = !!onClick

  const wrapperW = sideways ? dims.h : dims.w
  const wrapperH = sideways ? dims.w : dims.h

  const face = (
    <svg viewBox="0 0 60 84" width="100%" height="100%" preserveAspectRatio="none" role="img" aria-label={label}>
      <defs>
        <linearGradient id={`ivory-${uid}`} x1="0" y1="0" x2="0.35" y2="1">
          <stop offset="0" stopColor="#ffffff" />
          <stop offset="0.55" stopColor="#fffdf7" />
          <stop offset="1" stopColor="#f3ecdb" />
        </linearGradient>
        <linearGradient id={`gloss-${uid}`} x1="0" y1="0" x2="0.7" y2="1">
          <stop offset="0" stopColor="#ffffff" stopOpacity="0.85" />
          <stop offset="0.4" stopColor="#ffffff" stopOpacity="0.18" />
          <stop offset="1" stopColor="#ffffff" stopOpacity="0" />
        </linearGradient>
        <radialGradient id={`dora-${uid}`} cx="50%" cy="50%" r="60%">
          <stop offset="0" stopColor="#ef4444" stopOpacity="0.42" />
          <stop offset="1" stopColor="#ef4444" stopOpacity="0" />
        </radialGradient>
      </defs>
      <rect x="1.5" y="1.5" width="57" height="81" rx="4.5" fill="none" stroke="#e4d8bb" strokeWidth="1" />
      <rect x="3.5" y="3.5" width="53" height="77" rx="3" fill={`url(#ivory-${uid})`} />
      {red && <circle cx="30" cy="42" r="30" fill={`url(#dora-${uid})`} />}
      {renderFace(kind, red)}
      <path d="M3.5 3.5 h53 v30 l-53 14 Z" fill={`url(#gloss-${uid})`} opacity="0.5" />
      {red && (
        <g data-dora="true">
          <circle cx="50" cy="12" r="6" fill="#ef4444" opacity="0.9" />
          <circle cx="50" cy="12" r="3.4" fill="#fff" opacity="0.92" />
          <circle cx="50" cy="12" r="1.4" fill="#ef4444" />
          <circle cx="10" cy="72" r="2.6" fill="#ef4444" opacity="0.85" />
        </g>
      )}
    </svg>
  )

  const inner = (
    <span
      className="pointer-events-none block"
      style={
        sideways
          ? { position: "absolute", left: (wrapperW - dims.w) / 2, top: (wrapperH - dims.h) / 2, width: dims.w, height: dims.h, transform: "rotate(90deg)" }
          : { display: "block", width: "100%", height: "100%" }
      }
    >
      {face}
    </span>
  )

  const tone = selected
    ? "border-amber-400 ring-2 ring-amber-400 shadow-lg"
    : latest
      ? "border-amber-500 ring-2 ring-amber-500/70 shadow-md"
      : claimed
        ? "border-stone-300/80 opacity-55 shadow-none"
        : dimmed
          ? "border-stone-300 opacity-45 shadow-none"
          : "border-stone-300 shadow-sm"

  const classes = `relative inline-block select-none overflow-hidden align-middle ${tone} ${
    interactive ? "cursor-pointer transition-transform duration-150 hover:-translate-y-1" : ""
  } ${selected ? "-translate-y-2" : ""} ${className}`

  const body = (
    <>
      {inner}
      {recommended && (
        <span
          className="absolute right-0.5 top-0.5 z-10 block h-2 w-2 rounded-full bg-gradient-to-br from-emerald-400 to-amber-400 shadow-[0_0_6px_rgba(16,185,129,0.9)] ring-1 ring-white"
          data-assist="tile-dot"
          aria-hidden
        />
      )}
    </>
  )

  const style = { width: wrapperW, height: wrapperH, borderRadius: RADIUS[size], borderWidth: 1, borderStyle: "solid" as const }
  if (interactive) {
    return (
      <button
        type="button"
        onClick={onClick}
        aria-label={label}
        aria-pressed={selected}
        title={title ?? label}
        data-tile-face="true"
        data-tile-id={tile?.id}
        data-tile-kind={kind}
        data-tile-red={red ? "true" : undefined}
        className={classes}
        style={style}
      >
        {body}
      </button>
    )
  }
  return (
    <span data-tile-face="true" data-tile-id={tile?.id} data-tile-kind={kind} data-tile-red={red ? "true" : undefined} className={classes} style={style} title={title ?? label}>
      {body}
    </span>
  )
}

/** 牌背：玉绿竹背。 */
export function MahjongTileBack({ size = "hand", dimmed = false, className = "" }: { size?: MahjongTileSize; dimmed?: boolean; className?: string }) {
  const uid = useId().replace(/[^a-zA-Z0-9]/g, "")
  const dims = PX[size]
  const back = (
    <svg viewBox="0 0 60 84" width="100%" height="100%" preserveAspectRatio="none" role="img" aria-label="牌背">
      <defs>
        <linearGradient id={`jade-${uid}`} x1="0" y1="0" x2="0.4" y2="1">
          <stop offset="0" stopColor="#3f9f7c" />
          <stop offset="0.5" stopColor="#1f7a5c" />
          <stop offset="1" stopColor="#0f5a44" />
        </linearGradient>
        <linearGradient id={`jade-gloss-${uid}`} x1="0" y1="0" x2="0.8" y2="1">
          <stop offset="0" stopColor="#ffffff" stopOpacity="0.35" />
          <stop offset="1" stopColor="#ffffff" stopOpacity="0" />
        </linearGradient>
      </defs>
      <rect x="3" y="3" width="54" height="78" rx="4" fill={`url(#jade-${uid})`} />
      <rect x="7" y="7" width="46" height="70" rx="3" fill="none" stroke="#0b4534" strokeWidth="1.2" opacity="0.7" />
      <g stroke="#0b4534" strokeWidth="1.1" opacity="0.55" strokeLinecap="round">
        <line x1="30" y1="10" x2="30" y2="74" />
        {[18, 30, 42, 54, 66].map((y) => (
          <line key={y} x1="11" y1={y} x2="49" y2={y} />
        ))}
      </g>
      <g fill="#0b4534" opacity="0.5">
        {[
          [18, 30],
          [42, 30],
          [30, 12],
          [30, 66],
        ].map(([x, y]) => (
          <rect key={`${x}-${y}`} x={x - 1.4} y={y - 1.4} width="2.8" height="2.8" rx="0.8" transform={`rotate(45 ${x} ${y})`} />
        ))}
      </g>
      <path d="M3 3 h54 v34 l-54 12 Z" fill={`url(#jade-gloss-${uid})`} />
    </svg>
  )
  return (
    <span
      className={`relative inline-block select-none align-middle ${dimmed ? "opacity-45" : ""} ${className}`}
      style={{ width: dims.w, height: dims.h, borderRadius: RADIUS[size], borderWidth: 1, borderStyle: "solid", borderColor: "#0b4534" }}
      data-tile-back="true"
    >
      <span className="pointer-events-none block" style={{ display: "block", width: "100%", height: "100%" }}>
        {back}
      </span>
    </span>
  )
}

function renderFace(kind: number, red: boolean): ReactNode {
  const suit = suitOf(kind)
  if (suit === SUIT_MAN) return <ManFace num={numOf(kind)} red={red} />
  if (suit === SUIT_PIN) return <PinFace num={numOf(kind)} />
  if (suit === SUIT_SOU) return <SouFace num={numOf(kind)} />
  if (suit === SUIT_HONOR) return <HonorFace kind={kind} />
  if (isFlower(kind)) return <FlowerFace char={FLOWER_CHARS[kind - KIND_FLOWER_BASE] ?? "花"} tone={FLOWER_TONES[kind - KIND_FLOWER_BASE] ?? "#15803d"} />
  return null
}

function ManFace({ num, red }: { num: number; red: boolean }) {
  const ink = red ? "#c81e1e" : "#1f2937"
  return (
    <>
      <text x="30" y="36" textAnchor="middle" fontSize="30" fontWeight="700" fill={ink} fontFamily={SERIF} data-man-digit="true">
        {CN_DIGITS[num - 1] ?? ""}
      </text>
      <text x="30" y="72" textAnchor="middle" fontSize="25" fontWeight="700" fill={red ? "#9f1239" : "#b91c1c"} fontFamily={SERIF} data-man-char="true">
        萬
      </text>
    </>
  )
}

/** 筒子：n 个同心圆饼的经典排布。 */
function PinFace({ num }: { num: number }) {
  const dots = pinLayout(num)
  return (
    <>
      {dots.map((d, i) => {
        const tone = PIN_TONES[i % PIN_TONES.length] ?? "#dc2626"
        if (num === 1) {
          return (
            <g key={i}>
              <circle cx={d.x} cy={d.y} r={d.r} fill={tone} />
              <circle cx={d.x} cy={d.y} r={d.r * 0.72} fill="#fffdf7" />
              <circle cx={d.x} cy={d.y} r={d.r * 0.46} fill={tone} />
              <circle cx={d.x} cy={d.y} r={d.r * 0.2} fill="#fffdf7" />
            </g>
          )
        }
        return (
          <g key={i}>
            <circle cx={d.x} cy={d.y + 0.4} r={d.r} fill="#00000022" />
            <circle cx={d.x} cy={d.y} r={d.r} fill={tone} />
            <circle cx={d.x} cy={d.y} r={d.r * 0.6} fill="#fffdf7" />
            <circle cx={d.x} cy={d.y} r={d.r * 0.3} fill={tone} />
          </g>
        )
      })}
    </>
  )
}

/** 索子：1 索飞鸟，2–9 翠竹条。 */
function SouFace({ num }: { num: number }) {
  if (num === 1) return <BirdEmblem />
  return (
    <>
      {souLayout(num).map((d, i) => (
        <Bamboo key={i} cx={d.x} cy={d.y} h={d.h} />
      ))}
    </>
  )
}

function Bamboo({ cx, cy, h }: { cx: number; cy: number; h: number }) {
  const half = h / 2
  const w = Math.max(3.6, h * 0.4)
  return (
    <g>
      <rect x={cx - w / 2} y={cy - half + 0.6} width={w} height={h} rx={w / 2} fill="#166534" opacity="0.35" />
      <rect x={cx - w / 2} y={cy - half} width={w} height={h} rx={w / 2} fill="#15803d" />
      <rect x={cx - w * 0.22} y={cy - half + 1} width={w * 0.44} height={h - 2} rx={w * 0.22} fill="#86efac" opacity="0.85" />
      {[-half * 0.42, half * 0.42].map((dy) => (
        <rect key={dy} x={cx - w / 2} y={cy + dy - 1} width={w} height={2} rx={1} fill="#065f46" opacity="0.8" />
      ))}
    </g>
  )
}

/** 1 索的翠绿飞鸟 / 竹徽。 */
function BirdEmblem() {
  return (
    <g data-sou-bird="true">
      <path d="M30 12 C36 20 42 24 48 22 C44 30 36 32 30 30 C24 32 16 30 12 22 C18 24 24 20 30 12 Z" fill="#166534" />
      <path d="M30 18 C34 24 38 27 42 26 C38 31 33 32 30 31 C26 32 21 31 17 26 C21 27 26 24 30 18 Z" fill="#4ade80" opacity="0.75" />
      <ellipse cx="30" cy="46" rx="11" ry="14" fill="#15803d" />
      <ellipse cx="30" cy="46" rx="7" ry="10" fill="#86efac" opacity="0.85" />
      <circle cx="30" cy="28" r="5" fill="#166534" />
      <circle cx="31.6" cy="27" r="1.3" fill="#fffdf7" />
      <path d="M35 29 L41 30 L35 31.5 Z" fill="#d97706" />
      <path d="M30 60 C30 66 28 70 25 74 M30 60 C30 66 32 70 35 74" stroke="#166534" strokeWidth="2.4" fill="none" strokeLinecap="round" />
      <path d="M21 62 C25 60 35 60 39 62" stroke="#166534" strokeWidth="2" fill="none" strokeLinecap="round" />
    </g>
  )
}

function HonorFace({ kind }: { kind: number }) {
  const char = HONOR_CHARS[kind] ?? ""
  const isWhite = kind === KIND_WHITE
  if (isWhite) {
    return (
      <g data-dragon="white">
        <rect x="12" y="15" width="36" height="54" rx="3" fill="none" stroke="#1d4ed8" strokeWidth="3" />
        <rect x="17" y="20" width="26" height="44" rx="2" fill="none" stroke="#3b82f6" strokeWidth="1.4" />
        <path d="M20 26 L40 58 M40 26 L20 58" stroke="#93c5fd" strokeWidth="1" opacity="0.5" />
      </g>
    )
  }
  const fill = kind === KIND_GREEN ? "#15803d" : "#c81e1e"
  return (
    <text x="30" y="57" textAnchor="middle" fontSize="42" fontWeight="700" fill={fill} fontFamily={SERIF} data-honor="true">
      {char}
    </text>
  )
}

function FlowerFace({ char, tone }: { char: string; tone: string }) {
  return (
    <g data-flower="true">
      {Array.from({ length: 8 }, (_, i) => {
        const angle = (i * Math.PI) / 4
        return <ellipse key={i} cx={30 + Math.cos(angle) * 15} cy={40 + Math.sin(angle) * 15} rx="6" ry="9" fill={tone} opacity="0.35" transform={`rotate(${(angle * 180) / Math.PI} ${30 + Math.cos(angle) * 15} ${40 + Math.sin(angle) * 15})`} />
      })}
      <circle cx="30" cy="40" r="15" fill={tone} opacity="0.92" />
      <circle cx="30" cy="40" r="12" fill="none" stroke="#fffdf7" strokeWidth="0.9" opacity="0.7" />
      <text x="30" y="41" textAnchor="middle" dominantBaseline="central" fontSize="15" fontWeight="700" fill="#fffdf7" fontFamily={SERIF}>
        {char}
      </text>
      <text x="30" y="72" textAnchor="middle" fontSize="11" fill={tone} fontFamily={SERIF} opacity="0.7">
        花
      </text>
    </g>
  )
}

interface Dot {
  x: number
  y: number
  r: number
}

function pinLayout(n: number): Dot[] {
  switch (n) {
    case 1:
      return [{ x: 30, y: 42, r: 19 }]
    case 2:
      return [
        { x: 30, y: 27, r: 12 },
        { x: 30, y: 57, r: 12 },
      ]
    case 3:
      return [
        { x: 17, y: 24, r: 10 },
        { x: 30, y: 42, r: 10 },
        { x: 43, y: 60, r: 10 },
      ]
    case 4:
      return [
        { x: 19, y: 26, r: 10 },
        { x: 41, y: 26, r: 10 },
        { x: 19, y: 58, r: 10 },
        { x: 41, y: 58, r: 10 },
      ]
    case 5:
      return [
        { x: 18, y: 24, r: 9 },
        { x: 42, y: 24, r: 9 },
        { x: 30, y: 42, r: 9 },
        { x: 18, y: 60, r: 9 },
        { x: 42, y: 60, r: 9 },
      ]
    case 6:
      return [
        { x: 19, y: 22, r: 9 },
        { x: 41, y: 22, r: 9 },
        { x: 19, y: 42, r: 9 },
        { x: 41, y: 42, r: 9 },
        { x: 19, y: 62, r: 9 },
        { x: 41, y: 62, r: 9 },
      ]
    case 7:
      return [
        { x: 16, y: 20, r: 7.5 },
        { x: 30, y: 20, r: 7.5 },
        { x: 44, y: 20, r: 7.5 },
        { x: 20, y: 48, r: 9 },
        { x: 40, y: 48, r: 9 },
        { x: 20, y: 66, r: 9 },
        { x: 40, y: 66, r: 9 },
      ]
    case 8:
      return [
        { x: 20, y: 20, r: 8 },
        { x: 40, y: 20, r: 8 },
        { x: 20, y: 36, r: 8 },
        { x: 40, y: 36, r: 8 },
        { x: 20, y: 52, r: 8 },
        { x: 40, y: 52, r: 8 },
        { x: 20, y: 68, r: 8 },
        { x: 40, y: 68, r: 8 },
      ]
    case 9:
    default:
      return [
        { x: 16, y: 22, r: 8 },
        { x: 30, y: 22, r: 8 },
        { x: 44, y: 22, r: 8 },
        { x: 16, y: 42, r: 8 },
        { x: 30, y: 42, r: 8 },
        { x: 44, y: 42, r: 8 },
        { x: 16, y: 62, r: 8 },
        { x: 30, y: 62, r: 8 },
        { x: 44, y: 62, r: 8 },
      ]
  }
}

function souLayout(n: number): { x: number; y: number; h: number }[] {
  switch (n) {
    case 2:
      return [
        { x: 30, y: 26, h: 22 },
        { x: 30, y: 58, h: 22 },
      ]
    case 3:
      return [
        { x: 30, y: 22, h: 20 },
        { x: 18, y: 58, h: 20 },
        { x: 42, y: 58, h: 20 },
      ]
    case 4:
      return [
        { x: 19, y: 27, h: 20 },
        { x: 41, y: 27, h: 20 },
        { x: 19, y: 59, h: 20 },
        { x: 41, y: 59, h: 20 },
      ]
    case 5:
      return [
        { x: 18, y: 24, h: 18 },
        { x: 42, y: 24, h: 18 },
        { x: 30, y: 42, h: 18 },
        { x: 18, y: 60, h: 18 },
        { x: 42, y: 60, h: 18 },
      ]
    case 6:
      return [
        { x: 19, y: 22, h: 18 },
        { x: 41, y: 22, h: 18 },
        { x: 19, y: 42, h: 18 },
        { x: 41, y: 42, h: 18 },
        { x: 19, y: 62, h: 18 },
        { x: 41, y: 62, h: 18 },
      ]
    case 7:
      return [
        { x: 30, y: 18, h: 16 },
        { x: 19, y: 40, h: 16 },
        { x: 41, y: 40, h: 16 },
        { x: 19, y: 60, h: 16 },
        { x: 41, y: 60, h: 16 },
        { x: 19, y: 76, h: 12 },
        { x: 41, y: 76, h: 12 },
      ]
    case 8:
      return [
        { x: 20, y: 18, h: 15 },
        { x: 40, y: 18, h: 15 },
        { x: 20, y: 34, h: 15 },
        { x: 40, y: 34, h: 15 },
        { x: 20, y: 50, h: 15 },
        { x: 40, y: 50, h: 15 },
        { x: 20, y: 66, h: 15 },
        { x: 40, y: 66, h: 15 },
      ]
    case 9:
    default:
      return [
        { x: 16, y: 20, h: 15 },
        { x: 30, y: 20, h: 15 },
        { x: 44, y: 20, h: 15 },
        { x: 16, y: 42, h: 15 },
        { x: 30, y: 42, h: 15 },
        { x: 44, y: 42, h: 15 },
        { x: 16, y: 64, h: 15 },
        { x: 30, y: 64, h: 15 },
        { x: 44, y: 64, h: 15 },
      ]
  }
}


