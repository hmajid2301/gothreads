# Sherbet restyle — design

**Status:** approved 2026-12-07 (Sherbet + Sherbet dark)
**Date:** 2026-12-07
**Mockups:** `.superpowers/brainstorm/1145871-1796589404/content/bold-blend.html` (variants "A · Sherbet" and "A · Sherbet dark")

## Why

The UI works but looks generic: system font, cool navy/amber "Ocean Breeze" palette, soft
shadows. The owner wants it to feel modern and interesting. After four rounds of mockups
(13 directions), the pick is **Sherbet**: a playful "neo-brutalist" look — thick ink outlines,
hard offset shadows, sticker badges, a slight card tilt — softened with a round font
(Fredoka) and warm sherbet colours. Dark mode is **Sherbet dark**: deep berry background,
shadows that glow in the accent colours.

The review also found real defects (undefined colour classes, dead links, fake stats) that
should be fixed in the same effort because the restyle touches the same files.

## Goals

- Every page uses the Sherbet look in light mode and Sherbet dark in dark mode, via the
  existing `data-theme` toggle.
- One source of truth for colours, shadows, radii and fonts: the `@theme` block in
  `static/css/input.css` (TW-2).
- Shared components (buttons, cards, chips, item thumb, inputs, nav, toast, empty state)
  carry the look, so pages mostly restyle through them.
- No class in a `.templ` file references a colour that isn't defined in `@theme`.
- Text meets WCAG AA contrast (≥ 4.5:1 body text, ≥ 3:1 large text/UI outlines).
- Nothing on screen pretends to work when it doesn't.

## Non-goals

- Renaming tokens to the `AGENTS.md` semantic names (`bg-background`, `text-foreground`…).
  That's a mechanical follow-up PR after this lands (see "Follow-ups").
- Building Calendar, Settings, AI Suggest, real stats, or category filtering.
- Changing page layouts or information architecture beyond what's listed below.
- Self-hosting fonts or JS (htmx/Alpine already load from unpkg; Fredoka follows suit).

## Anti-goals (would be a failure even if it "works")

- Hard-to-read text: any text-on-colour pair under AA. In particular **no white text on
  orange** (2.1:1) — buttons use ink text.
- Tilt/rotation that makes text crooked inside forms, modals, or item detail. Tilt is only
  for grid cards and stickers.
- Arbitrary Tailwind values (`bg-[#…]`, `shadow-[…]`, `bg-[var(--…)]`) or inline `style=`
  for colours/shadows.
- Hand-written JS (ALP-1). The tilt is pure CSS (`nth-child`).
- A half-migrated app in `main`: each PR leaves every page coherent.

## Constraints

- AGENTS.md rules apply: Tailwind + `@theme` only (TW-1/2), Alpine only (ALP-1..3),
  templ components (COMP-1), `task lint`, `task unit:tests`, `task integration:tests` pass.
- After editing `.templ`: `templ generate`; after editing `input.css`: rebuild
  `static/css/output.css` (both are committed). `task format` runs `templ fmt` + rustywind.
- Dark mode is driven by `[data-theme="dark"]` on `<html>`, set by Alpine in `base.templ`.

## Approaches considered

1. **Theme first, then components** *(picked)* — swap token values in `input.css` keeping
   existing token names, add Fredoka, then restyle shared components, then sweep pages.
   Small reviewable PRs, app stays coherent after each.
2. **Rename to AGENTS.md semantic tokens at the same time** — ends aligned with the rules
   but touches ~560 class usages in one go; diffs unreviewable. Deferred to a follow-up.
3. **Rebuild page by page with new components** — cleanest per page, but leaves a
   half-old/half-new app for a while and is the most work.

## Design

### 1. Tokens (`static/css/input.css`)

Keep current token **names** (they're what 21 templ files use). Replace values; delete
unused tokens; add the missing ones the templates already reference.

**Light (`@theme`)**

| Token | Value | Use |
|---|---|---|
| `--color-canvas` | `#FFF4EC` | page background |
| `--color-card` | `#FFFFFF` | cards, nav, inputs |
| `--color-surface` | `#FFE9DA` | wells, image placeholders, hover fills |
| `--color-text` | `#3A1F3D` | ink: body text, outlines, hard shadows |
| `--color-muted` | `#7A6475` | secondary text (4.97:1 on canvas) |
| `--color-border` | `#3A1F3D` | the thick outline (same as ink) |
| `--color-border-soft` | `#E6D3D9` | hairlines inside cards/forms (new) |
| `--color-primary` | `#FF9A4D` | sherbet orange: primary buttons, logo chip, active tab |
| `--color-primary-hover` | `#FF8A33` | |
| `--color-primary-light` | `#FFE1C9` | tinted fills |
| `--color-accent` | `#FFA3CF` | bubblegum: stickers, AI button, AI badge |
| `--color-accent-light` | `#FFE0EF` | |
| `--color-secondary` | `#B4EBC4` | mint: active nav pill, "fresh" fills (fixes undefined `bg-secondary`) |
| `--color-info` | `#A9C1FF` | periwinkle |
| `--color-highlight` | `#FFE380` | butter: fact tiles, highlights (new) |
| `--color-success` | `#23704A` | text/icons (5.56:1) |
| `--color-error` | `#B8323F` | text/icons, destructive hover (5.44:1) |
| `--color-warning` | `#8A4B0C` | text/icons (6.27:1) |
| `--color-wear-fresh` / `-due` / `-overdue` | `#23704A` / `#8A4B0C` / `#B8323F` | wear badge text |
| `--color-cat-{tops,bottoms,shoes,outerwear,accessories,dresses}` | `#FFA3CF` / `#A9C1FF` / `#FF9A4D` / `#B4EBC4` / `#FFE380` / `#D9C2FF` | category chip fills |
| `--color-cat-*-text` | all `#3A1F3D` | ink on every pastel (all ≥ 6.9:1) |

Shadows are **hard offsets, no blur**, coloured by a `--color-shadow` token so dark mode
can recolour them:

| Token | Light value |
|---|---|
| `--color-shadow` | `#3A1F3D` |
| `--shadow-card` | `5px 5px 0 var(--color-shadow)` |
| `--shadow-card-hover` | `7px 7px 0 var(--color-shadow)` |
| `--shadow-raised` | `8px 8px 0 var(--color-shadow)` (modals) |
| `--shadow-btn` / `-hover` / `-active` | `4px 4px 0` / `6px 6px 0` / `1px 1px 0` of `--color-shadow` |
| `--shadow-btn-accent*` | same as `--shadow-btn*` (accent buttons now share ink shadow) |
| `--shadow-fab` | `4px 4px 0 var(--color-shadow)` |
| `--shadow-sm` | `2px 2px 0 var(--color-shadow)` (chips/active pills) (new) |
| `--shadow-inset` | `inset 0 2px 0 rgba(58,31,61,.08)` (replaces input's arbitrary `shadow-[inset…]`) |

Radii: `--radius-card: 22px` (with bottom-left `10px`, see ItemThumb), `--radius-btn: 16px`,
pills stay `rounded-full`.

Fonts: `--font-sans: "Fredoka", ui-rounded, system-ui, sans-serif;` loaded in
`base.templ` from Google Fonts (`wght@400;500;600;700`, `display=swap`, with `preconnect`).

Delete unused tokens: `mantle`, `primary-medium`, `primary-active`, `text-secondary`,
`surface-primary*`, `border-subtle*`, `btn-bg*`, `btn-text`, `accent-dark` (after
replacing its 4 uses), `error-hover`, `background`.

**Dark (`[data-theme="dark"]`)**

| Token | Value |
|---|---|
| `canvas` | `#221726` |
| `card` | `#2F2134` |
| `surface` | `#3A2A40` |
| `text` | `#FFEFE4` (15.4:1) |
| `muted` | `#C2AEBF` (8.3:1) |
| `border` | `#0E0810` (near-black outline) |
| `border-soft` | `#4A3850` |
| `shadow` | `#FF9A4D` (orange glow — default) |
| `primary`, `accent`, `secondary`, `info`, `highlight`, `cat-*` | unchanged pastels |
| `cat-*-text`, and text on any pastel | stays `#3A1F3D` via a fixed `--color-ink` token (new, same in both themes) |
| `success` / `error` / `warning` / `wear-*` | `#8FDCA8` / `#FF8FA3` / `#FFC76B` |

Dark-mode card shadow colours cycle orange → pink → periwinkle using CSS `nth-child`
selectors on the grid in `input.css` (no JS). This is the one place a small hand-written
CSS rule is justified (FE-2 "unless absolutely necessary"): a utility can't vary by
`nth-child` + theme cleanly.

**Text on coloured fills:** anything sitting on `primary`/`accent`/`secondary`/`info`/
`highlight`/`cat-*` uses `text-ink` (new fixed token), never `text-white` or `text-text`
(which flips to cream in dark mode).

### 2. Components (`internal/transport/http/views/components/`)

| Component | Change |
|---|---|
| `button.templ` | All variants get a 3px ink outline via Tailwind v4's built-in `border-3`. Primary: `bg-primary text-ink border-3 border-border rounded-btn shadow-btn`, hover lifts `-translate-x-0.5 -translate-y-0.5 shadow-btn-hover`, active presses `translate-x-0.5 translate-y-0.5 shadow-btn-active`. Accent: same with `bg-accent`. Ghost: `bg-card text-text`. Fab: same treatment, round. Remove `text-white` everywhere. |
| `card.templ` | `Card`/`CardInteractive`/`CardRaised` get `border-3 border-border shadow-card` (raised: `shadow-raised`). `SuccessCard` drops `bg-[var(--color-success)]…` for `bg-secondary text-ink`. `text-foreground` → `text-text`. |
| `chip.templ` | `Chip`: `border-2 border-border bg-card`. `ChipPrimary`: `bg-primary-light text-ink` (fixes undefined `text-primary-dark`). `ChipCategory`: `border-2 border-border bg-cat-* text-ink`. `AIBadge`: `bg-accent text-ink border-2`. `WearBadge`: keep logic, `bg-card border-2` + `text-wear-*`. |
| `item_thumb.templ` | Becomes the mockup card: white card, `border-3`, `rounded-card` plus `rounded-bl-card-tail` (registered `--radius-card-tail: 10px`), `shadow-card`; photo on top with `border-b-3`; below it a caption row (name bold, brand muted) and the category chip. **Remove the dark gradient overlay** (text no longer on photo). Wear badge → sticker (`bg-accent text-ink border-2 shadow-sm -rotate-6`) top-right, kept behind the existing `MaxWears > 0` guard. **Note:** wear limits don't exist in the data model (`service.Item` has no `MaxWears`; no handler sets it), so this sticker never renders today — style it, don't wire it. Hover: lift + bigger shadow. Tilt: done by parent grid class `.card-tilt` (see below). |
| `input.templ` | `border-2 border-border bg-card rounded-xl shadow-inset`; focus: `ring-2 ring-primary`. Drop arbitrary `shadow-[inset…]`. |
| `empty_state.templ` | Emoji in a sticker circle (`bg-highlight border-3`); `StatCard` value `text-primary-dark` → `text-text`. |
| `toast.templ` | `border-3 border-border shadow-card bg-card`, left stripe via `bg-{success,error,warning,info}` swatch; replace `border-l-green-500` etc. Remove inline `style=`. |
| `item_uploads.templ` | `bg-secondary/20`, `text-secondary`, `text-foreground` → defined tokens (`bg-secondary`, `text-ink`, `text-text`). |
| `categoryEmoji` | Exported once from `components` (`components.CategoryEmoji`); delete the copy in `pages/item_detail.templ`. |

**Tilt rule** (in `input.css`, alongside the htmx indicator rules):
`.card-tilt > :nth-child(4n+1){rotate:-0.8deg} .card-tilt > :nth-child(4n+3){rotate:0.8deg}`
plus `@media (prefers-reduced-motion: reduce)` and hover reset to `0`. Applied only on
wardrobe/home/outfits grids.

### 3. Layout (`layouts/base.templ`)

- Load Fredoka; `<meta name="theme-color">` → `#FF9A4D`.
- **Desktop nav:** white bar, `border-b-3 border-border`. Logo = orange chip with ink
  outline + `shadow-sm` reading "go threads" (replaces the blue "G" square). Active link:
  `bg-secondary text-ink border-2 border-border rounded-full`. Theme toggle stays.
- **Hide dead links:** Calendar (desktop nav, home quick action) and Settings (desktop icon,
  mobile tab) are removed until those pages exist. Logout stays.
- **Mobile tab bar:** fix the doubled label — the bubble currently prints the label text
  again. Tabs become text-only pills: inactive plain, active `bg-primary text-ink border-2
  shadow-sm rounded-xl`. Tabs: Home, Wardrobe, Outfits (3, since Settings is hidden).
  `border-t-3 border-border bg-card`.

### 4. Pages (`pages/`)

| Page | Change |
|---|---|
| `wardrobe.templ` | Header row: `h1` "My closet" + sticker with item count (replaces the `miniStat` row — delete `miniStat` and the fake "Worn —" / "$/Wear —"). Keep **one** add entry point: the header **"+ Add Item"** button on desktop (text must stay — e2e tests click `button:has-text('+ Add Item')`), the FAB on mobile (`md:hidden` on FAB, `hidden md:inline-flex` on header button). Remove the "✨ AI Suggest" button. **Filter chips: make them work** (decided, Q1): each grid card gets `data-category`; Alpine `x-show` hides cards whose category doesn't match `filter`. Move the `x-data` holding `filter` up so chips and grid share it. New e2e: clicking "Tops" hides a Bottoms item; "All" shows it again. Grid gets `card-tilt`. Upload modal: `border-3 shadow-raised`, `max-h-[90vh]` → `max-h-11/12`. |
| `home.templ` | Greeting stays but drop "Good morning" (always says morning) → "Hey there 👋". Stats: keep only real ones (Total Items, Outfits); drop "Cost / Wear $0" and "This Month 0". Quick actions: keep Upload Item; drop AI Suggest and Calendar. Recent items grid gets `card-tilt`. |
| `item_detail.templ` | Photo in outlined card with `shadow-card` (no wash sticker — no wear limits in the model). Facts as a 2×2 grid of outlined tiles (Category / Color / Worn / Size; first tile `bg-secondary`, last `bg-highlight`, text `text-ink`). Buttons: "Wear It Today" primary, Edit ghost, Delete ghost with `hover:text-error hover:border-error` (replaces raw `red-*`). No tilt. |
| `edit_item`, `new_item`, `outfit_detail`, `outfit_builder` | Raw `red-*`/`green-*` → `error`/`success` tokens; `text-foreground` → `text-text`; inline `style="box-shadow:…"` → `shadow-*` utilities. Otherwise inherit from components. |
| `outfits.templ` | Remove "✨ AI Suggest" button. Outfit cards use the card treatment. Inline duplicated primary-button class strings → `components.ButtonLink`. |
| `outfit_rating`, `outfit_ai_events` | `text-secondary` (mint — too light for text) → `text-success`. |
| `login.templ` | Centered `CardRaised`, logo chip, primary button; drop inline styles. |
| `style_matches.templ` | Inherits; check only. |

### 5. Docs

- `AGENTS.md` §7 "Color Palette": replace "Sunday Laundry" with the Sherbet palette table
  (names + roles), note `text-ink` for text on pastels and "no white on orange".
- Remove the stale "Ocean Breeze" header comment in `input.css`; component doc comments
  that mention plum/peach/honey get updated.

## Delivery (PR slices)

Each PR: `templ generate`, rebuild `output.css`, `task format`, `task lint`,
`task unit:tests`, `task integration:tests`, **`task e2e:test`**, then a manual browser pass
of every page in light + dark.

**E2E contract (must not break)** — `tests/e2e` locates by text/attributes:
`+ Add Item`, `Upload First Item`, `Your wardrobe is empty`, `Cancel`, `AI Analyse`,
`form[hx-post='/items/upload']`, `input[type='file'][name='image']`, `N photos selected`,
`#item-upload-queue-panel` (contains "Uploads"), `a[href*='/items/']:has-text(<item name>)`
(item name must be inside the link), `#wear-count` with text `0 times`/`1 time`/`N times`,
`Wear It Today`, `#toast-container`, `a[href$='/edit']`, `Edit Item`, `AI analysed`,
`input[name='name']`, filter chips `button:has-text('Tops')` / `'All'`.

1. **Tokens + font** — `input.css` values, new/deleted tokens, Fredoka, tilt rule,
   theme-color. Fix every undefined/arbitrary colour class so the "no undefined tokens"
   check passes. (App already looks ~70% Sherbet after this.)
2. **Components** — button, card, chip, input, empty state, toast, item thumb,
   `CategoryEmoji` dedupe.
3. **Layout + dead UI** — nav, mobile tabs fix, hide Calendar/Settings/AI Suggest/fake
   stats, single add button.
4. **Page sweep** — remaining page-level classes, item detail layout, login.
5. **Docs** — AGENTS.md palette section.

**Verification check** (run in PR 1 and 4): a script that extracts every
`(bg|text|border|ring|shadow|from|to)-<name>` used in `.templ` files and asserts each
`<name>` exists in `@theme` (or is a Tailwind built-in like `white`/`transparent`); plus
`rg '\[(#|var\()' internal/transport/http/views` returns nothing.

## Follow-ups (not in this work)

- Rename tokens to AGENTS.md semantic names (`canvas→background`, `text→foreground`,
  `card→surface`, …) — mechanical, one PR.
- Model wear limits (`max_wears` per item) so the "wash me!" sticker and wear badges can
  show; the styled-but-dormant UI is already there.
- Build Calendar / Settings / AI Suggest / real stats / working category filter, then
  re-add their UI.

## Decisions

- **Q1. Category filter chips** — make them work with Alpine (not hide). Keeps e2e
  `FilterChipsRender`; adds a filtering e2e test. Lands in the page-sweep PR.
