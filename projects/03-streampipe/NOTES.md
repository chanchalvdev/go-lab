# P3 · streampipe — Streaming Log-Analysis CLI

**Branch:** `p3-streampipe` · **Level:** mid · **Status:** design brief.
Detailed step-by-step plan reviewed before code.

## What it does

Streams access logs (NDJSON + Apache Common Log via regex) from file/stdin/gzip through
`Reader → Decoder → Filter → Aggregate → Encoder`, emitting top-K URIs, a status
histogram and p95 latency — **never buffering the whole input**. Optional live
progress and pprof profiling flags.

## Concepts taught

| Concept | Where it lives |
|---|---|
| `io.Reader/Writer` composition, `bufio.Scanner.Buffer` pitfalls | `internal/format` |
| `io.Pipe` + goroutines between stages | `internal/engine` |
| generics: `TopK[K comparable, V]`, `Stats[T]`, `Map/Filter` | `internal/query` |
| `regexp.MustCompile` at package init + named groups | `internal/format/apache.go` |
| `time.Ticker` progress emitter | engine |
| `runtime/pprof` + `net/http/pprof` (guarded flag) | cmd flags |
| benchmarks + `AllocsPerRun` + `sync.Pool` (baseline vs optimized) | decoder variants |
| fuzzing: `FuzzDecodeLine` | format tests |

## Pipeline interfaces (planned)

```go
type Record struct {
    TS        time.Time
    IP        string
    Method    string
    URI       string
    Status    int
    LatencyMS float64
}

type Decoder interface {
    // Streams records; never reads the whole input into memory.
    Decode(r io.Reader) (records <-chan Record, errs <-chan error)
}

type Stage[T, U any] func(ctx context.Context, in <-chan T) (<-chan U, error)
```

## Milestones

1. Record + NDJSON decoder (naive baseline kept for benchmarking)
2. Apache regex decoder + gzip/stdin sources
3. Generic TopK / histogram / p95 aggregators + filter expression
4. Engine pipeline + JSON/CSV/text output writers
5. Memory-ceiling test (100K vs 1M lines), benchmark table, profile flag

## Test plan

- Both decoders incl. malformed lines; scanner buffer-limit regression
- TopK edge cases: ties, k > n; golden aggregation results
- End-to-end over fixture; fuzz target; 2 benchmarks (baseline vs optimized)

## Definition of done

`make verify` green · benchmark numbers recorded in NOTES.md · recap + your review before P4.
