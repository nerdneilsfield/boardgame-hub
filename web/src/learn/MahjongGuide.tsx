import { useState } from "react"
import { MahjongTile } from "../games/mahjong/MahjongTile"
import { Card, Rules, Section } from "./LearnContent"

type MahjongTab = "basics" | "riichi" | "sichuan" | "mcr"

const TABS: { id: MahjongTab; label: string }[] = [
  { id: "basics", label: "牌面与基本胡法" },
  { id: "riichi", label: "日本立直" },
  { id: "sichuan", label: "四川血战到底" },
  { id: "mcr", label: "国标麻将" },
]

/** 一行内联小牌。 */
function TileRow({ kinds, red }: { kinds: number[]; red?: number }) {
  return (
    <span className="inline-flex items-end" data-guide-hand="true">
      {kinds.map((k, i) => (
        <span key={`${k}-${i}`} className="[&:not(:first-child)]:-ml-1">
          <MahjongTile kind={k} size="mini" red={red === i} />
        </span>
      ))}
    </span>
  )
}

const EXAMPLE_HAND = [0, 1, 2, 12, 13, 14, 24, 25, 26, 31, 31, 33, 33, 33]

const TILE_GROUPS: { name: string; note: string; row: { kinds: number[]; red?: number } }[] = [
  { name: "万子", note: "一~九万，正字配朱红「萬」；数字越大牌力越高。", row: { kinds: [0, 1, 2, 3, 4, 5, 6, 7, 8], red: 4 } },
  { name: "筒子", note: "一~九筒，同心圆饼按数量排布，红绿蓝三色。", row: { kinds: [9, 10, 11, 12, 13, 14, 15, 16, 17], red: 4 } },
  { name: "索子", note: "一索为飞鸟竹徽，二~九索为翠竹条。", row: { kinds: [18, 19, 20, 21, 22, 23, 24, 25, 26], red: 4 } },
  { name: "风牌", note: "东南西北，各四张共十六张。", row: { kinds: [27, 28, 29, 30] } },
  { name: "三元牌", note: "白板 / 發 / 中，各四张共十二张。", row: { kinds: [31, 32, 33] } },
  { name: "花牌", note: "春夏秋冬、梅兰菊竹，仅国标计番并补花。", row: { kinds: [34, 35, 36, 37, 38, 39, 40, 41] } },
]

const BASICS: string[] = [
  "和牌型：四组面子（顺子或刻子）+ 一对将牌（雀头），共 14 张；副露与手牌合计满足即可。",
  "吃：只可吃上家（左家）打出的牌，用连续两张组成顺子；碰：任意一家打出，用两张相同组成刻子。",
  "杠：四张相同。明杠碰他人打出、暗杠自摸四张、加杠在已有碰的基础上补第四张；暗杠两头扣背隐藏。",
  "自摸：自己摸到和牌张；荣和：和别人打出的牌。听牌：还差一张即可和牌的状态。",
  "副露（吃碰杠）会打开手牌，日麻里还会失去部分门清限定役，但能加快听牌速度。",
]

const RIICHI_YAKU: { name: string; note: string; row: { kinds: number[]; red?: number } }[] = [
  { name: "立直", note: "门清听牌时宣言，押 1000 点供托；和牌加一番。", row: { kinds: [0, 1, 2, 3, 4] } },
  { name: "门清自摸", note: "门清状态下自摸和牌，多加一番。", row: { kinds: [24, 25, 26, 27, 27] } },
  { name: "断幺九", note: "整手只含 2~8 的数字牌，没有幺九与字牌。", row: { kinds: [1, 2, 3, 10, 11, 12] } },
  { name: "役牌", note: "白/發/中，或自风、场风刻子，各算一番。", row: { kinds: [33, 33, 33] } },
  { name: "清一色", note: "整手同一门花色，门清六番、副露五番。", row: { kinds: [0, 1, 2, 3, 4, 5, 6, 7] } },
]

const RIICHI_TIPS: string[] = [
  "番符并重：和牌点数由「番数」与「符数」共同决定；满贯及以上只看番数档位（满贯 / 跳满 / 倍满 / 三倍满 / 役满）。",
  "宝牌：宝牌指示牌的下一张为宝牌，立直和牌再开里宝牌；赤五万 / 赤五筒 / 赤五索各一张固定为赤宝牌。",
  "流局：牌山摸完未有人和牌即流局；听牌者按听牌人数收取未听牌者的罚符，立直供托留给下一局和牌者。",
  "九种九牌：起手第一巡，幺九字牌达九种以上可宣告流局；四杠散了：四家合计四杠时中途流局。",
]

const SICHUAN_RULES: { name: string; note: string; row: { kinds: number[] } }[] = [
  { name: "缺一门", note: "胡牌时手牌只能含两门花色，定缺的那门必须打完。", row: { kinds: [0, 1, 2, 9, 10, 11] } },
  { name: "换三张", note: "开局每人选 3 张同花色牌，按顺/逆/对家方向同时交换。", row: { kinds: [3, 4, 5] } },
  { name: "定缺", note: "发牌后选一门花色作为缺门，本局不能胡含该花色的牌。", row: { kinds: [18, 19, 20] } },
  { name: "血战到底", note: "有人胡牌后其余三家继续打，直到只剩一家或牌墙摸完，先胡的人不再参与后续争夺。", row: { kinds: [27, 28, 29, 30] } },
]

const SICHUAN_TIPS: string[] = [
  "查花猪：牌局结束时手上仍留有三门花色的玩家为花猪，需向其余玩家赔分。",
  "查大叫：未听牌的玩家需赔偿已听牌玩家可能的最大番；听牌者之间不互赔。",
  "刮风下雨：明杠、暗杠分别即时结算杠分，由被杠方支付并记录，结算时一并清算。",
  "封顶番数：单局计番设有上限（默认 4 番），超过封顶按封顶计，避免单局分差过大。",
]

const MCR_RULES: { name: string; note: string; row: { kinds: number[] } }[] = [
  { name: "起和番数", note: "和牌牌型需达到起和番数（可选 4 番或 8 番）才能和。", row: { kinds: [0, 1, 2, 9, 10, 11] } },
  { name: "花牌计番", note: "春夏秋冬、梅兰菊竹各算一番，摸到立即补花后继续行牌。", row: { kinds: [34, 35, 36, 37] } },
  { name: "81 番种", note: "国标固定 81 个番种，按番值累加，同番种部分可重复计。", row: { kinds: [31, 32, 33] } },
  { name: "推不倒", note: "整手由 1/2/3/4/5/8/9 筒、2/4/5/6/8/9 索与白板组成，番值 8 番。", row: { kinds: [9, 10, 11, 12, 13, 16, 17] } },
]

const MCR_TIPS: string[] = [
  "计番先行：和牌前先看整手能达到的番种组合，宁做高番「碰碰和 / 清一色 / 一条龙」，不为小番拆掉大牌。",
  "无番和：部分玩法允许 0 番和牌（鸡和），国标默认要求达到起和番数，注意开局设置。",
  "组合番种：如「全带幺」「老少副」常与顺子、刻子结构叠加计番，是国标拉开分差的关键。",
]

export function MahjongGuide({ compact }: { compact?: boolean }) {
  const [tab, setTab] = useState<MahjongTab>("basics")
  return (
    <div>
      <div className={`flex flex-wrap gap-1.5 ${compact ? "mb-3" : "mb-5"}`} role="tablist" aria-label="选择麻将规则">
        {TABS.map((t) => (
          <button
            key={t.id}
            type="button"
            role="tab"
            aria-selected={t.id === tab}
            onClick={() => setTab(t.id)}
            className={`rounded-md border px-3 py-1.5 text-sm font-medium transition-colors ${
              t.id === tab ? "border-teal-600 bg-teal-50 text-teal-800" : "border-gray-300 bg-white text-gray-700 hover:bg-gray-50"
            }`}
          >
            {t.label}
          </button>
        ))}
      </div>

      {tab === "basics" && (
        <div>
          <Section title="牌面总览（共 136 张）" compact={compact}>
            <p className="mb-2 text-sm text-gray-600">万 / 筒 / 索三门数字牌各 1~9 各四张，加东南西北与白发中，合计 136 张；国标另加 8 张花牌。</p>
            <div className={`grid gap-2 ${compact ? "" : "md:grid-cols-2"}`}>
              {TILE_GROUPS.map((g) => (
                <Card key={g.name} compact={compact}>
                  <p className="text-sm font-semibold text-gray-900">{g.name}</p>
                  <div className="mt-2 overflow-x-auto pb-1">
                    <TileRow kinds={g.row.kinds} red={g.row.red} />
                  </div>
                  <p className="mt-1.5 text-xs text-gray-600">{g.note}</p>
                </Card>
              ))}
            </div>
          </Section>

          <Section title="胡牌型：四面子 + 一将" compact={compact}>
            <div className="flex flex-wrap items-center gap-3 rounded-xl border border-teal-200 bg-teal-50/60 px-3 py-2">
              <TileRow kinds={EXAMPLE_HAND} />
              <span className="text-xs text-gray-700">123万 · 456筒 · 789索 · 中中中 · 白白，共 14 张，即可和牌。</span>
            </div>
            <div className="mt-3">
              <Rules compact={compact} items={BASICS} />
            </div>
          </Section>
        </div>
      )}

      {tab === "riichi" && (
        <div>
          <Section title="核心役种" compact={compact}>
            <div className={`grid gap-2 ${compact ? "" : "md:grid-cols-2"}`}>
              {RIICHI_YAKU.map((y) => (
                <Card key={y.name} compact={compact}>
                  <div className="flex flex-wrap items-center gap-2">
                    <p className="text-sm font-semibold text-gray-900">{y.name}</p>
                    <TileRow kinds={y.row.kinds} red={y.row.red} />
                  </div>
                  <p className="mt-1.5 text-xs text-gray-600">{y.note}</p>
                </Card>
              ))}
            </div>
          </Section>
          <Section title="番符、宝牌与流局" compact={compact}>
            <Rules compact={compact} items={RIICHI_TIPS} />
          </Section>
        </div>
      )}

      {tab === "sichuan" && (
        <div>
          <Section title="血战流程" compact={compact}>
            <div className={`grid gap-2 ${compact ? "" : "md:grid-cols-2"}`}>
              {SICHUAN_RULES.map((r) => (
                <Card key={r.name} compact={compact}>
                  <div className="flex flex-wrap items-center gap-2">
                    <p className="text-sm font-semibold text-gray-900">{r.name}</p>
                    <TileRow kinds={r.row.kinds} />
                  </div>
                  <p className="mt-1.5 text-xs text-gray-600">{r.note}</p>
                </Card>
              ))}
            </div>
          </Section>
          <Section title="查花猪 / 查大叫 / 杠分" compact={compact}>
            <Rules compact={compact} items={SICHUAN_TIPS} />
          </Section>
        </div>
      )}

      {tab === "mcr" && (
        <div>
          <Section title="国标要点" compact={compact}>
            <div className={`grid gap-2 ${compact ? "" : "md:grid-cols-2"}`}>
              {MCR_RULES.map((r) => (
                <Card key={r.name} compact={compact}>
                  <div className="flex flex-wrap items-center gap-2">
                    <p className="text-sm font-semibold text-gray-900">{r.name}</p>
                    <TileRow kinds={r.row.kinds} />
                  </div>
                  <p className="mt-1.5 text-xs text-gray-600">{r.note}</p>
                </Card>
              ))}
            </div>
          </Section>
          <Section title="计番策略" compact={compact}>
            <Rules compact={compact} items={MCR_TIPS} />
          </Section>
        </div>
      )}

      <Section title="三套规则怎么选" compact={compact}>
        <div className={`grid gap-2 ${compact ? "" : "md:grid-cols-3"}`}>
          <Card compact={compact} className="border-sky-200 bg-sky-50/70">
            <p className="text-sm font-semibold text-sky-900">日本立直</p>
            <p className="mt-1 text-xs text-sky-950">强调门清与立直，番符细腻、宝牌翻倍，适合喜欢做牌与读牌的玩家。</p>
          </Card>
          <Card compact={compact} className="border-rose-200 bg-rose-50/70">
            <p className="text-sm font-semibold text-rose-900">四川血战到底</p>
            <p className="mt-1 text-xs text-rose-950">缺一门、换三张、先胡继续打，节奏爽快、分差大，适合快节奏对局。</p>
          </Card>
          <Card compact={compact} className="border-amber-200 bg-amber-50/70">
            <p className="text-sm font-semibold text-amber-900">国标麻将</p>
            <p className="mt-1 text-xs text-amber-950">81 番种、起和番数明确，计番严谨、竞技性强，适合追求番型组合的玩家。</p>
          </Card>
        </div>
      </Section>
    </div>
  )
}
