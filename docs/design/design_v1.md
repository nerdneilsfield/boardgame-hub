## 1. 整体架构与技术选型

核心设计围绕四个抽象展开：**权威服务端（Server-Authoritative）**、**房间 Actor 模型**、**可插拔规则引擎（GameEngine）**、**统一虚拟玩家（Bot）**。整个系统编译为一个单文件二进制，前端构建产物通过 `go:embed` 直接嵌入，部署时仅需一个可执行文件 + 一个 SQLite 数据库文件 + 可选的外部 AI 引擎（Stockfish / Pikafish）。

```text
[ React + Vite + TS (SVG/DOM 渲染) ]
            │  JSON over WebSocket (coder/websocket)
            ▼
┌──────────────────────────────────────────────────────────┐
│                     Go Server (单二进制)                  │
│  ┌─────────────┐   ┌──────────────────────────────────┐  │
│  │ HTTP / Auth │   │          Room Manager            │  │
│  │ & go:embed  │   │  ┌────────────────────────────┐  │  │
│  └─────────────┘   │  │ Room Actor (1 Goroutine)   │  │  │
│                    │  │ - Seats (Human / Bot)      │  │  │
│                    │  │ - Spectators               │  │  │
│                    │  │ - Clock & Timeout Ticker   │  │  │
│                    │  │ - GameEngine (纯状态机)     │  │  │
│                    │  └─────────────┬──────────────┘  │  │
│                    └────────────────┼─────────────────┘  │
│                                     │                    │
│  ┌─────────────────┐     ┌──────────▼────────────────┐   │
│  │ SQLite (WAL模式) │     │     Bot / AI Scheduler    │   │
│  │ 战绩 / 事件 / 快照│     │ - UCI 进程池 (Stockfish)  │   │
│  └─────────────────┘     │ - Go 原生启发式 (掼蛋)     │   │
│                          │ - gRPC/HTTP 扩展 (Python) │   │
│                          └───────────────────────────┘   │
└──────────────────────────────────────────────────────────┘

```

| 模块 | 选型 | 说明 |
| --- | --- | --- |
| **后端语言与 HTTP** | Go 1.23+ / 标准库 `net/http` | 1.22+ 路由已足够好用，无需重型 Web 框架 |
| **WebSocket** | `[github.com/coder/websocket](https://github.com/coder/websocket)` | API 干净，原生支持 `context.Context` 和并发写保护 |
| **数据库** | `modernc.org/sqlite` (纯 Go) | 无 CGO 依赖，方便跨平台静态编译；开启 WAL 模式 |
| **前端** | React + TypeScript + Vite + Tailwind CSS | 棋盘与卡牌用 SVG/DOM 渲染，状态管理用 Zustand |
| **棋类 AI 引擎** | Stockfish (国象) / Pikafish (中象) | 独立可执行文件，Go 通过 `os/exec` + UCI 协议调用 |

---

## 2. 项目目录结构

采用前后端同仓（Monorepo），后端通过 `go:embed` 引用前端 `dist` 目录：

```text
boardgame-hub/
├── cmd/
│   └── server/
│       └── main.go              # 入口：初始化配置、SQLite、引擎注册、HTTP服务
├── internal/
│   ├── protocol/                # WebSocket / HTTP 协议结构体定义
│   ├── room/                    # Room Manager、Room Actor、席位与断线重连管理
│   ├── clock/                   # 棋钟与单调时钟超时裁决
│   ├── engine/                  # 通用 GameEngine 接口与注册表
│   │   ├── chess/               # 国际象棋规则实现（可封装 notnil/chess）
│   │   ├── xiangqi/             # 中国象棋规则实现
│   │   └── guandan/             # 掼蛋规则、逢人配牌型解析、进贡状态机
│   ├── bot/                     # Bot 接口、并发信号量调度器
│   │   ├── uci/                 # Stockfish / Pikafish 通用 UCI 协议封装
│   │   └── guandan_ai/          # 掼蛋 Go 原生启发式 AI
│   ├── store/                   # SQLite Schema、迁移与 DAO（对局/事件/快照）
│   └── web/                     # go:embed 静态资源挂载
├── web/                         # Vite + React + TS 前端工程
│   └── src/
│       ├── net/                 # WS 客户端、自动重连、幂等 actionId 生成
│       ├── pages/               # Lobby（大厅）、Room（房间容器）
│       └── games/               # 各游戏独立渲染组件（chess / xiangqi / guandan）
├── engines/                     # 存放 stockfish / pikafish 二进制文件
├── Makefile                     # 一键构建前端 + 嵌入编译 Go 单二进制
└── go.mod

```

---

## 3. 核心抽象设计

### 3.1 通用游戏规则引擎（`GameEngine`）

规则引擎保持**无状态、无网络依赖、纯函数化**，既可直接服务于在线房间，也能用于本地单元测试和 AI 高速自博弈。

```go
package engine

import "encoding/json"

type PlayerID string

type GameResult struct {
    Finished bool            `json:"finished"`
    Winners  []PlayerID      `json:"winners,omitempty"`
    Reason   string          `json:"reason"` // checkmate, timeout, resign, guandan_win...
    Meta     json.RawMessage `json:"meta,omitempty"`
}

// GameState 由各游戏自行实现，必须支持 JSON 序列化用于落盘和快照
type GameState interface {
    // 返回当前允许行动的玩家列表（支持回合制单人，也支持掼蛋进贡等阶段多人并行操作）
    ActivePlayers() []PlayerID
}

type GameEngine interface {
    ID() string // "chess", "xiangqi", "guandan"
    MinPlayers() int
    MaxPlayers() int

    // 初始化开局状态（传入固定 seed 便于复盘重现随机发牌）
    Init(config json.RawMessage, players []PlayerID, seed int64) (GameState, error)

    // 校验动作是否合法
    Validate(state GameState, player PlayerID, action json.RawMessage) error

    // 执行动作：返回新状态 + 用于前端动画/音效的增量事件
    Apply(state GameState, player PlayerID, action json.RawMessage) (next GameState, event json.RawMessage, err error)

    // 视角投影：viewer 为 "" 时表示观战者视角（绝对不能暴露任何人的暗牌）
    Project(state GameState, viewer PlayerID) (view json.RawMessage, err error)

    // 可选：返回当前玩家的所有合法走法（象棋类下发给前端做高亮，前端免写规则）
    LegalActions(state GameState, player PlayerID) (json.RawMessage, error)

    // 胜负判定
    CheckResult(state GameState) *GameResult
}

```

> **为什么 `ActivePlayers()` 返回切片而不是单个 `PlayerID`？**
> 象棋同一时刻只有一人行动，但掼蛋在“进贡/还贡”或“双人同时准备”阶段可能允许多个玩家同时提交动作。返回切片能让房间层无痛兼容所有阶段制游戏。

### 3.2 房间 Actor 模型（`Room`）

每个房间独占一个 Goroutine，所有操作（玩家加入、断线、走棋、Bot 出牌、超时裁决）全部封装成 `Command` 塞入 `cmdCh` 串行执行，**房间内零锁、零竞态**。

关键解耦：**`Seat`（席位）与 `Conn`（WebSocket 连接）分离**。

```go
type SeatType string

const (
    SeatHuman SeatType = "human"
    SeatBot   SeatType = "bot"
)

type Seat struct {
    Index    int
    PlayerID engine.PlayerID
    Type     SeatType
    Bot      bot.Bot // 仅 SeatBot 时非空
    BotLevel int
    Online   bool
    Ready    bool
}

type Room struct {
    ID         string
    Engine     engine.GameEngine
    State      engine.GameState
    Version    int64
    LastEvents []json.RawMessage

    Seats      []*Seat
    Conns      map[engine.PlayerID]*ClientConn // 仅记录当前活跃连接
    Spectators map[string]*ClientConn
    SeenAction map[string]struct{}             // 幂等去重：记录已处理的 actionId

    Clock      *clock.MatchClock
    cmdCh      chan Command
    botCancel  context.CancelFunc              // 局面变化或房间关闭时取消正在思考的 Bot
}

```

房间主循环逻辑：

```go
func (r *Room) Run(ctx context.Context) {
    ticker := time.NewTicker(200 * time.Millisecond) // 仅用于服务端内部超时检测，不向客户端广播
    defer ticker.Stop()

    for {
        select {
        case <-ctx.Done():
            r.cancelBot()
            return
        case cmd := <-r.cmdCh:
            r.handleCommand(cmd)
        case <-ticker.C:
            r.checkClockTimeout()
        }
    }
}

```

### 3.3 统一 Bot 接口与 AI 自我对战

AI 对房间完全透明。每当状态推进（`Version++`）后，房间调用 `r.maybeTriggerBot()`：

1. 检查 `r.State.ActivePlayers()` 中是否有 `SeatBot`。
2. 异步启动一个 Goroutine，传入**经过 `Project(state, botPlayerID)` 过滤后的视角**（确保掼蛋 AI 无法作弊看底牌）。
3. 经过 `BotScheduler` 信号量限流后执行 `Bot.Decide(ctx, view)`，并叠加可配置的 **Pacing 延迟**（如 `600ms`，防止 AI 自我对战一秒打完一局）。
4. 计算完成后构造标准 `ActionCommand`（附带当前 `expectedVersion`）塞回 `r.cmdCh`。如果期间房间被重置或超时，`expectedVersion` 校验会自动丢弃过期决策。

```go
type Bot interface {
    Name() string
    Decide(ctx context.Context, req DecideRequest) (action json.RawMessage, err error)
}

type DecideRequest struct {
    GameID       string
    PlayerID     engine.PlayerID
    View         json.RawMessage // 视角过滤后的状态
    LegalActions json.RawMessage // 兜底合法动作，超时或异常时可随机回退
    TimeLeftMs   int64
    Level        int             // 难度等级 1~10
}

```

**AI 自我对战**无需任何特殊代码：建房时把 2 个或 4 个席位全部设为 `SeatBot`，人类以观战者身份连入即可实时观看、暂停（只需在房间加一个 `Paused bool` 暂停触发 Bot）或随时接管某个席位。

---

## 4. 通信协议与状态同步

采用 **Full Snapshot + Event** 模式。棋牌单局完整可见状态通常只有几百字节到几 KB，全量推送最简单且彻底杜绝客户端状态漂移。

### 4.1 关键消息定义（JSON over WebSocket）

**客户端 → 服务端：提交动作**

```json
{
  "type": "game.action",
  "roomId": "R-8492",
  "actionId": "uuid-v4-client-generated",
  "expectedVersion": 17,
  "payload": { "from": "e2", "to": "e4" }
}

```

* `actionId`：服务端查 `SeenAction`，重复提交直接忽略并返回 ACK，防止弱网重试或双击出牌。
* `expectedVersion`：若与服务端当前 `Version` 不一致，拒绝执行并下发最新快照纠正客户端。

**服务端 → 客户端：状态推送（按接收者单独投影）**

```json
{
  "type": "game.state",
  "roomId": "R-8492",
  "version": 18,
  "lastActionId": "uuid-v4-client-generated",
  "view": { "...由 Engine.Project(state, receiver) 生成..." },
  "legalActions": [ "...仅下发给当前行动方..." ],
  "event": { "type": "move", "from": "e2", "to": "e4" },
  "clock": {
    "activePlayer": "p2",
    "remainingMs": { "p1": 284500, "p2": 300000 },
    "serverNowMs": 1764432420000
  }
}

```

### 4.2 棋钟同步与断线重连

* **棋钟**：服务端内部使用 `time.Now()` 的单调时钟（Go 的 `time.Since` 默认走 monotonic clock）计算真实耗时；仅在状态变化时随快照下发剩余时间，客户端本地用 `requestAnimationFrame` 倒计时展示。
* **断线重连**：
1. 首次加入房间（免注册可用匿名访客），服务端签发 `playerToken` 存入浏览器 `localStorage`。
2. 手机切后台断网重连后，WS 握手携带 `roomId` 和 `playerToken`。
3. 服务端校验通过，用新 `ClientConn` 替换 `r.Conns[playerID]`，立即推送一份最新 `game.state` 全量快照，前端瞬间恢复局面。



---

## 5. AI 引擎接入细节

### 5.1 国际象棋（Stockfish）与 中国象棋（Pikafish）

两者均支持标准 **UCI 协议**，可以共用一套 `internal/bot/uci` 封装：

* **进程管理**：启动固定数量（如 2~4 个）的常驻引擎子进程池，每个进程强制配置 `setoption name Threads value 1` 和 `setoption name Hash value 64`，避免多盘 AI 自战把服务器 CPU/内存打满。
* **并发控制**：使用带缓冲的 `chan *uci.Process` 作为进程池 + 信号量，请求 `Decide` 时借出一个空闲进程，算完归还。
* **指令交互**：
* 发送：`position startpos moves e2e4 e7e5 ...`（注意传完整走法历史而非仅传 FEN，让引擎正确识别三次重复局面）。
* 发送：`go movetime 300`（或根据难度设置 `Skill Level` / `depth`）。
* 读取：`bestmove g1f3` → 转换为对应 `Action` JSON 返回。


* **超时兜底**：`context.WithTimeout(ctx, 5*time.Second)`，超时直接发送 `stop` 指令并从 `LegalActions` 中随机取一步兜底，绝不卡死房间。

### 5.2 掼蛋 AI 演进路线

* **V1（Go 原生规则启发式）**：直接写在 `internal/bot/guandan_ai` 中。核心由两部分组成：
1. **最优拆牌器**：给定当前手牌（含逢人配），通过搜索/启发式将手牌拆解为最少“手数”的组合，并计算手牌控制力估值。
2. **出牌决策器**：区分首发（出小单/小对/三带二）与跟牌（队友出大牌则 `PASS` 让牌；对手出牌则选“拆牌代价最小且能压制”的合法牌型；残局优先保冲刺）。


* **V2（可选强化学习扩展）**：实现一个 `RemoteBot` 满足同一个 `bot.Bot` 接口，通过 HTTP/gRPC 把 `View` 发给本地 Python 推理服务（如 DanZero 类模型），后端主架构无需改动一行代码。

---

## 6. SQLite 数据持久化设计

活跃对局全程在内存中运行，仅在**开局、每次合法动作提交、对局结束**时异步或轻量事务写入 SQLite（开启 `PRAGMA journal_mode=WAL; PRAGMA synchronous=NORMAL;`）。

```sql
-- 轻量用户表（支持免登录访客 + 后续绑定密码/邀请码）
CREATE TABLE users (
    id          TEXT PRIMARY KEY,
    nickname    TEXT NOT NULL,
    token_hash  TEXT NOT NULL UNIQUE,
    created_at  INTEGER NOT NULL
);

-- 对局主表
CREATE TABLE matches (
    id          TEXT PRIMARY KEY,
    game_id     TEXT NOT NULL,     -- chess / xiangqi / guandan
    config_json TEXT NOT NULL,
    seed        INTEGER NOT NULL,  -- 随机种子（发牌复现）
    players_json TEXT NOT NULL,    -- 席位与 Bot 配置
    status      TEXT NOT NULL,     -- playing / finished / aborted
    result_json TEXT,
    created_at  INTEGER NOT NULL,
    finished_at INTEGER
);

-- 简化 Event Sourcing：记录每一步动作，支持完整复盘与悔棋
CREATE TABLE match_events (
    match_id    TEXT NOT NULL,
    version     INTEGER NOT NULL,
    player_id   TEXT NOT NULL,
    action_id   TEXT NOT NULL,
    action_json TEXT NOT NULL,
    event_json  TEXT NOT NULL,
    created_at  INTEGER NOT NULL,
    PRIMARY KEY (match_id, version)
);

-- 定期或关键状态快照：重启恢复时直接加载最新快照，无需从头重放
CREATE TABLE match_snapshots (
    match_id    TEXT NOT NULL,
    version     INTEGER NOT NULL,
    state_json  TEXT NOT NULL,
    updated_at  INTEGER NOT NULL,
    PRIMARY KEY (match_id, version)
);

```

---

## 7. 分阶段实施路线

1. **Milestone 1：跑通联机骨架 + 国际象棋**
* 实现 `Room` Actor、`coder/websocket` 通信、`actionId`/`expectedVersion` 校验、断线重连恢复。
* 接入 `notnil/chess`（Go 现成国际象棋库）完成 `chess.Engine`，前端用 SVG 棋盘跑通双人建房、分享链接、完整对局与刷新重连。


2. **Milestone 2：接入 AI 体系 + 棋钟 + 中国象棋**
* 实现 `internal/bot/uci` 进程池，同时打通 Stockfish 与 Pikafish；支持“人机对战”和“AI 自我对战（观战 + 暂停）”。
* 实现中国象棋规则引擎（注意将帅照面与简单重复局面判和）及服务端单调时钟棋钟。


3. **Milestone 3：攻克掼蛋与复盘**
* 先独立编写 `internal/engine/guandan` 及完备的单元测试（重点覆盖逢人配百搭牌型识别、炸弹优先级、进贡/还贡/抗贡、接风与升级状态机）。
* 实现掼蛋 `Project` 视角过滤与 V1 启发式 Bot；前端增加扑克牌理牌/选牌交互及基于 `match_events` 的对局回放功能。

