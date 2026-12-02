# Контекст сборки — корень репозитория (нужен ../common через replace)
FROM golang:1.26-alpine AS builder

WORKDIR /app

COPY common ./common

COPY merchant-service/go.mod merchant-service/go.sum ./merchant-service/

WORKDIR /app/merchant-service
RUN go mod download

COPY merchant-service ./

RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o server ./cmd


FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S app && adduser -S app -G app

WORKDIR /app

COPY --from=builder /app/merchant-service/server .

USER app

EXPOSE 8082 9090

CMD ["./server"]