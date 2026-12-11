# UI/UX round: bugs, mobile, daily loop and outfit swaps

Source: the UI/UX review of 2026-12-11 (screens in `tmp/review/`, light, dark, 1440px and 390px).

## Intent

gothreads is used daily to log and plan outfits, mostly on a phone. Today:
- Mobile has hard bugs: sideways scrolling, no logout or theme, and an unreadable calendar.
- The daily task "what am I wearing today" takes several pages.
- Wearing the same outfit with a different coat on another day can't be recorded without making a near-duplicate outfit.

## Goals

- No page scrolls sideways at 390px. Every authed page is reachable and fully styled on direct navigation.
- Mobile users can switch theme and log out.
- Logging today's outfit takes one tap from Home when it's planned, and at most two when it isn't.
- A day can record the outfit with one or more items swapped. Wears go to the items actually worn.
- Outfits can carry several tags. Naming a new outfit needs no typing.

## Non-goals

- Saved outfit variants (approach B) and clone-and-swap (approach C).
- Multiple outfits per day.
- Redesigning the palette. Sherbet stays, and only dark-mode shadow colours change.

## Anti-goals

- Breaking e2e selectors: `aria-label="Edit <day>"` and `#day-editor`.
- Arbitrary Tailwind values or hand-written JS (`TestUnitThemeTokens`, ALP-1).
- Swaps that silently change the saved outfit.

## Approaches for outfit swaps

| | Approach | Trade-off |
|---|---|---|
| **A (picked)** | Per-day swaps. `outfit_day_items` stores the items worn that day when they differ from the outfit. | Needs a new table and a richer day editor. Matches "same outfit, different coat on another day". |
| B | Named variants per outfit | Must be set up in advance, so more to manage |
| C | Clone with one item swapped | Cheap, but creates duplicates and splits the history |

The user picked A.

## Work, as six PRs in order

### PR 1: `fix(ui)`, P0 bugs and dark-mode polish
1. `GET /wardrobe/analysis` with no `HX-Request` header redirects `303` to `/wardrobe`. HTMX requests are unchanged.
2. Remove mobile overflow:
   - The wardrobe filters form and the category chip row must shrink (`min-w-0` on the flex/grid children).
   - The outfit builder grid children get `min-w-0`.
   - A playwright-free guard: view tests assert `min-w-0` on those containers. Manual 390px check: `scrollWidth == innerWidth`.
3. Settings gets an **Appearance** section (Light / Dark / Auto, Alpine-bound to `localStorage.theme`, applied immediately) and a **Log out** link. Both are visible on every breakpoint.
4. Dark mode:
   - `--color-shadow` becomes a deep plum-black (`#120B14`) instead of orange.
   - The `.card-tilt` accent/info shadow overrides in dark mode go away.
   - Item images in dark mode sit on `bg-surface` with `ring-1 ring-border-soft`.
   - The disabled "Rate This Outfit" button uses the standard disabled style (`opacity-50 cursor-not-allowed`, same colours as the enabled one), with no pink wash.

### PR 2: Calendar on mobile and the day editor drawer
- Below `md`:
  - Month cells show the day number plus a cover thumbnail (photo or first item) filling the cell. They have no name or 2×2 grid, and planned days get a dashed ring.
  - Week view becomes a vertical agenda: one row per day with the date, name, a 2×2 preview and the forecast.
- `dayPeek` is hidden below `md`.
- The day editor opens in a `<dialog>`-style drawer (Alpine `x-show`, bottom sheet on mobile, right drawer on desktop). The content target is still `#day-editor`.
- The editor shows the last 5 distinct outfits as one-tap chips above the select.

### PR 3: Home "Today"
- A card at the top of Home with:
  - Today's weather (reuse `/weather/today`).
  - Today's outfit if set (name, 2×2 preview), with **Mark as worn** for planned days.
  - Otherwise: recent-outfit chips (log as worn) and "Dress with AI".
- "Due for a wash": items with `WearsSinceWash >= Threshold > 0`, with Mark washed. At most 6, with a link to the full list.
- "Not worn in 30+ days": up to 6 active items by last wear date ascending, never-worn first.
- Remove the duplicate Total items/Outfits tiles.

### PR 4: Wardrobe
- Stats, most/least worn, by-category and AI analysis go in a collapsible **Insights** section. It's open on desktop and closed on mobile by default, and the state is remembered in `localStorage`.
- Mobile shows search plus a **Filters (n)** button that opens a sheet with brand/colour/size/material. Active filters show as removable chips.
- Most/Least worn rows show a 24px thumbnail and link to the item.
- The quick-wear "👕+" button gets `aria-label="Wear <name> today"` and a 44px mobile target.

### PR 5: Outfits (presentation, builder, tags, naming, swaps)
- **Presentation:** outfit cards and detail use the 2×2 tile grid (shared with the calendar `dayPreview`, extracted to `components`). Detail drops the duplicate title and de-duplicates category chips ("2× Accessories"). It also shows "Worn n times · last <date>".
- **Builder on mobile:** order is flat lay (compact), picker, details. A sticky bottom bar shows "Create outfit (n items)".
- **Tags:** an `outfit_tags (outfit_id, tag)` table replaces the single `occasion` column. Migrate existing occasions into tags, then drop the column in the same migration.
  - The 7 occasions become suggested chips and free-text tags are allowed. Tags are lowercase-trimmed, at most 24 characters and at most 8 per outfit.
  - The outfits filter becomes tags. The AI suggestion takes the selected tag in place of occasion.
- **Naming:** the name is prefilled client-side as `"<item A> + <item B>"`. The two items are the first two by category order Outerwear, Tops, Dresses, Bottoms, Shoes, Accessories. The prefill updates until the user edits the field. Empty on submit means the server applies the same rule.
- **Swaps (approach A):**
  - The new table is `outfit_day_items (user_id, worn_on, item_id, PRIMARY KEY (user_id, worn_on, item_id))`, with RLS like `outfit_days`. Rows exist only when the day differs from the outfit.
  - In the day editor, after you choose an outfit, its items list with a **Swap** control per item. The control offers other active items of the same category, plus "remove".
  - Saving writes `outfit_day_items` when the set differs, and wear history uses the effective set.
  - Changing the day's outfit clears its swaps.
  - Calendar cells and the popover use the effective items and show a small "swapped" chip.
  - The day editor offers **Save as new outfit** when swaps exist.
  - Export includes `outfit_day_items`.

### PR 6: Items
- Item detail: **Wear it today** (primary) and **Edit** (secondary). Clone, Archive and Delete go in a "⋯" Alpine menu. The laundry chip moves next to the Worn tile.
- New item: a large drop zone (click, drag and drop, or camera) with an image preview. Show one-line hints for "AI Analyse" and "Quick Add".
- Settings laundry: inherited values render as the placeholder "Default (5)" with helper text "inherits"; set values look normal.

## Constraints

Everything in `AGENTS.md`, in particular:
- Tailwind tokens only, with new values added in `@theme`.
- `text-ink` on pastels.
- Alpine only.
- Table-driven view and handler tests.
- mockery mocks.
- `task lint`, unit and integration tests green.
- PR screenshots in light mode at 1440px, plus 390px for mobile-focused PRs.

## Left to the builder

- Exact copy for empty states.
- Drawer animation.
- Whether the "Due for a wash" full list is a filter on `/wardrobe` (`?due=1`) or its own page. Preferred: the filter.
