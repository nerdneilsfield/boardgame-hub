import { useState } from "react"
import { isRedSuit, rankLabel, suitGlyph, type GuandanCard } from "../games/guandan/model"
import { Card, Rules, Section } from "./LearnContent"

const LEVEL = 10 // 示例级牌：打 10，红桃 10 为逢人配

const c = (suit: GuandanCard["suit"], rank: number): GuandanCard => ({ id: suit.charCodeAt(0) * 100 + rank, deck: 0, suit, rank })

/**
 * 迷你扑克牌：与牌桌一致的面子。
 * 普通牌：花色 + 点数 + 级牌金环；逢人配另加金色「配」标。
 * 大小王：不使用 🃏 表情，改为「♛ / ♕」王冠 + 竖排「大王 / 小王」胶囊标。
 */
function CardFace({ card, level, tag }: { card: GuandanCard; level?: boolean; tag?: string }) {
  const red = isRedSuit(card.suit)
  // 王牌直接按 suit/rank 判定，不依赖 rankLabel 的返回文案。
  const joker = card.suit === "J"
  const bigJoker = joker && card.rank === 16
  const label = rankLabel(card.rank)
  return (
    <span
      data-card-face={joker ? (bigJoker ? "big-joker" : "small-joker") : "rank"}
      className={`relative inline-flex h-14 w-10 shrink-0 flex-col items-center justify-center rounded-md border bg-white shadow-sm ${
        joker
          ? bigJoker
            ? "border-rose-300 ring-1 ring-rose-300/70"
            : "border-slate-300 ring-1 ring-slate-300/80"
          : level
            ? "border-amber-400 ring-1 ring-amber-300"
            : "border-gray-300"
      }`}
    >
      {joker ? (
        <>
          <span
            className={`pointer-events-none absolute inset-0 rounded-md bg-gradient-to-b ${
              bigJoker ? "from-rose-50 via-white to-amber-50" : "from-indigo-50/60 via-white to-slate-50"
            }`}
            aria-hidden="true"
          />
          <span
            className={`pointer-events-none absolute inset-0 flex items-center justify-center text-xl font-bold ${
              bigJoker ? "text-rose-500/35" : "text-indigo-500/30"
            }`}
            aria-hidden="true"
          >
            {bigJoker ? "♛" : "♕"}
          </span>
          <span
            className={`absolute left-1/2 top-1 -translate-x-1/2 rounded-sm px-0.5 py-1 text-[8px] font-semibold leading-none tracking-[0.1em] shadow-sm ${
              bigJoker
                ? "bg-gradient-to-b from-rose-600 to-amber-600 text-amber-50"
                : "bg-gradient-to-b from-slate-700 to-indigo-800 text-slate-100"
            }`}
            style={{ writingMode: "vertical-rl" }}
          >
            {bigJoker ? "大王" : "小王"}
          </span>
        </>
      ) : (
        <>
          <span className={`text-[11px] leading-none ${red ? "text-red-600" : "text-gray-900"}`}>{suitGlyph(card.suit)}</span>
          <span className={`text-base font-bold leading-tight ${red ? "text-red-600" : "text-gray-900"}`}>{label}</span>
        </>
      )}
      {tag && (
        <span className="absolute -right-1.5 -top-1.5 rounded-sm bg-amber-400 px-1 text-[10px] font-bold text-amber-950 shadow">
          {tag}
        </span>
      )}
    </span>
  )
}

function Hand({ cards, levelRank = LEVEL, tagWild }: { cards: GuandanCard[]; levelRank?: number; tagWild?: boolean }) {
  return (
    <div className="flex flex-wrap gap-1">
      {cards.map((card, i) => (
        <CardFace
          key={`${card.suit}${card.rank}-${i}`}
          card={card}
          level={card.rank === levelRank && card.suit !== "J"}
          tag={tagWild && card.suit === "H" && card.rank === levelRank ? "配" : undefined}
        />
      ))}
    </div>
  )
}

const NORMAL_PATTERNS: { name: string; alt?: string; cards: GuandanCard[]; note: string }[] = [
  { name: "单张", cards: [c("S", 14)], note: "单张比大小；级牌仅次于大小王。" },
  { name: "对子", cards: [c("H", 9), c("S", 9)], note: "两张同点数。" },
  { name: "三同张", cards: [c("H", 7), c("S", 7), c("D", 7)], note: "三张同点数。" },
  { name: "三带二", alt: "夯", cards: [c("H", 8), c("S", 8), c("D", 8), c("C", 4), c("S", 4)], note: "三同张 + 一对，五张一起出。" },
  {
    name: "顺子",
    cards: [c("H", 10), c("S", 11), c("D", 12), c("C", 13), c("H", 14)],
    note: "五张连续单牌，A 可连 2-5 或 10-A，但不能跨过 A（如 QKA23 不合法）。",
  },
  { name: "三连对", alt: "木板", cards: [c("H", 3), c("S", 3), c("D", 4), c("C", 4), c("H", 5), c("S", 5)], note: "三对连续点数。" },
  { name: "二连三", alt: "钢板", cards: [c("H", 3), c("S", 3), c("D", 3), c("C", 4), c("H", 4), c("S", 4)], note: "两组连续三同张。" },
]

const BOMBS: { name: string; cards: GuandanCard[]; note: string }[] = [
  { name: "4 炸", cards: [c("S", 5), c("H", 5), c("D", 5), c("C", 5)], note: "四张同点数。" },
  { name: "5 炸", cards: [c("S", 6), c("H", 6), c("D", 6), c("C", 6), c("H", 10)], note: "五张（可借助逢人配）。" },
  { name: "同花顺", cards: [c("H", 7), c("H", 8), c("H", 9), c("H", 10), c("H", 11)], note: "五张同花连续，压过 5 炸。" },
  { name: "6 炸", cards: [c("S", 8), c("H", 8), c("D", 8), c("C", 8), c("H", 8), c("S", 8)], note: "六张同点数。" },
  { name: "7 炸", cards: [c("S", 9), c("H", 9), c("D", 9), c("C", 9), c("H", 9), c("S", 9), c("D", 9)], note: "七张。" },
  { name: "8 炸", cards: [c("S", 12), c("H", 12), c("D", 12), c("C", 12), c("H", 12), c("S", 12), c("D", 12), c("C", 12)], note: "八张，最大普通炸弹。" },
  { name: "天王炸", cards: [c("J", 16), c("J", 16), c("J", 15), c("J", 15)], note: "四大王四小王中任意四王组合，最大。" },
]

const WILD_EXAMPLES: { title: string; cards: GuandanCard[]; note: string }[] = [
  { title: "配同花顺", cards: [c("H", 3), c("H", 4), c("H", 5), c("H", 6), c("H", 10)], note: "红桃 10 当作红桃 7，补成 3-4-5-6-7 同花顺。" },
  { title: "配炸弹", cards: [c("S", 4), c("D", 4), c("C", 4), c("H", 10)], note: "红桃 10 当作 ♠4，凑成 4 炸。" },
  { title: "配钢板", cards: [c("S", 3), c("D", 3), c("C", 3), c("S", 4), c("D", 4), c("H", 10)], note: "红桃 10 当作 ♣4，凑成 33-44 钢板。" },
  { title: "配三带二", cards: [c("S", 7), c("D", 7), c("H", 10), c("C", 2), c("D", 2)], note: "红桃 10 当作第三张 7，组成 777 + 22。" },
]

const SINGLE_ORDER = ["大王", "小王", "级牌(10)", "A", "K", "Q", "J", "10", "9", "8", "7", "6", "5", "4", "3", "2"]

export function GuandanGuide({ compact }: { compact?: boolean }) {
  const [tab, setTab] = useState<"normal" | "bomb">("normal")

  return (
    <div>
      <Section title="基础规则速览" compact={compact}>
        <Rules
          compact={compact}
          items={[
            <>两副扑克共 108 张，4 人各 27 张；对家一队，<b className="text-red-700">红队 1·3 号</b> 对 <b className="text-blue-700">蓝队 2·4 号</b>。</>,
            <>
              级牌从 2 打到 A；当前级牌仅次于大小王。本页示例<b>打 10</b>，红桃 10 为逢人配。
            </>,
            <>出牌必须与上一手牌型相同且更大，否则过；连续三家都过则重新领出。</>,
          ]}
        />
      </Section>

      <Section title="逢人配（红桃级牌）" compact={compact}>
        <Card compact={compact} className="border-amber-200 bg-amber-50">
          <div className="flex flex-wrap items-center gap-3">
            <Hand cards={[c("H", LEVEL)]} tagWild />
            <p className="text-sm text-amber-900">
              红桃级牌可以当作<b>除大小王以外的任意一张牌</b>，用来组成同花顺、炸弹、钢板、三带二等。两张红桃级牌可一起用。
            </p>
          </div>
        </Card>
        <div className={`mt-3 grid gap-3 ${compact ? "" : "md:grid-cols-2"}`}>
          {WILD_EXAMPLES.map((ex) => (
            <Card key={ex.title} compact={compact}>
              <p className="mb-2 text-sm font-semibold text-gray-900">{ex.title}</p>
              <Hand cards={ex.cards} tagWild />
              <p className="mt-2 text-xs text-gray-600">{ex.note}</p>
            </Card>
          ))}
        </div>
      </Section>

      <Section title="牌型与大小层级" compact={compact}>
        <div className="mb-3 inline-flex rounded-md border border-gray-300 bg-white p-0.5" role="tablist">
          {(
            [
              ["normal", "普通牌型"],
              ["bomb", "炸弹体系"],
            ] as const
          ).map(([id, label]) => (
            <button
              key={id}
              type="button"
              role="tab"
              aria-selected={tab === id}
              onClick={() => setTab(id)}
              className={`rounded px-3 py-1 text-sm font-medium ${tab === id ? "bg-blue-600 text-white" : "text-gray-600 hover:bg-gray-100"}`}
            >
              {label}
            </button>
          ))}
        </div>
        {tab === "normal" ? (
          <div>
            <p className="mb-2 text-sm text-gray-600">普通牌型只有<b>同类型</b>才能压过：顺子只能压顺子，木板只能压木板。</p>
            <div className={`grid gap-3 ${compact ? "" : "md:grid-cols-2"}`}>
              {NORMAL_PATTERNS.map((p) => (
                <Card key={p.name} compact={compact}>
                  <p className="mb-2 text-sm font-semibold text-gray-900">
                    {p.name}
                    {p.alt && <span className="ml-1.5 text-xs font-normal text-gray-500">({p.alt})</span>}
                  </p>
                  <Hand cards={p.cards} />
                  <p className="mt-2 text-xs text-gray-600">{p.note}</p>
                </Card>
              ))}
            </div>
          </div>
        ) : (
          <div>
            <p className="mb-2 text-sm text-gray-600">炸弹可压任何普通牌型；炸弹之间张数多者大，同花顺是例外。</p>
            <ol className="relative space-y-2 border-l-2 border-amber-300 pl-4">
              {BOMBS.map((b, i) => (
                <li key={b.name} className="relative">
                  <span
                    className={`absolute -left-[22px] flex size-5 items-center justify-center rounded-full text-[10px] font-bold text-white ${
                      i === BOMBS.length - 1 ? "bg-red-600" : "bg-amber-500"
                    }`}
                  >
                    {i + 1}
                  </span>
                  <Card compact={compact}>
                    <div className="flex flex-wrap items-center gap-3">
                      <p className="w-16 shrink-0 text-sm font-semibold text-gray-900">{b.name}</p>
                      <Hand cards={b.cards} />
                    </div>
                    <p className="mt-2 text-xs text-gray-600">{b.note}</p>
                  </Card>
                </li>
              ))}
            </ol>
          </div>
        )}
        <div className={`mt-4 rounded-md border border-gray-200 bg-gray-50 ${compact ? "p-2.5" : "p-3"}`}>
          <p className="mb-1.5 text-xs font-semibold text-gray-700">单张大小顺序（从大到小）</p>
          <div className="flex flex-wrap items-center gap-1 text-sm text-gray-800">
            {SINGLE_ORDER.map((label, i) => (
              <span key={label} className="inline-flex items-center gap-1">
                <span className={`rounded px-1.5 py-0.5 ${label.startsWith("级牌") ? "bg-amber-100 font-semibold text-amber-900" : label.includes("王") ? "bg-red-100 text-red-800" : "bg-white"}`}>
                  {label}
                </span>
                {i < SINGLE_ORDER.length - 1 && <span className="text-gray-400">›</span>}
              </span>
            ))}
          </div>
        </div>
      </Section>

      <Section title="升级、进贡与接风" compact={compact}>
        <div className={`grid gap-3 ${compact ? "" : "md:grid-cols-3"}`}>
          <Card compact={compact}>
            <p className="text-sm font-semibold text-gray-900">头游 / 末游与升级</p>
            <ul className="mt-1.5 space-y-1 text-xs text-gray-700">
              <li>双下（本队拿 1、2 名）：升 3 级</li>
              <li>单下（本队拿 1、3 名）：升 2 级</li>
              <li>本队拿 1、4 名：升 1 级</li>
              <li className="pt-1 text-amber-800">过 A：打 A 时需队友不是末游才能通关</li>
            </ul>
          </Card>
          <Card compact={compact}>
            <p className="text-sm font-semibold text-gray-900">进贡 / 还贡 / 抗贡</p>
            <ul className="mt-1.5 space-y-1 text-xs text-gray-700">
              <li>双下：末游与三游各向头游、二游进一张最大非红桃级牌</li>
              <li>单下：末游向头游进贡</li>
              <li>受贡方还一张 ≤10 的牌</li>
              <li className="pt-1 text-red-700">抗贡：进贡方拿到两张大王则免贡</li>
            </ul>
          </Card>
          <Card compact={compact}>
            <p className="text-sm font-semibold text-gray-900">接风</p>
            <p className="mt-1.5 text-xs text-gray-700">某家出完最后一张牌后，其余三家都不要，由其<b>对家</b>获得下一轮领出权。</p>
          </Card>
        </div>
      </Section>

      <Section title="新手实战四技巧" compact={compact}>
        <Rules
          compact={compact}
          items={[
            <>记住大小王、级牌与已出炸弹，判断对手还剩什么。</>,
            <>逢人配优先组同花顺或高阶炸弹，别轻易单出。</>,
            <>队友领出时配合送牌；下家强时顶住，不让其轻易出头。</>,
            <>残局合理拆牌（如拆对子）抢先手，头游价值远大于保留牌型。</>,
          ]}
        />
      </Section>
    </div>
  )
}
