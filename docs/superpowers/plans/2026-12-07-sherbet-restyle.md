# Sherbet Restyle Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Restyle every page to the Sherbet (light) / Sherbet dark look, fix undefined colour classes, and remove UI that pretends to work.

**Architecture:** Token values change in `static/css/input.css` (names kept), shared templ components carry the outline + hard-shadow look, pages inherit. A Go test guards that every colour class used in templates exists in `@theme` and no arbitrary values remain.

**Tech Stack:** Go 1.24, templ, Tailwind CSS v4 (`tailwindcss_4` from flake), HTMX 2, Alpine 3, playwright-go e2e.

**Spec:** `docs/superpowers/specs/2026-12-07-sherbet-restyle-design.md` — token tables, component and page changes live there; this plan does not repeat them.

## Global Constraints

- Branch: `feat/sherbet-restyle`. Run inside `nix develop` (provides `tailwindcss`, `templ`, `rustywind`, `gotestsum`).
- After any `.templ` edit: `templ generate`. After any `input.css` or class change: `tailwindcss -i ./static/css/input.css -o ./static/css/output.css --minify`. Both outputs are committed.
- Every task ends with: `task format && task lint && CGO_ENABLED=0 task unit:tests && task integration:tests` green; tasks touching pages also `task e2e:test`.
- TW-2: no `-[…]` arbitrary values, no `style="…"` for colour/shadow. Register anything new in `@theme`.
- Text on any pastel (`primary`, `accent`, `secondary`, `info`, `highlight`, `cat-*`) uses `text-ink`. Never `text-white` on orange.
- Tilt only via the `.card-tilt` grid class; never on forms, modals, item detail.
- ALP-1: Alpine only, no hand-written JS.
- E2E contract strings from the spec ("E2E contract" section) must keep matching.
- Test naming: `TestUnit*`. Tests use table-driven style and `t.Context()` where a context is needed.
- Commit style: Conventional Commits (`feat(ui): …`, `fix(ui): …`, `docs: …`).

## Review Focus

1. **Dark mode text on pastels** — a chip/button/sticker using `text-text` instead of `text-ink` turns cream-on-pastel in dark mode (unreadable). Task 2 adds a guard-test row: templates must not combine `bg-(primary|accent|secondary|info|highlight|cat-*)` with `text-text`/`text-white` on one element.
2. **HTMX-swapped content** — upload results add an `ItemThumb` into `#wardrobe-grid` via `hx-swap-oob="afterbegin:#wardrobe-grid"`; the new card must carry `data-category` and respect the active filter. Task 4's e2e covers filter on page load; Task 4 Step 5 asserts `ItemThumb` output contains `data-category`.
3. **Reduced motion** — tilt and hover lifts must stop under `prefers-reduced-motion: reduce` (Task 1 CSS, checked by hand in Task 4's browser pass).
4. **Item without photo / without brand** — placeholder emoji path and empty brand must still render a tidy card (Task 2 unit test renders `ItemThumb` with empty `ImageURL` and `Brand`).
5. **Theme toggle before Alpine loads** — the inline script in `base.templ` sets `data-theme` early; the restyle must not move/remove it, or dark users get a light flash. Checked in Task 3 browser pass.

---

### Task 1: Theme guard test, Sherbet tokens, Fredoka

**Files:**
- Create: `internal/transport/http/views/theme_test.go` (package `views_test`)
- Modify: `static/css/input.css` (whole file), `internal/transport/http/views/layouts/base.templ` (head only)
- Modify (class fixes only, to satisfy the guard): `components/card.templ`, `components/chip.templ`, `components/empty_state.templ`, `components/item_uploads.templ`, `components/toast.templ`, `components/input.templ`, `components/item_thumb.templ`, `pages/new_item.templ`, `pages/edit_item.templ`, `pages/item_detail.templ`, `pages/outfit_detail.templ`, `pages/outfit_builder.templ`, `pages/outfit_rating.templ`, `pages/outfit_ai_events.templ`, `pages/login.templ`, `pages/wardrobe.templ`, `layouts/base.templ`

**Interfaces:**
- Produces: tokens from the spec §1 (light + dark), plus new utilities `text-ink`, `bg-highlight`, `bg-secondary`, `border-border-soft`, `shadow-sm` (hard), `shadow-inset`, `rounded-card`, `rounded-btn`, `rounded-bl-card-tail`, `text-2xs` (`0.65rem`), `text-3xs` (`0.6rem`); CSS class `.card-tilt`. Later tasks use these names verbatim.
- Produces: `TestUnitThemeTokens` guard, extended in Task 2.

- [ ] **Step 1: Write the failing guard test** `TestUnitThemeTokens` in `theme_test.go`. It reads `static/css/input.css` (path via `runtime.Caller` → repo root) and walks `internal/transport/http/views/**/*.templ`. Table of sub-tests:
  - `"no undefined colour tokens"`: every match of `\b(bg|text|border|border-[trblxy]|ring|outline|from|via|to|fill|stroke|divide|placeholder|shadow)-([a-z][a-z0-9-]*)(/\d+)?` where the name isn't a Tailwind built-in (`white`, `black`, `transparent`, `current`, `inherit`, sizes `xs…9xl`, `2xs`, `3xs`, alignment `left|right|center|justify`, widths `0|2|3|4|8|t|b|l|r|x|y`, `dashed|dotted|solid|none`, `gradient-to-*`, `opacity-*`) must have `--color-<name>` (or `--shadow-<name>` for `shadow-`) in `input.css`. Failure lists `file:line class`.
  - `"no arbitrary values"`: no match of `-\[[^\]]+\]` in templates (`aspect-[3/4]` → use `aspect-3/4`; `ring-[3px]` → `ring-3`; `max-h-[90vh]` → `max-h-11/12`; `text-[0.65rem]` → `text-2xs`).
  - `"no inline style colours"`: no `style="` containing `shadow` or `color` in templates.
  - `"no raw palette colours"`: no `(red|green|blue|yellow)-\d{2,3}` in templates.

- [ ] **Step 2: Run it, expect FAIL**
  Run: `CGO_ENABLED=0 go test ./internal/transport/http/views/ -run TestUnitThemeTokens -v`
  Expected: FAIL listing `text-foreground`, `bg-secondary`, `text-primary-dark`, `border-l-green-500`, `bg-[var(--color-success)]`, `shadow-[inset…]`, `style="box-shadow…"` etc.

- [ ] **Step 3: Rewrite `static/css/input.css`** with the spec §1 tables: light `@theme` values, `[data-theme="dark"]` overrides, hard-offset shadows using `--color-shadow`, new tokens listed in Interfaces, delete the unused tokens the spec names, `--font-sans` Fredoka stack, header comment "Sherbet". Add below the htmx rules:
  - `.card-tilt > :nth-child(4n+1){rotate:-0.8deg}` / `(4n+3){rotate:0.8deg}`, `:hover{rotate:0deg}`, disabled under `@media (prefers-reduced-motion: reduce)` (also zero `transition` on `.card-tilt > *`).
  - `[data-theme="dark"] .card-tilt > :nth-child(3n+2){--color-shadow:var(--color-accent)}` and `(3n){--color-shadow:var(--color-info)}` (default dark shadow is primary).

- [ ] **Step 4: Fix every class the guard flags** using spec §2/§4 mappings (`text-foreground`→`text-text`; `text-primary-dark`→`text-ink`; `text-secondary` on text→`text-success`; `bg-secondary/20`→`bg-secondary`; toast `border-l-*-500`→`border-l-{success,error,warning,info}`; `hover:text-red-600 hover:bg-red-50 hover:border-red-200`→`hover:text-error hover:border-error`; `text-green-700 bg-green-100`→`text-ink bg-secondary`; `SuccessCard`→`border-3 border-border bg-secondary text-ink shadow-card`; inline `style` shadows→`shadow-*`; arbitrary values per Step 1). Only class strings change in this task.

- [ ] **Step 5: Fonts + theme colour in `base.templ` `<head>`**: `preconnect` to `fonts.googleapis.com` and `fonts.gstatic.com` (crossorigin), stylesheet `https://fonts.googleapis.com/css2?family=Fredoka:wght@400;500;600;700&display=swap`; `theme-color` → `#FF9A4D`. Keep the inline theme script exactly where it is.

- [ ] **Step 6: Generate, test, verify**
  Run: `templ generate && tailwindcss -i ./static/css/input.css -o ./static/css/output.css --minify && CGO_ENABLED=0 go test ./internal/transport/http/views/ -run TestUnitThemeTokens -v`
  Expected: PASS. Then the Global Constraints gate; `task e2e:test` green.

- [ ] **Step 7: Commit**
  `git add -A static/css internal/transport/http/views && git commit -m "feat(ui): add Sherbet theme tokens, Fredoka and token guard test"`

---

### Task 2: Restyle shared components

**Files:**
- Modify: `components/button.templ`, `card.templ`, `chip.templ`, `input.templ`, `empty_state.templ`, `toast.templ`, `item_thumb.templ`, `item_uploads.templ`
- Modify: `pages/item_detail.templ` (delete local `categoryEmoji`, call `components.CategoryEmoji`)
- Create: `internal/transport/http/views/components/item_thumb_test.go`
- Modify: `internal/transport/http/views/theme_test.go` (add row)

**Interfaces:**
- Consumes: Task 1 utilities.
- Produces: `func CategoryEmoji(category string) string` (exported, in `item_thumb.templ`); `ItemThumb(item ItemThumbData, index int)` signature unchanged, root `<a>` now carries `data-category={ item.Category }`.

- [ ] **Step 1: Write failing tests**
  - `TestUnitItemThumb` (table, renders via `ItemThumb(...).Render(t.Context(), &buf)`):
    - `"has data-category"`: Category `"Tops"` → output contains `data-category="Tops"`.
    - `"name inside link"`: output matches `<a [^>]*href="/items/<id>"[\s\S]*<Name>[\s\S]*</a>` (e2e contract).
    - `"no photo no brand"`: empty `ImageURL`/`Brand` → contains `CategoryEmoji("Shoes")` (`👟`), does not contain `<img`.
    - `"no overlay gradient"`: output does not contain `bg-gradient-to-t`.
    - `"wear sticker hidden without limit"`: `MaxWears: 0` → no `wash me`.
    - `"wash sticker when due"`: `WearCount: 3, MaxWears: 3` → contains `wash me!`.
  - `TestUnitCategoryEmoji`: table `Tops→👕, Bottoms→👖, Shoes→👟, Outerwear→🧥, Accessories→👜, Dresses→👗, ""→🧺`.
  - `TestUnitThemeTokens` new row `"ink text on pastels"`: no single `class="…"` attribute containing both a `bg-(primary|accent|secondary|info|highlight|cat-[a-z]+)\b` and `text-(text|white)\b`.

- [ ] **Step 2: Run, expect FAIL**
  Run: `CGO_ENABLED=0 go test ./internal/transport/http/views/... -run 'TestUnit(ItemThumb|CategoryEmoji|ThemeTokens)' -v`
  Expected: FAIL (`CategoryEmoji` undefined; no `data-category`; `text-white` on `bg-primary` in buttons).

- [ ] **Step 3: Restyle components** per spec §2 table. Buttons: `border-3 border-border rounded-btn text-ink`, `shadow-btn` → hover `-translate-x-0.5 -translate-y-0.5 shadow-btn-hover` → active `translate-x-0.5 translate-y-0.5 shadow-btn-active`; Accent = same on `bg-accent`; Ghost on `bg-card text-text`; Fab round, same shadow. Cards `border-3 border-border bg-card shadow-card` (`CardRaised` → `shadow-raised`). Chips `border-2 border-border`, category chips `bg-cat-* text-ink`. Inputs `border-2 border-border bg-card rounded-xl shadow-inset focus:ring-3 focus:ring-primary`; AI-filled tint `bg-accent-light`. Toast `border-3 shadow-card` with left swatch. EmptyState emoji in `bg-highlight border-3 rounded-full` circle. ItemThumb per spec (white card, photo `border-b-3`, caption row name + muted brand + `ChipCategory`, sticker top-right, `rounded-card rounded-bl-card-tail`, hover lift + `shadow-card-hover`). Update doc comments that mention plum/peach/honey/lettucego. Delete `categoryEmoji` from `item_thumb.templ` and `pages/item_detail.templ`; add exported `CategoryEmoji`.

- [ ] **Step 4: Generate + run tests, expect PASS**
  Run: `templ generate && CGO_ENABLED=0 go test ./internal/transport/http/views/... -v`
  Expected: PASS. Then Global gate + `task e2e:test`.

- [ ] **Step 5: Commit**
  `git commit -am "feat(ui): restyle shared components for Sherbet"` (include new test file with `git add`).

---

### Task 3: Layout, mobile tabs, remove dead UI

**Files:**
- Modify: `layouts/base.templ`, `pages/home.templ`, `pages/wardrobe.templ` (header/actions/stats only), `pages/outfits.templ` (header only)
- Modify: `internal/transport/http/handlers/wardrobe_test.go` (add assertions)

**Interfaces:**
- Consumes: Task 2 components (`ButtonPrimary`, `ButtonLink`, `Fab`).
- Produces: Wardrobe header contains a button with exact text `+ Add Item` (class includes `hidden md:inline-flex`); FAB has `md:hidden`. Desktop nav = Home, Wardrobe, Outfits; mobile tabs = Home, Wardrobe, Outfits.

- [ ] **Step 1: Write failing assertions** in `wardrobe_test.go`, table `TestUnitDeadUIRemoved` over handlers Home (`GET /`), Wardrobe (`GET /wardrobe`), Outfits (`GET /outfits`) using the existing test setup in that file. For each body:
  - `assert.NotContains` `href="/calendar"`, `href="/settings"`, `AI Suggest`, `Good morning`, `Cost / Wear`, `$/Wear`, `This Month`.
  - Wardrobe only: `assert.Equal(t, 1, strings.Count(body, "+ Add Item"))`.
  - Keep existing asserts (`Total Items`, `Outfits`, `Upload your first item`) — they must still pass.

- [ ] **Step 2: Run, expect FAIL**
  Run: `CGO_ENABLED=0 go test ./internal/transport/http/handlers/ -run TestUnitDeadUIRemoved -v`
  Expected: FAIL on `/calendar`, `AI Suggest`, `Good morning`.

- [ ] **Step 3: Implement** per spec §3 and the dead-UI rows of §4: nav bar (`bg-card border-b-3`, logo chip "go threads" `bg-primary text-ink border-3 shadow-sm`, active link `bg-secondary text-ink border-2 rounded-full`); remove Calendar + Settings links (keep theme toggle + Logout); mobile tabs text-only pills (active `bg-primary text-ink border-2 shadow-sm rounded-xl`), bar `border-t-3`, fixing the doubled label. Home: greeting `Hey there 👋`, `StatCard`s only Total Items + Outfits, quick action only Upload Item, recent grid gets `card-tilt`. Wardrobe: `h1` "My closet" + count sticker (`bg-accent text-ink border-3 shadow-sm -rotate-6`), delete `miniStat` row + template, header `+ Add Item` `hidden md:inline-flex`, FAB `md:hidden`, delete AI Suggest. Outfits: delete AI Suggest, inline button strings → `components.ButtonLink`.

- [ ] **Step 4: Run tests, expect PASS**; Global gate + `task e2e:test` (e2e clicks `+ Add Item` at desktop width — must still find it).

- [ ] **Step 5: Browser pass** (`task dev`): light + dark, desktop + 390px mobile, Home/Wardrobe/Outfits. Check no dark-mode flash on reload (Review Focus 5) and mobile tab labels appear once.

- [ ] **Step 6: Commit** `git commit -am "feat(ui): Sherbet layout and nav, remove unbuilt features from UI"`

---

### Task 4: Page sweep + working category filter

**Files:**
- Modify: `pages/wardrobe.templ` (chips, grid, modal), `pages/item_detail.templ`, `pages/edit_item.templ`, `pages/new_item.templ`, `pages/outfits.templ` (cards), `pages/outfit_detail.templ`, `pages/outfit_builder.templ`, `pages/outfit_rating.templ`, `pages/outfit_ai_events.templ`, `pages/login.templ`, `pages/style_matches.templ`
- Modify: `tests/e2e/wardrobe_test.go` (add sub-test)

**Interfaces:**
- Consumes: `ItemThumb` root `data-category` (Task 2), `.card-tilt` (Task 1).
- Produces: wardrobe wrapper `x-data` holds `filter: 'all'` alongside `showUpload`; each grid child has `x-show="filter === 'all' || filter === $el.dataset.category"` and `x-cloak`-safe default (visible).

- [ ] **Step 1: Write failing e2e** `t.Run("FilterChipsFilterGrid", …)` in `TestE2EWardrobe`: login as `wardrobe-filter-grid@example.com`; `createItemViaAPI` `"Filter Tee","Tops"` and `"Filter Jeans","Bottoms"`; goto `/wardrobe`; click `button:has-text('Tops')` → `expect` `a[href*='/items/']:has-text('Filter Jeans')` `ToBeHidden`, `…'Filter Tee'` `ToBeVisible`; click `button:has-text('All')` → Jeans `ToBeVisible`.

- [ ] **Step 2: Run, expect FAIL**
  Run: `task e2e:test -- -run 'TestE2EWardrobe/FilterChipsFilterGrid'`
  Expected: FAIL (Jeans still visible).

- [ ] **Step 3: Implement the filter** in `wardrobe.templ`: move `filter: 'all'` into the outer `x-data`, remove the chip row's own `x-data`, chips keep `@click` and active styling (`bg-text text-canvas` active, `bg-card border-2 border-border` inactive); put the `x-show` from Interfaces on `ItemThumb`'s root (Task 2 owns the file — add it there so OOB-inserted upload cards get it too). Grid gets `card-tilt`.

- [ ] **Step 4: Page restyle** per spec §4 rows: item detail (outlined photo card, 2×2 fact tiles — first `bg-secondary text-ink`, last `bg-highlight text-ink`; primary `Wear It Today`, ghost Edit/Delete with `hover:text-error hover:border-error`; keep `#wear-count` + `Wear It Today` exact); upload modal `border-3 shadow-raised max-h-11/12`; outfit cards = card treatment + `card-tilt` grid; login = `CardRaised`, logo chip, primary button; remaining pages only inherit — eyeball them.

- [ ] **Step 5: Run everything**: Global gate + `task e2e:test` (all green, including new sub-test and existing `FilterChipsRender`, `WearLogFromItemDetail`, edit tests).

- [ ] **Step 6: Browser pass**: every page, light + dark, desktop + 390px; upload one item via modal and confirm the new card appears with the filter set to its category and is hidden under another (Review Focus 2); toggle OS reduced motion and confirm no tilt (Review Focus 3).

- [ ] **Step 7: Commit** `git commit -am "feat(ui): Sherbet page sweep and working category filter"` (add e2e file).

---

### Task 5: Update AGENTS.md palette

**Files:**
- Modify: `AGENTS.md` §7 "Color Palette — "Sunday Laundry"" block

- [ ] **Step 1: Replace the section** with "Color Palette — "Sherbet"": roles from spec §1 (Primary sherbet orange `#FF9A4D`, Ink `#3A1F3D`, Canvas `#FFF4EC` / dark `#221726`, Accent bubblegum `#FFA3CF`, Secondary mint `#B4EBC4`, Info periwinkle `#A9C1FF`, Highlight butter `#FFE380`), rules: `text-ink` on pastels, no white on orange, hard offset shadows via `--color-shadow`, tilt only via `.card-tilt`, font Fredoka. Note current utility names (`bg-canvas`, `text-text`, `bg-card`) and that the semantic rename is a planned follow-up.
- [ ] **Step 2: Verify** `rg -n 'Sunday Laundry|Ocean Breeze' AGENTS.md static internal` → no output.
- [ ] **Step 3: Commit** `git commit -am "docs: document Sherbet palette in AGENTS.md"`
