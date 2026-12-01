# MoneyEasy — Automated Personal Finance Tracker (PWA)

Self-hosted, region-agnostic personal finance tracker built with **Go + SQLite (WAL)** and **React + Vite + Tailwind CSS (PWA)**.

## Features

- **Transactions & Budgeting**
  - Supports **4 transaction types**: `expense`, `income`, `refund` (offsets category & net spend), and `transfer` (tracked without inflating spend/income).
  - **Tags** (`#travel`, `#reimbursable`, etc.) with filtering and CSV export.
  - Monthly category budgets, daily spend trends, and authenticated CSV export.
  - **Quick Add Modal** with natural-language parsing (AI + deterministic keyword fallback) and 1-click merchant rule creation.
- **Recurring Bills & Income**
  - Schedule daily, weekly, or monthly recurring expenses, income, or transfers with automatic background execution and manual "Run Due Now" trigger.
- **Automated Multi-Channel Ingestion**
  - **Push Webhook (`POST /api/v1/ingest/push`)**: Works with iOS Shortcuts, Android Tasker / MacroDroid, or any HTTP automation tool.
  - **Email Ingestion (`POST /api/v1/ingest/email` + Built-in TLS IMAP Poller)**: Decodes UTF-8 / Shift-JIS / ISO-2022-JP MIME messages and reconciles receipts against existing push transactions.
  - **CSV Import & Auto-Detect**: Auto-detects encoding, delimiter, column mapping, and sign mode (`POST /api/v1/csv/detect`), reconciles against existing records, and optionally batch-categorizes unknown merchants via LLM.
- **Pluggable Notification Targets & Scheduled Reports**
  - Built-in targets backed by the `notify.Target` interface: **Telegram Bot** (with interactive inline buttons & `/today`, `/week`, `/month` commands), **Email (SMTP)**, **Discord Webhook**, **Slack Webhook**, **ntfy**, and **Generic Webhook** (with custom JSON payload templates).
  - **Daily / Weekly / Monthly Reports**: Choose different notification targets per report schedule, toggle AI commentary, and customize the report layout template directly in the UI.
- **Configuration-First Rules & Editable LLM Prompts**
  - Configurable keyword blacklists, app whitelist/blacklist, and auto-categorization rules with an in-UI **Dry-Run Rule Tester**.
  - Pluggable **LLM Provider Registry** (Google Gemini, OpenAI, Anthropic Claude, OpenAI-Compatible / Ollama / OpenRouter / DeepSeek) with an in-UI **LLM Connection Tester**.
  - All 3 LLM system prompts (expense extraction, report commentary, CSV batch categorization) are editable and resettable from the Web UI.
- **General-First Design**
  - Neutral out-of-the-box defaults (`USD`, `UTC`, generic CSV profile) with 1-click **Region Presets** (`Hong Kong / HKD`, `Japan / JPY`, `Taiwan / TWD`, `Global / USD`).
  - Built-in **i18n** UI switcher (`繁體中文`, `English`, `日本語`).

---

## Quick Start (Docker / GHCR)

Pull the prebuilt multi-arch image (`linux/amd64`, `linux/arm64`) from GitHub Container Registry:

```bash
cp .env.example .env
docker compose pull && docker compose up -d
```

Or build locally:

```bash
cp .env.example .env
docker compose up -d --build
```

Open `http://localhost:8080` on desktop or install as a PWA on mobile (**Add to Home Screen**).

### Environment Variables (`.env`)

| Variable | Description | Default |
| --- | --- | --- |
| `PORT` | HTTP server port | `8080` |
| `DB_PATH` | SQLite database file path | `./data/moneyeasy.db` |
| `APP_PASSWORD` | Optional password protecting Web UI & `/api/v1/*` | *(empty = no password)* |
| `GEMINI_API_KEY` | Optional env fallback for Gemini API key | *(configured in UI)* |
| `OPENAI_API_KEY` | Optional env fallback for OpenAI API key | *(configured in UI)* |
| `ANTHROPIC_API_KEY` | Optional env fallback for Anthropic API key | *(configured in UI)* |

---

## Local Development

```bash
# Terminal 1: Go backend
go run ./cmd/server

# Terminal 2: Vite frontend dev server (proxies /api -> localhost:8080)
cd web && npm ci && npm run dev
```

Run tests and production frontend build:

```bash
go vet ./... && go test -race -count=1 ./...
npm --prefix web run build
```

---

## Push Automation & Email Integration

1. Open **Settings → Push API & Backup** to copy your Push Endpoint URL and `X-API-Key`.
2. In **iOS Shortcuts**, **Android Tasker / MacroDroid**, or any webhook automation:
   - Method: `POST` to `/api/v1/ingest/push`
   - Header: `X-API-Key: <your-api-key>`
   - Body: JSON (`{"app": "BankApp", "title": "Payment", "body": "..."}`) or plain text (`text`).
3. For **Email**, enable the built-in **IMAP Poller** under **Settings → Email / IMAP** or POST parsed emails to `/api/v1/ingest/email`.

---

## CI/CD (GitHub Actions → GHCR)

Pushing to `main` or creating a version tag (`v*.*.*`) runs `go vet`, `go test -race`, `npm ci && npm run build`, injects the release tag into the binary (`internal/version`) via Go `-ldflags`, and publishes multi-arch Docker images to `ghcr.io/kevindiu/moneyeasy`.

---

## AI Agents & Contributors

See [AGENTS.md](./AGENTS.md) for the codebase architecture, extension guides (adding Notification Targets, LLM Providers, or Region Presets), SQLite migration rules, and verification commands.
