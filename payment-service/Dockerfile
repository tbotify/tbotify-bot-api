# Контекст сборки — корень репозитория (нужен ../common через replace)
FROM golang:1.26-alpine AS builder

WORKDIR /app

COPY common ./common

COPY payment-service/go.mod payment-service/go.sum ./payment-service/

WORKDIR /app/payment-service
RUN go mod download

COPY payment-service ./

RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o server ./cmd


FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S app && adduser -S app -G app

WORKDIR /app

COPY --from=builder /app/payment-service/server .

USER app

EXPOSE 8084 9092

CMD ["./server"]
