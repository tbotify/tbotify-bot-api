#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."                      # корень репозитория
CERTS_DIR="certs"
CA_DIR="${CA_DIR:-$HOME/tbotify-ca}"         # здесь живёт ca.key, вне репозитория
DAYS_CA=3650
DAYS_LEAF=365

command -v openssl >/dev/null || { echo "openssl не найден" >&2; exit 1; }

mkdir -p "$CERTS_DIR" "$CA_DIR"
chmod 700 "$CA_DIR"

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

# ---------- CA ----------
if [[ "${NEW_CA:-0}" == "1" || ! -f "$CA_DIR/ca.key" ]]; then
  echo "==> новый CA в $CA_DIR"
  cat > "$TMP/ca.cnf" <<'EOF'
[req]
distinguished_name = dn
x509_extensions = v3_ca
prompt = no
[dn]
CN = tbotify-internal-ca
[v3_ca]
basicConstraints = critical,CA:TRUE
keyUsage = critical,keyCertSign,cRLSign
subjectKeyIdentifier = hash
EOF
  openssl ecparam -name prime256v1 -genkey -noout -out "$CA_DIR/ca.key"
  openssl req -x509 -new -key "$CA_DIR/ca.key" -sha256 -days "$DAYS_CA" \
    -config "$TMP/ca.cnf" -out "$CA_DIR/ca.crt"
  chmod 600 "$CA_DIR/ca.key"
else
  echo "==> используем существующий CA из $CA_DIR (NEW_CA=1 — пересоздать)"
fi

# ---------- выпуск сертификата ----------
# issue <имя_файла> <CN> <extendedKeyUsage> [subjectAltName]
issue() {
  local name="$1" cn="$2" eku="$3" san="${4:-}"

  openssl ecparam -name prime256v1 -genkey -noout -out "$TMP/$name.key"
  openssl req -new -key "$TMP/$name.key" -subj "/CN=$cn" -out "$TMP/$name.csr"

  {
    echo "basicConstraints = CA:FALSE"
    echo "keyUsage = critical,digitalSignature"
    echo "extendedKeyUsage = $eku"
    [[ -n "$san" ]] && echo "subjectAltName = $san"
  } > "$TMP/$name.ext"

  openssl x509 -req -in "$TMP/$name.csr" \
    -CA "$CA_DIR/ca.crt" -CAkey "$CA_DIR/ca.key" \
    -CAcreateserial -CAserial "$CA_DIR/ca.srl" \
    -out "$TMP/$name.crt" -days "$DAYS_LEAF" -sha256 -extfile "$TMP/$name.ext"

  cp "$TMP/$name.crt" "$TMP/$name.key" "$CERTS_DIR/"
}

echo "==> выпуск сертификатов"
issue user "user-service" "serverAuth" "DNS:user-service,DNS:localhost,IP:127.0.0.1"
issue auth   "auth-service" "clientAuth"
issue bot    "bot"          "clientAuth"
issue merchant "merchant-service" "serverAuth" "DNS:merchant-service,DNS:localhost,IP:127.0.0.1"
issue payment "payment-service" "serverAuth,clientAuth" "DNS:payment-service,DNS:localhost,IP:127.0.0.1"

cp "$CA_DIR/ca.crt" "$CERTS_DIR/ca.crt"

# Контейнеры работают от непривилегированного пользователя app,
# поэтому файлы должны читаться всеми (для dev). На сервере используйте Docker secrets.
chmod 644 "$CERTS_DIR"/*.crt "$CERTS_DIR"/*.key

# ---------- проверка ----------
echo "==> проверка"
for n in user auth bot merchant payment; do
  openssl verify -CAfile "$CERTS_DIR/ca.crt" "$CERTS_DIR/$n.crt"
  openssl x509 -in "$CERTS_DIR/$n.crt" -noout -enddate
done

echo
echo "Готово: $CERTS_DIR/"
ls -l "$CERTS_DIR"