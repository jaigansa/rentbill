# RentBill — Monthly Rent Billing & Accounting (INR only)

Single-landlord desktop/local-server app to manage properties, tenants, monthly rent bills, collections (payments), expenses, and accounting reports. Pure Go backend, embedded responsive PWA frontend, SQLite storage (`modernc.org/sqlite`, `CGO_ENABLED=0`). All amounts in Indian Rupees (₹) only. No GST — simple rent, arrears, discount, total model.

## Core Flow

1. Add property + tenants (rent per month, move-in date, security deposit, opening arrears).
2. **Generate monthly bills** — 1-click batch roll for all active tenants, idempotent per month (skips tenants already billed that month).
3. **Carry arrears** — unpaid amounts from previous bills flow into the current month's `previous_balance`.
4. **Share bill** — download/share PDF or bill summary per tenant.
5. **Record collection (payment)** against a bill → income; amount, date, method (UPI/Bank/Cash/Cheque), reference no., notes. Bill status auto-moves DRAFT → SENT → PAID/PARTIAL/OVERDUE.
6. **Record expenses** → accounting.
7. Reports: monthly collection, outstanding (aging with arrears), expenses, net income.

## Tech Stack

| Layer | Choice |
|-------|--------|
| Language | Go 1.25+ |
| Module path | `rentbill` |
| CGO | `CGO_ENABLED=0` (pure Go static binary) |
| Database | SQLite via `modernc.org/sqlite` (single connection, WAL, `foreign_keys=ON`) |
| Frontend | Embedded responsive single-page PWA (`public/`), served via `go embed` / `http.FS` |
| Icons | Lucide (`data-lucide`) via `lucide.min.js` |
| GUI launcher | Chromium app mode (`--app=`) or kiosk mode (`--kiosk`) via `internal/browser`, fallback to default browser |
| Build | `make build` / `go build -o rentbill .` |
| Tests | `go test -v ./...` |
| Lint | `go vet ./...` + `gofmt -l .` (must be empty) |

## Project Layout

```
main.go              # CLI entry, flags, server lifecycle, DB init, GUI launch
embed.go             # //go:embed all:public
internal/
├── amount/          # amount.go — INR amount-in-words formatter
├── api/             # server.go, routes.go, middleware.go, helpers.go, static.go,
│                    # auth.go, properties.go, tenants.go, bills.go, payments.go,
│                    # expenses.go, credit_notes.go, reports.go, settings.go, backup.go
├── database/        # db.go, models.go, db_test.go
│   └── queries/     # auth.go, backup.go, bills.go, credit_notes.go, expenses.go,
│                    # payments.go, properties.go, reports.go, settings.go, tenants.go, vacate.go
├── printer/         # printer.go — TCP ESC/POS POS printer client
└── browser/         # launcher.go — Chromium --app= / --kiosk launcher
public/
├── index.html       # Vertical left nav (collapsible), PWA shell, 7 tab views
├── css/style.css
├── js/api.js        # fetchWithAuth, all API clients, formatINR
├── js/app.js        # App orchestrator, nav toggle, event delegation
├── js/views/*.js    # dashboard, tenants, vacate, bills, collections, expenses, credit_notes, reports, settings
├── js/lucide.min.js
├── manifest.json    # PWA manifest
└── icons/           # SVG icon placeholders (72px–512px)
rentbill.sh          # Linux install/run/status/logs/uninstall wrapper
Makefile             # build/test/check/cross-compile targets
go.mod / go.sum
```

## Runtime Modes

| Mode | CLI Flag | Behavior |
|------|----------|----------|
| GUI (default) | none | Binds `127.0.0.1:8080`, opens Chromium app window |
| Headless | `-server` | HTTP server only, no GUI window |
| LAN sharing | `-share` | Binds `0.0.0.0` so LAN devices can reach it |
| Kiosk | `-kiosk` | Full-screen Chromium browser (`--kiosk`) |
| Token auth | `-token` | Enforces `X-RentBill-Token` on `/api/` except `/api/health` |
| Reset PIN | `-reset-pin` | Disables PIN and exits |

CLI flags: `-port`, `-host`, `-share`, `-lan`, `-token`, `-db-path`, `-server`, `-kiosk`, `-reset-pin`, `-version`.

## Quick Start

```bash
# Clone / enter the project directory
cd /home/jaigansa/Projects/code/own/rbill

# Build static binary
make build

# Run in GUI mode (Chromium app window on :8080)
make run

# Run headless server
make server

# Run with LAN sharing (phones on Wi-Fi can reach it)
make share

# Run full test + lint
make check && make test

# Cross-compile
make linux-arm64   # Linux ARM64
make windows       # Windows .exe
make mac           # macOS binary
```

Or use the wrapper script:
```bash
./rentbill.sh run          # GUI mode
./rentbill.sh share        # LAN sharing
./rentbill.sh status       # Service status
./rentbill.sh logs         # Follow logs
sudo ./rentbill.sh install # Install as systemd service
sudo ./rentbill.sh uninstall
```

## POS Printer (Thermal Receipt)

RentBill supports network thermal POS printers over TCP (port 9100, ESC/POS). No printer driver needed on the server.

Enable in **Settings** (or via API `POST /api/settings`):
- `printer_enabled` = `true`
- `printer_host` = printer IP (e.g., `192.168.1.50`)
- `printer_port` = `9100`
- `printer_paper_width` = `58` or `80` (mm)

Then open any bill and click **Print Receipt** — silent receipt output directly to the printer.

## Full-Screen Kiosk Browser

For a dedicated full-screen Chromium window (no address bar, no window frame):

```bash
./rentbill -kiosk -port 8080
```

- Launches Chromium with `--kiosk` showing the standard RentBill interface
- Optional 4-digit PIN lock can be configured in **Settings**

## Security

- CSP, `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`
- Anti-DNS-rebinding (localhost always, private IPs only with `-share`)
- Anti-CSRF (Origin/Referer validation)
- Token auth (`-token`) and 4-digit PIN sessions
- Right-click disabled in frontend

## Database Schema

Tables: `properties`, `tenants`, `bills`, `payments`, `expenses`, `credit_notes`, `app_settings`, `app_sessions`.

Key formula: `total_amount = rent + previous_balance − discount_amount` (all INR).

Soft deletes (`deleted_at`) on `bills`, `payments`, `expenses`, `credit_notes`. Hard deletes forbidden.

Unique DB index on `bills(tenant_id, billing_month)` enforces one bill per tenant per month.

## Testing

```bash
# Unit tests (database + API handlers)
make test

# Vet + fmt + test
make check && make test
```

Unit and integration tests cover: health, property/tenant CRUD, bill lifecycle (create → payment → PAID), batch idempotency, arrears carry-forward, vacate settlements, soft deletes, settings, PIN enable/verify/disable, security hardening, and static embedding.

## Cross-Compilation

```bash
make linux-arm64   # Linux ARM64 static binary
make windows       # Windows .exe
make mac           # macOS binary
```

All cross-compiles use `CGO_ENABLED=0`.

## Rules

1. Never commit unused code.
2. No Rust/Cargo — Go only.
3. `gofmt -l .` must be empty.
4. Every `/api/` route behind `SecurityMiddleware` + `AuthMiddleware` (except `/api/health` and auth endpoints).
5. Tests must pass before considering a change done.
6. INR only — no currency field, no GST/tax.
7. Arrears always carry into next month's `previous_balance`.

## License

Internal tool — single-landlord use. No cloud account; data stays on your machine.
