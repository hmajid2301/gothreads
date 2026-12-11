# Outfit builder: flat-lay slots, implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The outfit builder is usable on desktop. Today the form is a 2:3 grid with a fixed 4-column wardrobe, and at 1024–1280px both columns get too narrow: tiles are about 40px and names truncate to "A…". The flat lay is also a tall photo stack that duplicates the numbered list.

The new layout (mockup D, chosen 2026-12-11):
- **Left column (22rem, sticky):** "Your outfit".
  - A flat lay arranged like a body: outerwear and tops, then bottoms, then shoes, with accessories in a column on the right.
  - Each empty category is a dashed slot. Clicking a slot filters the wardrobe to that category.
  - Wardrobe tiles can be dragged onto the lay.
  - A `Flat lay / Order` switch reveals the existing drag-to-reorder list.
  - Below the lay: a collapsible Details section, then Save.
- **Right column (fluid):** search, category tabs and an auto-fill wardrobe grid with tiles at least 9rem wide.
- **Header row:** title, Dress with AI, Rate, weather.

**Mockup:** `/tmp/gt-mockups/d-slots.html`. This is a throwaway reference; the real build is templ only.

**Architecture:**
- All changes are in views. No service, store or handler changes.
- `outfit_builder.templ` is restructured; `outfit_builder.go` gains `builderSlots`; `static/css/input.css` gains three layout tokens.
- `OutfitAISuggestAppliedEvent` / `setSelectedItems`, the `item_ids` form contract and every handler stay as they are.
- New Alpine state: `view` (`'lay'|'order'`) and `dragItem`. The existing `category` filter gets a `pick(c)` helper.

**Tech Stack:** Go 1.24, templ, HTMX 2, Alpine 3, Tailwind v4.

**Branch:** `feat/outfit-builder-slots` off `main` (`bbbbf4e`). Don't stack it on `feat/wardrobe`.

**Decisions the user made on 2026-12-11:**
- Mockup D, with A's `Flat lay / Order` switch.
- The flat lay replaces the stacked canvas and the duplicate list; the list survives only as the Order view.
- Details is collapsed when editing (the summary shows the saved name) and open for a new outfit, so the name field isn't missed.

## Global Constraints

- Tailwind tokens only, with no arbitrary values (`TestUnitThemeTokens`). New sizes go in `@theme`:
  - `--grid-template-columns-builder: 22rem minmax(0, 1fr);` gives `lg:grid-cols-builder`.
  - `--grid-template-columns-tiles: repeat(auto-fill, minmax(9rem, 1fr));` gives `grid-cols-tiles`.
  - `--spacing-tile-xl: 4.75rem; --spacing-tile-lg: 4rem; --spacing-tile-md: 3.25rem; --spacing-tile-sm: 2.75rem;` give `size-tile-*`.

  Checked: Tailwind 4.3 generates `lg:grid-cols-builder`, `grid-cols-tiles` and `size-tile-lg` from these keys.
- No inline `style=` for sizes or rotation. Per-category tile size is a class lookup (`tileClass(c)`); tilt uses `rotate-2` / `-rotate-2` with `motion-reduce:rotate-0`.
- Alpine only. No `document.querySelector`; scroll the wardrobe into view with `$refs.wardrobe`. `x-cloak` on every `x-show`.
- `text-ink` on pastel fills.
- Keep these e2e and unit selectors and contracts:
  - `#selected-items-list` with `input[name='item_ids']`. It must stay in the DOM in both views, so toggle it with `x-show`, never `x-if`.
  - `#outfit-name`, `#outfit-description`, `[name='occasion']`, `#rating-result`, `#ai-spinner`, `#rating-spinner`, `#weather-badge`.
  - The `group` named `Wardrobe items`, and wardrobe buttons with `aria-pressed` and `data-name`.
  - The buttons `Remove <name>`, `Create Outfit` / `Save Changes`, `Rate This Outfit` and `Dress with AI`.
- `Remove <name>` must resolve to exactly one *visible* button. The lay's remove button is always rendered (`opacity-0 group-hover:opacity-100 focus-visible:opacity-100`, not `hidden`). The Order list's remove buttons are hidden while `view === 'lay'`, and Playwright role queries skip hidden elements.
- Table-driven tests, `t.Context()`, helpers at the bottom, minimal comments. `task generate` leaves no diff. Commit `output.css`.

## Review Focus

- **Dresses and hats.**
  - `Dresses` shares the top row with Tops, and only appears as a slot if the user owns dresses.
  - Hats are Accessories, so they appear in the accessory column. `FlatLayLayer` still sets their order in the Order view.
- **Only categories the user owns get an empty slot.** Use `builderCategories(items)`, so a wardrobe with no shoes shows no dashed "+ Shoes".
- **Dropping an item that is already selected is a no-op,** not a toggle-off.
- **AI suggest replaces the selection** via `setSelectedItems`, and the lay and the list both re-render from `selectedItems`.
- **A new outfit with no items** shows only dashed slots plus the hint, and Save still posts. The handler validates.

---

### Task 1: Layout tokens and slot data

**Files:**
- Modify: `static/css/input.css` (`@theme` additions above)
- Modify: `internal/transport/http/views/pages/outfit_builder.go`
- Modify: `internal/transport/http/views/pages/outfit_builder_test.go`

**Interfaces:**
- `type builderSlotRows struct { Body [][]string; Side []string }`
- `func builderSlots(items []service.Item) builderSlotRows`:
  - Body rows: `{Outerwear, Tops, Dresses}`, then `{Bottoms}`, then `{Shoes}`.
  - Side: `{Accessories}`.
  - Each row is filtered to categories present in `items`, and empty rows are dropped.
  - Unknown categories are ignored.

- [ ] **Step 1: Write the failing test.** Add `TestUnitBuilderSlots`, table-driven. It calls `builderSlots` through an exported test hook or a `_test` in-package file; the in-package file (`package pages`) is preferred. Cases:
  - empty
  - tops and bottoms only
  - full set including Dresses
  - accessories only (Body is empty, Side is `[Accessories]`)
- [ ] **Step 2:** Implement `builderSlots`. Add the tokens to `input.css`.
- [ ] **Step 3:** `CGO_ENABLED=0 go test ./internal/transport/http/views/...`, then commit `feat(outfits): flat-lay slot rows and builder layout tokens`.

### Task 2: Restructure the builder page

**Files:**
- Modify: `internal/transport/http/views/pages/outfit_builder.templ`
- Modify: `internal/transport/http/views/pages/outfit_builder_test.go`

**Shape:**

```
form.grid.gap-6.lg:grid-cols-builder        (x-data as today + view, dragItem, pick, tileClass, dropOnLay)
├─ header (lg:col-span-2): back · h1 · [Dress with AI] [Rate This Outfit] #weather-badge
├─ aside.lg:sticky.lg:top-24.lg:self-start  (left)
│   ├─ Card "Your outfit" · n items · [Flat lay | Order] switch
│   │   ├─ #flatlay  x-show="view === 'lay'"   @dragover.prevent @drop.prevent="dropOnLay()"
│   │   │   ├─ body rows (builderSlots.Body): per category →
│   │   │   │    selected tiles of that category (img, size via tileClass, tilt, remove ✕)
│   │   │   │    + "+" add-more button  OR  dashed empty slot button "Pick <Category>"
│   │   │   └─ side column (builderSlots.Side): same, smaller tiles
│   │   ├─ #selected-items-list  x-show="view === 'order'"  (today's <ol>, plus a 10×10 thumbnail per row)
│   │   └─ hint: "Tap a slot to pick from that category, or drag clothes onto the lay."
│   ├─ #rating-result, #rating-spinner, #ai-spinner     (moved here: the rating is about the outfit)
│   ├─ <details open?={ builderName(outfit) == "" }> summary "Details · <name>" → name/AI-name/description/occasion
│   └─ submit button (full width)
└─ section (right)
    ├─ sticky lg:top-24 toolbar: search + category tabs (+ "Picking <cat> · show all" when filtered)
    └─ #builder-items  x-ref="wardrobe"  grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-tiles
         builderItemCard: + draggable="true" @dragstart="dragItem = { ...$el.dataset }" @dragend="dragItem = null"
```

Alpine additions, in the same `x-data` string:
- `view: 'lay'`
- `dragItem: null`
- `inCat(c) { return this.selectedItems.filter(i => i.category === c) }`
- `pick(c) { this.category = c; this.$nextTick(() => this.$refs.wardrobe.scrollIntoView({ behavior: 'smooth', block: 'nearest' })) }`
- `dropOnLay() { if (this.dragItem && !this.isSelected(this.dragItem.id)) this.toggleItem(this.dragItem); this.dragItem = null }`
- `tileClass(c)` returns:
  - `'size-tile-xl'` for Outerwear
  - `'size-tile-lg'` for Tops, Dresses and Bottoms
  - `'size-tile-md'` for Shoes
  - `'size-tile-sm'` for everything else

  The class literals live in the x-data string, so Tailwind's `@source` scan of `*_templ.go` finds them.

- [ ] **Step 1: Write the failing tests.** Extend `outfit_builder_test.go` with a table over `OutfitBuilder(items, outfit)`. It asserts substrings for:
  - `lg:grid-cols-builder` and `lg:grid-cols-tiles`
  - `x-ref="wardrobe"`
  - `aria-label="Pick Tops"` present and `aria-label="Pick Shoes"` absent when the items have no shoes
  - `id="selected-items-list"` with `x-show="view === 'order'"`
  - `@drop.prevent="dropOnLay()"` and `draggable="true"` on wardrobe cards
  - `<details` with `open` for a new outfit and without `open` for an outfit with a name
  - no `flatlay-canvas`
  - the existing name-button assertions still hold
- [ ] **Step 2:** Implement the templ. Delete the old canvas, keeping `#flatlay` as the new id. Move `#rating-result` and the spinners. Give the Order list rows a thumbnail.
- [ ] **Step 3:** `templ generate && task lint && CGO_ENABLED=0 go test ./internal/transport/http/...`. `TestUnitThemeTokens` must pass.
- [ ] **Step 4:** Commit `feat(outfits): build outfits on a flat lay with category slots`.

### Task 3: e2e coverage

**Files:**
- Modify: `tests/e2e/outfits_test.go`

- [ ] **Step 1:** Add `TestE2EOutfits_BuilderSlotFilters`:
  1. Create a Tops and a Bottoms item, then go to `/outfits/new`.
  2. Click `Pick Bottoms`. The jeans card is visible and the tee card is hidden.
  3. Click the jeans card. `#flatlay` contains an img with alt = the jeans name.
  4. Switch to `Order`. `#selected-items-list` contains the jeans name.
- [ ] **Step 2:** Run the existing outfit e2e tests unchanged: `BuilderKeyboardSelectAndCreate`, `EditOutfit`, `RateOutfit*` and `BuilderWeather`. If a `Remove <name>` lookup is ambiguous, fix the markup, not the test (see Global Constraints).
- [ ] **Step 3:** `task integration:tests` (e2e included). Commit `test(outfits): slot filtering e2e`.

### Task 4: Visual check and PR

- [ ] Seed realistic data (items with photos, an outfit with 6 or more items across all categories). Screenshot `/outfits/new` and `/outfits/<id>/edit` at 1440px and at 1100px, light mode, and look at each one (PR-1 to PR-3). Also check dark mode and a 390px mobile width by eye: the stack is lay → details → save → wardrobe.
- [ ] Open the PR with the screenshots. In the description, link the before screenshot (the 1100px squeeze).

## Out of scope / follow-ups

- **A sticky mobile Save bar** above the bottom nav. Mobile keeps the current order of lay, details, save, then wardrobe.
- **Keyboard drag onto the lay.** Clicking a card already adds it, so drag is a pointer-only shortcut.
- **Showing the AI suggestion's per-item `reasons`** on the lay tiles.
