# PR 2: Calendar on mobile and the day editor drawer, implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make the calendar readable at 390px, move the day editor into a drawer and add one-tap recent-outfit chips.

**Architecture:** Templ and handler changes only, with no schema change. Recent outfits come from the existing `CalendarService.ListRange` over the last 30 days. The drawer is an Alpine shell in `Calendar` that wraps `#day-editor`, and `DayEditor` inherits its `open` scope. Branch `feat/calendar-mobile` off `main` (`84f1cb1`), with one commit per task.

**Tech Stack:** Go 1.24, templ, HTMX 2, Alpine 3, Tailwind v4.

**Spec:** `docs/superpowers/specs/2026-12-11-ui-ux-round-design.md`, section "PR 2".

## Global Constraints

- Tailwind tokens only, with no arbitrary values. `TestUnitThemeTokens` stays green. `text-ink` on pastels.
- Alpine only, with no vanilla JS. Every `x-show` gets `x-cloak`.
- Keep these e2e selectors: `#day-editor`, `#day-editor button:has-text('Clear')`, `aria-label="Edit <Monday 2 January>"` and `#day-<date>`.
- Table-driven tests, `t.Context()`, mockery `EXPECT()`, helpers at the bottom of the file, minimal comments.
- `task generate` leaves no diff. Rebuild and commit `static/css/output.css`.
- All files are under `internal/transport/http/views/pages/calendar.templ` (abbreviated `calendar.templ`) and `internal/transport/http/handlers/calendar.go` unless stated.

## Review Focus

- **Drawer close paths.** Escape, a backdrop tap, Cancel, and a successful Save, Clear or Wore it all close the drawer. Opening another day while it's open swaps the content and keeps it open. Asserted in Task 1's view test (attributes) and checked manually.
- **The drawer above the mobile bottom nav.** The nav is `z-40`, so the sheet must be `z-50` and its Save button must not sit under the nav at 390×844. Manual check in Task 5.
- **A day whose outfit has no item images.** The mobile month cover falls back to the first item's category emoji, not an empty box. Test case in Task 3.
- **Recent chips when `ListRange` fails.** The editor still renders, with no chips and no 500. Test case in Task 2.
- **Duplicate IDs.** Responsive markup renders `forecast-<date>` and `peek-forecast-<date>` exactly once per cell, or the OOB forecast swap breaks. Asserted in Tasks 3 and 4.

---

### Task 1: The day editor drawer

**Files:**
- Modify: `calendar.templ`:
  - `Calendar`: replace `<div id="day-editor" class="mt-6"></div>` with the drawer shell.
  - `DayCell`: change `hx-swap` to `innerHTML`, removing `show:#day-editor:top`.
  - `DayEditor`: drop its root `x-data="{ open: true }" x-show="open" x-cloak`.
  - `DayPhoto`: the upload form auto-submits.
- Modify: `tests/e2e/calendar_test.go`, `tests/e2e/calendar_forecast_test.go`: replace `editor.Locator("button[type='submit']")` with `editor.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Save", Exact: playwright.Bool(true)})`.
- Test: `internal/transport/http/views/pages/calendar_test.go`

**Interfaces:**
- Produces: the Alpine scope var `open` (bool) on the shell. `DayEditor` and anything inside `#day-editor` close the drawer with `open = false`.

- [ ] **Step 1: Reproduce the e2e failure on `main`.** Stop the dev server and run `task e2e -- -run TestE2ECalendar_PlanFutureDay`. Note which two elements match the strict-mode `button[type='submit']` locator. If the cause isn't the `DayPhoto` Upload button, record it in the commit body and make sure this task removes it.
- [ ] **Step 2: Write the failing tests.**
  - `TestUnitCalendarDrawer` renders `pages.Calendar(view)` for a December 2026 month view. Assert that it contains:
    - `id="day-editor"`
    - `role="dialog"`
    - `aria-modal="true"`
    - `aria-labelledby="day-editor-title"`
    - `x-show="open"`
    - `@keydown.escape.window="open = false"`
    - `md:right-0`
    - `rounded-t-card`

    Also assert that it does not contain `show:#day-editor:top`.
  - `TestUnitDayEditor` is table-driven over `pages.DayEditor(in)`:
    - "planned past day" (current planned, `WornCutoff` after the day) contains `id="day-editor-title"` and `if ($event.detail.successful) open = false`. It does not contain `x-data="{ open: true }"`.
    - "day with outfit and no photo" has `strings.Count(html, `type="submit"`) == 1`, contains `hx-trigger="change"` on the photo form and does not contain `>Upload</button>`.
    - "no outfits" contains `/outfits/new`.
- [ ] **Step 3:** Run `CGO_ENABLED=0 go test ./internal/transport/http/views/pages -run 'CalendarDrawer|DayEditor'`. The tests fail.
- [ ] **Step 4: Build the drawer shell in `Calendar`, right after the forecast `<div hx-get>`.**
  - The outer `div` has:
    - `x-data="{ open: false }"`
    - `@keydown.escape.window="open = false"`
    - `@htmx:after-swap="if ($event.detail.target.id === 'day-editor') open = true"`
  - Backdrop: a `div` with `x-show="open" x-cloak x-transition.opacity @click="open = false"` and classes `bg-ink/50 fixed inset-0 z-50`.
  - Panel: a `div` with `x-show="open" x-cloak x-transition`, `role="dialog" aria-modal="true" aria-labelledby="day-editor-title"`.
    - Mobile classes: `fixed inset-x-0 bottom-0 z-50 max-h-11/12 overflow-y-auto rounded-t-card border-3 border-border bg-card shadow-raised p-5`.
    - Desktop classes: `md:inset-y-0 md:right-0 md:left-auto md:max-h-none md:w-full md:max-w-md md:rounded-none`.
    - Contents: a close button (`aria-label="Close"`, `@click="open = false"`, `✕`), then `<div id="day-editor"></div>`.
- [ ] **Step 5: Change `DayEditor`.**
  - The root becomes a plain `<div>`, with no card chrome because the panel provides it.
  - `<h3>` gets `id="day-editor-title"`.
  - The existing `open = false` handlers stay and now close the shell.
  - In `DayPhoto`, the upload form gets `hx-trigger="change"`, the Upload button is removed and the file input keeps `required`.
- [ ] **Step 6: Update the e2e Save locators** in all three calendar tests and the forecast test.
- [ ] **Step 7:** Run `templ generate`, the unit tests and `TestUnitThemeTokens`. All pass.
- [ ] **Step 8:** Commit `feat(calendar): open the day editor in a drawer`.

### Task 2: Recent outfit chips

**Files:**
- Modify: `calendar.go`: `EditDay`, plus a new `recentOutfits`.
- Modify: `calendar.templ`: `DayEditorInput` and `DayEditor`.
- Test: `internal/transport/http/handlers/calendar_test.go`. Update every test that calls `EditDay` (`EditDay`, `EditDayForecast`, `WeekView`/`edit`) with `cal.EXPECT().ListRange(mock.Anything, mock.Anything, mock.Anything).Return(...)`.
- Test: `internal/transport/http/views/pages/calendar_test.go` (`TestUnitDayEditor`)

**Interfaces:**
- Produces:
  - `DayEditorInput.Recent []service.Outfit`. Only `ID` and `Name` are set.
  - `const recentOutfitDays = 30` and `const recentOutfitLimit = 5` in `calendar.go`.
  - `func recentOutfits(days []service.OutfitDay, limit int) []service.Outfit` returns the newest day first, distinct by `OutfitID`, at most `limit` outfits.

- [ ] **Step 1: Write the failing tests.**
  - `TestUnitCalendarHandler_EditDayRecent` is table-driven:
    - "newest first and distinct": `ListRange` returns days 1, 2, 3 and 4 Dec with outfits A, B, A and C. The body has the chips in the order C, A, B, and A appears once. Assert the order via `strings.Index` on `>C</button>` and the other names.
    - "capped at five": 7 distinct outfits give 5 chips.
    - "list error still renders": `ListRange` returns `assert.AnError`. The status is 200, the body contains `Save` and it does not contain `aria-label="Recent outfits"`.
    - "range is the last 30 days": the expectation is `ListRange(mock.Anything, today.AddDate(0, 0, -30), today)`, where `today` is computed as in the handler.
  - In `TestUnitDayEditor`, add "chips put the outfit in one tap". With `Recent: []service.Outfit{{ID: id, Name: "Work"}}`, the HTML contains:
    - `aria-label="Recent outfits"`
    - `hx-put="/calendar/days/2026-12-01"`
    - `hx-vals='{"outfit_id":"<id>"}'`
    - `type="button"`

    When `Current.OutfitID == id`, it also contains `aria-pressed="true"`.
- [ ] **Step 2:** Run the tests. They fail.
- [ ] **Step 3: Implement.**
  - In `EditDay`, call `h.calendar.ListRange(ctx, today.AddDate(0, 0, -recentOutfitDays), today)`. On error, log `failed to list recent outfit days` at error level and leave `Recent` nil.
  - In `DayEditor`, render the chips above the `<form>`, only when `len(in.Recent) > 0 && len(outfits) > 0`:
    - The container is `<div role="group" aria-label="Recent outfits" class="mb-3 flex flex-wrap gap-2">`.
    - Each chip is a `<button type="button">` with `hx-put={ dayURL(day, "", in.Week) }`, `hx-vals` built with `fmt.Sprintf` and `hx-swap="none"`. It also gets `@htmx:after-request="if ($event.detail.successful) open = false"` and `aria-pressed`.
    - Chip styles: `border-border bg-card text-text rounded-full border-2 px-3 py-1.5 text-sm font-semibold shadow-sm`. The pressed chip uses `bg-secondary text-ink`.
- [ ] **Step 4:** Run the tests. They pass.
- [ ] **Step 5:** Commit `feat(calendar): one-tap recent outfits in the day editor`.

### Task 3: Mobile month cells, and the popover on desktop only

**Files:**
- Modify: `calendar.templ`: `DayCell` (month branch), a new `templ dayCover(od *service.OutfitDay)`, `dayPreview` and `dayPeek`.
- Test: `calendar_test.go` (`TestUnitDayCell`)

**Interfaces:**
- Produces: `func coverImage(od *service.OutfitDay) (src string, fallback service.Item)` returns `od.Cover` if set, else the first item with an `ImageURL`. If there's no image at all, `src` is `""` and `fallback` is the first item, used for its category emoji.

- [ ] **Step 1: Write the failing tests.** Add cases to `TestUnitDayCell`:
  - "mobile month uses the day photo as cover": `photo` contains `src="/images/day.png"` inside an element with `md:hidden`.
  - "mobile month falls back to the first item image": `worn` has a `md:hidden` cover with `src="/images/knit.png"`.
  - "mobile month without images shows the category emoji": the items have no `ImageURL`, and the output contains the `md:hidden` cover with `components.CategoryEmoji("Tops")`.
  - "desktop preview hides on mobile": `worn` wraps the name and 2×2 grid in `hidden md:block`.
  - "planned forecast renders once": `strings.Count(html, `id="forecast-2026-12-01"`) == 1` and `strings.Count(html, `id="peek-forecast-2026-12-01"`) == 1`.
  - "popover is desktop only": the `role="tooltip"` element's class contains `hidden md:block`.
  - Keep the existing cases. Update the "month shows readable name…" substrings only if class order changes.
- [ ] **Step 2:** Run the tests. They fail.
- [ ] **Step 3: Implement.**
  - In the month branch of `DayCell` (`!in.Week && od != nil`), render `@dayCover(od)` with classes `md:hidden mt-1 aspect-square w-full rounded-lg border-2 border-border object-cover`, then wrap the existing `dayPreview` in `<span class="hidden w-full md:block">`.
  - Planned days keep `border-dashed`, which is the dashed ring.
  - The `Planned` label and `ForecastBadge` row stays single, with `hidden md:flex` on its wrapper.
  - The week branch is unchanged here.
  - In `dayPeek`, add `hidden md:block` to the root classes.
- [ ] **Step 4:** Run the tests and `TestUnitThemeTokens`. All pass.
- [ ] **Step 5:** Commit `feat(calendar): cover thumbnails for month days on mobile`.

### Task 4: Week view as a mobile agenda

**Files:**
- Modify: `calendar.templ`:
  - In `Calendar`, the grid div gets `id="calendar-grid"`. In week view its classes become `grid grid-cols-1 gap-2 md:grid-cols-7 md:gap-2`, and the weekday header cells get `hidden md:block`.
  - `DayCell`: the week branch.
- Modify: `tests/e2e/calendar_test.go` (`TestE2ECalendar_WeekView`):
  - The cell locator becomes `#calendar-grid > div[id^='day-']`.
  - The class assertion becomes `md:min-h-40`.
- Modify: `internal/transport/http/handlers/calendar_test.go` (`TestUnitCalendarHandler_WeekView`): want `md:min-h-40` for week, and keep `min-h-16` for month.
- Test: `calendar_test.go` (`TestUnitDayCell`, `TestUnitCalendarDrawer`)

**Interfaces:**
- Consumes: `monthTiles`, `dayTile` (existing).

- [ ] **Step 1: Write the failing tests.**
  - `TestUnitDayCell`, "week row on mobile": `Week: true` with `worn` contains:
    - `flex-row`
    - `md:flex-col`
    - the short weekday `Tue` inside an `md:hidden` element
    - the outfit name
    - a `grid grid-cols-2` 2×2 preview inside `md:hidden`
    - the existing flat lay (`h-16 w-16`) inside `hidden md:block`

    The forecast `id` count is 1 for a planned week day.
  - Update the existing "week shows a centred flat lay…" case so it no longer lists `grid w-full grid-cols-2` under `missing`.
  - `TestUnitCalendarDrawer`, add a week view case: contains `id="calendar-grid"` and `md:grid-cols-7`, and the weekday header contains `hidden md:block`.
- [ ] **Step 2:** Run the tests. They fail.
- [ ] **Step 3: Implement the week branch.**
  - The cell wrapper is `md:min-h-40`, with no mobile min height.
  - The button is `flex-row items-center gap-3 md:flex-col md:items-start`.
  - Children, in order:
    - A date block: `Mon` short weekday (`md:hidden`) plus the day number.
    - A `min-w-0 flex-1` column with the name and the mobile 2×2 grid (`md:hidden`, using `monthTiles`/`dayTile`, at most 4 tiles at `h-10 w-10`).
    - The desktop flat lay and item list (`hidden md:block`).
    - The single forecast badge.
  - An empty week day on mobile shows the date block and `Nothing planned` in `text-muted`.
- [ ] **Step 4:** Run the unit tests. They pass.
- [ ] **Step 5:** Commit `feat(calendar): week view becomes an agenda on mobile`.

### Task 5: Verify, PR, screenshots

- [ ] Run `nix develop -c task generate`. Rebuild CSS. `git status` shows only the intended files.
- [ ] Run `task lint`, `task unit:tests` and `task integration:tests`. All green.
- [ ] Stop the dev server. Run `task e2e` for `TestE2ECalendar` (all of `calendar_test.go` and `calendar_forecast_test.go`). It passes, including the strict-mode case that failed on `main`.
- [ ] Rebuild `./tmp/main`, restart it and run `/tmp/gt-login.sh`. Dismiss the upload dock.
- [ ] Manual check at 390×844 on `/calendar?month=2026-12` and `/calendar?view=week&date=2026-12-07`:
  - `document.documentElement.scrollWidth === 390`.
  - Cells show covers, and 9 Dec shows its photo.
  - Tapping a day opens the bottom sheet above the nav, and its Save button is visible.
  - Tapping a recent chip saves and closes.
  - Escape and a backdrop tap close the sheet.
  - The week is a vertical list.
- [ ] Repeat at 1440×900: the right-hand drawer, the popover on hover and the month grid are unchanged apart from the drawer.
- [ ] Take screenshots: light 1440 (month, week, drawer open) and light 390 (month, week, sheet open). Save them under `tmp/review/pr2-*`, look at each one and fix anything broken.
- [ ] Self-review the branch diff against this plan (subagents return 402). Then push, run `fj pr create --base main --head feat/calendar-mobile`, and upload the screenshots to a PR comment (AGENTS PR-4). Say in the body that the review was a self-review.
