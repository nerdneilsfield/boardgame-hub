projectname := "boardgame-hub"
pkg := "github.com/nerdneilsfield/boardgame-hub"
version := `git describe --tags --always --dirty 2>/dev/null || echo dev`
commit := `git rev-parse --short HEAD 2>/dev/null || echo none`
date := `date -u +%Y-%m-%dT%H:%M:%SZ`
buildinfo := pkg + "/internal/buildinfo"
ldflags := "-X " + buildinfo + ".Version=" + version + " -X " + buildinfo + ".Commit=" + commit + " -X " + buildinfo + ".Date=" + date

# 列出所有可用的命令
default:
    @just --list

# 构建 Golang 二进制文件（前端需已同步到 internal/web/dist）
build:
    CGO_ENABLED=0 go build -ldflags '{{ldflags}}' -o {{projectname}} .

# 构建前端并同步到 internal/web/dist（保留 placeholder.txt）
build-web:
    npm --prefix web run build
    rsync -a --delete --exclude 'placeholder.txt' web/dist/ internal/web/dist/

# 先构建前端，再编译单一二进制
build-all: build-web && build

# 安装 Golang 二进制文件
install:
    go install -ldflags '{{ldflags}}' .

# 运行应用程序
run:
    go run -ldflags '{{ldflags}}' .

# 运行测试并显示覆盖率
test:
    CGO_ENABLED=0 go test --cover -parallel=1 -v -coverprofile=coverage.out ./...
    go tool cover -func=coverage.out | sort -rnk3

# 清理环境
clean:
    rm -rf coverage.out dist {{projectname}} {{projectname}}.exe

# 显示测试覆盖率
cover:
    go test -v -race ./... -coverprofile=coverage.out
    go tool cover -func=coverage.out

# 格式化 Go 文件
fmt:
    go tool gofumpt -l -w .
    go tool goimports -w -local {{pkg}} .
    gofmt -w .

# 检查 Go 文件格式
fmt-check:
    test -z "$(go tool gofumpt -l .)" || { echo "gofumpt: files need formatting"; exit 1; }
    test -z "$(go tool goimports -l -local {{pkg}} .)" || { echo "goimports: files need formatting"; exit 1; }
    test -z "$(gofmt -l .)" || { echo "gofmt: files need formatting"; exit 1; }

# 安装 Git hooks
hooks:
    go tool lefthook install

# 运行 go vet
vet:
    go vet ./...

# 运行 linter
lint:
    golangci-lint run -c .golangci.yml

# 安装前端依赖，构建单一二进制并运行 CI 检查
check:
    npm --prefix web ci
    just build-all
    just fmt-check lint vet test release-check

# 校验 goreleaser 配置
release-check:
    goreleaser check

# 构建本地发布快照，无需 Docker
release-test:
    goreleaser release --snapshot --clean --skip=docker
