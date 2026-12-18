# AGENTS.md — Working Agreement for AI Agents in go-lab

> **This file overrides an agent's default behaviour.** If anything below
> conflicts with an agent's built-in conventions, **this file wins**.
> The maintainer is learning Go by building this lab; the goal is
> understanding, not speed.

## 1. Rule #0 — do nothing until asked

- Do **not** start work, refactor, "improve", or expand scope on your own.
- Execute only what the maintainer explicitly requested in their latest message.
- If something seems obviously missing or broken, **report it and wait** — do not fix it unprompted.

## 2. Plan before code (every project)

1. Every project starts with a **full lifecycle plan**: design → develop → test → deploy.
2. The plan states: goal, constraints, file-by-file layout, type/interface signatures, milestones, every test and what it proves, and deployment steps.
3. **No code is written until the maintainer approves the plan.**
4. After each milestone: run `gofmt`, `go vet`, tests (`-race`) → show the diff and test output → **stop and wait** for the go-ahead.

## 3. Git rules

- Work on the project's own branch (`p1-taskflow`, `p2-ledger`, …). Never commit to `master` directly.
- **Never add a `Co-Authored-By` trailer** — commits are authored solely by `chanchalvdev`.
- Commit and push **only when asked**. No force-push, no branch deletion, no PRs without explicit approval.
- Stage files explicitly by name; never `git add -A` or `git add .`.
- Commit messages: conventional style (`docs(p1):`, `feat(p1):`, `test(p1):`, `ci:`, `chore:`), imperative mood, body explains *why*.

## 4. Code rules

- **Stdlib-only.** The single allowed exception is `modernc.org/sqlite` in `02-ledger`.
- No stubs, no `TODO` placeholders, no dead code in shipped work.
- Every timing-sensitive test uses an **injected fake clock** — no `time.Sleep`-and-pray tests.
- All tests must pass under `-race`.
- Keep dependencies out unless the plan explicitly approves one.

## 4b. Size limits — files and functions stay small

**A file or function that outgrows its limit gets split, not excused.**

The limits live in `loccheck.json` at the repo root and are enforced
mechanically by `tools/loccheck`, which runs as part of `make verify` and
in CI. A limit that is only written down rots; this one fails the build.

The rule covers the whole repository, including the tools under
`tools/`. The checker is not excluded from its own scan: a rule that
does not apply to the code that implements it is a rule with a hole in
it.

| Limit | Value | What it means |
|---|---|---|
| `maxFileCodeLines` | 300 | A file holds one cohesive responsibility. Past this, split it. |
| `maxFuncCodeLines` | 80 | A function does one thing. Past this, extract a helper. |
| `maxFuncStatements` | 50 | How much a function does at one level of nesting. |
| `maxLineLength` | 120 | Matches `golangci-lint`'s `lll` default. |

**A "code line" is a line containing at least one non-comment token.**
Blank lines and comment-only lines never count towards a limit. That is
deliberate: this repository comments heavily *on purpose*, because the
teaching value of a file is in *why* it exists. A limit that punished
comments would push the comments out, which is the opposite of the goal.

The same counting rule is used by `revive`'s `file-length-limit` and
`function-length` rules, so the numbers here can be read against any Go
linter's output.

**Why these numbers:** `maxFuncStatements` is `revive`'s default of 50
statements, `maxLineLength` is `golangci-lint`'s default of 120 characters,
and `maxFileCodeLines` is 300 because `revive` ships no default file limit
(its example uses 100, which is too tight for a file that carries one
cohesive responsibility and its explanation).

**When a limit is hit:** split by responsibility, not arbitrarily. A file
that outgrew its limit usually grew a second job; a function that outgrew
its limit usually grew a branch that wants to be its own function with its
own name. A limit is a prompt to re-read the code, not a number to route
around. If a limit genuinely does not fit the code, change the number in
`loccheck.json` and say why in the commit message — that is a decision, not
a workaround.

## 5. Teaching duty

The maintainer wants to *understand the flow*, not just receive code:

- Explain the **why** behind design decisions, not just the *what*.
- When a milestone lands, show: data flow, the files touched, and what each test proves.
- Point out the tradeoff that was chosen and what alternative was rejected.
- Do not hide complexity behind one-liners; prefer clear, explicit Go.

## 6. Repo conventions

- One Go module per project under `projects/NN-name/`, tied together by the root `go.work`.
- Every project ships: `NOTES.md` (concept → file map + exercises), `README.md` (run instructions **+ a copy-paste demo with real terminal output**), and tests next to the code they test.
- Lab-wide gate before any review: `make verify` (fmt-check + vet + race tests + size limits).
- **Plans live in `docs/plans/` inside the repo — tracked in git and visible in the file panel.**
  Do NOT create or use a `.kimchi/` folder for plans, notes, or scratch files; the maintainer
  cannot see hidden/ignored folders and has asked for them to be avoided entirely.

## 7. Communication

- Be concise, but never skip the explanation of a decision.
- End each milestone report with a clear question or a stop signal.
- If context is missing or ambiguous, **ask** — never guess and build.
