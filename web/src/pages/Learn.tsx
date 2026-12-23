import { LearnContent } from "../learn/LearnContent"
import { PrefsToolbar } from "../components/PrefsToolbar"
import type { GameId } from "../net/types"
import { isGameVisible, useHiddenGames } from "../store/hiddenGames"
import { navigate } from "./Lobby"

const VALID: GameId[] = ["chess", "xiangqi", "gomoku", "reversi", "jungle", "guandan", "doudizhu", "texas_holdem", "mahjong"]

/** 从 /learn 或 /learn/:gameId 解析当前游戏，非法值回落到 chess。 */
export function parseLearnGame(segment: string | undefined): GameId {
  return VALID.find((g) => g === segment) ?? "chess"
}

export function Learn({ gameId }: { gameId: GameId }) {
  const holdemEnabled = useHiddenGames((s) => s.holdemEnabled)
  const effectiveGameId: GameId = isGameVisible(gameId, holdemEnabled) ? gameId : "chess"
  const subtitle = holdemEnabled
    ? "Interactive Guides · 国际象棋 / 中国象棋 / 五子棋 / 黑白棋 / 斗兽棋 / 掼蛋 / 斗地主 / 德州扑克 / 麻将"
    : "Interactive Guides · 国际象棋 / 中国象棋 / 五子棋 / 黑白棋 / 斗兽棋 / 掼蛋 / 斗地主 / 麻将"

  return (
    <div className="mx-auto max-w-4xl px-4 py-6">
      <header className="relative mb-6 rounded-2xl border border-amber-200/70 bg-gradient-to-r from-stone-900 via-stone-800 to-stone-900 p-4 text-white shadow-lg shadow-stone-900/20">
        {/* 圆角裁切与暖金辉光都在装饰层里，标题栏本体不裁剪，外观浮层才能居中展开。 */}
        <div className="pointer-events-none absolute inset-0 overflow-hidden rounded-2xl" aria-hidden="true">
          <div className="absolute inset-0 bg-[radial-gradient(ellipse_at_top_left,rgba(251,191,36,0.18),transparent_55%)]" />
        </div>
        <div className="relative flex flex-wrap items-center justify-between gap-3">
          <div className="flex flex-wrap items-center gap-3">
            <button
              type="button"
              onClick={() => navigate("/")}
              className="inline-flex items-center gap-1 rounded-md border border-white/20 bg-white/10 px-3 py-1.5 text-sm text-amber-50 transition-colors hover:border-amber-400/70 hover:bg-white/15"
            >
              ← 返回大厅
            </button>
            <div>
              <h1 className="text-2xl font-bold tracking-wide text-amber-50">规则与学习中心</h1>
              <p className="text-xs text-amber-200/80">{subtitle}</p>
            </div>
          </div>
          <PrefsToolbar gameId={effectiveGameId} surface="dark" />
        </div>
      </header>
      <LearnContent gameId={effectiveGameId} onSelectGame={(id) => navigate(`/learn/${id}`)} />
    </div>
  )
}
