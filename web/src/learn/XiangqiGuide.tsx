import { useMemo, useState, type ReactNode } from "react"
import type { XiangqiColor, XiangqiPiece } from "../games/xiangqi/model"
import { Card, Legend, PiecePicker, Rules, Section } from "./LearnContent"

const COLS = 9
const ROWS = 10
const CELL = 10
const PAD = 4
const WIDTH = COLS * CELL + PAD * 2
const HEIGHT = ROWS * CELL + PAD * 2
const PIECE_R = 4.2

/** 坐标：file 0–8 从左到右，rank 0–9 从红方底线向上；红方在下。 */
type Sq = { file: number; rank: number }
type Kind = "k" | "a" | "b" | "n" | "r" | "c" | "p"
type Board = Record<string, XiangqiPiece>

const RED_GLYPH: Record<Kind, string> = { k: "帥", a: "仕", b: "相", n: "馬", r: "車", c: "炮", p: "兵" }
const BLACK_GLYPH: Record<Kind, string> = { k: "将", a: "士", b: "象", n: "马", r: "车", c: "炮", p: "卒" }

const key = (f: number, r: number) => `${f},${r}`
const inBoard = (f: number, r: number) => f >= 0 && f < COLS && r >= 0 && r < ROWS
const inPalace = (f: number, r: number, red: boolean) => f >= 3 && f <= 5 && (red ? r >= 0 && r <= 2 : r >= 7 && r <= 9)
const crossedRiver = (red: boolean, r: number) => (red ? r >= 5 : r <= 4)

type Mark = { to: Sq; capture?: boolean; blocked?: "leg" | "eye" }

/** 计算红方某棋子的合法走法；返回被别住/塞住的方向用于红色标注。 */
function movesFor(piece: XiangqiPiece, from: Sq, board: Board): { moves: Mark[]; blocked: Sq[] } {
  const red = piece.color === "r"
  const dir = red ? 1 : -1
  const moves: Mark[] = []
  const blocked: Sq[] = []
  const at = (f: number, r: number) => board[key(f, r)]
  const tryGo = (f: number, r: number) => {
    if (!inBoard(f, r)) return
    const target = at(f, r)
    if (target?.color === piece.color) return
    moves.push({ to: { file: f, rank: r }, capture: !!target })
  }
  const slide = (df: number, dr: number) => {
    let f = from.file + df
    let r = from.rank + dr
    for (; inBoard(f, r); f += df, r += dr) {
      const target = at(f, r)
      if (!target) {
        moves.push({ to: { file: f, rank: r } })
      } else {
        if (target.color !== piece.color) moves.push({ to: { file: f, rank: r }, capture: true })
        return
      }
    }
  }

  switch (piece.kind) {
    case "k":
      for (const [df, dr] of [[0, 1], [0, -1], [1, 0], [-1, 0]] as const) {
        const f = from.file + df!
        const r = from.rank + dr!
        if (inPalace(f, r, red)) tryGo(f, r)
      }
      break
    case "a":
      for (const [df, dr] of [[1, 1], [1, -1], [-1, 1], [-1, -1]] as const) {
        const f = from.file + df!
        const r = from.rank + dr!
        if (inPalace(f, r, red)) tryGo(f, r)
      }
      break
    case "b": {
      for (const [df, dr] of [[2, 2], [2, -2], [-2, 2], [-2, -2]] as const) {
        const f = from.file + df!
        const r = from.rank + dr!
        // 不过河
        if (crossedRiver(red, r)) continue
        // 塞象眼：田字中心有子则不能走
        if (at(from.file + df! / 2, from.rank + dr! / 2)) {
          blocked.push({ file: from.file + df! / 2, rank: from.rank + dr! / 2 })
          continue
        }
        tryGo(f, r)
      }
      break
    }
    case "n": {
      for (const [df, dr, lf, lr] of [
        [1, 2, 0, 1],
        [-1, 2, 0, 1],
        [1, -2, 0, -1],
        [-1, -2, 0, -1],
        [2, 1, 1, 0],
        [2, -1, 1, 0],
        [-2, 1, -1, 0],
        [-2, -1, -1, 0],
      ] as const) {
        const leg = { file: from.file + lf!, rank: from.rank + lr! }
        if (at(leg.file, leg.rank)) {
          blocked.push(leg) // 别马腿
          continue
        }
        tryGo(from.file + df!, from.rank + dr!)
      }
      break
    }
    case "r":
      slide(1, 0)
      slide(-1, 0)
      slide(0, 1)
      slide(0, -1)
      break
    case "c": {
      for (const [df, dr] of [[1, 0], [-1, 0], [0, 1], [0, -1]] as const) {
        let f = from.file + df!
        let r = from.rank + dr!
        let screen = false
        for (; inBoard(f, r); f += df!, r += dr!) {
          const target = at(f, r)
          if (!screen) {
            if (!target) moves.push({ to: { file: f, rank: r } }) // 空位直线走
            else screen = true // 第一个子是炮架
          } else if (target) {
            if (target.color !== piece.color) moves.push({ to: { file: f, rank: r }, capture: true }) // 隔山打子
            break
          }
        }
      }
      break
    }
    case "p": {
      tryGo(from.file, from.rank + dir)
      // 过河后可横走，不能后退
      if (crossedRiver(red, from.rank)) {
        tryGo(from.file + 1, from.rank)
        tryGo(from.file - 1, from.rank)
      }
      break
    }
  }
  return { moves, blocked }
}

const P = (kind: Kind, color: XiangqiColor): XiangqiPiece => ({ kind, color }) as XiangqiPiece

/** 每种棋子的示例局面：主题红棋位于中心附近，配少量黑子演示吃子与阻挡。 */
const LAYOUTS: Record<Kind, { subject: Sq; board: Board }> = {
  k: {
    subject: { file: 4, rank: 1 },
    board: { [key(4, 1)]: P("k", "r"), [key(3, 0)]: P("a", "r"), [key(5, 2)]: P("p", "b") },
  },
  a: {
    subject: { file: 4, rank: 1 },
    board: { [key(4, 1)]: P("a", "r"), [key(3, 2)]: P("p", "b") },
  },
  b: {
    // 黑卒在 (3,3) 塞住左上方向的象眼
    subject: { file: 4, rank: 2 },
    board: { [key(4, 2)]: P("b", "r"), [key(3, 3)]: P("p", "b"), [key(6, 0)]: P("b", "r") },
  },
  n: {
    // 黑卒在 (4,5) 别住正上方两条马腿
    subject: { file: 4, rank: 4 },
    board: { [key(4, 4)]: P("n", "r"), [key(4, 5)]: P("p", "b"), [key(3, 5)]: P("p", "b") },
  },
  r: {
    subject: { file: 4, rank: 4 },
    board: { [key(4, 4)]: P("r", "r"), [key(4, 8)]: P("p", "b"), [key(1, 4)]: P("c", "b") },
  },
  c: {
    // 黑卒在 (4,6) 作炮架，黑将 (4,8) 可被打
    subject: { file: 4, rank: 2 },
    board: { [key(4, 2)]: P("c", "r"), [key(4, 6)]: P("p", "b"), [key(4, 8)]: P("k", "b"), [key(7, 2)]: P("p", "b") },
  },
  p: {
    // 过河兵 (4,5) 可进可横；未过河兵 (0,3) 只能进
    subject: { file: 4, rank: 5 },
    board: { [key(4, 5)]: P("p", "r"), [key(0, 3)]: P("p", "r"), [key(3, 5)]: P("p", "b") },
  },
}

const OPTIONS: { id: Kind; label: string }[] = [
  { id: "k", label: "帅/将" },
  { id: "a", label: "仕/士" },
  { id: "b", label: "相/象" },
  { id: "n", label: "马" },
  { id: "r", label: "车" },
  { id: "c", label: "炮" },
  { id: "p", label: "兵/卒" },
]

const PIECE_RULES: Record<Kind, { value: string; lines: string[] }> = {
  k: { value: "∞", lines: ["九宫内横直各一格，不能出宫。", "将帅不能在同一纵线上直接照面（飞将），中间无子时走成照面为非法。"] },
  a: { value: "2", lines: ["九宫内斜走一格，不能出宫，是保卫将帅的最后一道防线。"] },
  b: { value: "2", lines: ["走「田」字：斜两格，田字中心（象眼）有子则被塞住。", "不能过河，全程留在己方半场。"] },
  n: { value: "4", lines: ["走「日」字，与马腿方向相邻的交叉点有子则被别住（别马腿）。", "开局宜早出马，与炮配合构成屏风马。"] },
  r: { value: "9", lines: ["横直任意距离，不能越子，是象棋中最强的子。", "开局尽早出车，占领要道（如巡河车、过河车）。"] },
  c: { value: "4.5", lines: ["走法与车相同，但吃子必须恰好隔一个棋子（炮架）。", "开局常架中炮（当头炮）直接威胁对方中卒。"] },
  p: { value: "2（过河）", lines: ["过河前只能向前一格，不能横走。", "过河后可向前或横向走，仍不能后退；过河兵价值大增。"] },
}

function Disc({ piece, x, y }: { piece: XiangqiPiece; x: number; y: number }) {
  const red = piece.color === "r"
  return (
    <g transform={`translate(${x} ${y})`}>
      <circle r={PIECE_R} fill="#f5e6c8" stroke={red ? "#b91c1c" : "#111827"} strokeWidth={0.5} />
      <circle r={PIECE_R - 0.9} fill="none" stroke={red ? "#b91c1c" : "#111827"} strokeWidth={0.25} />
      <text
        textAnchor="middle"
        dominantBaseline="central"
        fontSize={5.2}
        fontWeight={700}
        fill={red ? "#b91c1c" : "#111827"}
        style={{ fontFamily: '"Noto Serif SC", "Songti SC", "STKaiti", "KaiTi", serif' }}
      >
        {(red ? RED_GLYPH : BLACK_GLYPH)[piece.kind as Kind] ?? piece.kind}
      </text>
    </g>
  )
}

function Grid() {
  const stroke = "#5b4636"
  const sw = 0.22
  const px = (f: number) => PAD + f * CELL
  const py = (r: number) => PAD + (ROWS - 1 - r) * CELL
  const lines: ReactNode[] = []
  for (let r = 0; r < ROWS; r += 1) lines.push(<line key={`h${r}`} x1={px(0)} y1={py(r)} x2={px(8)} y2={py(r)} stroke={stroke} strokeWidth={sw} />)
  for (let c = 0; c < COLS; c += 1) {
    if (c === 0 || c === 8) lines.push(<line key={`v${c}`} x1={px(c)} y1={py(0)} x2={px(c)} y2={py(9)} stroke={stroke} strokeWidth={sw} />)
    else {
      lines.push(<line key={`vt${c}`} x1={px(c)} y1={py(0)} x2={px(c)} y2={py(5)} stroke={stroke} strokeWidth={sw} />)
      lines.push(<line key={`vb${c}`} x1={px(c)} y1={py(4)} x2={px(c)} y2={py(9)} stroke={stroke} strokeWidth={sw} />)
    }
  }
  for (const [r0, r1] of [[0, 2], [7, 9]] as const) {
    lines.push(<line key={`p1-${r0}`} x1={px(3)} y1={py(r0)} x2={px(5)} y2={py(r1)} stroke={stroke} strokeWidth={sw} />)
    lines.push(<line key={`p2-${r0}`} x1={px(5)} y1={py(r0)} x2={px(3)} y2={py(r1)} stroke={stroke} strokeWidth={sw} />)
  }
  lines.push(<rect x={px(0) - 0.6} y={py(9) - 0.6} width={8 * CELL + 1.2} height={9 * CELL + 1.2} fill="none" stroke={stroke} strokeWidth={0.5} />)
  const riverY = (py(4) + py(5)) / 2
  lines.push(
    <text key="rl" x={px(2)} y={riverY} textAnchor="middle" dominantBaseline="central" fontSize={4} fill="#6b5343" letterSpacing={1.5} style={{ fontFamily: '"Noto Serif SC", "Songti SC", "STKaiti", serif' }}>
      楚 河
    </text>,
    <text key="rr" x={px(6)} y={riverY} textAnchor="middle" dominantBaseline="central" fontSize={4} fill="#6b5343" letterSpacing={1.5} style={{ fontFamily: '"Noto Serif SC", "Songti SC", "STKaiti", serif' }}>
      汉 界
    </text>,
  )
  return <g>{lines}</g>
}

export function XiangqiGuide({ compact }: { compact?: boolean }) {
  const [kind, setKind] = useState<Kind>("n")
  const { subject, board } = LAYOUTS[kind]
  const piece = board[key(subject.file, subject.rank)]!
  const { moves, blocked } = useMemo(() => movesFor(piece, subject, board), [piece, subject, board])
  const px = (f: number) => PAD + f * CELL
  const py = (r: number) => PAD + (ROWS - 1 - r) * CELL

  return (
    <div>
      <Section
        title="棋子走法演示"
        compact={compact}
        aside={
          <Legend
            items={[
              { color: "bg-teal-400", label: "可走" },
              { color: "bg-amber-400", label: "可吃" },
              { color: "bg-red-500", label: "被别/塞住" },
            ]}
          />
        }
      >
        <PiecePicker options={OPTIONS} value={kind} onChange={setKind} compact={compact} />
        <div className={`mt-3 grid gap-4 ${compact ? "" : "md:grid-cols-[minmax(0,300px)_1fr]"}`}>
          <svg viewBox={`0 0 ${WIDTH} ${HEIGHT}`} className={`block w-full select-none ${compact ? "max-w-[240px]" : "max-w-[300px]"}`} role="img" aria-label="中国象棋演示棋盘">
            <rect x={0} y={0} width={WIDTH} height={HEIGHT} rx={1.5} fill="#f0d9b5" />
            <Grid />
            <circle cx={px(subject.file)} cy={py(subject.rank)} r={PIECE_R + 0.8} fill="#f6f669" opacity={0.6} />
            {moves.map((m) =>
              m.capture ? (
                <g key={`c${m.to.file}-${m.to.rank}`}>
                  <circle cx={px(m.to.file)} cy={py(m.to.rank)} r={PIECE_R + 0.7} fill="#f59e0b" opacity={0.5} />
                  <circle cx={px(m.to.file)} cy={py(m.to.rank)} r={PIECE_R + 0.7} fill="none" stroke="#b45309" strokeWidth={0.5} />
                </g>
              ) : (
                <circle key={`m${m.to.file}-${m.to.rank}`} cx={px(m.to.file)} cy={py(m.to.rank)} r={2.4} fill="#14b8a6" opacity={0.9} />
              ),
            )}
            {blocked.map((b) => (
              <g key={`b${b.file}-${b.rank}`}>
                <rect x={px(b.file) - 2.6} y={py(b.rank) - 2.6} width={5.2} height={5.2} fill="#dc2626" opacity={0.85} rx={0.8} />
                <text x={px(b.file)} y={py(b.rank)} textAnchor="middle" dominantBaseline="central" fontSize={3.6} fill="#fff" fontWeight={700}>
                  ✕
                </text>
              </g>
            ))}
            {Object.entries(board).map(([k, p]) => {
              const [f, r] = k.split(",").map(Number)
              return <Disc key={k} piece={p} x={px(f!)} y={py(r!)} />
            })}
          </svg>
          <div>
            <p className={`font-semibold text-gray-900 ${compact ? "text-sm" : ""}`}>子力参考：<span className="text-teal-700">{PIECE_RULES[kind].value}</span></p>
            <Rules items={PIECE_RULES[kind].lines} compact={compact} />
            <div className={`mt-2 space-y-1 text-gray-600 ${compact ? "text-xs" : "text-xs"}`}>
              {kind === "n" && <p>示例中黑卒分别别住上方与左上两条马腿（红 ✕），所以这两个方向走不了。</p>}
              {kind === "b" && <p>示例中黑卒塞住左上方向的象眼，该方向不能飞；象也不能过河。</p>}
              {kind === "c" && <p>示例中黑卒是炮架：炮可沿直线走到任意空点，但只有隔着一个子的黑将可以吃。</p>}
              {kind === "p" && <p>示例中过河兵（中间）可进可横；左侧未过河兵只能前进。</p>}
              {kind === "k" && <p>将帅只能在九宫内走一格，且不能与对方将帅直接照面。</p>}
            </div>
          </div>
        </div>
      </Section>

      <Section title="胜负判定与常见误区" compact={compact}>
        <Card compact={compact} className="border-red-200 bg-red-50">
          <p className="font-semibold text-red-800">困毙判负，不是和棋！</p>
          <p className="mt-1 text-sm text-red-900">无合法走法的一方直接判负（困毙）。国际象棋的「逼和」是和棋，两者完全不同——很多国象玩家初学象棋会在这里犯错。</p>
        </Card>
        <div className="mt-3">
          <Rules
            compact={compact}
            items={[
              <>被将军而无法解除为<b>将死</b>，判负。</>,
              <>禁止<b>长将</b>：连续不断将军而不吃子，判负。</>,
              <>走子后造成己方被将军或与对方将帅<b>照面</b>（飞将）均为非法着法，不能走出。</>,
            ]}
          />
        </div>
      </Section>

      <Section title="新手入门要点" compact={compact}>
        <Rules
          compact={compact}
          items={[
            <>子力参考：车 9、炮 4.5、马 4、过河兵 2、士象 2。</>,
            <>开局尽早出车，占领要道；马炮配合保护中卒。</>,
            <>常见开局：<b>当头炮</b>（炮架中线，进攻犀利）、<b>屏风马</b>（双马护中卒，稳健）、<b>飞相局</b>（先固中路，后发制人）。</>,
          ]}
        />
      </Section>
    </div>
  )
}
