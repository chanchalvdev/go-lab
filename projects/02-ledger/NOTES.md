# P2 · ledger — Accounting REST API + SQLite

**Branch:** `p2-ledger` · **Level:** mid · **Status:** design brief.
Detailed step-by-step plan reviewed before code.

## What it does

Personal ledger REST API: accounts, transactions in **integer cents** (never floats), atomic two-account transfers in a single SQL transaction, filtered/paginated history, monthly reports, idempotency keys, migrations applied on open.

Plus an **embedded web dashboard** served by the same binary — `internal/web/` with `//go:embed` templates and `html/template` — so the API is demonstrable in a browser with zero frontend toolchain, no npm, no node_modules.

## Concepts taught

| Concept | Where it lives |
|---|---|
| `http.Server` + Go 1.22 ServeMux method/wildcard routing | `internal/api/server.go` |
| middleware chain `func(http.Handler) http.Handler` | `internal/api/middleware.go` |
| strict JSON (`DisallowUnknownFields`), error envelope | `internal/api/json.go` |
| `database/sql`, prepared statements, `BeginTx` + deferred rollback | `internal/store` |
| `sql.ErrNoRows` → sentinel error → 404 mapping | handlers |
| `slog` request-scoped logging (request IDs) | middleware |
| graceful `http.Server.Shutdown` | `cmd/ledger/main.go` |
| `//go:embed` (HTML templates compiled into the binary) | `internal/web/` |
| `html/template` context-aware escaping (XSS-safe rendering) | `internal/web/` |
| serving the dashboard route from the same `http.Server` | `internal/web/`, `cmd/ledger/main.go` |
| `httptest` + golden JSON tests | `*_test.go` |

## Endpoints

- `GET /healthz`
- `POST|GET /api/v1/accounts[/{id}]`
- `POST /api/v1/transfers` (honors `Idempotency-Key`)
- `GET /api/v1/transactions?account_id=&limit=&cursor=`
- `GET /api/v1/reports/monthly?year=&month=`

## Planned layout

```
cmd/ledger/main.go         wiring: config → store → api → serve
internal/config/config.go  env config
internal/domain/domain.go  Account, Transaction, errors, money
internal/store/store.go    SQLite open (WAL + busy_timeout), migrations
internal/store/accounts.go
internal/store/transfers.go
internal/api/…             server, middleware, json, handlers
internal/web/…             embedded dashboard: //go:embed templates + html/template (+ tests)
```

## Store interface (planned)

```go
type Store interface {
    CreateAccount(ctx context.Context, in NewAccount) (Account, error)
    GetAccount(ctx context.Context, id int64) (Account, error)
    Transfer(ctx context.Context, fromID, toID int64, cents int64, memo string) (TransferID, error)
    ListTransactions(ctx context.Context, f Filter) ([]Transaction, int, error)
    MonthlyReport(ctx context.Context, year, month int) ([]CategoryTotal, error)
}
```

## Dashboard (P2 v1)

The API gets an **embedded web dashboard** so it is demonstrable in a browser, not just via curl.

- Route `GET /` renders the dashboard (accounts list, balances, recent transfers, monthly-report links) from `//go:embed templates/*.html` via `html/template`.
- Same binary, same port, no npm — `go run ./cmd/ledger` then open `http://localhost:8080`.
- Concepts taught: `embed` (templates compiled into the binary), `html/template` execution, and **context-aware auto-escaping** (a crafted account name/memo must render inert — proven by a test that injects `<script>`).
- Milestone: **M8.5 — dashboard** (after M8 report/CLI, before polish).

## Test plan

- Atomicity: mid-transfer failure leaves both balances unchanged (proven)
- Idempotency: same key twice → exactly one transfer
- Cent arithmetic exactness (`testing/quick` property test)
- Full HTTP integration on real SQLite in `t.TempDir()`
- Panic middleware → JSON 500; optional bearer auth on/off
- Dashboard: golden HTML render for seeded data; auto-escaping test (`<script>` in a memo/account name appears escaped)

## Definition of done

`make verify` green · API runnable · golden tests · dashboard green (golden render + escaping test) · recap + your review before P3.
