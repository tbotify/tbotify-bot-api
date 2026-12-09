#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

# git pull --ff-only

docker network inspect tbotify-bot-api >/dev/null 2>&1 || docker network create tbotify-bot-api

docker build -t tbotify-migrate -f migrations/Dockerfile .

SERVICES_WITH_DB=("user-service:user-db" "merchant-service:merchant-db" "payment-service:order-db")
SERVICES_WITHOUT_DB=("auth-service" "mock-robokassa")

for item in "${SERVICES_WITH_DB[@]}"; do
  svc="${item%%:*}"; db="${item##*:}"
  ( cd "$svc"
    docker compose up -d --wait "$db"   # ждёт healthcheck БД
    ./scripts/migrate.sh up             # миграции до нового кода
    docker compose up -d --build --wait # новая версия сервиса
  )
done

for svc in "${SERVICES_WITHOUT_DB[@]}"; do
  ( cd "$svc" && docker compose up -d --build --wait )
done

( cd api-gateway && docker compose up -d --build --wait )

docker image prune -f