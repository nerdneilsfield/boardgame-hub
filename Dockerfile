# Stage 1: build the web frontend with Node.
FROM node:26-alpine AS web
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/index.html web/tsconfig*.json web/vite.config.ts ./
COPY web/src/ ./src/
RUN npm run build

# Stage 2: compile the Go server with the frontend embedded via go:embed.
FROM golang:1.27.4-alpine AS build
ARG VERSION=dev
ARG COMMIT=none
ARG DATE=unknown
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY main.go ./
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY third_party/ ./third_party/
RUN rm -rf internal/web/dist
COPY --from=web /web/dist/ ./internal/web/dist/
RUN CGO_ENABLED=0 go build -trimpath \
    -ldflags "-s -w \
    -X github.com/nerdneilsfield/boardgame-hub/internal/buildinfo.Version=${VERSION} \
    -X github.com/nerdneilsfield/boardgame-hub/internal/buildinfo.Commit=${COMMIT} \
    -X github.com/nerdneilsfield/boardgame-hub/internal/buildinfo.Date=${DATE}" \
    -o /out/boardgame-hub .

FROM debian:bookworm-slim AS engines
ARG TARGETARCH
WORKDIR /tmp/pikafish
RUN set -eux; \
    apt-get update; \
    apt-get install -y --no-install-recommends ca-certificates curl p7zip-full; \
    mkdir -p /engines; \
    curl -fsSL --retry 3 -o pikafish.7z https://github.com/official-pikafish/Pikafish/releases/download/Pikafish-2026-09-06/Pikafish.2026-09-06.7z; \
    echo '41952bbfe2520faceb5902c69e6ab4845cc999841d2b49a95cc1be7867a25e5b  pikafish.7z' | sha256sum -c -; \
    7z e -o/engines pikafish.7z pikafish.nnue Copying.txt NNUE-License.md; \
    case "$TARGETARCH" in \
        amd64) \
            7z e pikafish.7z Pikafish-Linux-x86-64-universal; \
            install -m 0755 Pikafish-Linux-x86-64-universal /engines/pikafish; \
            ;; \
        arm64) \
            apt-get install -y --no-install-recommends g++ make; \
            curl -fsSL --retry 3 -o source.tar.gz https://github.com/official-pikafish/Pikafish/archive/refs/tags/Pikafish-2026-09-06.tar.gz; \
            echo '4d905f5bb9d96632900aa88505d816e2d5997919e1375077a591cfeb0e6c7a10  source.tar.gz' | sha256sum -c -; \
            tar -xzf source.tar.gz --strip-components=1; \
            cp /engines/pikafish.nnue src/; \
            make -C src -j"$(nproc)" build ARCH=armv8 COMP=gcc; \
            install -m 0755 src/pikafish /engines/pikafish; \
            ;; \
        *) echo "Unsupported Pikafish architecture: $TARGETARCH" >&2; exit 1 ;; \
    esac

# The official amd64 Pikafish binary requires GLIBC_2.38.
FROM debian:trixie-slim
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates stockfish \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd --gid 65532 nonroot \
    && useradd --uid 65532 --gid 65532 --no-create-home nonroot \
    && mkdir -p /engines /data \
    && ln -s /usr/games/stockfish /engines/stockfish \
    && chown 65532:65532 /data

COPY --from=engines /engines/ /engines/
WORKDIR /app
COPY --from=build /out/boardgame-hub /app/boardgame-hub

USER 65532:65532
EXPOSE 8080
VOLUME ["/data"]
ENTRYPOINT ["/app/boardgame-hub"]
CMD ["serve", "--addr", ":8080", "--db", "/data/boardgame-hub.db"]
