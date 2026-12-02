# Контекст сборки — корень репозитория (нужен ../common через replace)
FROM golang:1.26-alpine AS builder

WORKDIR /app

COPY common ./common

COPY auth-service/go.mod auth-service/go.sum ./auth-service/

WORKDIR /app/auth-service
RUN go mod download

COPY auth-service ./

RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o server ./cmd


FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S app && adduser -S app -G app

WORKDIR /app

COPY --from=builder /app/auth-service/server .

USER app

EXPOSE 8083

CMD ["./server"]