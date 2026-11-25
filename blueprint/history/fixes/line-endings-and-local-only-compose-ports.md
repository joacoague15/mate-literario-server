# Fix: Line endings and local-only compose ports

**Type:** Fix
**Status:** verified
**Branch:** fix/line-endings-and-local-only-compose-ports
**Fixes:** F-01, F-02

## The problem

- **F-02 (P2):** the repo has no `.gitattributes`, and this machine's system git
  config sets `core.autocrlf=true`. Every committed file is LF
  (`git ls-files --eol`: 107 × `i/lf`), but checkouts rewrite changed files as
  CRLF. 19 files are currently `w/crlf`, including all 6 Go files and `go.mod`.
  The effects:
  - `gofmt -l .` lists every Go file on a clean tree.
  - `go mod tidy -diff` reports a full `go.sum` diff.
  - The overview's plan fingerprint hashes working-tree bytes, so it drifts.

  Every format gate in later features would fail spuriously.
- **F-01 (P3):** `docker-compose.yml:9` publishes Postgres as `"5432:5432"`,
  which binds every host interface. With the example credentials, anyone on
  the same network can log in. The API port (`"8080:8080"`, line 24) has the
  same exposure.

## The fix

- Add `.gitattributes` containing `* text=auto eol=lf`. Git will then always
  check out text files as LF, whatever the machine's `core.autocrlf` is. No
  file in the repo needs CRLF: there are no `.bat`, `.cmd` or `.ps1` files.
- Convert only the working-tree copies that `git ls-files --eol` reports as
  `w/crlf` back to LF. The conversion must change line endings only, never
  content (for example `sed -i 's/\r$//'` on exactly those paths). Don't use
  `git reset --hard` or `git checkout-index -f`, which would discard this
  spec's own uncommitted edits. The index is already LF, so committed history
  doesn't change and git should show no content diff for the converted files.
- In `docker-compose.yml`, bind both published ports to loopback:
  `"127.0.0.1:5432:5432"` and `"127.0.0.1:8080:8080"`.
- Must not break:
  - host `go run .` against `localhost:5432`
  - `docker compose exec db psql`
  - the `api` service reaching `db` over the compose network
  - `curl.exe http://localhost:8080/...` from Windows
- No new dependencies, tooling or configuration surface.

## Build steps

- [x] **1. Line endings (F-02).**
  - Add `.gitattributes`.
  - Convert the `w/crlf` working copies to LF.
  - Done when:
    - `git ls-files --eol` shows every file as `i/lf w/lf` with `attr/text=auto eol=lf`.
    - `gofmt -l .` prints nothing.
    - `go mod tidy -diff` reports no diff.
    - `git status` shows only `.gitattributes` as new, plus this fix's
      intended files. No phantom modifications.
- [x] **2. Local-only compose ports (F-01).**
  - Change both `ports` entries in `docker-compose.yml`.
  - Done when:
    - After `docker compose up -d --build`, `docker compose ps` shows
      `127.0.0.1:5432->5432/tcp` and `127.0.0.1:8080->8080/tcp`.
    - `curl.exe -i http://localhost:8080/readyz` returns 200.
    - Host `go run .` with `DATABASE_URL` at `localhost:5432` still connects.

## Verify

- `gofmt -l .` is empty, and `go vet ./...` and `go build ./...` pass.
- `go mod tidy -diff` shows no diff.
- `git ls-files --eol` shows no `w/crlf`.
- After the stack is recreated, `docker compose ps` shows loopback bindings,
  and `/readyz` returns 200 from `localhost`.
- The stack is currently running from the earlier check. Recreating it
  (`docker compose up -d`) applies the new port bindings and keeps the
  database volume.


<!-- blueprint:completion {"schemaVersion":2,"specBytes":3349,"specSha256":"0433396c800e95ea77b85c49cdce40b9b39b485236c827977fc31cc810256a20","branch":"refs/heads/fix/line-endings-and-local-only-compose-ports","head":"c2c4178a7d0986ea36118223d77245b5d63a1b61","baseRef":"refs/heads/master","baseCommit":"c2c4178a7d0986ea36118223d77245b5d63a1b61","sourceTree":"98e139054ac7425d821c61376134b30676fc8f58","landing":"local-merge","absentOptional":[]} -->

## Try it now

Run or do:

```
docker compose ps --format "{{.Service}}  {{.Ports}}"
```

Expected:

```
api  127.0.0.1:8080->8080/tcp
db  127.0.0.1:5432->5432/tcp
```

This proves: the API and Postgres are reachable only from this machine, not from the local network.
