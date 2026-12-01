# AGENTS.md — MoneyEasy Engineering Guide for AI Agents

This document describes the architecture, conventions, extension points, and verification workflow for AI coding agents working on **MoneyEasy**.

---

## 1. Tech Stack & Layout

- **Backend**: Go (`go.mod`), `chi/v5` HTTP router, pure-Go SQLite (`modernc.org/sqlite`) in WAL mode.
- **Frontend**: React 19 + TypeScript + Vite 6 + Tailwind CSS v4 + `vite-plugin-pwa` (Workbox) in `web/`.
- **Deployment**: Multi-stage `Dockerfile` builds `web/dist` and embeds/serves it from the Go server binary; GitHub Actions (`.github/workflows/ci-cd.yml`) builds and pushes multi-arch images to GHCR with version metadata injected via `-ldflags`.

### Directory Map

```text
cmd/server/main.go               # App entrypoint: opens SQLite, starts IMAP, Report, Recurring, Telegram Bot loops & HTTP server
internal/domain/
  models.go                      # Core domain structs (Transaction, Category, Rule, RecurringRule, NotificationChannel, Settings)
  presets.go                     # Built-in single-currency Region Presets (hk, jp, tw, global)
internal/db/
  db.go                          # SQLite open, WAL pragmas, idempotent migrations (ensureColumn), neutral default seeding
  store.go                       # CRUD queries, dashboard aggregation, config export/import
  migrations/                    # Initial SQL table schemas (re-executed on startup; see Migration Rules below)
internal/llm/
  provider.go                    # Provider interface, ProviderRegistry (RegisterProvider/RegisteredProviders), editable system prompts
  gemini.go / openai.go / anthropic.go
internal/ingest/
  pipeline.go                    # Push/Email ingestion pipeline: RawEvent -> PreFilter -> LLM -> Dedup/Reconcile -> Store -> Notify
  rules.go                       # Pre-filter (blacklist/whitelist) and categorization rule engine
  quickparse.go                  # Natural-language parser (LLM + deterministic fallback with dynamic payment methods & tx_type)
  imap.go                        # Background TLS IMAP poller with MIME/charset decoding
  recurring.go                   # Background RecurringScheduler (daily/weekly/monthly auto-entry)
  csvimport/
    parser.go                    # Encoding auto-detect (UTF-8 / Shift-JIS) & CSV row parser
    reconcile.go                 # CSV preview, reconciliation, commit, and batched AI categorization
    detect.go                    # Heuristic + LLM CSV schema auto-detector
internal/notify/
  target.go                      # Pluggable Target interface & FieldSpec / TargetMeta schema
  dispatcher.go                  # Target registry (RegisterTarget / RegisteredTargets), async/sync dispatch, per-target report dispatch
  target_telegram.go             # Telegram Bot API target
  target_email.go                # SMTP Email target (STARTTLS 587 / TLS 465)
  target_webhook.go              # Discord, Slack, ntfy, and Generic Webhook (with payload_template) targets
  telegram_bot.go                # Interactive Telegram Bot long-poller (callbacks + natural-text quick entry + /today /week /month)
internal/report/
  generator.go                   # Daily/Weekly/Monthly statistics, editable template renderer, AI commentary
  scheduler.go                   # Cron-like report scheduler dispatching to user-selected notification targets
internal/api/
  router.go                      # Chi routes, APP_PASSWORD middleware, X-API-Key ingest middleware, SPA static handler
  handlers.go                    # REST handlers for all UI and ingestion endpoints
internal/version/version.go      # Build Version / Commit / BuildDate injected via -ldflags
web/src/
  i18n/index.tsx                 # Lightweight React context i18n (zh-TW, en, ja)
  types.ts                       # TypeScript types mirroring Go JSON payloads
  api/client.ts                  # Typed fetch client (injects X-App-Password header)
  App.tsx                        # Layout, auth gate, navigation, language switcher, QuickAddModal orchestration
  components/QuickAddModal.tsx   # Create / Edit / Rescue transaction modal (tx_type, tags, natural-language parse)
  pages/                         # DashboardPage, TransactionsPage, InboxPage, CSVImportPage, SettingsPage
```

---

## 2. Pluggable Extension Points

Prefer extending existing interfaces/registries rather than adding hardcoded `switch` statements.

### Adding a New Notification Target
1. Create `internal/notify/target_<name>.go` implementing `notify.Target`:
   - `Meta() TargetMeta` (define `Type`, `Name`, `Description`, and `Fields []FieldSpec`)
   - `Validate(cfg domain.ChannelConfig) error`
   - `Send(ctx context.Context, client *http.Client, cfg domain.ChannelConfig, ev NotificationEvent) error`
   - Use `cfg.Params["<key>"]` for custom fields that do not need dedicated struct fields on `ChannelConfig`.
2. Register it in `NewDispatcher` in `internal/notify/dispatcher.go` via `d.RegisterTarget(...)`.
3. **No frontend changes required**: `GET /api/v1/channels/types` exposes `TargetMeta`, and `SettingsPage.tsx` renders the dropdown option and form fields dynamically.

### Adding a New LLM Provider
1. Implement `llm.Provider` (`Name`, `ExtractExpense`, `CompleteText`) in `internal/llm/<name>.go`.
2. Call `RegisterProvider(ProviderMeta{...}, factory)` in `init()`.
3. `GET /api/v1/settings/llm/providers` automatically exposes it to the Web UI dropdown and populates its default model.

### Adding a New Region Preset
1. Append a `RegionPreset` entry in `BuiltinRegionPresets()` inside `internal/domain/presets.go`.
2. It will automatically appear in `GET /api/v1/presets/regions` and **Settings → General → Region Presets**.

---

## 3. Core Invariants & Gotchas

1. **Idempotent SQLite Migrations (`internal/db/db.go`)**
   - `Store.migrate()` runs every `.sql` file on every startup.
   - **Never** add bare `ALTER TABLE ... ADD COLUMN` inside `.sql` files (SQLite fails with `duplicate column name` on second boot).
   - Always use `s.ensureColumn(table, column, definition)` for new columns on existing tables, and `CREATE TABLE IF NOT EXISTS` / `CREATE INDEX IF NOT EXISTS` for new tables/indexes.
2. **General-First, Region-Neutral Defaults**
   - Fresh installs must stay neutral (`USD`, `UTC`, generic CSV profile, empty email sender whitelist, no hardcoded vendor/brand names in UI placeholders or seed data).
   - Region-specific defaults (e.g., HKD/JPY/TWD payment methods, bank CSV profiles, email whitelists) belong exclusively in `internal/domain/presets.go`.
3. **Single-Currency Simplicity**
   - The app intentionally operates in a single base currency per installation without FX exchange-rate tables or external FX API dependencies. Do not introduce FX conversion unless explicitly requested.
4. **Transaction Type Accounting**
   - Canonical types (`domain.NormalizeTxType`): `expense`, `income`, `refund`, `transfer`.
   - `expense`: adds to spend, category spend, and daily trend.
   - `refund`: subtracts from net spend and category spend; tracked in `total_refund`.
   - `income`: tracked in `total_income`; `net_amount = total_income - total_amount`.
   - `transfer`: stored and listed, excluded from spend/income/refund totals.
5. **Authentication**
   - `/api/v1/ingest/*` uses `X-API-Key` (header or `?api_key=`).
   - All UI `/api/v1/*` routes use `X-App-Password` when `APP_PASSWORD` is set.
   - File downloads from the browser (like CSV export) must use authenticated `fetch()` + `Blob` rather than `<a href>` links so `X-App-Password` is attached.
6. **Sandboxed Testing**
   - Unit tests should use `httptest.NewRecorder()` and custom `http.RoundTripper` mocks rather than binding real localhost TCP ports, so `go test ./...` passes in restricted/sandboxed environments without network permissions.

---

## 4. Verification Commands

Always run these after code changes and confirm both exit `0`:

```bash
go vet ./... && go test -race -count=1 ./...
npm --prefix web run build
```

Note: Do not run `git commit` or `git push` unless explicitly requested by the user.
