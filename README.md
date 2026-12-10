# Transaksi API Service (`transaksi`)

Product API service mandiri untuk domain **Transaksi** berbasis **Go + Gin + PostgreSQL**. Service ini hanya mengurus data dan bisnis logika transaksi, menerima trafik melalui **Kong API Gateway**, dan memvalidasi autentikasi serta otorisasi scope menggunakan **Keycloak RS256 JWT (JWKS)**.

---

## Arsitektur & Integrasi

- **Port Service:** `8082` (diakses eksternal melalui Kong API Gateway di `http://localhost:8000/transaksi`).
- **Database:** PostgreSQL (`fabd-transaksi-postgres`, database `transaksi_db`, port host `5433`, tabel `transactions` otomatis dibuat & di-seed saat startup).
- **Autentikasi & Otorisasi:**
  - Memvalidasi *Bearer Access Token* RS256 dari Keycloak menggunakan JWKS endpoint (`KEYCLOAK_JWKS_URL`) dengan cache & auto-refresh.
  - Memeriksa scope JWT per endpoint (`transaksi:read` dan `transaksi:write`).
- **Infrastruktur Bersama:** Menggunakan network Docker eksternal `fabd-gateway-net` yang disediakan oleh repository `developer-portal-infra`.

---

## Prasyarat

- **Docker & Docker Compose** (untuk menjalankan via container), atau **Go `>= 1.24`** (untuk menjalankan lokal)
- Infrastruktur bersama (**Keycloak + Kong + network `fabd-gateway-net`**) sudah berjalan dari `developer-portal-infra`

---

## Cara Menjalankan

### Opsi 1: Menggunakan Docker Compose (*Disarankan*)

1. Pastikan infrastruktur bersama sudah aktif:
   ```bash
   cd /home/hezkil/developer-portal-infra
   docker compose up -d
   ```

2. Jalankan service `transaksi` beserta database PostgreSQL-nya:
   ```bash
   cd /home/hezkil/transaksi
   docker compose up -d --build
   ```

3. Cek status service:
   ```bash
   curl http://localhost:8082/health
   # atau melalui Kong API Gateway:
   curl http://localhost:8000/transaksi/health
   ```

### Opsi 2: Menjalankan Lokal tanpa Docker (Go)

Pastikan PostgreSQL (`localhost:5433`, database `transaksi_db`) dan Keycloak (`http://localhost:8180`) sudah aktif, lalu jalankan:

```bash
cd /home/hezkil/transaksi
go run ./cmd/server
```

### Variabel Environment Utama

| Variabel | Default (Lokal) | Keterangan |
|---|---|---|
| `APP_ENV` | `development` | Mode aplikasi (`development` / `production`) |
| `APP_HOST` / `APP_PORT` | `0.0.0.0` / `8082` | Host dan port HTTP server |
| `DB_HOST` / `DB_PORT` | `localhost` / `5433` | Host dan port PostgreSQL (`transaksi-postgres:5432` di Docker) |
| `DB_USER` / `DB_PASSWORD` / `DB_NAME` | `postgres` / `transaksi_pass` / `transaksi_db` | Kredensial & nama database |
| `KEYCLOAK_ISSUER_URL` | `http://localhost:8180/realms/developer-portal` | Expected `iss` claim pada JWT |
| `KEYCLOAK_JWKS_URL` | `<ISSUER>/protocol/openid-connect/certs` | URL JWKS untuk validasi signature RS256 |
| `KEYCLOAK_JWKS_CACHE_TTL_SECONDS` | `300` | Lama cache public key JWKS (detik) |

### Menjalankan Unit Test

```bash
cd /home/hezkil/transaksi
go test -v ./...
```

---

## Alur Penggunaan (Integrasi dengan Developer Portal)

1. Developer login ke **Developer Portal** (`http://localhost:5173`) dan membuat aplikasi.
2. Developer mengajukan **Request API Access** untuk produk **Transaksi** dan memilih endpoint yang dibutuhkan (`GET` → `transaksi:read`, `POST`/`PATCH` → `transaksi:write`).
3. Admin menyetujui pengajuan di menu **Approve API Access**.
4. Developer membuat **Access Token** di menu **Access Generate Token** (atau melalui `POST http://localhost:8080/api/v1/developer/tokens/transaksi`), yang menghasilkan JWT Keycloak RS256 berdurasi **1 jam (3600 detik)**.
5. Token digunakan untuk mengakses endpoint Transaksi baik melalui **Product & API Reference Playground** di Developer Portal maupun langsung lewat `curl` / Postman melalui Kong (`http://localhost:8000/transaksi`).

### Daftar Endpoint

Melalui Kong (`http://localhost:8000/transaksi`) atau langsung (`http://localhost:8082`):

| Method | Path | Auth / Scope | Keterangan |
|---|---|---|---|
| `GET` | `/health` | Public | Health check service |
| `GET` | `/api/v1/transaksi/whoami` | Bearer JWT | Informasi klaim token (`client_id`, `scopes`, header Kong) |
| `GET` | `/api/v1/transaksi` | `transaksi:read` | Daftar transaksi (filter opsional: `?status=SUCCESS&type=PAYMENT`) |
| `POST` | `/api/v1/transaksi` | `transaksi:write` | Membuat transaksi baru |
| `GET` | `/api/v1/transaksi/:id` | `transaksi:read` | Detail transaksi (contoh seed: `trx-001`, `trx-002`, `trx-003`) |
| `PATCH` | `/api/v1/transaksi/:id/status` | `transaksi:write` | Update status transaksi (`PENDING`, `SUCCESS`, `FAILED`, `CANCELLED`) |
| `GET` | `/api/v1/transaksi/summary` | `transaksi:read` | Ringkasan jumlah & total nominal transaksi |

### Contoh Pengujian dengan `curl`

```bash
# 1. Generate Access Token untuk aplikasi melalui Developer Portal Backend
curl -s -X POST http://localhost:8080/api/v1/developer/tokens/transaksi \
  -H "Authorization: Bearer <PORTAL_LOGIN_TOKEN>" \
  -H "Content-Type: application/json" \
  -d '{"application_id": "<APP_UUID>"}' | jq

# 2. Panggil Transaksi API melalui Kong API Gateway
curl -s http://localhost:8000/transaksi/api/v1/transaksi/whoami \
  -H "Authorization: Bearer <ACCESS_TOKEN>" | jq

curl -s http://localhost:8000/transaksi/api/v1/transaksi \
  -H "Authorization: Bearer <ACCESS_TOKEN>" | jq
```

---

## Struktur Folder

```text
transaksi/
├── cmd/
│   └── server/
│       └── main.go                    # Entry point: load config, init DB, setup Gin router & auth middleware
├── internal/
│   ├── auth/
│   │   ├── middleware.go              # Gin middleware validasi Bearer JWT & pengecekan scope
│   │   ├── verifier.go                # Verifier Keycloak RS256 JWT via JWKS + cache
│   │   └── verifier_test.go           # Unit test verifier JWT & scope
│   ├── config/
│   │   └── config.go                  # Loader konfigurasi .env (app, PostgreSQL, Keycloak JWKS)
│   ├── database/
│   │   └── postgres.go                # Koneksi PostgreSQL (pgxpool)
│   ├── handler/
│   │   ├── transaksi.go               # HTTP handler endpoint Transaksi (/health, /whoami, CRUD, /summary)
│   │   └── transaksi_test.go          # Unit test handler endpoint Transaksi
│   └── model/
│       ├── transaksi.go               # Struct domain Transaksi & request/response DTO
│       └── postgres_store.go          # Repository PostgreSQL + auto-create tabel & data seed awal
├── migrations/
│   ├── 000001_create_transactions_table.up.sql
│   └── 000001_create_transactions_table.down.sql
├── postman/
│   └── FABD-Developer-Page-Transaksi.postman_collection.json  # Koleksi Postman siap pakai
├── docker-compose.yml                 # Stack mandiri transaksi + transaksi-postgres (network: fabd-gateway-net)
├── Dockerfile                         # Multi-stage Docker build binary Go
└── go.mod / go.sum                    # Manajemen dependensi Go
```
