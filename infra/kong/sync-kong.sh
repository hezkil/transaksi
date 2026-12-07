#!/bin/sh
set -eu

KEYCLOAK_INTERNAL_URL="${KEYCLOAK_INTERNAL_URL:-http://keycloak:8080}"
KEYCLOAK_PUBLIC_ISSUER="${KEYCLOAK_PUBLIC_ISSUER:-http://localhost:8180/realms/developer-portal}"
KEYCLOAK_REALM="${KEYCLOAK_REALM:-developer-portal}"
KONG_ADMIN_URL="${KONG_ADMIN_URL:-http://kong:8001}"
SYNC_INTERVAL_SECONDS="${SYNC_INTERVAL_SECONDS:-60}"
RUN_ONCE="${RUN_ONCE:-false}"

wait_for_services() {
  echo "[kong-sync] Waiting for Keycloak realm '${KEYCLOAK_REALM}' at ${KEYCLOAK_INTERNAL_URL}..."
  i=0
  while [ $i -lt 60 ]; do
    if curl -sf "${KEYCLOAK_INTERNAL_URL}/realms/${KEYCLOAK_REALM}" >/dev/null 2>&1; then
      break
    fi
    i=$((i + 1))
    sleep 2
  done

  echo "[kong-sync] Waiting for Kong Admin API at ${KONG_ADMIN_URL}..."
  i=0
  while [ $i -lt 30 ]; do
    if curl -sf "${KONG_ADMIN_URL}/status" >/dev/null 2>&1; then
      break
    fi
    i=$((i + 1))
    sleep 2
  done
}

push_kong_config() {
  RAW_PUBKEY="$1"
  PEM_BODY=$(echo "${RAW_PUBKEY}" | fold -w 64 | sed 's/^/          /')

  cat > /tmp/kong-synced.yml <<EOF
_format_version: "3.0"
_transform: true

services:
  - name: transaksi-health-service
    url: http://transaksi:8082/health
    routes:
      - name: transaksi-health-route
        paths:
          - /transaksi/health
        strip_path: true
        methods:
          - GET
          - OPTIONS

  - name: transaksi-service
    url: http://transaksi:8082
    routes:
      - name: transaksi-api-route
        paths:
          - /transaksi
        strip_path: true
        methods:
          - GET
          - POST
          - PUT
          - PATCH
          - DELETE
          - OPTIONS
        plugins:
          - name: cors
            config:
              origins:
                - http://localhost:5173
                - http://localhost:5174
                - http://localhost:5175
              methods:
                - GET
                - POST
                - PUT
                - PATCH
                - DELETE
                - OPTIONS
              headers:
                - Accept
                - Authorization
                - Content-Type
                - Origin
              credentials: true
              max_age: 3600
          - name: jwt
            config:
              key_claim_name: iss
              claims_to_verify:
                - exp
          - name: rate-limiting
            config:
              minute: 120
              policy: local
          - name: request-transformer
            config:
              add:
                headers:
                  - "X-Gateway:kong"

  - name: developer-service
    url: http://host.docker.internal:8080
    routes:
      - name: developer-api-route
        paths:
          - /developer
        strip_path: true
        methods:
          - GET
          - POST
          - PUT
          - PATCH
          - DELETE
          - OPTIONS
        plugins:
          - name: cors
            config:
              origins:
                - http://localhost:5173
                - http://localhost:5174
                - http://localhost:5175
              methods:
                - GET
                - POST
                - PUT
                - PATCH
                - DELETE
                - OPTIONS
              headers:
                - Accept
                - Authorization
                - Content-Type
                - Origin
                - X-User-Id
              credentials: true
              max_age: 3600

consumers:
  - username: keycloak-developer-portal
    jwt_secrets:
      - key: "${KEYCLOAK_PUBLIC_ISSUER}"
        algorithm: RS256
        rsa_public_key: |
          -----BEGIN PUBLIC KEY-----
${PEM_BODY}
          -----END PUBLIC KEY-----
EOF

  curl -sf -X POST "${KONG_ADMIN_URL}/config" -F "config=@/tmp/kong-synced.yml" >/dev/null
}

wait_for_services

LAST_PUBKEY=""
echo "[kong-sync] Starting Keycloak RS256 -> Kong key rotation watcher (interval: ${SYNC_INTERVAL_SECONDS}s)..."

while true; do
  REALM_JSON=$(curl -sf "${KEYCLOAK_INTERNAL_URL}/realms/${KEYCLOAK_REALM}" || true)
  RAW_PUBKEY=$(echo "${REALM_JSON}" | sed -n 's/.*"public_key":"\([^"]*\)".*/\1/p')

  KONG_HAS_KC=$(curl -sf "${KONG_ADMIN_URL}/consumers/keycloak-developer-portal" || true)

  if [ -n "${RAW_PUBKEY}" ] && { [ "${RAW_PUBKEY}" != "${LAST_PUBKEY}" ] || [ -z "${KONG_HAS_KC}" ]; }; then
    echo "[kong-sync] Detected key initialization/rotation or Kong reload. Updating Kong declarative config..."
    if push_kong_config "${RAW_PUBKEY}"; then
      LAST_PUBKEY="${RAW_PUBKEY}"
      echo "[kong-sync] SUCCESS: Kong JWT plugin synced with 100% Keycloak RS256."
    else
      echo "[kong-sync] WARNING: Failed to push config to Kong, will retry next cycle."
    fi
  fi

  if [ "${RUN_ONCE}" = "true" ]; then
    break
  fi

  sleep "${SYNC_INTERVAL_SECONDS}"
done
