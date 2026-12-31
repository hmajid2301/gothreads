# Trip summary rows design

## Goal

Make each day in the trip page's "Outfits by date" list a compact summary row
about the day's main outfit, instead of a card full of item pills. Mockup:
`.superpowers/mockups/trip-and-week.html`, section A1.

## Problems today

- `ListTripCalendarDays` orders a day's entries by `created_at`, ignoring
  `is_main`, so the title shows whichever entry was added first.
- `mergeTripDays` folds every entry on a day into one `TripDay`. The pills and
  the colour bar then mix the main outfit with sleep or lounge outfits.

## Design

- **Main entry first.** `ListTripCalendarDays` orders by
  `od.worn_on, od.is_main DESC, od.created_at, od.id`, the same order as
  `ListOutfitDays`. The first row of each day sets `Title` and `OutfitID`, as
  it does now.
- **`TripDay.OutfitItemIDs`.** A new field holding only the main entry's items.
  `ItemIDs` stays the union of every entry on the day, because packing,
  laundry and `projectMissingTripPieces` depend on it. Proposed days leave
  `OutfitItemIDs` empty. The view uses `ItemIDs` for those days.
- **Row layout (`tripDay` in `trip.templ`).**
  - Left: date (`Mon, 2 Jan`), with the proposed, travel day, repair warning
    and weather badges kept as they are now.
  - Then the 2×2 `OutfitPreview` of the main outfit's items.
  - Then the outfit name as a link with `→`.
  - Day options sit as a small link on the right.
  - On a calendar day, the preview and the name link to `/outfits/{OutfitID}`.
    On a proposed day, the name is plain text and the existing
    "Edit proposed look" and "Keep" actions stay.
  - The row shows only the main outfit. The other entries on the day (sleep,
    lounge) are not shown.
  - The item pills and the `OutfitColourBar` are removed.
  - Empty days keep "No look planned" with "Pick saved" and "Build".
- **Day options.** The existing `<details>` in `tripDayActions` stays, with the
  same actions. Its summary is styled as the small muted link on the right.
  When it opens, the panel spans the full row width below.
- **Phone (<640px).** The row stacks: the date and badges, then the preview
  next to the name, then the Day options link.
- **Styling.** Use the Sherbet tokens only, so `TestUnitThemeTokens` passes.
  Solid borders mark calendar days and dashed borders mark proposed days, as
  now.

## Tests

- Store integration: on a day with two entries, the main entry supplies
  `Title`, `OutfitID` and `OutfitItemIDs`, and `ItemIDs` still holds both
  entries' items.
- View unit: a calendar day links its name and preview to the outfit page.
  The preview shows only the main outfit's items. There are no item pills.
  A proposed day keeps its actions and has no outfit link.
  `TestUnitTripDayShowsColourBar` is replaced by a test that no colour bar is
  rendered.
- The PR includes screenshots at 1440px and 390px in light mode, using the
  seeded Manchester-style trip.

## Out of scope

- The 2-column layout with Packing beside the rows.
- Showing sleep or lounge outfits on the trip page.
- The calendar week redesign. Design 3b is still in progress.
