# Fix: Stale review rule in schema.md

**Type:** Fix
**Status:** verified
**Branch:** fix/stale-review-rule-in-schema-md
**Fixes:** F-54

## The problem

`blueprint/reference/schema.md:227`, under "Decisions on record", still says:

> Comments and ratings attach to the book, and are allowed on any book.

Feature 22 reversed that decision. A new rating
(`PUT /v1/books/{id}/rating`) or a new comment (`POST /v1/books/{id}/comments`)
now needs a book with at least one proposal that is `currently_reading` or
`already_read`; otherwise the API answers `409 book_not_read`. The code,
`openapi.yaml`, the package docs and the overview already agree with the new
rule; only this reference line contradicts it, so a later spec that reads the
decisions would plan against the old rule. A search of `blueprint/` (outside
history and the findings ledger) found no other stale wording.

## The fix

Replace that one bullet with the current rule, keeping the file's style (one
short bullet, wrapped at about 78 columns):

```markdown
- Comments and ratings attach to the book. New ones are allowed only once the
  club is reading it or has read it (one of its proposals is
  `currently_reading` or `already_read`). Existing ones stay; comments stay
  editable and deletable, but an existing rating on such a book cannot be
  changed.
```

Documentation only: no code, query, test, `openapi.yaml` or migration change.
Do not touch the other decision lines or the archived feature files.

## Build steps

- [x] **1. Update the decision line.** Edit `blueprint/reference/schema.md:227`
  as above.
  - **Done when:** the bullet states the feature 22 rule, a search of
    `blueprint/` (excluding `history/` and `findings.md`) finds no text saying
    reviews are allowed on any book, and `go build ./...` and `go test ./...`
    still pass. Mark F-54 `fixed` in the ledger with a Resolution note.

## Verify

- Read `blueprint/reference/schema.md` "Decisions on record": the comments and
  ratings bullet matches `openapi.yaml`'s `rateBook` and `createComment`
  descriptions.
- `go build ./...` and `go test ./...` pass (nothing executable changed).
- After `/implement`, run `/audit` to move F-54 from `fixed` to `closed`
  before `/complete` (P3, so it does not block completion either way).


<!-- blueprint:completion {"schemaVersion":2,"specBytes":2282,"specSha256":"01a75b2b4a0447f1e51aa00b225001cbb859ef13573c8214764afd697c6bc53a","branch":"refs/heads/fix/stale-review-rule-in-schema-md","head":"f469260b1b454bf48e1384e59736c7e014a23704","baseRef":"refs/heads/main","baseCommit":"f469260b1b454bf48e1384e59736c7e014a23704","sourceTree":"707a421aff1ae8f36e08fb8a6a1012cfbfba0749","landing":"local-merge","absentOptional":[]} -->
