# 多阶段构建：纯 Go 静态编译（含纯 Go SQLite，无需 CGO）
FROM golang:1.27-alpine AS builder

WORKDIR /src
ENV CGO_ENABLED=0 \
    GOTOOLCHAIN=auto

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN go build -trimpath -ldflags="-s -w" -o /out/pet-server ./cmd/server

FROM alpine:3.21

RUN apk add --no-cache ca-certificates tzdata \
    && mkdir -p /app/data /app/uploads \
    && chmod -R 0777 /app/data /app/uploads

WORKDIR /app
ENV TZ=Asia/Shanghai \
    APP_ENV=dev \
    DB_DRIVER=sqlite \
    DB_DSN="file:/app/data/petdb.sqlite?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)" \
    UPLOAD_DIR=/app/uploads \
    ALLOWED_ORIGIN_PATTERNS="*"

COPY --from=builder /out/pet-server /app/pet-server

EXPOSE 7860 8080 10000

CMD ["/app/pet-server"]
