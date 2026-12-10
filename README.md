# Transaksi Dummy API Service (Keycloak + Kong API Gateway)

Service API dummy `transaksi` di luar Core, Cortix, dan Cazz yang dapat diakses dari **Developer Page** melalui **Kong API Gateway** dan diamankan menggunakan **Keycloak** (OIDC/JWT RS256) serta mengenali **Developer Page JWT** (HS256).

## Arsitektur

- **Keycloak** (`http://localhost:8180`): Realm `developer-portal`, client `developer-page-transaksi` (`client_credentials`), mengeluarkan JWT RS256.
- **Kong API Gateway** (`http://localhost:8000`): Reverse proxy + CORS + Rate Limiting + JWT validation (`key_claim_name: iss` untuk Keycloak RS256 & Developer Page HS256).
  - Route `/transaksi/*` -> `transaksi` service (`:8082`)
  - Route `/developer/*` -> `fabd-core-developer-service` (`:8080`)
- **Transaksi Dummy Service** (`http://localhost:8082`):
  - Menyimpan data transaksi secara persisten di **PostgreSQL** (`fabd-transaksi-postgres`, database `transaksi_db`, port host `5433`, tabel `transactions` otomatis dibuat & di-seed saat startup).
  - Memverifikasi Bearer token secara ganda:
    1. **Keycloak RS256 JWT** (via JWKS endpoint dengan cache & auto-refresh)
    2. **Developer Page HS256 JWT** (via `DEVELOPER_PAGE_JWT_SECRET` yang sama dengan `JWT_SECRET` di `fabd-core-developer-service`)

## Menjalankan Service Transaksi (Docker)

Pastikan infrastruktur bersama (Keycloak, Kong, dan network `fabd-gateway-net`) sudah berjalan dari repository `fabd-infra`:

```bash
cd /home/hezkil/fabd-infra
docker compose up -d
```

Lalu jalankan service `transaksi` beserta database PostgreSQL-nya secara mandiri:

```bash
cd /home/hezkil/transaksi
docker compose up -d --build
```

## Menjalankan Transaksi Service secara Lokal (tanpa Docker)

```bash
cd /home/hezkil/transaksi
go run ./cmd/server
```

## Endpoint Tersedia

Melalui Kong API Gateway (`http://localhost:8000/transaksi`) atau langsung (`http://localhost:8082`):

| Method | Path | Auth / Scope | Keterangan |
|---|---|---|---|
| `GET` | `/health` | Public | Health check |
| `GET` | `/api/v1/transaksi/whoami` | Bearer JWT | Menampilkan identitas token (`auth_source`: `keycloak` / `developer_page`), `client_id`, `scopes` & header Kong |
| `GET` | `/api/v1/transaksi` | `transaksi:read` | Daftar transaksi (query: `?status=SUCCESS&type=PAYMENT`) |
| `POST` | `/api/v1/transaksi` | `transaksi:write` | Membuat transaksi baru |
| `GET` | `/api/v1/transaksi/:id` | `transaksi:read` | Detail transaksi (`trx-001`, `trx-002`, `trx-003`) |
| `PATCH` | `/api/v1/transaksi/:id/status` | `transaksi:write` | Update status transaksi (`PENDING`, `SUCCESS`, `FAILED`, `CANCELLED`) |
| `GET` | `/api/v1/transaksi/summary` | `transaksi:read` | Ringkasan jumlah & nominal transaksi |

## Contoh Pengujian dengan `curl`

1. Ambil Keycloak token per-Application melalui endpoint terproteksi Developer Service:
```bash
curl -s -X POST http://localhost:8080/api/v1/developer/tokens/transaksi \
  -H "Authorization: Bearer <PORTAL_LOGIN_TOKEN>" \
  -H "Content-Type: application/json" \
  -d '{"application_id": "<APP_UUID>"}' | jq
```

2. Akses Service Transaksi melalui Kong API Gateway menggunakan token tersebut (atau token login Developer Page):
```bash
curl -s http://localhost:8000/transaksi/api/v1/transaksi/whoami \
  -H "Authorization: Bearer <ACCESS_TOKEN>" | jq

curl -s http://localhost:8000/transaksi/api/v1/transaksi \
  -H "Authorization: Bearer <ACCESS_TOKEN>" | jq
```
