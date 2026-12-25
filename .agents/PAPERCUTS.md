# Papercuts

## Open

- [ ] `2026-12-24T14:37:29Z` — `claude` — `TestE2EItemColourSwatch` logs in as the fixed `item-swatch@example.com`, so a rerun against the same DB finds the previous run's items and the `ToHaveCount(2)` check fails. Fix: wrap the email in `uniqueEmail(...)` like the other e2e tests.
- [ ] `2026-12-24T14:37:29Z` — `claude` — `task migrate:*` builds `GOOSE_DBSTRING` from `.env` through a template var, so an exported `GOTHREADS_DB_NAME` is ignored and it is easy to migrate the shared `gothreads` DB by accident. Workaround: set `GOTHREADS_DB_NAME` in the worktree's `.env`, or run `goose` with an explicit DSN; fix: build the DSN in shell so exported env wins.
- [ ] `2026-12-24T14:37:29Z` — `claude` — `task e2e:test` hard-codes port 8081; if a stray server from another worktree holds it, the `/health` wait passes against that server and the new one only logs the bind error (`main.go` does not exit on `Serve` failure), so the tests silently hit the wrong app. Fix: make the port configurable and exit when `Serve` fails.
- [ ] `2026-12-25T10:40:00Z` — `claude` — Renaming a migration file (e.g. to fix a goose version clash with `main`) keeps the same pgtestdb template, which seems keyed on file contents only, so migration integration tests fail with `failed to migrate down to …: version not found`. Workaround: drop the stale `testdb_tpl_<hash>` database; fix: include file names in the `gothreadstest` template hash.
