# MoneyEasy — 自動化個人記數 Web App (PWA)

Self-hosted personal expense tracker built with **Go + SQLite (WAL)** and **React + Vite + Tailwind PWA**, supporting:
- **Manual Quick Entry** (floating `+` button, budgets, 1-click merchant rule creation, CSV export)
- **Push Notification Forwarding** (`POST /api/v1/ingest/push` for iOS Shortcuts / PayPay)
- **Email Auto-Ingestion** (`POST /api/v1/ingest/email` webhook + built-in TLS **IMAP Poller** with Shift-JIS / ISO-2022-JP MIME decoding & cross-source reconciliation)
- **CSV Import & Reconciliation** (Shift-JIS / UTF-8 auto-detection, customizable bank/PayPay profiles, preview & match against existing expenses)
- **Configuration-First Rules & Notifications** (keyword blacklists, app whitelist/blacklist, merchant categorization rules, multi-provider LLM + custom prompt, Telegram & Webhook alerts)

## Quick Start (Docker / GHCR)

Pull prebuilt multi-arch image (`linux/amd64`, `linux/arm64`) from GitHub Container Registry:

```bash
cp .env.example .env
docker compose pull && docker compose up -d
```

Or build locally:

```bash
cp .env.example .env
docker compose up -d --build
```

Open `http://localhost:8080` on desktop or iPhone Safari (**Add to Home Screen** for PWA).

## CI/CD (GitHub Actions → GHCR)

Pushing to `main` or tagging `v*.*.*` automatically runs `go vet`, `go test -race`, frontend `npm run build`, and pushes a multi-arch image to `ghcr.io/kevindiu/moneyeasy`.

## Local Development

```bash
# Terminal 1: Go backend
go run ./cmd/server

# Terminal 2: Vite frontend dev server (proxies /api -> localhost:8080)
cd web && npm install && npm run dev
```

## iOS Shortcut & Email Integration

1. Open **設定 → iOS Shortcut & 備份** in the Web UI to copy your Endpoint URL and `X-API-Key`.
2. In iOS **捷徑 (Shortcuts)**, use **Get Contents of URL** (`POST` to `/api/v1/ingest/push` with header `X-API-Key`).
3. For Email, either enable **IMAP Poller** under **設定 → Email / IMAP** (e.g. Gmail App Password) or forward emails via Webhook to `/api/v1/ingest/email`.
