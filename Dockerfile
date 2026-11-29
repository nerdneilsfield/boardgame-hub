FROM golang:1.27.3-alpine AS build

ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . ./
RUN CGO_ENABLED=0 go build -trimpath \
    -ldflags "-s -w -X github.com/nerdneilsfield/boardgame-hub/internal/buildinfo.Version=${VERSION}" \
    -o /out/boardgame-hub ./

FROM gcr.io/distroless/static-debian13:nonroot

USER nonroot:nonroot
WORKDIR /app
COPY --from=build /out/boardgame-hub /app/boardgame-hub

ENTRYPOINT ["/app/boardgame-hub"]
CMD ["serve"]
