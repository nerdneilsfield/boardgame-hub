import { PlayingCardRow } from "../games/doudizhu/DoudizhuTable"
import type { HoldemCard } from "../games/holdem/model"
import { Card, Rules, Section } from "./LearnContent"

let cardSeq = 0
const c = (suit: HoldemCard["suit"], rank: number): HoldemCard => {
  cardSeq += 1
  return { id: cardSeq, suit, rank }
}

function Hand({ cards }: { cards: HoldemCard[] }) {
  return <PlayingCardRow cards={cards} size="mini" overlap="[&>*:not(:first-child)]:-ml-3" />
}

const RANKINGS: { name: string; en: string; cards: HoldemCard[]; note: string }[] = [
  {
    name: "皇家同花顺",
    en: "Royal Flush",
    cards: [c("H", 14), c("H", 13), c("H", 12), c("H", 11), c("H", 10)],
    note: "同花色的 10-J-Q-K-A，德州扑克最高牌型；出现概率极低。",
  },
  {
    name: "同花顺",
    en: "Straight Flush",
    cards: [c("S", 9), c("S", 8), c("S", 7), c("S", 6), c("S", 5)],
    note: "五张同花色的连续牌；先比顺子顶端点数，花色不分大小。",
  },
  {
    name: "四条",
    en: "Four of a Kind",
    cards: [c("S", 9), c("H", 9), c("D", 9), c("C", 9), c("H", 13)],
    note: "四张同点数 + 一张踢脚牌；先比四条点数，再比踢脚。",
  },
  {
    name: "葫芦",
    en: "Full House",
    cards: [c("S", 8), c("H", 8), c("D", 8), c("C", 5), c("S", 5)],
    note: "三条 + 一对；先比三条点数，再比对子点数。",
  },
  {
    name: "同花",
    en: "Flush",
    cards: [c("H", 14), c("H", 11), c("H", 8), c("H", 6), c("H", 3)],
    note: "五张同花色、不要求连续；从最大单牌开始逐张比较。",
  },
  {
    name: "顺子",
    en: "Straight",
    cards: [c("S", 10), c("H", 9), c("D", 8), c("C", 7), c("S", 6)],
    note: "五张连续点数；A 既能接 K 作最大，也能作 1 接 2-3-4-5。",
  },
  {
    name: "三条",
    en: "Three of a Kind",
    cards: [c("S", 12), c("H", 12), c("D", 12), c("C", 7), c("S", 3)],
    note: "三张同点数 + 两张踢脚；先比三条，再比踢脚。",
  },
  {
    name: "两对",
    en: "Two Pair",
    cards: [c("S", 14), c("H", 14), c("D", 13), c("C", 13), c("S", 4)],
    note: "两组对子 + 一张踢脚；先比大对，再比小对，最后比踢脚。",
  },
  {
    name: "一对",
    en: "One Pair",
    cards: [c("S", 11), c("H", 11), c("D", 14), c("C", 7), c("S", 2)],
    note: "一对 + 三张踢脚；先比对子，再按踢脚顺序比较。",
  },
  {
    name: "高牌",
    en: "High Card",
    cards: [c("S", 14), c("H", 13), c("D", 9), c("C", 6), c("S", 3)],
    note: "没有任何组合时，依次比较五张单牌的大小。",
  },
]

const BOARD = [c("S", 12), c("H", 9), c("D", 4), c("C", 13), c("S", 2)]
const HOLE = [c("S", 14), c("S", 11)]

const STREETS: { name: string; en: string; count: number; note: string }[] = [
  { name: "翻前", en: "Preflop", count: 0, note: "每人先发 2 张底牌；盲注就位后，从大盲左手边的第一位（UTG）开始行动。只剩两人时按钮位先行动。" },
  { name: "翻牌", en: "Flop", count: 3, note: "桌面翻开 3 张公共牌；所有仍在牌局的玩家依次过牌、下注、跟注或加注。" },
  { name: "转牌", en: "Turn", count: 4, note: "再翻第 4 张公共牌；底池继续增长，听牌与成牌开始拉开差距。" },
  { name: "河牌", en: "River", count: 5, note: "最后一张公共牌；本轮结束后不再发牌，进入摊牌。" },
  { name: "摊牌", en: "Showdown", count: 5, note: "仍留在牌局的玩家亮出底牌，用“底牌 + 公共牌”中最好的 5 张比大小。" },
]

const TIPS: string[] = [
  "起手牌与位置：前位只玩高对、AK/AQ 同花这类强牌；按钮位（庄位）行动最晚、信息最多，可以适当放宽。",
  "底池赔率入门：跟注额 ÷（当前底池 + 跟注额）。假设当前底池 100、你需要跟注 20，赔率 = 20 ÷ 120 ≈ 16.7%；听牌胜率高于它才值得继续。",
  "控制情绪、少跟弱牌：输掉一个大池后不要立刻用边缘牌追损，先按位置与牌力回到正常范围，长期才不会漏筹码。",
]

export function HoldemGuide({ compact }: { compact?: boolean }) {
  return (
    <div>
      <Section title="十种牌型阶梯" compact={compact}>
        <p className="mb-2 text-sm text-gray-600">从最强到最弱；摊牌时按阶梯逐级比较，同一牌型再比点数与踢脚。</p>
        <ol className="space-y-2">
          {RANKINGS.map((item, index) => (
            <li
              key={item.name}
              data-hand-rank={index + 1}
              data-hand-name={item.name}
              className={`flex flex-wrap items-center gap-3 rounded-xl border px-3 py-2 ${
                index === 0
                  ? "border-amber-400 bg-gradient-to-r from-amber-100 via-yellow-50 to-white shadow-sm"
                  : index === 1 || index === 2
                    ? "border-amber-200 bg-amber-50/60"
                    : "border-gray-200 bg-white"
              } ${compact ? "gap-2 px-2 py-1.5" : ""}`}
            >
              <span
                className={`flex h-7 w-7 shrink-0 items-center justify-center rounded-full text-xs font-black text-white ${
                  index === 0 ? "bg-gradient-to-br from-amber-500 to-rose-500" : index === 1 || index === 2 ? "bg-amber-600" : "bg-stone-700"
                }`}
              >
                {index + 1}
              </span>
              <div className="w-24 shrink-0">
                <p className="text-sm font-semibold text-gray-900">{item.name}</p>
                <p className="text-[10px] uppercase tracking-wider text-gray-400">{item.en}</p>
              </div>
              <Hand cards={item.cards} />
              <p className={`text-xs text-gray-600 ${compact ? "" : "md:ml-auto md:max-w-[16rem]"}`}>{item.note}</p>
            </li>
          ))}
        </ol>
      </Section>

      <Section title="四条街与下注流程" compact={compact}>
        <div className={`grid gap-2 ${compact ? "" : "md:grid-cols-5"}`}>
          {STREETS.map((street, index) => (
            <Card key={street.name} compact={compact} className={index === STREETS.length - 1 ? "border-emerald-200 bg-emerald-50/70" : undefined}>
              <div className="flex items-baseline justify-between gap-2">
                <p className="text-sm font-semibold text-gray-900">
                  {index + 1}. {street.name}
                </p>
                <span className="text-[10px] uppercase tracking-wider text-gray-400">{street.en}</span>
              </div>
              <div className="mt-2 flex min-h-[52px] items-start">
                {street.count === 0 ? (
                  <Hand cards={HOLE} />
                ) : (
                  <Hand cards={BOARD.slice(0, street.count)} />
                )}
              </div>
              <p className="mt-2 text-xs text-gray-600">{street.note}</p>
            </Card>
          ))}
        </div>
      </Section>

      <Section title="庄位、盲注与边池" compact={compact}>
        <div className={`grid gap-3 ${compact ? "" : "md:grid-cols-3"}`}>
          <Card compact={compact}>
            <p className="text-sm font-semibold text-gray-900">庄位 D 与行动顺序</p>
            <div className="mt-2 flex flex-wrap items-center gap-2 text-xs">
              <span className="inline-flex h-6 w-6 items-center justify-center rounded-full bg-gray-900 font-mono font-bold text-white">D</span>
              <span className="rounded bg-sky-100 px-1.5 py-0.5 font-semibold text-sky-700">SB 小盲</span>
              <span className="rounded bg-amber-100 px-1.5 py-0.5 font-semibold text-amber-800">BB 大盲</span>
            </div>
            <p className="mt-2 text-xs text-gray-600">
              庄位翻后最后行动，位置优势最大。盲注每手轮转一位：小盲通常为 1/2 个大盲，大盲为最低入场额。
            </p>
          </Card>
          <Card compact={compact}>
            <p className="text-sm font-semibold text-gray-900">两人单挑的特殊规则</p>
            <ul className="mt-1.5 space-y-1 text-xs text-gray-700">
              <li>只剩两名玩家时，按钮位同时下小盲，翻前第一个行动。</li>
              <li>翻牌之后改为大盲先行动，按钮位后行动，保持位置优势。</li>
              <li>摊牌时也从翻后先行动的一方开始亮牌。</li>
            </ul>
          </Card>
          <Card compact={compact} className="border-amber-200 bg-amber-50">
            <p className="text-sm font-semibold text-gray-900">边池 Side Pot</p>
            <ul className="mt-1.5 space-y-1 text-xs text-amber-950">
              <li>短筹码全下后，主池只计入他能覆盖的部分。</li>
              <li>其余深筹码额外投入形成边池，只有参与了该边池的玩家能争夺。</li>
              <li>短筹码即使牌最大，也只能赢主池，不能分边池。</li>
            </ul>
            <div className="mt-2 flex flex-wrap gap-1">
              <span className="rounded-full bg-amber-300 px-2 py-0.5 text-[10px] font-semibold text-amber-950">主池 240</span>
              <span className="rounded-full bg-emerald-600 px-2 py-0.5 text-[10px] font-semibold text-white">边池 160</span>
            </div>
          </Card>
        </div>
      </Section>

      <Section title="新手实战三技巧" compact={compact}>
        <Rules compact={compact} items={TIPS} />
      </Section>
    </div>
  )
}
