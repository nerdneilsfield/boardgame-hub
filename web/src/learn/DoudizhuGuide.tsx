import { PlayingCardBack, PlayingCardRow } from "../games/doudizhu/DoudizhuTable"
import type { DoudizhuCard } from "../games/doudizhu/model"
import { Card, Rules, Section } from "./LearnContent"

let cardSeq = 0
const c = (suit: DoudizhuCard["suit"], rank: number): DoudizhuCard => {
  cardSeq += 1
  return { id: cardSeq, suit, rank }
}

function Hand({ cards }: { cards: DoudizhuCard[] }) {
  return <PlayingCardRow cards={cards} size="mini" overlap="[&>*:not(:first-child)]:-ml-3" />
}

const PATTERNS: { name: string; cards: DoudizhuCard[]; note: string }[] = [
  { name: "单张", cards: [c("S", 14)], note: "一张牌。单张顺序：大王 > 小王 > 2 > A > K > … > 3。" },
  { name: "对子", cards: [c("H", 9), c("S", 9)], note: "两张同点数；比较点数，不比花色。" },
  { name: "三带一", cards: [c("S", 7), c("H", 7), c("D", 7), c("C", 4)], note: "三张同点数 + 任意一张单牌。" },
  { name: "三带二", cards: [c("S", 8), c("H", 8), c("D", 8), c("C", 5), c("S", 5)], note: "三张同点数 + 一对。" },
  {
    name: "顺子",
    cards: [c("S", 6), c("H", 7), c("D", 8), c("C", 9), c("S", 10)],
    note: "至少 5 张连续单牌；2 与大小王不能进顺子。",
  },
  {
    name: "连对",
    cards: [c("S", 4), c("H", 4), c("D", 5), c("C", 5), c("S", 6), c("H", 6)],
    note: "至少 3 对连续点数，如 44-55-66。",
  },
  {
    name: "飞机带翅膀",
    cards: [c("S", 7), c("H", 7), c("D", 7), c("S", 8), c("H", 8), c("D", 8), c("C", 3), c("S", 4)],
    note: "两组以上连续三张，每组再带一张单牌或一对。",
  },
  {
    name: "四带二",
    cards: [c("S", 9), c("H", 9), c("D", 9), c("C", 9), c("S", 3), c("H", 5)],
    note: "四张同点数 + 两张单牌；也允许带两对。",
  },
  { name: "4 炸", cards: [c("S", 13), c("H", 13), c("D", 13), c("C", 13)], note: "四张同点数，可压过任何普通牌型。" },
  { name: "王炸", cards: [c("J", 16), c("J", 15)], note: "大王 + 小王，全场最大；出王炸倍数再翻。" },
]

const KITTY = [c("S", 12), c("H", 8), c("D", 3)]

export function DoudizhuGuide({ compact }: { compact?: boolean }) {
  return (
    <div>
      <Section title="基础流程速览" compact={compact}>
        <Rules
          compact={compact}
          items={[
            <>一副牌 54 张，三人各发 17 张，桌上留 3 张底牌。</>,
            <>叫分 1 / 2 / 3 分抢地主；叫到最高分的人拿到 3 张底牌，成为地主，一人对两位农民。</>,
            <>地主先出牌，按顺序轮转；出牌必须与上一手同牌型且更大，或者过牌。地主先出完牌即地主胜；两位农民都出完牌则农民胜。</>,
            <>底分 × 倍数决定输赢；每出一个炸弹或王炸翻一倍，春天 / 反春天再各翻一倍。</>,
          ]}
        />
        <div className={`mt-3 grid gap-3 ${compact ? "" : "md:grid-cols-2"}`}>
          <Card compact={compact} className="border-amber-200 bg-amber-50">
            <p className="mb-2 text-sm font-semibold text-gray-900">底牌：从暗到明</p>
            <div className="flex flex-wrap items-center gap-3">
              <div>
                <p className="mb-1 text-[11px] text-gray-600">叫分阶段</p>
                <div className="flex gap-1">
                  {[0, 1, 2].map((i) => (
                    <PlayingCardBack key={i} size="mini" />
                  ))}
                </div>
              </div>
              <span className="text-lg text-amber-700" aria-hidden>
                →
              </span>
              <div>
                <p className="mb-1 text-[11px] text-gray-600">地主确定后</p>
                <Hand cards={KITTY} />
              </div>
            </div>
            <p className="mt-2 text-xs text-amber-900">地主拿到底牌后共 20 张；两位农民仍各 17 张，但信息上处于暗牌优势。</p>
          </Card>
          <Card compact={compact}>
            <p className="mb-2 text-sm font-semibold text-gray-900">一人对两人</p>
            <div className="flex flex-wrap items-center gap-2 text-xs">
              <span className="rounded-full bg-amber-300 px-2 py-0.5 font-semibold text-amber-950">地主 👑</span>
              <span className="text-gray-400">vs</span>
              <span className="rounded-full bg-emerald-600 px-2 py-0.5 font-semibold text-white">农民</span>
              <span className="rounded-full bg-emerald-600 px-2 py-0.5 font-semibold text-white">农民</span>
            </div>
            <p className="mt-2 text-xs text-gray-600">两位农民是队友，合作目标只有一个：让其中一位农民先出完牌。地主则要抢先走完自己的 20 张。</p>
          </Card>
        </div>
      </Section>

      <Section title="全部关键牌型" compact={compact}>
        <p className="mb-2 text-sm text-gray-600">
          “带牌”牌的牌型只比主体部分：例如三带一比三张的点数，不看所带的单牌。
        </p>
        <div className={`grid gap-3 ${compact ? "" : "md:grid-cols-2"}`}>
          {PATTERNS.map((pattern) => (
            <Card key={pattern.name} compact={compact} className={pattern.name.includes("炸") ? "border-rose-200 bg-rose-50/60" : undefined}>
              <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
                <p className="w-24 shrink-0 text-sm font-semibold text-gray-900">{pattern.name}</p>
                <Hand cards={pattern.cards} />
              </div>
              <p className="mt-2 text-xs text-gray-600">{pattern.note}</p>
            </Card>
          ))}
        </div>
      </Section>

      <Section title="大小、炸弹与倍数" compact={compact}>
        <div className={`grid gap-3 ${compact ? "" : "md:grid-cols-3"}`}>
          <Card compact={compact}>
            <p className="text-sm font-semibold text-gray-900">单牌大小</p>
            <div className="mt-2 flex flex-wrap items-center gap-1 text-xs text-gray-800">
              {["大王", "小王", "2", "A", "K", "Q", "J", "10", "9", "8", "7", "6", "5", "4", "3"].map((label, i, list) => (
                <span key={label} className="inline-flex items-center gap-1">
                  <span className={`rounded px-1.5 py-0.5 ${label.includes("王") ? "bg-rose-100 font-semibold text-rose-800" : label === "2" ? "bg-amber-100 font-semibold text-amber-900" : "bg-gray-50"}`}>
                    {label}
                  </span>
                  {i < list.length - 1 && <span className="text-gray-400">›</span>}
                </span>
              ))}
            </div>
            <p className="mt-2 text-xs text-gray-600">花色不分大小；同牌型只比点数，或比顺子 / 连对的最大一张。</p>
          </Card>
          <Card compact={compact}>
            <p className="text-sm font-semibold text-gray-900">炸弹与王炸</p>
            <ul className="mt-1.5 space-y-1 text-xs text-gray-700">
              <li>四张同点数为炸弹，可压任何普通牌型。</li>
              <li>炸弹之间比点数；王炸（大王 + 小王）最大，压过所有炸弹。</li>
              <li className="pt-1 font-semibold text-rose-700">每出一个炸弹或王炸，倍数 ×2。</li>
            </ul>
          </Card>
          <Card compact={compact} className="border-amber-200 bg-amber-50">
            <p className="text-sm font-semibold text-gray-900">春天 / 反春天</p>
            <ul className="mt-1.5 space-y-1 text-xs text-amber-950">
              <li><b>春天：</b>地主出完牌时两位农民一张未出，倍数 ×2。</li>
              <li><b>反春天：</b>农民获胜且地主只出过一手牌，倍数 ×2。</li>
              <li className="pt-1">最终得分 = 底分 × 倍数，地主与两位农民各按胜负结算。</li>
            </ul>
          </Card>
        </div>
      </Section>

      <Section title="新手实战三技巧" compact={compact}>
        <Rules
          compact={compact}
          items={[
            <>地主先控顶牌：手上最大的 2、王和炸弹不要随手交出去，先用小牌试探，把出牌权留在自己手里。</>,
            <>农民分工要清楚：靠近地主出牌顺位的一家负责守门，尽量拦地主的小牌；另一家学会放行，队友领出时不要抢，必要时用大牌送队友先走。</>,
            <>记大王、小王、2 与断张：记住还没出现的大牌和某个点数已经断了几张，就能判断对手是否藏着炸弹，决定要不要顶、要不要让。</>,
          ]}
        />
      </Section>
    </div>
  )
}
