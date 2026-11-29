# Boardgame Hub 实施计划

Plan readiness: ready — Go 1.27.4、`golangci-lint`、`goreleaser` 已就绪，用户已授权由协调者派发多 Agent 实施。

## Outcome and scope

基于 [docs/design/design_v1.md](../design/design_v1.md) 构建单二进制棋牌对战平台 `boardgame-hub`（Go 后端 + `go:embed` React 前端 + SQLite WAL 持久化），分三个里程碑交付：

1. **M1（联机骨架 + 国际象棋）**：匿名访客身份、SQLite 持久化与重启恢复、单房间 Actor、WebSocket `Full Snapshot + Event` 协议（`actionId` 幂等、`expectedVersion` 校验、断线重连）、国际象棋引擎、React SVG 棋盘与单二进制打包。
2. **M2（棋钟 + AI 体系 + 中国象棋）**：服务端单调棋钟与超时裁决、统一 `Bot` 调度器与通用 UCI 进程池（Stockfish / Pikafish + 无外部引擎时的内置兜底 Bot）、AI 人机与自我对战（观战、暂停/恢复、接管席位）、中国象棋引擎与前端棋盘。
3. **M3（掼蛋 + 回放）**：纯 Go 掼蛋规则引擎（含逢人配、炸弹优先级、进贡/还贡/抗贡、接风、升级状态机与暗牌隔离）、Go 原生启发式掼蛋 AI、掼蛋前端理牌/出牌交互、基于 `match_events` 的对局回放。

**明确排除（Out of scope）**：
- 账号密码注册/登录/OAuth、邀请码体系（仅做免注册访客 + `playerToken`）。
- 掼蛋 V2 Python gRPC/HTTP `RemoteBot` 推理服务（保持 `bot.Bot` 接口可扩展，不引入 gRPC/Python）。
- 房间聊天、排行榜/ELO、分布式多实例、中国象棋亚洲竞赛长将/长捉复杂判例、国际象棋超时单王判和细则。

Existing changes: `docs/design/design_v1.md`（未跟踪设计文档，保留不动）；其余文件来自初始模板提交 `afac698`（`github.com/nerdneilsfield/go-template`）。
Authorization: implementation（已授权由协调者分派至 Codex、Pi、OpenCode 执行）。

## Design and constraints

### 1. 仓库基线、入口与 `go:embed`

现有仓库已具备 Cobra CLI（`main.go`、`cmd/root.go`、`cmd/version.go`）、Zap 日志、`Makefile`/`justfile`/`Dockerfile`/`Dockerfile.goreleaser`/`.goreleaser.yml` 和 `lefthook.yml`（`gofumpt`、`goimports`、`go mod tidy -diff`、Conventional Commits）。

- **入口与重命名**：将模块与二进制名从 `go-template` 统一改为 `github.com/nerdneilsfield/boardgame-hub` / `boardgame-hub`（含 `Dockerfile.goreleaser`），在现有 Cobra 树下新增 `cmd/serve.go`（`boardgame-hub serve`，支持 `--addr`、`--db`、`--stockfish`、`--pikafish`、`--pikafish-nnue`），不另建 `cmd/server/main.go`。修复 `Makefile`/`justfile` 中 `cover` 目标将 `CGO_ENABLED=0` 与 `-race` 混用的问题。
- **按需引入依赖**：T1 引入 `modernc.org/sqlite`，T2 引入 `github.com/coder/websocket` 与 `github.com/notnil/chess`，避免 `go mod tidy` 移除未引用包。
- **`go:embed` 干净检出可用**：前端用本机已有的 `npm`（`node v26.13.0` / `npm 11.20.0`）构建至 `internal/web/dist`。将 `.gitignore` 中全局 `dist/` 改为 `/dist/`，并添加 `/internal/web/dist/*` 与 `!/internal/web/dist/placeholder.txt`（非隐藏文件），确保干净检出无 Node 时 `//go:embed dist` 与 `go test ./...` 均可正常编译；`Dockerfile` 改为 Node + Go 多阶段构建。

### 2. 核心组件与共享契约

#### 2.1 `internal/engine`（纯状态机，零网络依赖）

沿用设计文档的 `GameEngine` 接口，仅做三项必要补齐（不增设多余抽象）：

- 引擎内玩家标识统一采用稳定席位 ID（`"s0"`..`"s3"`），与人类 `userID`/Bot 解耦，接管席位时无需改写引擎状态。
- 增加 `MarshalState(GameState) (json.RawMessage, error)` 与 `UnmarshalState(json.RawMessage) (GameState, error)`，解决快照反序列化回具体类型的问题；`Apply` 不得原地修改入参 `state`。
- `Project(state, viewer)` 与 `ProjectEvent(event, viewer)` 在 `viewer == ""`（观战）或对手视角时过滤暗牌（象棋类直接透传事件，掼蛋隐藏他人手牌与私密还贡牌）。`LegalActions` 仅用于象棋类下发高亮走法，掼蛋不枚举全量手牌组合，改由内置简单合法回退（跟牌 Pass、首发最小单张、进贡最大非配牌、还贡最小合法牌）兜底。
- 投降与超时由 `Room` 统一裁决并落盘（双人局判对方胜，四人掼蛋判对方队胜）。

#### 2.2 `internal/room`（单 Goroutine Actor）

- **状态机**：`waiting` → `playing` → `finished` / `aborted`。
- **席位与连接隔离**：
  - `Conns map[SeatID]*ClientConn` 与 `Spectators map[string]*ClientConn` 分开维护；观战连接固定按 `viewer=""` 投影，禁止提交游戏动作。
  - 重连替换旧连接时，Actor 内通过指针相等性（`r.Conns[seatID] == conn`）校验当前活跃连接，直接忽略旧连接的延迟断线或排队动作（无需额外版本号字段）。
  - 每个 `ClientConn` 拥有独立写协程和容量 32 的出站 channel；慢连接满队时 Actor 仅从映射移除并关闭出站 channel，由连接协程调用 `ws.Close`，Actor 永不阻塞在网络写/关上。
  - `Room.cmdCh` 容量 128；已终局且无连接超过 30 分钟的房间从内存回收。
- **幂等与版本校验**：
  - 幂等键 `(seatID, actionID)` → 已提交 `version`，重启恢复时从 `match_events` 重建。
  - 先查幂等（命中直接返回原 `version` ACK）再校验 `expectedVersion`（不一致则回复含 `actionId` 和 `currentVersion` 的冲突错误并推送最新 `game.state`）。
- **AI 自战控制**：统一通过 `room.seat_config` 配置人类/Bot 席位；对局中房主（`HostID`）可发 `room.pause` / `room.resume` 与 `seat.takeover`（接管 Bot 席位；一人最多占一个席位）。

#### 2.3 `internal/protocol`（HTTP + WS 与暗牌边界）

- **访客鉴权**：`POST /api/guest` 用 `crypto/rand` 生成 token，SQLite 仅存 `SHA-256(token)`；`GET /api/me` 校验 `Authorization: Bearer <token>`。
- **WS 鉴权**：连入 `/ws` 后 5 秒内发送首帧 `room.join` `{roomId, token, role:"player"|"spectator"}`，避免 token 进 URL 日志。
- **接口清单**：
  - HTTP：`GET /healthz`, `POST /api/guest`, `GET /api/me`, `GET /api/rooms`, `POST /api/rooms`, `GET /api/rooms/{id}`, `GET /api/matches`, `GET /api/matches/{id}/replay`（M3）。
  - WS（C→S）：`room.join`, `room.ready`, `room.seat_config`, `room.start`, `room.pause`, `room.resume`, `seat.takeover`, `game.action`, `game.resign`。
  - WS（S→C）：`room.state`, `game.state`, `action.ack`, `error`。
- **暗牌与回放安全边界**：发牌随机种子用 `crypto/rand` 生成，任何 HTTP/WS/Replay 响应均不暴露原始 `seed`；进行中对局调用 `/replay` 返回 `403`，仅已终局对局开放回放。

#### 2.4 `internal/clock`（单调棋钟）

- 基于 `time.Now()` 单调时钟扣减 `ActivePlayers()` 剩余时间，支持 `initialMs` + `incrementMs` 及不限时模式。
- Room Actor 处理每条落子/控制命令前先结算一次当前耗时，已超时直接裁决（越期落子无效、非法动作不加秒）；`200ms` ticker 仅用于无命令时的超时唤醒。
- 暂停时冻结棋钟；服务端重启恢复后重置 `lastTick = time.Now()`（不扣宕机时间），保留暂停态。
- 前端用本地 `performance.now()` + `requestAnimationFrame` 递减展示 `remainingMs`，不依赖客户端墙钟。

#### 2.5 `internal/bot` 与 `internal/bot/uci`

- `Scheduler` 负责并发信号量（默认 4）、Pacing 延迟（如 AI 自战 `600ms`）和 `5s` 超时兜底。
- Room 维护递增 `botGen uint64`（每次状态变化、暂停、恢复、接管或终局递增并 cancel 在途 Bot）；被取消的 Bot 不提交兜底，过期 `botGen` 回包直接丢弃。
- `uci.Pool` 管理常驻进程池（默认 2 进程，`Threads=1`, `Hash=64`，跨局发 `ucinewgame`，每次发送 `position startpos moves ...` 与 `go movetime ...`，Pikafish 可选配 `--pikafish-nnue`）。超时发 `stop` 后最多等 `500ms` 排空 `bestmove`，未归位则杀进程重建，避免迟到结果串局。本地无引擎二进制时自动回退到内置兜底 Bot。

#### 2.6 `internal/store`（SQLite WAL 原子落盘）

- `modernc.org/sqlite` + `SetMaxOpenConns(1)` + 连接级 `PRAGMA journal_mode=WAL; synchronous=NORMAL; busy_timeout=5000;`（进程崩溃不丢已提交事务；事务内统一走 `*sql.Tx` 并及时关闭 `Rows`）。
- 提供单一事务方法 `CommitTransition(ctx, ...)` 原子写入 `match_events`（带 `(match_id, seat_id, action_id)` 唯一索引）、每 10 步及开局/终局的 `match_snapshots`，以及 `matches` 的 `version/status/result/clock/control`。Actor 仅在提交成功后更新内存并广播。
- 服务端启动时加载 `status='playing'` 对局：读最新快照并重放尾部 `match_events`，同时重建 `SeenAction`。

#### 2.7 三款游戏规则要点

- **国际象棋（`internal/engine/chess`）**：封装 `github.com/notnil/chess`。`State` 仅存不可变走法列表 `{Moves []string}`（不共享可变 `*chess.Game` 指针），除 `Outcome()` 外检查 `EligibleDraws()` 实现三次重复自动判和。
- **中国象棋（`internal/engine/xiangqi`）**：9×10 `a0–i9`（红方底线 0，UI 翻转）。实现 7 子走法与阻挡、将帅照面禁手、**困毙判负**、设计文档约定的 V1 简化三次重复判和（`(布局, 行棋方)`）及 120 半回合无吃子判和。
- **掼蛋（`internal/engine/guandan`）**：
  - 108 张实体牌分配唯一 `CardID (0..107)` 防双副重复引用。
  - 含逢人配的合法出牌由服务端按固定优先级（炸弹层级 > 主点高者）规范化解析并写入事件（不做复杂前端牌型歧义弹窗）；炸弹顺序 `四炸 < 五炸 < 同花顺 < 六炸..十炸 < 四王`。
  - 规则表：按队存级数（`2..A`，升至 A 封顶，打 A 拿头游且非 1+4 即过 A 胜，否则留级 A）；房间配置支持 `roundsMode: "upgrade"|"single"`；最大贡牌为非逢人配最大牌；还贡默认自然点数 `≤10` 非逢人配（若手中无则允许还最小非逢人配防死锁）；单贡末游 2 大王或双贡三四游合计 2 大王抗贡（头游首发）；接风仅统计在场未完席位全 Pass 后交由队友领牌。

### 3. 待确认项（Blocking unknowns）

1. **Go 工具链环境**：当前 shell `PATH` 中未找到 `go`（`go.mod` 为 `go 1.27.1`），本机亦无 `stockfish`/`pikafish`。需提供 `go` 路径或安装好 Go 后继续；无外部引擎时先用 mock UCI + 内置兜底 Bot 验证。
2. **默认方案确认**：(a) 复用现有 Cobra 结构重命名为 `boardgame-hub` 并新增 `serve` 子命令；(b) 按 T1→T9 顺序推进（M1/M2/M3 阶段验收），掼蛋同时支持 `upgrade`（默认）与 `single` 模式。

## Acceptance map

| ID | Behavior or invariant | Task | Check and expected result |
| --- | --- | --- | --- |
| A1 | `boardgame-hub serve` 启动、SQLite WAL 原子提交与访客鉴权 | T1 | `go test -race ./cmd/... ./internal/store/...` 通过；启动后 `/healthz` 200、`POST /api/guest` 返回 token、`GET /api/me` 鉴权通过（无 token 返 401） |
| A2 | 国际象棋双人联机、重连替换、观战隔离、幂等/版本校验与三次重复判和 | T2 | `go test -race ./internal/engine/chess/... ./internal/room/...` 通过：四步杀、三次重复自动和、旧连接替换后断线/动作被忽略、观战提交被拒、重复 `actionId` 幂等、旧 `expectedVersion` 返回纠偏快照 |
| A3 | 服务端重启后从 SQLite 恢复状态、版本与 `actionId` 去重 | T2 | 集成测试重建 `RoomManager` 加载同一 SQLite，棋盘/版本一致且重发原 `actionId` 不重复执行 |
| A4 | 干净检出可跑 Go 测试，前端嵌入 `CGO_ENABLED=0` 单二进制可玩国际象棋 | T3 | 未构建前端时 `go test ./...` 通过；`npm --prefix web run build` + `make build` 产出单二进制，启动后 `/` 与 SPA 正常、双端对局并刷新恢复 |
| A5 | 单调棋钟同步裁决、加秒、暂停持久化与前端倒计时 | T4 | `go test -race ./internal/clock/... ./internal/room/...` 通过：越期动作先于 tick 到达仍判超时、非法动作不加秒、暂停重启不扣时；前端构建通过 |
| A6 | Bot 调度器、`botGen` 取消防穿越、UCI 进程池隔离与 AI 自战（暂停/接管） | T5 | `go test -race ./internal/bot/... ./internal/room/...` 通过：mock UCI 验证池限流与超时 kill 重建不串局、pause/resume 丢弃旧回包、双 Bot 自战+观战+接管 |
| A7 | 中国象棋规则（7 子/阻挡/照面/困毙判负/三次重复/120 半回合）与前端可玩 | T6 | `go test -race ./internal/engine/xiangqi/... ./internal/room/...` 通过；前端构建并可玩人机/自战（有 Pikafish 时加跑真实冒烟，缺失时标明仅测 mock/兜底） |
| A8 | 掼蛋全套规则（实体牌 ID、逢人配、炸弹层级、进/还/抗贡、接风、过 A）且不泄暗牌 | T7 | `go test -race ./internal/engine/guandan/...` 用固定牌面覆盖上述规则分支（含无 `≤10` 牌还贡、双贡抗贡），断言投影与事件零暗牌零 `seed` 泄露 |
| A9 | 掼蛋启发式 AI 仅凭过滤视角稳定完成多局 4-Bot 自战 | T8 | `go test -race ./internal/bot/guandan_ai/...` 通过：固定阶段夹具 + 20 局（单局与升级局）4-Bot 自战在预算内全部正常终局、零非法动作 |
| A10 | 掼蛋牌桌交互与三款游戏 `match_events` 对局回放 | T9 | `npm --prefix web run build` + `make build` 成功；测试校验三款游戏回放与进行中局回放 `403`（无 `seed`），单二进制完成掼蛋 1 人 + 3 Bot 对局并复盘 |

## Execution

Read this plan and linked spec ([docs/design/design_v1.md](../design/design_v1.md)); use counterweight's `references/deep.md` execution loop. Run ready tasks in dependency order, one task at a time; verify, inspect diff, commit (Conventional Commits), and update this plan before the next task.

### T1: 项目重命名、服务端骨架与 SQLite 原子持久层

Status: done
Depends on: none
Acceptance: A1
Targets: `go.mod`, `main.go`, `cmd/root.go`, `cmd/version.go`, `cmd/version_test.go`, `Makefile`, `justfile`, `.golangci.yml`, `lefthook.yml`, `.gitignore`, `Dockerfile`, `Dockerfile.goreleaser`, `.goreleaser.yml`; 新增 `cmd/serve.go`, `internal/store/sqlite.go`, `internal/store/schema.sql`, `internal/store/store_test.go`, `internal/protocol/messages.go`
Contracts: `Store`（`CreateGuest`, `AuthToken`, `CreateMatch`, `CommitTransition`, `LoadActiveMatches`, `ListMatches`, `LoadReplay`）；HTTP `/healthz`, `POST /api/guest`, `GET /api/me`

- [x] 迁移模板命名为 `boardgame-hub`（含 `Dockerfile.goreleaser`），修复 `cover` 目标 CGO/`-race` 冲突；引入 `modernc.org/sqlite`，实现 `internal/store` 单事务 `CommitTransition` 与基础 HTTP 服务。
- [x] 验证（cwd: 仓库根目录）：`go test -race ./cmd/... ./internal/store/...` 通过；启动 `go run . serve --addr 127.0.0.1:18080 --db /tmp/bgh-t1.db`，`curl` 验证 `/healthz` 200、`POST /api/guest` 发 token、`GET /api/me` 鉴权通过且无 token 返 401。
- [x] Inspect the diff for scope, contract mistakes, and unnecessary code.
- [x] Commit: `feat: bootstrap boardgame-hub server and atomic sqlite store`

Evidence: commit `e47dcef` (Pi): `go test -race -v ./cmd/... ./internal/store/...` PASS, `go vet ./...` clean, `golangci-lint run -c .golangci.yml` 0 issues, real `serve` HTTP smoke passed (`/healthz` 200, `/api/guest` 201, `/api/me` 200/401, WAL verified).

### T2: 通用引擎契约、房间 Actor、WS 协议与国际象棋后端闭环

Status: done
Depends on: T1
Acceptance: A2, A3
Targets: 新增 `internal/engine/engine.go`, `internal/engine/registry.go`, `internal/engine/chess/chess.go`, `internal/engine/chess/chess_test.go`, `internal/room/actor.go`, `internal/room/manager.go`, `internal/room/conn.go`, `internal/room/room_test.go`; 修改 `go.mod`, `internal/protocol/messages.go`, `cmd/serve.go`
Contracts: `GameEngine`（稳定 `SeatID`、不可变 `Apply`、`MarshalState`/`UnmarshalState`、`Project`/`ProjectEvent`）；WS 首帧 `room.join` 鉴权；`r.Conns[seatID] == conn` 防旧连接竞态；连接协程独立关 WS；幂等先于版本校验；先提交事务再发布内存与广播

- [x] 引入 `github.com/coder/websocket` 与 `github.com/notnil/chess`，实现 `engine` 注册表、国际象棋引擎（不可变走法列表状态、三次重复自动和）、Room Actor / `RoomManager`（观战隔离、慢连接踢出、投降、SQLite 恢复状态与 `SeenAction`）及 WS/HTTP 路由。
- [x] 验证（cwd: 仓库根目录）：`go test -race ./internal/engine/chess/... ./internal/room/...` 覆盖四步杀、三次重复、旧连接替换拦截、观战拒步、重复 `actionId` 幂等、旧 `expectedVersion` 纠偏及重建 `RoomManager` 重启恢复。
- [x] Inspect the diff for scope, contract mistakes, and unnecessary code.
- [x] Commit: `feat: add room actor, websocket protocol, and chess engine`

Evidence: commit `b0a4d33` (Codex): `go test -race`、 `go vet`、`golangci-lint`（0 issues）、`go mod tidy -diff` 与 CLI 真实 HTTP 冒烟全通。

### T3: React 前端工程、国际象棋 UI 与 `go:embed` 单二进制（M1 验收切片）

Status: pending
Depends on: T2
Acceptance: A4
Targets: 新增 `internal/web/embed.go`, `internal/web/dist/placeholder.txt`, `web/`（`package.json`, `package-lock.json`, `vite.config.ts`, `src/net/`, `src/store/`, `src/pages/Lobby.tsx`, `src/pages/Room.tsx`, `src/games/chess/ChessBoard.tsx`）；修改 `cmd/serve.go`, `Makefile`, `justfile`, `.gitignore`, `Dockerfile`, `.goreleaser.yml`
Contracts: `.gitignore` 用 `/dist/` + `!/internal/web/dist/placeholder.txt`；前端 WS 客户端遵循 T2 协议（`localStorage` 访客 token、首帧 `room.join`、UUID `actionId`、自动重连）

- [ ] 初始化 Vite + React + TypeScript + Tailwind + Zustand 工程，实现大厅建房/分享链接、房间容器与国际象棋 SVG 棋盘（合法落点高亮、升变选择、投降），接入 `internal/web` 嵌入挂载并更新构建脚本与多阶段 `Dockerfile`。
- [ ] 验证（cwd: 仓库根目录）：未构建前端时 `go test ./...` 通过；`npm --prefix web run build` 与 `make build` 产出 `./boardgame-hub` 单二进制；启动 `./boardgame-hub serve --addr 127.0.0.1:18080 --db /tmp/bgh-m1.db` 验证 `/`、静态资源、SPA 回退及双端国际象棋对局刷新恢复。
- [ ] Inspect the diff for scope, contract mistakes, and unnecessary code.
- [ ] Commit: `feat: add react web client, chess board UI, and embedded single-binary build`

Evidence: pending

### T4: 服务端单调棋钟与超时裁决

Status: pending
Depends on: T3
Acceptance: A5
Targets: 新增 `internal/clock/clock.go`, `internal/clock/clock_test.go`; 修改 `internal/room/actor.go`, `internal/room/room_test.go`, `internal/protocol/messages.go`, `internal/store/sqlite.go`, `web/src/pages/Room.tsx`
Contracts: Actor 每条命令前同步扣时裁决 + `200ms` 唤醒 ticker；非法动作不加秒；暂停与剩余时间随事务持久化，重启不扣宕机时间；前端基于 `performance.now()` 倒计时

- [ ] 实现 `internal/clock` 并接入 Room 同步结算、超时终局与 SQLite 持久化；前端用 `performance.now()` + `requestAnimationFrame` 展示倒计时。
- [ ] 验证（cwd: 仓库根目录）：`go test -race ./internal/clock/... ./internal/room/...` 覆盖越期动作先于 tick 到达仍判超时、加秒、暂停重启不扣时；`npm --prefix web run build` 通过。
- [ ] Inspect the diff for scope, contract mistakes, and unnecessary code.
- [ ] Commit: `feat: add monotonic match clock and timeout adjudication`

Evidence: pending

### T5: 统一 Bot 调度器、通用 UCI 进程池与 AI 对战/自战控制

Status: pending
Depends on: T4
Acceptance: A6
Targets: 新增 `internal/bot/bot.go`, `internal/bot/scheduler.go`, `internal/bot/fallback.go`, `internal/bot/uci/pool.go`, `internal/bot/uci/pool_test.go`; 修改 `internal/room/actor.go`, `internal/room/room_test.go`, `internal/protocol/messages.go`, `cmd/serve.go`, `web/src/pages/Lobby.tsx`, `web/src/pages/Room.tsx`
Contracts: `bot.Bot` 仅消费 `Project` 视角；Room 用 `botGen` 丢弃过时回包、取消不提交兜底；`uci.Pool` 1 搜索/借用、超时 `stop` 限时排空否则 kill 重建、跨局 `ucinewgame`；WS `room.pause`/`room.resume`/`seat.takeover`/`room.seat_config`

- [ ] 实现信号量限流与 Pacing 的 `Scheduler`、通用 `uci.Pool`（Stockfish/Pikafish 共用）与内置兜底 Bot；在 Room 与前端接入人机建房、全 Bot 自战、观战暂停/恢复与人类接管席位。
- [ ] 验证（cwd: 仓库根目录）：`go test -race ./internal/bot/... ./internal/room/...` 用 mock UCI 子进程验证限流、超时迟到 `bestmove` 隔离与进程重建、pause/resume 丢弃旧 `botGen`、双 Bot 国际象棋自战+接管；若有 `engines/stockfish` 额外跑真实冒烟。
- [ ] Inspect the diff for scope, contract mistakes, and unnecessary code.
- [ ] Commit: `feat: add bot scheduler, uci engine pool, and ai self-play controls`

Evidence: pending

### T6: 中国象棋规则引擎、Pikafish 接入与前端棋盘（M2 验收切片）

Status: pending
Depends on: T5
Acceptance: A7
Targets: 新增 `internal/engine/xiangqi/xiangqi.go`, `internal/engine/xiangqi/rules.go`, `internal/engine/xiangqi/xiangqi_test.go`, `web/src/games/xiangqi/XiangqiBoard.tsx`; 修改 `internal/bot/uci/pool.go`, `cmd/serve.go`, `web/src/pages/Lobby.tsx`, `web/src/pages/Room.tsx`
Contracts: 9×10 `a0–i9`（红方底线 0，UI 翻转）；V1 简化三次重复判和与 120 半回合无吃子判和；支持 `--pikafish` 与 `--pikafish-nnue`

- [ ] 实现纯 Go 中国象棋规则引擎（7 子走法与阻挡、将帅照面禁手、将死、困毙判负、三次重复与 120 半回合判和），接入 Pikafish UCI 与兜底 Bot，实现前端 SVG 中国象棋棋盘（楚河汉界、九宫格、高亮合法落点、红黑视角翻转）。
- [ ] 验证（cwd: 仓库根目录）：`go test -race ./internal/engine/xiangqi/... ./internal/room/...` 覆盖全部规则边界与人机/自战闭环；`npm --prefix web run build` + `make build` 成功（有 Pikafish + NNUE 时加跑真实冒烟，缺失时标明仅测 mock/兜底）。
- [ ] Inspect the diff for scope, contract mistakes, and unnecessary code.
- [ ] Commit: `feat: add xiangqi engine, pikafish support, and board UI`

Evidence: pending

### T7: 掼蛋规则引擎与核心单元测试

Status: done
Depends on: T2
Acceptance: A8
Targets: 新增 `internal/engine/guandan/cards.go`, `internal/engine/guandan/pattern.go`, `internal/engine/guandan/tribute.go`, `internal/engine/guandan/engine.go`, `internal/engine/guandan/guandan_test.go`; 修改 `cmd/serve.go`
Contracts: `Engine.ID() == "guandan"`，4 席两队，108 张实体牌唯一 `CardID (0..107)`；规范化牌型解析；`upgrade`/`single` 模式；`Project`/`ProjectEvent` 严防暗牌泄露

- [x] 实现纯 Go 掼蛋状态机：洗发、级牌与逢人配牌型解析与炸弹优先级、接风、单/双进贡与还贡（含无 `≤10` 牌回退）及抗贡、按队升级与过 A 终局、视角脱敏与快照序列化。
- [x] 验证（cwd: 仓库根目录）：`go test -race -v ./internal/engine/guandan/...` 用固定牌面覆盖逢人配全部牌型、炸弹层级、单/双进贡/还贡回退/抗贡、接风、过 A 与留级 A，以及投影和事件零暗牌泄露断言。
- [x] Inspect the diff for scope, contract mistakes, and unnecessary code.
- [x] Commit: `feat: add guandan game engine with wildcard and tribute rules`

Evidence: commit `c61c0aa` (Codex): `go test -race -count=1 -v ./internal/engine/guandan/...` 8 个顶层用例全通，`go vet` 与 `golangci-lint` 0 issues（`cmd/serve.go` 注册将在集成阶段统一接入）。

### T8: 掼蛋 Go 原生启发式 AI（`guandan_ai`）

Status: pending
Depends on: T5, T7
Acceptance: A9
Targets: 新增 `internal/bot/guandan_ai/decompose.go`, `internal/bot/guandan_ai/bot.go`, `internal/bot/guandan_ai/bot_test.go`; 修改 `cmd/serve.go`
Contracts: 实现 `bot.Bot`，仅消费 `DecideRequest.View`，带步数/时间上限，覆盖 `playing`/`tribute`/`return_tribute` 全阶段

- [ ] 实现限时启发式拆牌器与出牌决策器（首发、跟牌、队友让牌、残局冲刺、进/还贡选牌），注册到 Bot 工厂并跑通 4 人并行 Bot 调度。
- [ ] 验证（cwd: 仓库根目录）：`go test -race ./internal/bot/guandan_ai/... ./internal/room/...` 通过：固定手牌验证各阶段决策，20 个固定种子（含单局与升级局）4-Bot 自战全部在预算内正常结束、零非法动作、零死锁。
- [ ] Inspect the diff for scope, contract mistakes, and unnecessary code.
- [ ] Commit: `feat: add heuristic guandan AI bot`

Evidence: pending

### T9: 掼蛋前端牌桌与基于 `match_events` 的对局回放（M3 验收切片）

Status: pending
Depends on: T6, T8
Acceptance: A10
Targets: 新增 `web/src/games/guandan/GuandanTable.tsx`, `web/src/pages/Replay.tsx`; 修改 `internal/store/sqlite.go`, `cmd/serve.go`, `web/src/pages/Lobby.tsx`, `web/src/pages/Room.tsx`, `web/src/App.tsx`
Contracts: `GET /api/matches` 返回对局列表；`GET /api/matches/{id}/replay` 对 `playing` 局返回 `403`，对已终局返回不含 `seed` 的逐手回放帧

- [ ] 实现掼蛋牌桌 UI（理牌排序、多选出牌、不出、进贡/还贡选牌面板、余牌数与级数显示）；实现后端回放 API 与前端通用回放器（支持 Chess / Xiangqi / Guandan 逐步前进/后退）。
- [ ] 验证（cwd: 仓库根目录）：`go test -race ./...`、`npm --prefix web run build`、`make build` 全通；测试覆盖三款游戏回放（含进行中局 `403` 及无 `seed` 校验），单二进制完成掼蛋 1 人 + 3 Bot 对局并在回放页逐步还原。
- [ ] Inspect the diff for scope, contract mistakes, and unnecessary code.
- [ ] Commit: `feat: add guandan table UI and match event replay`

Evidence: pending

## Final acceptance

在仓库根目录验证：
1. 干净检出（未构建前端）下 `go test ./...` 通过；随后 `make build`（含 `npm --prefix web run build` 与 `CGO_ENABLED=0 go build`）产出单个 `./boardgame-hub` 二进制。
2. `go test -race ./...`、`go vet ./...`、`make fmt-check` 全部通过。
3. 启动 `./boardgame-hub serve --addr 127.0.0.1:18080 --db /tmp/boardgame-hub-e2e.db`，端到端冒烟国际象棋（双人/重连/重启恢复/超时/回放）、中国象棋（人机/自战/暂停/接管/回放）与掼蛋（1 人 + 3 Bot/暗牌不泄露/已终局回放与进行中局回放 `403`）。

## Progress and handoff

- Last completed task: T1–T9 全部完成并本地提交（18 commits，`afac698..c5cbc16`）。
- Final verification (`HEAD = c5cbc16`):
  - `make fmt-check`、`go vet ./...`、`golangci-lint run -c .golangci.yml`（0 issues）、`go test -race -count=1 ./...`（全部 11 个含测试 Go 包通过）、`goreleaser check`、`make build-all` 全部通过；
  - 真实 Stockfish 19 人机与自我对战、单二进制 30/30 E2E、Gemini 4 Hydrogen 独立审查（0 Critical，5 Major + 5 Minor 全部修复并提交）及真实 Orca 浏览器全量复测全部通过。
- Next ready task: none（`pikafish` 未安装，中象 AI 已验证 mock UCI 与内置兜底路径，后续放入 `engines/pikafish` 即可自动接入）。
- Blockers: none
