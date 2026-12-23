# Boardgame Hub

[![CI](https://github.com/nerdneilsfield/boardgame-hub/actions/workflows/ci.yml/badge.svg)](https://github.com/nerdneilsfield/boardgame-hub/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/nerdneilsfield/boardgame-hub)](https://github.com/nerdneilsfield/boardgame-hub/releases)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

Boardgame Hub 是可自托管的多人棋牌服务，内置国际象棋、中国象棋、五子棋、黑白棋、斗兽棋、掼蛋、斗地主、德州扑克和麻将九款多人游戏，另提供单人数独。服务端和网页前端打包在同一个 `CGO_ENABLED=0` Go 二进制中，使用 SQLite 持久化对局，支持好友联机、五档难度 AI、实时观战和终局回放。

## 主要特性

- 单二进制部署：服务端、网页前端与斗地主神经网络权重编译进同一个 `CGO_ENABLED=0` Go 可执行文件，数据持久化到单个 SQLite 文件。
- 赛博霓虹：新用户默认使用深色霓虹界面，可在外观设置中切换。黑白棋与斗兽棋均提供交互练习；系统开启减少动态效果后会简化动画。
- 五子棋：15×15 自由规则，黑先白后，横竖斜任一方向连成五子及以上获胜，无禁手。支持好友对局、五档电脑对手和一步取胜练习。
- 单人数独：从大厅进入 `/sudoku`，可选入门、简单、普通、困难、专家、大师六档（分别有 50、42、34、28、26、24 个提示数）。每题有唯一解，支持键盘和触屏、冲突标记、撤销和本浏览器自动存档。
- 九款多人游戏与五档 AI：支持国际象棋、中国象棋、五子棋、黑白棋、斗兽棋、掼蛋、斗地主、德州扑克和麻将，所有 Bot 统一提供 `入门`、`简单`、`普通`、`困难`、`大师` 五档难度，牌类 AI 仅读取本席可见信息。
- 完整的房间与观战控制：免注册生成访客身份即可建房或凭链接加入；房主可调整席位与难度、暂停或继续计时、原地重开或重新选座，也可在房间内或大厅列表手动关闭房间；观战者可切换视角并中途接管 Bot 席位。
- 恢复、回放与交互教程：服务重启后自动恢复进行中的对局（全 Bot 房间恢复后默认暂停），已结束对局提供逐手回放；内置 `/learn` 规则教程、四套页面主题、棋盘/牌桌配色与浏览器合成音效。

## 快速开始

### 使用 Docker（推荐）

GHCR 镜像支持 `linux/amd64` 和 `linux/arm64`，已内置 Stockfish、Pikafish 以及 `pikafish.nnue` 权重。以下命令将 SQLite 数据库保存在命名卷 `boardgame-hub-data` 中，重建容器后历史记录和未完成对局仍然保留。

```sh
docker run -d --name boardgame-hub \
  -p 8080:8080 \
  -v boardgame-hub-data:/data \
  ghcr.io/nerdneilsfield/boardgame-hub:latest
```

启动后在浏览器打开 <http://localhost:8080> 进入大厅，或请求 <http://localhost:8080/healthz> 确认返回 `{"status":"ok"}`。

容器进程以 UID/GID `65532:65532` 运行，默认数据库路径为 `/data/boardgame-hub.db`。如果将命名卷换成宿主机绑定目录，该目录需要赋予 `65532:65532` 写入权限。

### 使用预编译二进制

从 [GitHub Releases](https://github.com/nerdneilsfield/boardgame-hub/releases) 下载对应平台（Linux、macOS、Windows 的 `amd64` 或 `arm64`）的压缩包，解压后直接运行：

```sh
./boardgame-hub serve
```

二进制已内嵌前端页面与斗地主神经网络权重，无需安装 Node.js 或 Python。如果本机安装了 Stockfish 或 Pikafish，服务会自动查找并启用；未找到外部引擎时，中国象棋使用内置纯 Go 搜索 AI，国际象棋回退为仅选首个合法着法的兜底 Bot。

## 游戏与 AI 说明

房间内将空位切换为 Bot 时默认设为 `2 · 简单` 档，房主可在等待期按席位单独调整。

| 游戏 | 人数与主要规则选项 | AI 引擎与难度实现 |
| --- | --- | --- |
| 国际象棋 (`chess`) | 2 人；不限时、3+2、10+5、30+0 | Stockfish（UCI）；入门与简单采用浅层 MultiPV 采样，普通与困难启用 `UCI_LimitStrength`/`UCI_Elo`，大师使用满级搜索 |
| 黑白棋 (`reversi`) | 2 人，自动跳过无合法落子的回合，终局数子 | Alpha-Beta 搜索，辅助显示翻子数与评分 |
| 斗兽棋 (`jungle`) | 2 人，攻入兽穴或封锁对方获胜，连续 100 手未吃子判和 | Alpha-Beta 搜索，评估子力和进攻距离 |
| 五子棋 (`gomoku`) | 2 人，支持不限时和计时对局 | 内置五连窗口评分，优先取胜和堵四，难度越高选点的随机性越低 |
| 中国象棋 (`xiangqi`) | 2 人；不限时、3+2、10+5、30+0 | 优先使用 Pikafish（UCI + NNUE）限强；无外部引擎时自动回退至内置纯 Go Alpha-Beta 与吃子静态搜索 |
| 掼蛋 (`guandan`) | 4 人 2v2；单局/升级赛、地方预设、起打级牌、3 种洗牌、进还贡、逢人配、过 A 模式、必打级牌 | 内置纯 Go 拆牌评估、公开记牌统计与残局 2v2 条件采样推演，兼容全部地方规则预设 |
| 斗地主 (`doudizhu`) | 3 人；0–3 分叫分、最多重发 3 次、标准/不洗牌炸弹场、春天与炸弹翻倍 | 叫分由纯 Go 评估；出牌在入门与简单档使用启发式采样，普通至大师档使用内嵌 `esrrhs/doudizhu_ai` 纯 Go 三角色神经网络 |
| 德州扑克 (`texas_holdem`) | 2–6 人（满 2 人可开局）；初始筹码 200–100,000、自定义盲注、每 6 手升盲、主池/边池结算 | 内置纯 Go 169 类位置与筹码翻前范围、基于公开下注历史的贝叶斯范围缩窄、阻断牌与边池联合采样及多街期望决策 |
| 麻将 (`mahjong`) | 4 人；日本立直（赤宝牌、食断、多响/头跳）、四川血战到底（换三张、定缺、封顶 3–6 番、自摸加底或加番）、国标 81 番（花牌、起和门槛 4 或 8 番）；单局、东风圈、半庄圈 | 内置纯 Go 三规则共用内核：五进制查表向听与进张、规则专属目标评估（立直打点、川麻定缺与刮风下雨、国标 8 番逆向规划）、公开信息危险度模型 |

## 设计文档

- [docs/design/design_v1.md](docs/design/design_v1.md)：整体架构、目录结构与核心抽象。
- [docs/design/mahjong_architecture.md](docs/design/mahjong_architecture.md)：麻将引擎的规则插件架构、牌张编码、三层计算分离，三套规则的规范与边界裁决，以及麻将 AI 的评估与防守模型。
- [docs/design/ai_architecture.md](docs/design/ai_architecture.md)：六款游戏的 AI 引擎结构、五档难度校准方式与提示接口。

## 命令行与配置

`./boardgame-hub version` 输出版本号、提交哈希和构建时间。`./boardgame-hub --help` 列出全部子命令，全局参数 `-v`（`--verbose`）开启调试日志。

| `serve` 参数 | 说明 | 默认值 |
| --- | --- | --- |
| `--addr` | HTTP 与 WebSocket 监听地址 | `:8080` |
| `--db` | SQLite 数据库文件路径 | `./boardgame-hub.db` |
| `--stockfish` | Stockfish 可执行文件路径 | 自动查找 |
| `--pikafish` | Pikafish 可执行文件路径 | 自动查找 |
| `--pikafish-nnue` | Pikafish NNUE 权重文件路径 | 自动查找 |
| `--bot-delay` | Bot 最小思考停顿时长（设为 `0` 关闭人工停顿，实际停顿上限为该值的 2 倍） | `900ms` |

外部 UCI 引擎与权重按以下优先级查找，命中第一项即停止：

1. 命令行参数：`--stockfish`、`--pikafish`、`--pikafish-nnue`。
2. 环境变量：`BOARDGAME_HUB_STOCKFISH`、`BOARDGAME_HUB_PIKAFISH`、`BOARDGAME_HUB_PIKAFISH_NNUE`。
3. 权重就近路径（仅 `pikafish.nnue`）：已解析 `pikafish` 可执行文件同目录下的 `pikafish.nnue`。
4. 本地目录：`./engines/<name>`。
5. 容器目录：`/engines/<name>`。
6. 系统 `$PATH`（仅限可执行文件）。

### HTTP 与 WebSocket 接口摘要

服务提供以下主要入口：

- `GET /healthz` 与 `GET /api/version`：健康检查与构建版本信息。
- `POST /api/guest` 与 `GET /api/me`：创建和校验访客 Bearer Token。
- `GET /api/rooms`、`GET /api/rooms/{id}`、`POST /api/rooms`、`DELETE /api/rooms/{id}`：查询、创建和关闭房间（关闭房间仅限房主）。
- `GET /ws`：房间实时同步、入座/换座、对局操作、观战视角切换与房主控制（鉴权 Token 通过首帧 `room.join` 发送）。
- `GET /api/matches` 与 `GET /api/matches/{id}/replay`：查询对局列表与已结束对局的逐手回放。

## 本地源码构建与验证

本地从源码构建需要安装 Go 1.27.1 及以上版本、Node.js 22（含 npm）、`make` 和 `rsync`。在仓库根目录依次执行以下命令编译单二进制并启动服务：

```sh
npm --prefix web ci
make build-all
./boardgame-hub serve
```

在浏览器打开 <http://localhost:8080> 即可验证运行。

运行完整质量检查需要安装 `golangci-lint` 2.15.0 和 `GoReleaser` 2.20.3。`make check` 会安装前端依赖、运行 TypeScript 类型检查与 Vite 生产构建、编译 `CGO_ENABLED=0` 单二进制，然后依次执行 Go 格式检查、lint、`go vet`、覆盖率测试和 GoReleaser 配置校验。

```sh
make check
go test -race -count=1 ./...
```

在未安装 Docker 守护进程的环境中，运行 `make release-test` 可生成本地发布快照。向仓库推送 `v*` 标签后，GitHub Actions 会自动发布跨平台压缩包、GHCR 多架构镜像、校验和文件及构建证明。

## 许可证

Boardgame Hub 本身采用 [MIT 许可证](LICENSE)。项目内嵌的斗地主推理代码与模型权重来自 `esrrhs/doudizhu_ai`，采用 [MIT 许可证](third_party/esrrhs-doudizhu_ai-f21caa0/LICENSE)。Docker 镜像内打包的 Stockfish、Pikafish 及 Pikafish NNUE 权重沿用各自上游许可证。
