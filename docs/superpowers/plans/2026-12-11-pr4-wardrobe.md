# PR 4: Wardrobe, implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The wardrobe on a phone opens on search and items instead of a wall of stats. Facet filters live in a sheet, active filters are removable chips, and the stats rows and quick-wear button are easier to use.

**Architecture:**
- All changes are in views (`wardrobe.templ`, `wardrobe_stats.templ`, `item_thumb.templ`). No service, store or handler logic changes.
- The handler test only gains assertions.
- Alpine owns three pieces of client state:
  - the Insights open/closed state, persisted in `localStorage`
  - the mobile filter sheet's open state
  - a `desktop` media-query flag

**Tech Stack:** Go 1.24, templ, HTMX 2, Alpine 3, Tailwind v4.

**Spec:** `docs/superpowers/specs/2026-12-11-ui-ux-round-design.md`, section "PR 4".

**Decisions the user made on 2026-12-11:**
- Insights stays where the stats are now, above search and filters.
- Desktop keeps the inline facet selects. The sheet is mobile only, and the selects are rendered once.
- Removable chips cover brand, colour, size, material and Due, on all breakpoints. Search and category show their own state.
- The quick-wear label becomes `Wear <name> today` everywhere (wardrobe and Home), and the selectors are updated.

**Branch:** `feat/wardrobe` off `main` (`bbbbf4e`, #92 merged).

## Global Constraints

- Tailwind tokens only, `text-ink` on pastels, Alpine only, and `x-cloak` on every `x-show`. `TestUnitThemeTokens` stays green.
- Don't put a pastel `bg-*` and `text-text` in the same class attribute, even across `templ.KV` branches.
- Table-driven tests, `t.Context()`, helpers at the bottom of the file, minimal comments.
- `task generate` leaves no diff. Commit `output.css`.
- Keep the e2e selectors `#wardrobe-filters`, `#wardrobe-results`, `#wardrobe-grid`, `#wardrobe-count`, `#wardrobe-stats`, the `Search wardrobe` searchbox and the category `label`s.
- The md breakpoint is `48rem`. Alpine media queries use `matchMedia('(min-width: 48rem)')`, so they match Tailwind's `md:`.

## Review Focus

- **Facet values with URL-special characters,** such as the brand `H&M` or the colour `Off white`. The chip's remove link must keep the other filters and escape them properly (`url.Values.Encode`). Covered in Task 2's table.
- **Removing one chip keeps the rest.** That includes `q`, `category`, `archived=1` and `due=1`. The existing Due chip currently links to bare `/wardrobe` and drops everything. Covered in Task 2.
- **Chips and the count after an HTMX filter change.** The form swaps only `#wardrobe-results`, so the chips row and the `Filters (n)` badge must be OOB-selected. If they aren't, they go stale. This is a bug today: "Clear filters" doesn't appear after an HTMX change. Covered in Task 2 (`hx-select-oob` assertion) and the Task 4 e2e.
- **A `localStorage` value that is missing or invalid** falls back to the breakpoint default, open at md and up and closed below. Only an explicit toggle writes to storage. Covered in Task 1 (the exact Alpine expression is asserted) and the manual check.
- **A wardrobe with no facet values** (all `FilterValues` empty and no active facet) has no `Filters` button and no empty sheet. Covered in Task 2.

---

### Task 1: Collapsible Insights and stats-row thumbnails

**Files:**
- Modify: `internal/transport/http/views/pages/wardrobe_stats.templ`:
  - `WardrobeStats` is wrapped in the Insights disclosure.
  - `rankedItems` gets thumbnails.
- Create: `internal/transport/http/views/pages/wardrobe_test.go`

**Interfaces:**
- Produces:
  - `templ WardrobeStats(stats service.WardrobeStats)`, with the same signature. It keeps `id="wardrobe-stats"` on the outer `<section>`.
  - `templ rankedItem(item service.Item)`, used by `rankedItems`.

- [ ] **Step 1: Write the failing test.** `TestUnitWardrobeInsights` is table-driven over `pages.WardrobeStats(stats)` and asserts these substrings:
  - The toggle is `<button type="button"` with `aria-controls="wardrobe-insights"`, `:aria-expanded="open"` and the text `Insights`.
  - The state expression is `x-data="{ open: localStorage.getItem('wardrobeInsightsOpen') === null ? matchMedia('(min-width: 48rem)').matches : localStorage.getItem('wardrobeInsightsOpen') === '1' }"`.
  - The toggle writes `@click="open = !open; localStorage.setItem('wardrobeInsightsOpen', open ? '1' : '0')"`.
  - The body has `id="wardrobe-insights"`, `x-show="open"` and `x-cloak`. It still contains `id="wardrobe-analysis"` and `Most worn`.
  - "Most worn with an image": the row contains `href="/items/<id>"`, `<img src="/images/tee.png"`, `h-6 w-6` and `alt=""`, since the name is already the link text.
  - "Least worn without an image": the row contains `h-6 w-6` and the category emoji `👖`.
- [ ] **Step 2:** Run `CGO_ENABLED=0 go test ./internal/transport/http/views/pages/ -run WardrobeInsights`. It fails.
- [ ] **Step 3: Implement.**
  - The `<section id="wardrobe-stats">` holds a heading row: the toggle button, labelled `Insights` with a chevron that rotates via `:class="open && 'rotate-180'"`.
  - Below it is `<div id="wardrobe-insights" x-show="open" x-cloak>`, which contains the existing tiles, the lists and the analysis loader.
  - Each `rankedItem` is a single `<a>` covering the thumbnail and the name, with `flex min-w-0 items-center gap-2`. The thumbnail is a 24px `rounded-md border-2 border-border bg-surface` box holding an `object-cover` image or `components.CategoryEmoji` at `text-xs`. The name has `truncate`.
  - The analysis loader keeps `hx-trigger="load"`.
- [ ] **Step 4:** Run the pages tests and `TestUnitThemeTokens`. Both pass. Update `wardrobe_test.go` in handlers if it asserted on the old markup. It only checks `id="wardrobe-stats"`, which stays.
- [ ] **Step 5:** Commit `feat(wardrobe): collapsible insights with item thumbnails`.

### Task 2: Active-filter chips and the mobile Filters sheet

**Files:**
- Modify: `internal/transport/http/views/pages/wardrobe.templ`:
  - `wardrobeFilters` gets the sheet wrapper, the `Filters (n)` button and `#active-filters`.
  - The Due chip moves into `#active-filters`.
  - `hx-select-oob` is extended.
- Test: `internal/transport/http/views/pages/wardrobe_test.go`, `internal/transport/http/handlers/wardrobe_test.go` (`TestUnitShowWardrobe_FilterForm`: add the OOB assertion)

**Interfaces:**
- Produces, in package `pages`:
  ```go
  type activeFilter struct {
      Label     string // "Brand: H&M", "Colour: Off white", "Size: M", "Material: Wool", "Due for a wash"
      RemoveURL string // /wardrobe?<all current params except this one>
  }
  func (v WardrobeView) activeFilters() []activeFilter // order: Due, Brand, Colour, Size, Material
  func (v WardrobeView) facetCount() int               // non-empty Brand/Color/Size/Material
  func (v WardrobeView) hasFacets() bool               // any FilterValues slice non-empty, or facetCount() > 0
  ```
  `RemoveURL` is built from `url.Values` with keys `q, category, brand, color, size, material, archived=1, due=1`, skipping empty values and the removed key. It's `fmt.Sprintf("/wardrobe?%s", vals.Encode())`, or `/wardrobe` when nothing is left.

- [ ] **Step 1: Write the failing tests.**
  - `TestUnitWardrobeActiveFilters` is table-driven over `pages.Wardrobe(view)`:
    - **"brand with ampersand keeps others":** with `Filter{Query: "tee", Category: "Tops", Brand: "H&M", Color: "Off white"}`, the output contains `aria-label="Remove filter: Brand: H&amp;M"` and an href with `/wardrobe?category=Tops&amp;color=Off+white&amp;q=tee`. That's templ-escaped, with keys in sorted `Encode` order.
    - **"due chip keeps archived and query":** with `Filter{Due: true, Query: "x"}` and `ShowArchived: true`, the output contains the label `Due for a wash` and a remove href `/wardrobe?archived=1&amp;q=x`.
    - **"no active facets":** the output doesn't contain `Remove filter:`.
    - **"count badge":** with Brand and Size set, the output contains `Filters (2)`. With none set, it contains `>Filters<` and no `(0)`.
    - **"no facet values":** with an empty `FilterValues` and no facet set, the output doesn't contain `aria-label="Open filters"`.
    - Every case contains `id="active-filters"` (empty when there are no chips) and `id="filters-count"` when the button renders.
  - `TestUnitWardrobeFilterSheet` with `FilterValues.Brands: {"Uniqlo"}` asserts these substrings:
    - `aria-label="Open filters"`, the button has `md:hidden` and `@click="sheetOpen = true"`.
    - `x-data="{ sheetOpen: false, desktop: matchMedia('(min-width: 48rem)').matches }"`.
    - The sheet panel has `x-show="sheetOpen || desktop"`, `x-cloak`, `role="dialog"` and `aria-label="Filters"`.
    - A `Done` button with `@click="sheetOpen = false"`, plus `@keydown.escape.window="sheetOpen = false"`.
    - The backdrop has `x-show="sheetOpen"` and `md:hidden`.
    - `name="brand"` appears exactly once (`strings.Count == 1`).
  - In `TestUnitShowWardrobe_FilterForm` (handlers), add to `want`: `hx-select-oob="#wardrobe-count, #active-filters, #filters-count"`.
- [ ] **Step 2:** Run the tests. They fail.
- [ ] **Step 3: Implement.**
  - The form's root gets the `x-data` above, plus `x-init="matchMedia('(min-width: 48rem)').addEventListener('change', e => desktop = e.matches)"`.
  - Row 1 is the search box (unchanged) and the `Filters` button (`md:hidden`), which has a `<span id="filters-count">` holding `Filters` or `Filters (n)`.
  - The facet selects and the desktop "Clear filters" link move into a `<div x-show="sheetOpen || desktop" x-cloak role="dialog" aria-label="Filters">` wrapper:
    - Below md, it's a fixed bottom sheet: `fixed inset-x-0 bottom-0 z-50 rounded-t-card border-t-3 border-border bg-card p-5 shadow-raised flex flex-col gap-3`. The selects are full width, and there's a `Done` button that uses the primary button classes.
    - At md and up, it's the inline row: `md:static md:z-auto md:flex-row md:flex-wrap md:border-0 md:bg-transparent md:p-0 md:shadow-none md:rounded-none`. `Done` gets `md:hidden`.
  - The backdrop is `fixed inset-0 z-40 bg-black/50 md:hidden`, with `x-show="sheetOpen"`, `x-cloak` and `@click="sheetOpen = false"`.
  - Above the category row, add `<div id="active-filters" class="flex flex-wrap gap-2">` with one `<a>` per `activeFilters()`:
    - Classes: `border-border bg-accent text-ink rounded-full border-2 px-3 py-1 text-sm font-semibold shadow-sm`.
    - Text `<Label> ✕`, with `aria-label="Remove filter: <Label>"`.
    - "Clear filters" goes here as the last chip-row link when `Filter.Active()`. Remove it from the facet row.
  - Delete the old Due chip from the category row.
  - Set `hx-select-oob="#wardrobe-count, #active-filters, #filters-count"`.
- [ ] **Step 4:** Run the pages and handlers tests and `TestUnitThemeTokens`. All pass.
- [ ] **Step 5:** Commit `feat(wardrobe): filters sheet on mobile and removable filter chips`.

### Task 3: Quick-wear label and touch target

**Files:**
- Modify: `internal/transport/http/views/components/item_thumb.templ:76-89`
- Test: `internal/transport/http/views/components/item_thumb_test.go:134`, `internal/transport/http/handlers/wardrobe_test.go:109-110,313`, `tests/e2e/wear_test.go:52`

- [ ] **Step 1: Write the failing test.**
  - In `TestUnitItemThumb`, the quick-wear case asserts `aria-label="Wear Blue Tee today"`, `title="Wear it today"`, `h-11 w-11` and `md:h-9 md:w-9`, and that it doesn't contain `Wore Blue Tee`.
  - Update the handler tests to `Wear Item 2 today` and so on, and line 313's missing string to `Wear it today`.
- [ ] **Step 2:** Run the tests. They fail.
- [ ] **Step 3: Implement.**
  - Set `aria-label={ fmt.Sprintf("Wear %s today", item.Name) }` and `title="Wear it today"`.
  - Change the button's size to `h-11 w-11 md:h-9 md:w-9`, and the emoji to `text-base md:text-sm`.
  - Update the e2e selector in `wear_test.go` to `Wear %s today`.
- [ ] **Step 4:** Run `task unit:tests` and `TestUnitThemeTokens`. Both pass.
- [ ] **Step 5:** Commit `fix(wardrobe): clearer quick-wear label and larger touch target`.

### Task 4: e2e at 390px, verify, PR, screenshots

**Files:**
- Modify: `tests/e2e/wardrobe_search_test.go`: add `TestE2EWardrobe_MobileFilterSheet`.

- [ ] **Step 1: Write the e2e test.** `TestE2EWardrobe_MobileFilterSheet` runs at a 390×844 viewport (`page.SetViewportSize(390, 844)`) and uses two items with brands `Uniqlo` and `H&M`:
  - `#wardrobe-insights` is hidden on first load.
  - The `Brand` select is hidden until **Open filters** is clicked.
  - Select `H&M`, then click Done. The URL contains `brand=H%26M`, there's 1 card, the chip `Remove filter: Brand: H&M` is visible and `#filters-count` has the text `Filters (1)`.
  - Click the chip. There are 2 cards, and no `Remove filter:` remains.
  - `document.documentElement.scrollWidth <= innerWidth`.
- [ ] **Step 2:** Run `task e2e:test -- -run 'TestE2EWardrobe|TestE2EWear'`. Everything passes, including the existing search and filter tests on desktop.
- [ ] **Step 3: Verify.** Run `nix develop -c task generate`, which leaves a clean diff. Then run `task lint`, `task unit:tests` and `task integration:tests`, which should all be green, then the full `task e2e:test`. The two known `main` failures (`TestE2EBuilderWeather` and `TestE2EItem_EditPage/DeleteItemFromDetailPage`) are noted, not fixed.
- [ ] **Step 4: Manual check at 390px and 1440px on the dev server:**
  - Toggle Insights, reload, and check the state is remembered.
  - Check that the chips update after a desktop select change without a reload.
  - Check that the `?due=1` chip shows next to the facet chips.
  - Check that the analysis loads when Insights is opened.
- [ ] **Step 5: Screenshots** in light mode using seeded data:
  - 1440: `/wardrobe` with Insights open, and `/wardrobe?brand=…&due=1` showing the chips.
  - 390: `/wardrobe` with Insights collapsed, the filter sheet open, and the chips after filtering.

  Review each one.
- [ ] **Step 6: Open the PR.** Push `feat/wardrobe`, then run `fj pr create --base main --head feat/wardrobe "feat(wardrobe): insights, filter sheet and chips"`. The body:
  - says it's a self-review, because subagents return 402
  - lists the known e2e failures
  - attaches the screenshots to a PR comment
