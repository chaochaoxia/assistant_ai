# 多阶段构建：编译主服务 (server)、独立 MCP 服务 (mcp-arammayhem) 与离线知识库导入工具 (ingest)
FROM golang:1.26-alpine AS builder

WORKDIR /src

ENV GOPROXY=https://goproxy.cn,direct \
    CGO_ENABLED=0 \
    GOOS=linux

COPY go.mod go.sum ./
RUN go mod download

COPY cmd ./cmd
COPY internal ./internal

RUN go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server && \
    go build -trimpath -ldflags="-s -w" -o /out/mcp-arammayhem ./cmd/mcp-arammayhem && \
    go build -trimpath -ldflags="-s -w" -o /out/ingest ./cmd/ingest

FROM alpine:3.21

WORKDIR /app

RUN sed -i 's/dl-cdn.alpinelinux.org/mirrors.tencent.com/g' /etc/apk/repositories && \
    apk add --no-cache ca-certificates tzdata && \
    cp /usr/share/zoneinfo/Asia/Shanghai /etc/localtime && \
    echo "Asia/Shanghai" > /etc/timezone

COPY --from=builder /out/server /app/server
COPY --from=builder /out/mcp-arammayhem /app/mcp-arammayhem
COPY --from=builder /out/ingest /app/ingest
COPY configs ./configs
COPY prompts ./prompts
COPY knowledge ./knowledge

RUN mkdir -p /app/uploads /app/logs

EXPOSE 8080 8081

CMD ["/app/server"]
