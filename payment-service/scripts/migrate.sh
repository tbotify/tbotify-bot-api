#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."   # корень сервиса

CMD="${1:-up}"

docker run --rm \
  --network tbotify-bot-api \
  --env-file .env \
  -v "$PWD/migrations:/sql:ro" \
  tbotify-migrate -dir /sql -cmd "$CMD"