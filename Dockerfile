# Stage 1: build the web frontend with Node.
FROM node:22-alpine AS web
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

# Stage 2: compile the Go server with the frontend embedded via go:embed.
FROM golang:1.27.3-alpine AS build
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . ./
# Keep the committed placeholder so go:embed has a dist/ directory even if the
# frontend build produced nothing, then overlay the real assets.
COPY --from=web /web/dist/ ./internal/web/dist/
RUN CGO_ENABLED=0 go build -trimpath \
    -ldflags "-s -w -X github.com/nerdneilsfield/boardgame-hub/internal/buildinfo.Version=${VERSION}" \
    -o /out/boardgame-hub ./

# Stage 3: minimal runtime image.
FROM gcr.io/distroless/static-debian13:nonroot

USER nonroot:nonroot
WORKDIR /app
COPY --from=build /out/boardgame-hub /app/boardgame-hub

ENTRYPOINT ["/app/boardgame-hub"]
CMD ["serve"]
