# Контекст сборки — корень репозитория (нужен ../common через replace)
FROM golang:1.26-alpine AS builder

WORKDIR /app

COPY common ./common

COPY user-service/go.mod user-service/go.sum ./user-service/

WORKDIR /app/user-service
RUN go mod download

COPY user-service ./

RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o server ./cmd


FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S app && adduser -S app -G app

WORKDIR /app

COPY --from=builder /app/user-service/server .

USER app

EXPOSE 8082 9090

CMD ["./server"]