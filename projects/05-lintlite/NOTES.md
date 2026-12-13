# P5 · lintlite — AST-Based Static Analyzer

**Branch:** `p5-lintlite` · **Level:** advanced · **Status:** design brief.
Detailed step-by-step plan reviewed before code.

## What it does

```
lintlite ./... [--format=json|text]
```

Loads Go packages **without** `x/tools` (drives `go list -json`, then parses with
`go/parser`), runs a pluggable rule registry in a bounded parallel pool, prints
`file:line:col [rule] message`, exits 1 on findings, and lints its own source in CI.

## Rules (v1 — six)

| Rule | Catches |
|---|---|
| `blank-err` | `x, _ := f()` where the blanked value is an `error` |
| `no-default-ctx` | `context.Background()/TODO()` in a non-main function without a ctx param |
| `http-no-timeout` | `http.Client{}` literal with zero `Timeout` |
| `defer-in-loop` | `defer` directly in a loop body (fd/lock leak risk) |
| `printf-directive` | `fmt.Printf` verb- vs arg-count mismatch on constant formats |
| `ignored-json-error` | `json.Unmarshal(b, &v)` with the error return discarded |

## Concepts taught

| Concept | Where it lives |
|---|---|
| `go/token.FileSet` → `token.Position` mapping | `internal/engine` |
| `ast.Inspect` with parent stacks | rules |
| `types.Config` + `types.Info` (graceful degradation to syntax-only) | `internal/engine` |
| `go list -json` package driver (no x/tools) | `internal/load` |
| rule interface + registry | `internal/engine/rule.go` |
| `//lintlite:ignore <rule>` via `ast.CommentMap` | engine |
| golden `// want rule@line` test harness | `internal/golden` |
| deterministic output under parallelism | engine |

## Interfaces (planned)

```go
type Diagnostic struct {
    Rule    string
    Message string
    Pos     token.Position
}

type Rule interface {
    Name() string
    Apply(fc *FileContext) []Diagnostic
}
```

## Milestones

1. Loader (`go list -json` + `go/parser`) + `FileContext`
2. Rule registry + 2 syntax-only rules
3. Type-aware rules with graceful degradation
4. Suppression comments + parallel engine + JSON/text reporters
5. Golden harness + fixtures + self-lint + benchmark on synthetic package

## Definition of done

`make verify` green · all rules flag fixtures with zero false positives on this lab's own code · recap + final review.
