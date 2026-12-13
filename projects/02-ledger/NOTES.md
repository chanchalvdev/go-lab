# P2 · ledger — Accounting REST API + SQLite

**Branch:** `p2-ledger` · **Level:** mid · **Status:** design brief.
Detailed step-by-step plan reviewed before code.

## What it does

Personal ledger REST API: accounts, transactions in **integer cents** (never floats), atomic two-account transfers in a single SQL transaction, filtered/paginated history, monthly reports, idempotency keys, migrations applied on open.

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

## Test plan

- Atomicity: mid-transfer failure leaves both balances unchanged (proven)
- Idempotency: same key twice → exactly one transfer
- Cent arithmetic exactness (`testing/quick` property test)
- Full HTTP integration on real SQLite in `t.TempDir()`
- Panic middleware → JSON 500; optional bearer auth on/off

## Definition of done

`make verify` green · API runnable · golden tests · recap + your review before P3.
