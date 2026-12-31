# Trip Summary Rows Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Each day on the trip page shows a compact summary row about the day's main outfit: the date and badges, a 2×2 preview, and the outfit name as a link. Day options sit on the right.

**Architecture:** The store returns calendar entries with the main entry first and records the main entry's items in a new `TripDay.OutfitItemIDs`. The `tripDay` templ component is redrawn as a row and drops the item pills and the colour bar. Packing and laundry keep using the combined `TripDay.ItemIDs`.

**Tech Stack:** Go 1.24, sqlc, templ, Tailwind (Sherbet tokens), HTMX.

**Spec:** `docs/superpowers/specs/2026-12-30-trip-summary-rows-design.md`

## Global Constraints

- Follow `AGENTS.md`. In particular:
  - Run `CGO_ENABLED=0`.
  - Tests are table-driven, use `t.Context()`, and keep helpers at the bottom of the file.
  - No arbitrary Tailwind values.
  - Text on pastel fills uses `text-ink`.
  - Keep comments to a minimum.
  - Error messages use "failed to …".
- Regenerate code with `task generate`, or with `sqlc generate` and `templ generate`. Commit the generated files.
- Use `fmt.Sprintf` for URLs. The outfit link is `fmt.Sprintf("/outfits/%s", day.OutfitID)`.
- Gates: `task lint`, `task unit:tests` and `task integration:tests`, which includes `TestUnitThemeTokens`.

## Review Focus

- A day with two entries where the main entry was created **second**: the row must show the main entry's name and pieces, not the older entry's. (Task 1 tests this.)
- Packing still includes the pieces from the non-main entries (sleep or lounge) on the same day. (Task 1 tests this.)
- A proposed day has no `OutfitID`, so it must not render an `/outfits/` link. Its "Edit proposed look" and "✓ Keep" actions must stay. (Task 2 tests this.)
- An empty day still shows "No look planned", "Pick saved" and "🧩 Build". (`TestUnitTripTimeline`'s "empty" case covers this.)
- A main outfit whose items are all archived has an empty `OutfitItemIDs`. The row must still render, with an empty preview and the name link. (Task 2 tests this.)

---

### Task 1: Main entry first and `OutfitItemIDs`

**Files:**
- Modify: `internal/store/db/sqlc/queries/trip.sql` (`ListTripCalendarDays`)
- Regenerate: `internal/store/db/trip.sql.go`
- Modify: `internal/service/trip.go` (`TripDay`)
- Modify: `internal/store/trip.go` (`mergeTripDays`)
- Test: `internal/store/trip_integration_test.go`

**Interfaces:**
- Produces: `service.TripDay.OutfitItemIDs []uuid.UUID`, which holds only the main entry's items. It is nil on proposed days.

- [ ] **Step 1: Write a failing integration test.** Add `TestIntegrationTripMainEntry` in `trip_integration_test.go`. Follow the setup of the existing tests (see `TestIntegrationTripLooksAndPacking`):
  - Create a trip with a day that has two calendar entries: entry A, created first (sleep outfit, item X), and entry B, created second (day outfit, items Y and Z).
  - Make B the main entry with `SetCalendarEntryMain`.
  - Load the trip and assert:
    - `Title` is B's name.
    - `OutfitID` is B's outfit.
    - `OutfitItemIDs` holds exactly Y and Z.
    - `ItemIDs` holds X, Y and Z.
    - The trip's `Pieces` include X.
- [ ] **Step 2:** Run `task integration:tests` (or `go test -tags integration -run TestIntegrationTripMainEntry ./internal/store/`). Expect a failure on `Title` or `OutfitItemIDs`.
- [ ] **Step 3:** In `ListTripCalendarDays`, change the `ORDER BY` to `t.id, od.worn_on, od.is_main DESC, od.created_at, od.id`, then regenerate the sqlc code.
- [ ] **Step 4:** Add `OutfitItemIDs []uuid.UUID` to `TripDay`. In `mergeTripDays`, set `OutfitItemIDs: slices.Clone(row.ItemIds)` when a day's first row is appended. Later rows on the same day only extend `ItemIDs`, as they do now.
- [ ] **Step 5:** Run the test and `task unit:tests`. Both pass.
- [ ] **Step 6:** Commit with `fix(trips): list the main calendar entry first on trip days`.

### Task 2: Summary row layout

**Files:**
- Modify: `internal/transport/http/views/pages/trip.templ` (`tripDay`, plus a small `TripView.previewItems(day)` helper next to `dayItems` in the same file)
- Modify: `internal/transport/http/views/pages/trip_days.templ` (the `tripDayActions` Day options summary styling only)
- Test: `internal/transport/http/views/pages/trip_timeline_test.go`

**Interfaces:**
- Consumes: `TripDay.OutfitItemIDs` from Task 1.
- Produces: `func (v TripView) previewItems(day service.TripDay) []service.Item`. It returns the items for `OutfitItemIDs` when that list is non-empty, and the items for `ItemIDs` otherwise. Order follows the IDs, and it reuses the `dayItems` lookup.

- [ ] **Step 1: Write failing view tests.** Replace `TestUnitTripDayShowsColourBar` with a table-driven `TestUnitTripSummaryRow` that renders `TripWorkspace`. Cases:
  - **"calendar day":** `OutfitID` is set, `Title` is "City walk", `OutfitItemIDs` holds the tee and `ItemIDs` holds the tee and the PJs. Assert:
    - the HTML contains `href="/outfits/<id>"` at least twice (the preview and the name);
    - it contains "City walk";
    - it contains no `bg-swatch-` (no colour bar);
    - the PJs' name doesn't appear in the day row. Their image alt or pill text must be absent, so check the rendered `<article id="trip-day-…">` substring.
  - **"proposed day":** `Proposed: true`, `Title` is "Walk". There is no `/outfits/` href, and "Edit proposed look" and "✓ Keep" are present.
  - **"archived main":** `OutfitID` is set and `OutfitItemIDs` is empty. The page renders without error and contains the name link.
- [ ] **Step 2:** Run `go test ./internal/transport/http/views/pages/ -run 'TestUnitTripSummaryRow|TestUnitTripTimeline'`. Expect failures.
- [ ] **Step 3: Implement the row in `tripDay`.**
  - Keep the `<article>` id, the classes for calendar and proposed days, and the `scroll-mt-20` class.
  - Layout: `grid gap-3 sm:grid-cols-[...]` is not allowed (it's an arbitrary value). Use `flex flex-col gap-3 sm:flex-row sm:items-center` instead.
  - The parts, in order:
    1. A date block (`sm:w-40 shrink-0`) with the existing badges.
    2. The `OutfitPreview` (`PreviewMedium`, `w-24 shrink-0`), wrapped in `<a href=/outfits/{id} aria-label=Title>` when `OutfitID != uuid.Nil`.
    3. `<div class="min-w-0 flex-1">`, holding the name as `<a class="font-bold hover:text-primary break-words">{ title } →</a>`. On proposed days the name is plain `<p class="font-bold">`.
    4. `tripDayActions`, on the right (`sm:ml-auto`).
  - Remove the pills `<ul>` and `OutfitColourBar`.
  - "No look planned" stays in the name slot.
- [ ] **Step 4:** In `tripDayActions`, restyle the Day options `<summary>` as a small muted link: `text-muted-foreground text-sm font-semibold underline underline-offset-4`, followed by `▾`. Keep `<details>` and all the actions. The open panel must span the row. Put `<details>` in a `w-full sm:w-auto` wrapper, and give the panel content `basis-full` where needed. Check this in the browser.
- [ ] **Step 5:** Run `templ generate`, the view tests, `task unit:tests` (including `TestUnitThemeTokens`) and `task lint`. All pass.
- [ ] **Step 6:** Run the app with seeded data (a 7-day trip with photo outfits, a travel day, a proposed day and a sleep outfit on some days). Screenshot `/trips/{id}` in light mode at 1440px and at 390px with `playwright-cli`. Look at both screenshots: no broken layout and no truncated names. Fix anything wrong and re-shoot.
- [ ] **Step 7:** Commit with `feat(trips): show each trip day as a summary row`.

### Task 3: PR

- [ ] Rebase onto `origin/main`, push, and open the PR with `fj`. The body links the spec and lists both commits. Attach the 1440px and 390px screenshots, as described in AGENTS.md PR-1 and PR-4.
- [ ] Report the PR number and screenshot links to the lead: `tuios send-agent-message -s gothreads -w a6818c08 "…"`.
