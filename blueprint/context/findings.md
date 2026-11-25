# Findings

> **Generated file.** The findings ledger: review findings raised by `/audit`
> against the work in progress, each with a durable ID, severity (P0-P3), and
> status. `/implement` marks repaired findings `fixed`, a later `/audit` pass
> moves them to `closed`, and `/complete` refuses to land while any P0 or P1
> finding is `open` or `fixed`, then archives resolved findings with the work
> and resets this file.

### F-01 [P3] fixed - Compose publishes Postgres on all host interfaces with example credentials

**File:** docker-compose.yml:9
**Found:** 2026-11-25 by /audit independent (scope: current; lens: security)
**Why it matters:** `"5432:5432"` binds the dev database to every host
interface (Docker also bypasses host firewalls such as ufw on Linux). With the
`.env.example` credentials copied as-is, anyone on the same network can log in
to the local database. Low impact because it is local dev data only.
**Suggested fix:** Bind to loopback: `"127.0.0.1:5432:5432"` (optionally the
same for `"127.0.0.1:8080:8080"`). Host `go run .`, `psql` via `docker compose
exec`, and the `api` service (which uses the compose network) all keep working.
Current requirement lost: None (LAN access to the dev database is not a
requirement).
**Resolution:**

### F-02 [P2] fixed - No .gitattributes: Windows checkouts turn sources to CRLF and fail gofmt

**File:** .gitattributes (missing)
**Found:** 2026-11-25 by /audit (scope: full; lens: quality)
**Why it matters:** The machine's system git config sets `core.autocrlf=true`
and the repo declares no line-ending policy. Committed blobs are LF
(`git ls-files --eol` shows `i/lf`), but every checkout rewrites the working
tree as CRLF (`w/crlf`). On a clean `master`, the documented format check
`gofmt -l .` lists all 6 Go files, and `go mod tidy -diff` reports a full diff
of `go.sum`. Every later `/implement` and `/complete` gate that runs gofmt
will fail spuriously, or tempt a "reformat everything" change. Blueprint's
overview fingerprint also hashes working-tree bytes, so the CRLF plans will
look like drift.
**Suggested fix:** Add a one-line `.gitattributes` with `* text=auto eol=lf`.
Commit it, then refresh the working copy from a clean tree (for example
`git rm -r --cached -q . && git reset --hard`, run only with no uncommitted
work) so the files come back as LF. Committed history is unaffected because
the index is already LF. Current requirement lost: None.
**Resolution:**
