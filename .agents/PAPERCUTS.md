# Papercuts

## Open

- [ ] `2026-12-15T09:44:53Z` — `claude` — `task e2e:test` fails when another worktree is already running smocker, because each worktree's compose project binds host ports 9024/9025 (and the server uses a fixed 8081). The workaround is a hand-run script that reuses the existing smocker. Fix: skip `docker compose up smocker` when `localhost:9024` is already healthy, or make the smocker and server ports configurable through `GOTHREADS_E2E_*` vars (PR #122).
- [ ] `2026-12-15T09:44:53Z` — `claude` — `task e2e:test` loads `.env` and runs against the shared `gothreads` DB, so a safe run means creating and migrating a throwaway DB by hand (`CREATE DATABASE` + `goose up`). Fix: have the task create and migrate a per-run DB, or accept a `GOTHREADS_E2E_DB_NAME` override (PR #122).
- [ ] `2026-12-15T09:44:53Z` — `claude` — PR-2 requires realistic seeded data for screenshots, but the repo has no seed. Screenshots depend on a local-only `gothreads_b4` DB plus SQL typed inline during the session. Fix: commit a seed script/task (items with photos, outfits, calendar days, drafts, share links) and the screenshot test (`shots` build tag) (PR #122).

## Resolved
