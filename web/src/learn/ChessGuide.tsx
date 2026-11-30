import { useMemo, useState } from "react"
import { Piece, type PieceKind } from "../games/chess/Piece"
import { Card, Legend, PiecePicker, Rules, Section } from "./LearnContent"

const CELL = 45
const BOARD = 8 * CELL
const FILES = "abcdefgh"

/** 演示板上固定摆放的示例棋子：主题白棋位于 SUBJECT[kind]，另有己方与对方棋子用来说明阻挡与吃子。 */
type Demo = Record<string, { kind: PieceKind; color: "w" | "b" }>

/** 每种棋子的主题格。 */
const SUBJECT: Record<PieceKind, string> = { k: "d4", q: "d4", r: "d4", b: "d4", n: "d4", p: "d4" }

/** 每种棋子对应的示例局面，让同一套走法计算自然展示阻挡、吃子、兵的两步与斜吃。 */
const LAYOUTS: Record<PieceKind, Demo> = {
  k: { d4: { kind: "k", color: "w" }, c5: { kind: "p", color: "b" }, e3: { kind: "p", color: "w" } },
  q: { d4: { kind: "q", color: "w" }, f6: { kind: "n", color: "b" }, d7: { kind: "p", color: "b" }, f4: { kind: "p", color: "w" }, d2: { kind: "p", color: "w" } },
  r: { d4: { kind: "r", color: "w" }, d7: { kind: "p", color: "b" }, d2: { kind: "p", color: "w" }, g4: { kind: "n", color: "b" }, b4: { kind: "p", color: "w" } },
  b: { d4: { kind: "b", color: "w" }, f6: { kind: "p", color: "b" }, b6: { kind: "n", color: "b" }, f2: { kind: "p", color: "w" }, c3: { kind: "p", color: "w" } },
  n: { d4: { kind: "n", color: "w" }, e6: { kind: "p", color: "b" }, f5: { kind: "b", color: "b" }, c6: { kind: "p", color: "w" } },
  // 主题白兵在 d4；e5 的黑兵演示普通斜吃；
  // e4 的黑兵刚从 e7 跳两格与 d4 并排，用来演示吃过路兵（目标格 e3 为空但可吃）。
  p: { d4: { kind: "p", color: "w" }, e4: { kind: "p", color: "b" }, e5: { kind: "n", color: "b" } },
}

function sq(file: number, rank: number): string {
  return FILES[file]! + (rank + 1)
}
function parse(s: string): { file: number; rank: number } {
  return { file: FILES.indexOf(s[0]!), rank: Number(s[1]) - 1 }
}

type Move = { to: string; capture: boolean; note?: string }

/** 计算某个棋子的伪合法走法（不考虑将军），用于演示板高亮。 */
function movesFor(kind: PieceKind, from: string, board: Demo): Move[] {
  const { file: f, rank: r } = parse(from)
  const at = (file: number, rank: number) => board[sq(file, rank)]
  const out: Move[] = []
  const push = (file: number, rank: number, note?: string) => {
    if (file < 0 || file > 7 || rank < 0 || rank > 7) return
    const target = at(file, rank)
    if (target?.color === "w") return // 己方棋子阻挡
    out.push({ to: sq(file, rank), capture: !!target, note })
  }
  const slide = (df: number, dr: number) => {
    let file = f + df
    let rank = r + dr
    for (; file >= 0 && file <= 7 && rank >= 0 && rank <= 7; file += df, rank += dr) {
      const target = at(file, rank)
      if (target?.color === "w") break
      out.push({ to: sq(file, rank), capture: !!target })
      if (target) break
    }
  }

  switch (kind) {
    case "k":
      for (const df of [-1, 0, 1]) for (const dr of [-1, 0, 1]) if (df || dr) push(f + df, r + dr)
      break
    case "q":
      for (const df of [-1, 0, 1]) for (const dr of [-1, 0, 1]) if (df || dr) slide(df, dr)
      break
    case "r":
      slide(1, 0)
      slide(-1, 0)
      slide(0, 1)
      slide(0, -1)
      break
    case "b":
      slide(1, 1)
      slide(1, -1)
      slide(-1, 1)
      slide(-1, -1)
      break
    case "n":
      for (const [df, dr] of [[1, 2], [2, 1], [2, -1], [1, -2], [-1, -2], [-2, -1], [-2, 1], [-1, 2]] as const) push(f + df!, r + dr!)
      break
    case "p": {
      // 白兵：向前一格；起始横排可走两格；斜前方有黑子才可吃。
      if (!at(f, r + 1)) {
        push(f, r + 1, r === 1 ? "首步可走一格" : undefined)
        if (r === 1 && !at(f, r + 2)) push(f, r + 2, "起始可走两格")
      }
      for (const df of [-1, 1]) {
        const target = at(f + df, r + 1)
        if (target?.color === "b") {
          push(f + df, r + 1, "斜吃")
        } else if (!target && at(f + df, r)?.color === "b" && at(f + df, r)?.kind === "p") {
          // 吃过路兵：目标格为空，但旁边有刚跳两格的敌兵。
          push(f + df, r + 1, "吃过路兵")
        }
      }
      break
    }
  }
  return out
}

const PIECE_OPTIONS: { id: PieceKind; label: string }[] = [
  { id: "k", label: "王 K" },
  { id: "q", label: "后 Q" },
  { id: "r", label: "车 R" },
  { id: "b", label: "象 B" },
  { id: "n", label: "马 N" },
  { id: "p", label: "兵 P" },
]

const PIECE_RULES: Record<PieceKind, { value: string; lines: string[] }> = {
  k: {
    value: "∞",
    lines: ["横、直、斜各走一格，是全场唯一不能被换掉的子。", "不能走到被对方攻击的格子；王车易位是唯一一次走两格的机会。"],
  },
  q: { value: "9", lines: ["横、直、斜任意距离，不能越过任何棋子。", "子力最强，开局不宜过早出动，以免被追逐失先。"] },
  r: { value: "5", lines: ["横、直任意距离，不能越子。", "开局阶段被兵和马象挡住，通常在中局才发挥威力。"] },
  b: { value: "3", lines: ["斜线任意距离，不能越子；整局永远待在起始格颜色的斜线上。", "一方两象分别控制黑格与白格，共同覆盖全盘。"] },
  n: { value: "3", lines: ["走「日」字：直两格再横一格，可以越过其他棋子。", "是唯一能跳过别人的子，最适合开局抢占中心。"] },
  p: {
    value: "1",
    lines: ["只能向前走一格，不能后退；起始横排可走两格。", "吃子与走法不同：只能斜向前吃一格。", "抵达对方底线必须升变，通常升为后。"],
  },
}

export function ChessGuide({ compact }: { compact?: boolean }) {
  const [kind, setKind] = useState<PieceKind>("n")
  const board = LAYOUTS[kind]
  const moves = useMemo(() => movesFor(kind, SUBJECT[kind], board), [kind, board])

  return (
    <div>
      <Section
        title="棋子走法演示"
        compact={compact}
        aside={<Legend items={[{ color: "bg-teal-400", label: "可走" }, { color: "bg-amber-400", label: "可吃" }]} />}
      >
        <PiecePicker options={PIECE_OPTIONS} value={kind} onChange={setKind} compact={compact} />
        <div className={`mt-3 grid gap-4 ${compact ? "" : "md:grid-cols-[minmax(0,320px)_1fr]"}`}>
          <svg
            viewBox={`-8 -8 ${BOARD + 16} ${BOARD + 16}`}
            className={`block w-full select-none ${compact ? "max-w-[260px]" : "max-w-[320px]"}`}
            role="img"
            aria-label={`${PIECE_RULES[kind].lines[0]} 演示棋盘`}
          >
            <rect x={-8} y={-8} width={BOARD + 16} height={BOARD + 16} rx={6} fill="#6b4f3a" />
            {Array.from({ length: 64 }, (_, i) => {
              const col = i % 8
              const row = Math.floor(i / 8)
              return <rect key={i} x={col * CELL} y={row * CELL} width={CELL} height={CELL} fill={(col + row) % 2 === 0 ? "#f0d9b5" : "#b58863"} />
            })}
            {moves.map((m) => {
              const { file, rank } = parse(m.to)
              return m.capture ? (
                <g key={m.to}>
                  <rect x={file * CELL} y={(7 - rank) * CELL} width={CELL} height={CELL} fill="#f59e0b" opacity={0.55} rx={4} />
                  <circle cx={file * CELL + CELL / 2} cy={(7 - rank) * CELL + CELL / 2} r={7} fill="none" stroke="#b45309" strokeWidth={3} />
                </g>
              ) : (
                <g key={m.to}>
                  <circle cx={file * CELL + CELL / 2} cy={(7 - rank) * CELL + CELL / 2} r={8} fill="#14b8a6" opacity={0.85} />
                  {m.note && (
                    <text x={file * CELL + CELL / 2} y={(7 - rank) * CELL + CELL / 2 + 20} textAnchor="middle" fontSize={9} fill="#0f766e" fontWeight={700}>
                      {m.note}
                    </text>
                  )}
                </g>
              )
            })}
            {/* d4 高亮为起点 */}
            {(() => {
              const { file, rank } = parse(SUBJECT[kind])
              return <rect x={file * CELL} y={(7 - rank) * CELL} width={CELL} height={CELL} fill="#f6f669" opacity={0.6} />
            })()}
            {Object.entries(board).map(([square, piece]) => {
              const { file, rank } = parse(square)
              return (
                <g key={square} transform={`translate(${file * CELL} ${(7 - rank) * CELL})`}>
                  <Piece kind={piece.kind} color={piece.color} />
                </g>
              )
            })}
          </svg>
          <div>
            <p className={`font-semibold text-gray-900 ${compact ? "text-sm" : ""}`}>子力参考：<span className="text-teal-700">{PIECE_RULES[kind].value}</span></p>
            <Rules items={PIECE_RULES[kind].lines} compact={compact} />
            <p className={`mt-2 text-xs text-gray-500 ${compact ? "" : "text-sm"}`}>
              白棋位于 {SUBJECT[kind]}；青色圆点为可走格，琥珀色为可吃格
              {kind === "p" && "；e5 黑马为普通斜吃，e4 黑兵刚跳两格故可吃过路兵到 e3（首步两格见下方规则说明）"}。
            </p>
          </div>
        </div>
      </Section>

      <Section title="三大特殊规则" compact={compact}>
        <div className={`grid gap-3 ${compact ? "" : "md:grid-cols-3"}`}>
          <Card compact={compact}>
            <p className="font-semibold text-gray-900">王车易位</p>
            <p className="mt-1 text-gray-700">短易位 <b className="font-mono">O-O</b>（王 g1、车 f1），长易位 <b className="font-mono">O-O-O</b>（王 c1、车 d1）。两者视为王的一步棋。</p>
            <p className="mt-2 text-xs text-gray-500">条件：王与车都未动过、中间无子、王当前未被将军、王经过和到达的格子都不受攻击。</p>
          </Card>
          <Card compact={compact}>
            <p className="font-semibold text-gray-900">吃过路兵</p>
            <p className="mt-1 text-gray-700">对方兵从起始格走两格，与己方兵并排时，己方兵可在<b>下一手</b>斜进到它跳过的格并将其吃掉，就像它只走了一格。</p>
            <p className="mt-2 text-xs text-gray-500">机会只存在一手，错过即失效。</p>
          </Card>
          <Card compact={compact}>
            <p className="font-semibold text-gray-900">兵升变</p>
            <p className="mt-1 text-gray-700">兵抵达对方底线必须升变为后、车、象或马（不能不变），通常选后。</p>
            <p className="mt-2 text-xs text-gray-500">升变视为同一手棋；用兵吃子升变同样成立。</p>
          </Card>
        </div>
      </Section>

      <Section title="胜负与和棋" compact={compact}>
        <Rules
          compact={compact}
          items={[
            <>
              <b>将死</b>：王被将军且无法解除，判负。
            </>,
            <>
              <b>逼和</b>：未被将军但无任何合法着法，判<b>和棋</b>——这是国际象棋与中国象棋最大的差别之一。
            </>,
            <>同一局面三次重复、双方都无子力将死（如单王对单王）均判和棋。</>,
          ]}
        />
      </Section>

      <Section title="新手开局四原则" compact={compact}>
        <Rules
          compact={compact}
          items={[
            <>抢占中心：首步优先 <b className="font-mono">e4</b> 或 <b className="font-mono">d4</b>，用兵和马控制中央四格。</>,
            <>先出马象，再出车后：轻子先动，后不宜过早暴露。</>,
            <>尽早王车易位，把王移到安全位置。</>,
            <>避免同一棋子反复移动，每一步都争取发展新子。</>,
          ]}
        />
      </Section>
    </div>
  )
}
