# Findings

> **Generated file.** The findings ledger: review findings raised by `/audit`
> against the work in progress, each with a durable ID, severity (P0-P3), and
> status. `/implement` marks repaired findings `fixed`, a later `/audit` pass
> moves them to `closed`, and `/complete` refuses to land while any P0 or P1
> finding is `open` or `fixed`, then archives resolved findings with the work
> and resets this file.

### F-01 [P3] open - Compose publishes Postgres on all host interfaces with example credentials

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
