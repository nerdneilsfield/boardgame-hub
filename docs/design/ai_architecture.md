# AI 架构

本文梳理 Boardgame Hub 全部六款游戏的 AI 引擎结构、难度校准方式与提示接口。相关代码集中在 `internal/bot/`。

---

## 1. 统一抽象

### 1.1 两个接口

`internal/bot/bot.go` 定义了两个接口：

```go
// Bot decides a move for one seat.
type Bot interface {
	Name() string
	Decide(ctx context.Context, req DecideRequest) (json.RawMessage, error)
}

// HintAnalyzer is an optional Bot extension that returns ranked MultiPV or scored hints.
type HintAnalyzer interface {
	Analyze(ctx context.Context, req DecideRequest, multiPV int) (HintResult, error)
}
```

`DecideRequest` 携带游戏 ID、座位 ID、本席可见视图、合法动作集合、剩余时间与难度档位：

```go
type DecideRequest struct {
	GameID       string
	SeatID       engine.SeatID
	View         json.RawMessage
	LegalActions json.RawMessage
	TimeLeftMs   int64
	Level        int
}
```

Bot 只能读 `View` 与 `LegalActions`。这两个字段由引擎的视角投影与合法动作计算产出，是引擎与 AI 之间唯一的接口。所有 AI 的「不能看对手暗牌」这一约束由接口边界保证，而不是靠每个 Bot 自觉。

`HintAnalyzer` 是可选扩展。房间收到提示请求时先检查当前 Bot 是否实现了它，实现了就返回多候选排序，没有实现则退化为单条建议。

### 1.2 调度

`internal/bot/scheduler.go` 的 `Scheduler` 负责三件事。

并发上限：`NewScheduler` 建立容量为 4 的信号量，同时最多四个决策在跑。

思考停顿：`Pacing` 是最小停顿时长，`MaxPacing` 是上限。`--bot-delay` 命令行参数设置 `Pacing`，设为 `0` 关闭人工停顿，上限默认为停顿值的两倍。

超时兜底：`Timeout` 默认为 5 秒。超时后调度器放弃该次结果，回退到 `FallbackBot` 选一个合法动作，保证房间不会因为 AI 卡住。超时中的 Bot 仍占用并发槽位直到返回。

### 1.3 注册

`bot.Registry` 按游戏 ID 映射首选 Bot，未注册的游戏使用 `FallbackBot`。`cmd/serve.go` 的 `newGameRegistry()` 与 `runServe` 负责注册引擎与 Bot：

| 游戏 | 引擎 | Bot |
| --- | --- | --- |
| `chess` | `internal/engine/chess` | UCI 进程池（Stockfish） |
| `xiangqi` | `internal/engine/xiangqi` | UCI 进程池（Pikafish）或纯 Go 兜底 |
| `guandan` | `internal/engine/guandan` | `internal/bot/guandan_ai` |
| `doudizhu` | `internal/engine/doudizhu` | `internal/bot/doudizhu_ai` |
| `texas_holdem` | `internal/engine/holdem` | `internal/bot/holdem_ai` |
| `mahjong` | `internal/engine/mahjong` | `internal/bot/mahjong_ai` |

国际象棋与中国象棋走 UCI 外部引擎，其余四款是内置纯 Go 实现。前端难度标签为 `入门`、`简单`、`普通`、`困难`、`大师`，对应 `Level` 的 1 到 5。

---

## 2. 六款游戏的引擎结构

### 2.1 国际象棋

UCI 进程池，`internal/bot/uci/pool.go` 封装 `os/exec` 与 UCI 协议，负责进程启动、`go`/`position`/`uci` 指令交换、MultiPV 请求与超时中止。棋谱解析为 `go` 命令形式。

外部引擎缺失时退回 `FallbackBot`，只选第一个合法着法。

### 2.2 中国象棋

优先 Pikafish（UCI + NNUE 权重），找不到时注册 `internal/bot/xiangqi_ai` 的纯 Go 实现。

纯 Go 实现是自写的 Alpha-Beta 搜索，带吃子静态搜索（quiescence）。搜索在 `negamax` 中递归，深度到达上限后进入静态搜索，只展开吃子着法，避免在不吃子的连将链上浪费深度。

### 2.3 掼蛋

`internal/bot/guandan_ai` 是纯 Go 实现，由四部分组成。

拆牌评估 `decompose.go` 把手牌拆成对子、三张、顺子等组合，评估每个组合的强度与留牌价值。

公开记牌 `publicView` 统计已出的牌，推算未见牌池 `unseenPool`，为每个座位推算需要的牌型。

条件采样推演 `rollout.go` 在残局按条件采样对手手牌，做短程模拟给出期望得分。

队友配合 `courtesy` 在部分档位开启，队友手牌强时倾向让牌。

### 2.4 斗地主

`internal/bot/doudizhu_ai` 内嵌 `esrrhs/doudizhu_ai` 的纯 Go 三角色神经网络，权重随二进制分发。叫分由纯 Go 评估完成，出牌在高档位由网络给出候选，低档位改用启发式采样。

`third_party/esrrhs-doudizhu_ai-f21caa0/` 固定到上游 commit `f21caa0`，保留其 MIT 许可证。

### 2.5 德州扑克

`internal/bot/holdem_ai` 是纯 Go 实现，包含四个模块。

`preflop.go` 维护 169 类位置与筹码翻前的起手范围表。

`range.go` 基于公开下注历史做贝叶斯范围缩窄，按对手的下注线与尺度更新可能的起手组合。

`equity.go` 做阻断牌处理与边池联合采样，多街期望决策。

`bot.go` 负责把这些结果组织成候选动作并按档位选牌。

### 2.6 麻将

`internal/bot/mahjong_ai` 是纯 Go 实现，三套规则共用一套评估框架。详细设计见 [mahjong_architecture.md](mahjong_architecture.md)。

要点：

- 两步进张：先算一步向听与进张，第 3 档起对靠前候选做两步前瞻。
- 规则专属 EV：立直算打点与立直决策，川麻算定缺、换牌与刮风下雨收入，国标做 8 番目标的逆向规划。
- 防守：只读公开信息生成每张牌的危险度，含现物、筋、壁与副露特征。
- 确定性：采样种子由请求公开负载的 SHA-256 派生，同一请求可复现。

---

## 3. 五档难度校准

难度不是靠「让子」实现的，而是每款游戏各自定义一组档位参数，参数同时影响搜索深度、采样温度、防守权重与可用信息。共同点有三条：

1. **第 1 档与第 2 档靠采样制造弱点。** 低档位保留一个干净的候选排序，然后在排序靠前的候选之间按温度采样，弱点来自选择而不是来自脏信息。
2. **第 3 档是「正常」档。** 各游戏的第 3 档参数接近满强度的评估，但不追求最优解。
3. **第 4 档与第 5 档的差别在深度与信息量。** 第 5 档通常开启全部信息通道（完整范围、完整搜索、更多采样次数）。

### 3.1 各游戏的档位机制

**国际象棋（UCI）**，`internal/bot/uci/pool.go` 的 `strengthProfile`：

| 档位 | MultiPV | 搜索深度上限 | 候选保留数 | Elo 限制 | Skill | 温度（厘兵） |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | 5 | 1 | 5 | 关闭 | 关闭 | 260 |
| 2 | 3 | 2 | 3 | 关闭 | 关闭 | 140 |
| 3 | 3 | 不限 | 3 | 1450 | 5 | 45 |
| 4 | 2 | 不限 | 2 | 2050 | 13 | 22 |
| 5 | 1 | 不限 | 1 | 关闭 | 最高 | 0 |

第 1、2 档不启用引擎自带的限强，而是用浅搜索加温度采样，因为 Stockfish 的 Elo 限制器带来的噪声与这里的噪声量级相同，混用会让弱档不可控。第 3、4 档交给引擎的限强，第 5 档满级搜索。思考时间按档位从 25 毫秒到 500 毫秒线性递增，超过第 5 档时继续增长到 800 毫秒。

**中国象棋（纯 Go）**，`internal/bot/xiangqi_ai/bot.go` 的 `tierSettings`：

| 档位 | 搜索深度 | 静态搜索 | 候选保留数 | 采样温度（厘兵） | 附加裁剪 |
| --- | --- | --- | --- | --- | --- |
| 1 | 1 | 关闭 | 5 | 260 | 丢弃直接判负的着法 |
| 2 | 1 | 关闭 | 3 | 120 | 丢弃分差大于 280 分的着法 |
| 3 | 2 | 关闭 | 2 | 45 | 保留分差在 65 分窗口内的着法 |
| 4 | 3 | 2 层 | 全部 | 0 | 无 |
| 5 | 4 | 4 层 | 全部 | 0 | 无 |

低档位在候选中按温度采样，温度从 260 厘兵降到 45，第 4 档起只取最优。

**掼蛋**，`internal/bot/guandan_ai/bot.go` 的 `tiers` 表：

| 档位 | 预算 | 动态记牌 | 逢人配 | 队友配合 | 残局推演 | 噪声 | 采样候选数 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 1 入门 | 12ms | 关闭 | 关闭 | 关闭 | 关闭 | 0.55 | 4 |
| 2 简单 | 15ms | 关闭 | 关闭 | 开启 | 关闭 | 0.25 | 2 |
| 3 普通 | 25ms | 开启 | 开启 | 开启 | 关闭 | 0 | 1 |
| 4 困难 | 50ms | 开启 | 开启 | 开启 | 开启 | 0 | 1 |
| 5 大师 | 100ms | 开启 | 开启 | 开启 | 开启 | 0 | 1 |

`botTier` 的每个字段都是一项可调的旋钮，难度是数据而不是散落的条件判断。

**斗地主**，`internal/bot/doudizhu_ai/bot.go`：

- 第 1、2 档用启发式 `casualPlay`，不调用网络。第 1 档在前 4 个候选中按温度 55 采样，第 2 档在前 2 个候选中按温度 6 采样。
- 第 3 档起使用神经网络候选，并裁掉与最优分差大于 8 分的候选。
- 第 4、5 档先检查能否直接走完牌（`finishPlay`），能则直接出，否则用网络候选。
- 叫分分档：第 1 档按手牌强度减去随机扰动选分，第 3 档用启发式，第 4 档以上用带牌型最小步数的强度评估。

**德州扑克**，`internal/bot/holdem_ai/bot.go` 的 `profileFor`：

| 档位 | 采样次数 | 翻前范围表 | 翻后范围 | 诈唬率 | 噪声 | 松弛度 | 尺寸选项 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 1 | 80 | 关闭 | 关闭 | 0 | 0.20 | 0.25 | 0.5 |
| 2 | 160 | 开启 | 关闭 | 0.03 | 0.06 | 0.22 | 0.5, 0.75 |
| 3 | 280 | 开启 | 0.4 | 0.03 | 0.02 | 0.22 | 0.5, 0.75 |
| 4 | 420 | 开启 | 1 | 0.03 | 0 | 0.22 | 0.5, 0.75, 1 |
| 5 | 600 | 开启 | 1 | 0.14 | 0 | 0.20 | 0.33, 0.5, 0.75, 1 |

低档位的噪声与松弛度模拟不成熟的判断：噪声让决策不可预测，松弛度让 AI 低估跟注成本而过于松。第 4 档起开启推跟（push/fold）与翻前纪律。第 5 档诈唬率明显提高，因为采样次数足够支撑混合策略。

**麻将**，`internal/bot/mahjong_ai/eval.go` 的 `profileFor`：

| 档位 | 两步前瞻 TopK | 防守系数 | 目标系数 | 采样温度 | 采样候选数 |
| --- | --- | --- | --- | --- | --- |
| 1 入门 | 0 | 0.05 | 0.35 | 2.6 | 3 |
| 2 简单 | 0 | 0.35 | 0.65 | 0.9 | 2 |
| 3 普通 | 4 | 0.75 | 0.95 | 0 | 1 |
| 4 困难 | 6 | 1.05 | 1.15 | 0 | 1 |
| 5 大师 | 10 | 1.30 | 1.30 | 0 | 1 |

低档位没有两步前瞻，防守与目标权重被压低，采样只在前几个接近的候选中进行，且与最优分差超过 8 分的候选被排除。第 3 档起温度为 0，取确定性最优。

### 3.2 校准方法

各档位的强度关系靠同种子对局验证，而不是靠公式推导。校准的具体做法是固定一副牌局（或牌谱），让相邻两档轮流执子，比较胜率与平均得分，调整参数直到强度差稳定且单调。

由于各游戏的随机源都由请求内容派生（座位 ID 加可见状态的哈希），同一组输入在两档之间是可复现的，对局结果不会因为 Bot 内部使用全局随机数而漂移。

---

## 4. 提示接口

### 4.1 HintAnalyzer

`HintResult` 承载引擎名、深度与候选列表：

```go
type HintResult struct {
	Engine string     `json:"engine"`
	Depth  int        `json:"depth,omitempty"`
	Lines  []HintLine `json:"lines"`
}

type HintLine struct {
	Action  json.RawMessage `json:"action"`
	UCI     string          `json:"uci,omitempty"`
	Ponder  string          `json:"ponder,omitempty"`
	PV      []string        `json:"pv,omitempty"`
	ScoreCP *int            `json:"scoreCp,omitempty"`
	MateIn  *int            `json:"mateIn,omitempty"`
	Label   string          `json:"label,omitempty"`
	Reason  string          `json:"reason,omitempty"`
}
```

`Action` 是引擎原生的动作载荷，前端按游戏类型解释。`Label` 与 `Reason` 是中文短句，说明这条候选的含义与依据。UCI 相关字段只在棋类引擎里有值。

### 4.2 单播

提示是单播的。房间侧的处理在 `internal/room/actor.go`：

1. 收到 `game.hint` 请求时检查请求者是否是当前可行动玩家。
2. 构造 `DecideRequest`，`Level` 固定为 5，因此提示永远是满强度的建议，不受房主设定的 Bot 难度影响。
3. 用 2500 毫秒的独立超时预算调用 `Analyze(req, 3)`。
4. 结果通过 `game.hint` 消息只发给请求者本人。

`multiPV` 取 3，即最多三条候选。前端把候选按顺序展示，并允许玩家直接采用其中一条。

### 4.3 各游戏的实现

| 游戏 | 提示来源 | 深度字段含义 |
| --- | --- | --- |
| 国际象棋 | UCI `MultiPV` | 引擎搜索深度 |
| 中国象棋 | 纯 Go 搜索的多候选 | 实际搜索深度 |
| 掼蛋 | 第 5 档评估 | 评估层数 |
| 斗地主 | 第 5 档网络候选 | 网络评估层数 |
| 德州扑克 | 第 5 档 EV 排序 | 采样次数 |
| 麻将 | 第 5 档牌效排序 | 固定为 2 |

所有实现的共同点是：提示一律用第 5 档参数计算，与房间设定的 Bot 难度解耦。这样提示在低难度房间里仍然是满强度的参考。

### 4.4 前端启用方式

提示功能在前端默认关闭，由 `web/src/store/assist.ts` 的会话级开关控制。开关状态存在 `sessionStorage`，刷新页面后仍保留。

具体的手势与触发方式属于界面细节，不在本文展开。

---

## 5. 混合设计

### 5.1 两条路线并存

AI 的实现分两类。

**外部 UCI 引擎**：国际象棋用 Stockfish，中国象棋用 Pikafish。棋类的搜索空间与评估函数已经高度成熟，重写的收益低于集成成本。进程池负责生命周期与超时，失败时回退到纯 Go 实现或兜底 Bot。

**内置纯 Go 实现**：掼蛋、斗地主、德州扑克、麻将。牌类游戏的评估依赖规则细节与公开信息统计，内置实现可以直接调用规则引擎的牌型解析与公开信息视图，不需要在外部进程里重建一遍。

### 5.2 外部引擎的接入约定

`internal/bot/uci/pool.go` 与 `cmd/serve.go` 的 `registerUCI` 遵循以下约定。

可执行文件按命令行参数、环境变量、权重就近路径、`./engines/<name>`、`/engines/<name>`、系统 `PATH` 的顺序查找，命中第一项即停止。对应的环境变量是 `BOARDGAME_HUB_STOCKFISH`、`BOARDGAME_HUB_PIKAFISH`、`BOARDGAME_HUB_PIKAFISH_NNUE`。

找到 Pikafish 但找不到 NNUE 权重时仍可启动，只是失去 NNUE 加速。完全找不到 Pikafish 时注册纯 Go 的中国象棋 Bot。中国象棋找不到 Pikafish 时仍可用纯 Go Bot，因此中国象棋在任何环境下都有可用的 AI。

### 5.3 权重与许可

内嵌的第三方资产只有一份：斗地主神经网络，位于 `third_party/esrrhs-doudizhu_ai-f21caa0/`，固定到上游 commit `f21caa0`，采用 MIT 许可证。Docker 镜像内打包的 Stockfish、Pikafish 与 Pikafish NNUE 权重沿用各自上游许可证，不随源码仓库分发。

这是项目对第三方资产的统一处理方式：可再分发的资产进仓库并固定版本，不可再分发的资产只在镜像内提供。

---

## 6. 边界

- 所有 Bot 只读本席视角。这由 `DecideRequest` 的字段边界保证，前端与协议层不向 Bot 传递对手暗牌。
- 所有 Bot 的动作都必须落在引擎给出的合法动作集合内。`FallbackBot` 在异常时同样从合法动作中选。
- 提示使用满强度参数，与 Bot 难度无关。
- Bot 的思考时间受 `--bot-delay` 控制，人工停顿与实际思考分开计量，因此低档位不会因为停顿而显得更快。
