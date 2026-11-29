# Boardgame Hub

Boardgame Hub 是可自托管的多人桌游服务，支持国际象棋、中国象棋和掼蛋。你可以建房和朋友或 AI 对局，也可以观战和回放已结束的对局。一个 Go 二进制同时提供网页和对局服务。

## 本地运行

安装 Go 1.27.1 或更新版本、Node.js 22（含 npm）、make 和 rsync，然后在仓库根目录执行。

```sh
npm --prefix web ci
make build-all
./boardgame-hub serve
```

在浏览器打开 <http://localhost:8080>，创建房间并选择游戏。

## Docker

GHCR 镜像支持 Linux amd64 和 arm64，内置 Stockfish、Pikafish 和 Pikafish NNUE 权重。以下命令将 SQLite 数据保存在 Docker 命名卷中，容器重建后仍可使用同一个卷。

```sh
docker run -d --name boardgame-hub \
  -p 8080:8080 \
  -v boardgame-hub-data:/data \
  ghcr.io/nerdneilsfield/boardgame-hub:latest
```

打开 <http://localhost:8080>，或请求 `/healthz` 检查服务。容器以 UID/GID `65532:65532` 运行。若用主机目录替代命名卷，该目录须允许此用户写入。数据库路径是容器内的 `/data/boardgame-hub.db`。

## 命令行

`./boardgame-hub version` 显示版本、提交和构建时间。`./boardgame-hub --help` 列出子命令，`./boardgame-hub serve --help` 显示服务参数。

| `serve` 参数 | 用途 | 默认值 |
| --- | --- | --- |
| `--addr` | HTTP 监听地址 | `:8080` |
| `--db` | SQLite 数据库路径 | `./boardgame-hub.db` |
| `--stockfish` | Stockfish 可执行文件路径 | 自动查找 |
| `--pikafish` | Pikafish 可执行文件路径 | 自动查找 |
| `--pikafish-nnue` | Pikafish NNUE 权重文件路径 | 自动查找 |

本地运行时可将引擎放在 `./engines/`，也可用参数指定路径。未找到棋类引擎时，服务使用内置 Bot。掼蛋使用内置 AI。

## 检查与发布

安装 golangci-lint 2.15.0 和 GoReleaser 2.20.3 后，运行 `make check` 或 `just check`。这两个命令会安装前端依赖，执行 TypeScript 检查和 Vite 构建，编译单二进制，再运行 Go 格式检查、lint、vet、测试和 GoReleaser 配置检查。

`make release-test` 和 `just release-test` 可在没有 Docker 守护进程的机器上构建本地发布快照。推送 `v*` tag 会发布 GitHub Release 二进制和 GHCR 镜像，并生成校验和及构建证明。

## 许可证

Boardgame Hub 使用 [MIT 许可证](LICENSE)。镜像内的棋类引擎和 NNUE 权重沿用各自的许可证。
