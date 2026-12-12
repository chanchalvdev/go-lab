# P4 · distkv — Replicated Key-Value Store

**Branch:** `p4-distkv` · **Level:** advanced · **Status:** design brief.
Detailed step-by-step plan reviewed before code.

## What it does

Three-node cluster over localhost TCP:

```
dkv node --id n1 --peers n2=127.0.0.1:9002,n3=127.0.0.1:9003 --data ./data/n1
dkv put key value        # client: retries, follows leader redirects
dkv get key
```

Custom binary frames (`magic u16 | version u8 | type u8 | len u32 | crc32 u32 | payload`),
write-ahead log with `fsync` + checksums, atomic snapshots + log compaction, leader
election with randomized timeouts, `AppendEntries` replication with conflict truncation,
majority commit before client ack.

## Scope honesty (Raft-lite)

In scope: terms, election, log replication, snapshots, majority commit.
**Out of scope:** membership changes, pre-vote, sharding, byzantine faults.

## Concepts taught

| Concept | Where it lives |
|---|---|
| `encoding/binary` framing + crc32 + `MaxFrameSize` guard | `internal/wire` |
| `net.Conn` deadlines, per-connection goroutine lifecycle | `internal/server` |
| actor loop (single owner goroutine), reply channels | `internal/node` |
| `time.Timer` reset discipline; the `time.After` leak trap | `internal/node/election.go` |
| WAL append + `Sync` + torn-write recovery | `internal/storage/wal.go` |
| atomic snapshot (`tmp` + `os.Rename`) + WAL truncation | `internal/storage/snapshot.go` |
| deterministic sim network (drop/delay/partition, seeded RNG) | `internal/nettest` |

## Interfaces (planned)

```go
type Transport interface {
    Send(ctx context.Context, to PeerID, m Message) error
    Recv() <-chan Envelope
}

type Store interface {
    Get(k string) ([]byte, bool)
    Apply(cmd Command) (Result, error)
    Snapshot() ([]byte, error)
    Restore(b []byte) error
}
```

## Invariants (tested, not assumed)

1. One leader per term in a stable network
2. Writes acknowledged only after majority replication
3. Committed logs never diverge between nodes
4. Restart recovers identical state from WAL + snapshot
5. Torn WAL write at any byte offset → clean error, never a partial apply

## Milestones

1. Wire framing + message types (+ fuzz)
2. Single-node store + WAL + snapshot + recovery
3. Election with injectable clock
4. Replication + commit + client leader-redirect
5. Sim-net fault scenarios + real-TCP 3-node smoke test

## Definition of done

`make verify` green · invariants demonstrated in tests · NOTES.md safety argument · recap + your review before P5.
