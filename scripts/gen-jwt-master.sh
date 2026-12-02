#!/usr/bin/env bash
set -euo pipefail

SECRET="${JWT_SECRET:?задайте JWT_SECRET}"   # то же значение, что в api-gateway/.env
USER_ID="${USER_ID:-1}"
TTL_DAYS="${TTL_DAYS:-30}"

b64() { openssl base64 -A | tr '+/' '-_' | tr -d '='; }

now=$(date +%s)
exp=$((now + TTL_DAYS*86400))

header=$(printf '{"alg":"HS256","typ":"JWT"}' | b64)
payload=$(printf '{"user_id":%s,"role":"ROLE_ADMIN","iat":%s,"exp":%s}' "$USER_ID" "$now" "$exp" | b64)
sig=$(printf '%s.%s' "$header" "$payload" | openssl dgst -sha256 -hmac "$SECRET" -binary | b64)

echo "$header.$payload.$sig"