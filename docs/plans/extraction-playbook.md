# Extraction Playbook — from `go-lab` to standalone GitHub repos

> **When to use this:** after a project is finished, merged into `master`, and `make verify`
> is green. This playbook turns `projects/0N-name/` into its own public repository with
> **full git history**, correct import paths, a portfolio-grade README, and topics.
>
> **Never run this without the maintainer's explicit approval** — it creates public
> repositories and pushes rewritten history.

---

## Why extract at all?

GitHub profiles show **six pinned repositories** (repos + gists combined). The lab is one
repo with five projects; as a monorepo it would occupy **one** pin slot for five pieces
of work. Extracted, each project gets its own tile, description, language badge and
topics. The lab itself stays public as the *curriculum* artifact.

| Before (now) | After (extraction) |
|---|---|
| `chanchalvdev/go-lab` — 1 pin | `chanchalvdev/go-lab` — curriculum, 1 pin |
| — | `chanchalvdev/taskflow` — 1 pin |
| — | `chanchalvdev/ledger` — 1 pin |
| — | `chanchalvdev/streampipe` — 1 pin |
| — | `chanchalvdev/distkv` — 1 pin |
| — | `chanchalvdev/lintlite` — 1 pin |

Six pins used, six available. That is the whole strategy.

---

## Prerequisites

```bash
brew install git-filter-repo     # macOS; or: pipx install git-filter-repo
```

`git filter-repo` is not bundled with git. Check with `git filter-repo --version`.

---

## Step 1 — prepare the source commit

Work from a **clean** `master` in the lab repo:

```bash
cd ~/Desktop/Chanchal/go-lab
git switch master
git pull --ff-only
git status                     # must be empty
make verify                    # must be green
```

## Step 2 — extract one project into a new repo

Replace `01-taskflow` with the project being extracted:

```bash
PROJECT=01-taskflow
NAME=$(basename "$PROJECT" | cut -d- -f2-)      # taskflow

git clone --no-local . "/tmp/extract-$NAME"     # isolated copy; never touch the lab
cd "/tmp/extract-$NAME"

git filter-repo --force \
  --path "projects/$PROJECT" \
  --subdirectory-filter . \
  --path-rename "projects/$PROJECT/:"
```

After this the repo root *is* the project (`cmd/`, `internal/`, `go.mod`, …).

## Step 3 — rewrite the import paths

The module path must match the new repository:

```bash
# old: github.com/chanchalvdev/go-lab/taskflow  ->  new: github.com/chanchalvdev/taskflow
go mod edit -module "github.com/chanchalvdev/$NAME"

# update every import that referenced the old path
grep -rl "go-lab/$NAME" . --include='*.go' | xargs -r sed -i '' "s|go-lab/$NAME|github.com/chanchalvdev/$NAME|g"

# sanity: no stale path left
grep -rn "go-lab/" . --include='*.go' || echo "clean"
```

> If the project has zero internal imports (likely for P1), only `go mod edit` is needed.

## Step 4 — add the files a standalone repo needs

```bash
# CI that runs on this repo alone
mkdir -p .github/workflows
cp /tmp/extract-template-ci.yml .github/workflows/ci.yml   # see §"CI template" below

# Docker-free projects need nothing else; ledger/distkv may add a Dockerfile later
```

**Remove lab-only files** that do not belong in a standalone repo:

- `NOTES.md` → keep, but retitle its header to stand alone
- `AGENTS.md` → keep (it is your working agreement; it reads well publicly)

## Step 5 — verify the extracted repo standalone

```bash
go build ./...
go vet ./...
go test ./... -race
gofmt -l .        # must print nothing
```

The extracted repo has **no `go.work`** (that file stays in the lab), so the commands above
run in plain module mode — exactly how a visitor will use it.

## Step 6 — push to a new public repo

```bash
cd "/tmp/extract-$NAME"
git remote remove origin
gh repo create "chanchalvdev/$NAME" --public --description "<one-line description>" --push
```

Set topics (these drive GitHub search — they are part of the impression):

```bash
gh repo edit "chanchalvdev/$NAME" --add-topic go --add-topic concurrency --add-topic "<topic>"
```

**Topic sets per project:**

| Project | Topics |
|---|---|
| `taskflow` | `go`, `concurrency`, `goroutines`, `channels`, `worker-pool`, `cli` |
| `ledger` | `go`, `http`, `rest-api`, `sqlite`, `transactions`, `middleware` |
| `streampipe` | `go`, `streaming`, `io`, `generics`, `performance`, `cli` |
| `distkv` | `go`, `distributed-systems`, `raft`, `consensus`, `wal`, `networking` |
| `lintlite` | `go`, `static-analysis`, `ast`, `compiler-tooling`, `linter` |

## Step 7 — portfolio README for the new repo

The lab README is a curriculum; a standalone repo needs a **problem-first** README:

```markdown
# <project-name>

<One sentence: what it does and why it is interesting.>

## Why it exists
<The problem, in 2–3 sentences.>

## What it demonstrates
- <concept> — <where to look in the code>

## How to run it
```bash
go run ./cmd/<name> ...
```

## Design notes
<The 2–3 decisions worth explaining, and the alternative you rejected.>

## Tests
`go test ./... -race` — <N> tests covering <what>.

## License
MIT
```

## Step 8 — release tag

```bash
git tag -a v1.0.0 -m "First public release"
git push origin v1.0.0
gh release create v1.0.0 --title "v1.0.0" --notes "Initial public release."
```

## Step 9 — update the lab

In `go-lab`, note the new repo in the project `NOTES.md` and in the README status table,
then commit on the lab's `master`.

---

## CI template for a standalone repo

```yaml
name: ci
on:
  push:
  pull_request:
jobs:
  verify:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with:
          go-version: '1.27.x'
      - name: gofmt check
        run: |
          unformatted=$(gofmt -l .)
          if [ -n "$unformatted" ]; then echo "gofmt needed on:"; echo "$unformatted"; exit 1; fi
      - name: go vet
        run: go vet ./...
      - name: go test (race)
        run: go test ./... -race
```

---

## Profile README (Phase 5)

GitHub shows a profile README when a **public** repository named exactly after your
username exists and contains a `README.md`:

```bash
gh repo create chanchalvdev --public --description "Go learning lab" --add-readme
```

Profile README outline:

```markdown
# chanchalvdev

Learning Go by building five real systems — mid-level to advanced.

| Project | What it teaches | Repo |
|---|---|---|
| taskflow | goroutines, channels, worker pools, graceful shutdown | [link] |
| ledger   | net/http, middleware, SQL transactions             | [link] |
| streampipe | streaming I/O, generics, benchmarking            | [link] |
| distkv   | TCP protocol, WAL, snapshots, Raft-lite             | [link] |
| lintlite | go/ast, go/types, rule engines                      | [link] |

Curriculum and design notes: [go-lab](https://github.com/chanchalvdev/go-lab)
```

---

## Checklist per project

- [ ] `make verify` green in the lab on `master`
- [ ] `git filter-repo` extraction done in a temp copy
- [ ] `go mod edit -module` + import rewrite + no `go-lab/` references left
- [ ] `go build`, `go vet`, `go test -race`, `gofmt -l` clean **without** `go.work`
- [ ] standalone CI workflow added
- [ ] portfolio README written
- [ ] topics set
- [ ] `gh repo create --public --push`
- [ ] `v1.0.0` tag + release
- [ ] lab README/NOTES updated
- [ ] pin the new repo on your profile

---

## Decision log

| Date | Decision | Reason |
|---|---|---|
| 2026-12-13 | Playbook created: learn in monorepo → extract per project → pin all 5 + profile README | GitHub allows 6 pins; a monorepo would waste 5 of them |
| 2026-12-13 | `go.work` canonical on every lab branch | Prevents the shared-file merge conflict that appeared when each branch edited the module list |
