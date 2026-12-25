# Data sources for the Sentence header

Research for #294, part of map #292. Mockup: `wild.html#s1`.

> Thursday 24 December · London. It's ☁️ 10–13° and grey out. Today you're wearing your orange bomber, white tee, dark jeans, tan sneakers and your cap. [↻ Swap a piece] [Change outfit] [✨ Surprise me]. Your grey tee needs a wash, and 32 things haven't left the wardrobe in a month, like your chambray shirt and leather jacket. Hey threads, [Ask]

Line numbers are from `origin/main` at `6e920f05`.

## How the home page loads today

- **A single full-page handler.** `GET /` → `WardrobeHandler.ShowHome` (`internal/transport/http/handlers/wardrobe.go:268`) loads everything in sequence and renders `pages.Home(HomeView)` (`wardrobe.go:375`). No fragment loads lazily.
- **One self-refreshing fragment.** `TodayCard` (`internal/transport/http/views/pages/home.templ:138`) is `#today-card`, with `hx-get="/" hx-select="#today-card" hx-swap="outerHTML" hx-trigger="calendar-day-changed from:body"` (`home.templ:142-147`). On every change it re-runs the whole `ShowHome` and keeps only the card.
- **What fires the refresh.** Calendar writes set `HX-Trigger: calendar-day-changed`: `SetDay` (PUT `/calendar/days/{date}`), `ConfirmDay` (POST `…/worn`), and `renderEntryChange` (`calendar_entries.go:41`). The home buttons use `hx-swap="none"` and depend on that trigger: "Mark as worn" at `home.templ:169-174`, the alternative buttons (PUT day, `home.templ:200-205`), and "Change outfit", which opens the `#day-editor` drawer (`home.templ:178-186`).
- **What the refresh leaves out.** The `<header>` (date, location, weather line, sticker; `home.templ:63-78`) is **outside** `#today-card`, so it never refreshes. If the Sentence puts the outfit chips in the header, it must become (or sit inside) the swap target. Two ways to do that: widen `hx-select` to a wrapper that holds both the header and the card, or give the Sentence its own `id` and `hx-select-oob`. Every refresh costs a full `ShowHome` run.
- **Two existing handlers to reuse.** "Surprise me" maps to `POST /outfits/suggest` (`OutfitHandler.SuggestOutfit`, `handlers/outfit.go:576`), already used at `home.templ:214`. It queues an AI job and returns only a toast. "Change outfit" maps to the existing `#home-today-change` button.

## Per-request cost today (`ShowHome`)

| Step | Call | DB / API |
|---|---|---|
| Items | `ItemService.ListItems` (`service/item.go:381`) → `ListItems` SQL (non-archived; includes the resolved laundry threshold) | 1 query |
| Has outfits | `OutfitService.HasOutfits` (`service/outfit.go:417`) | 1 |
| Weather | `WeatherService.Today` (`service/weather.go:94`): `GetSettings` + Open-Meteo `Forecast` | 1 query + 1 HTTP, cached in process for `GOTHREADS_WEATHER_CACHE_TTL` (default 30m, `config.go:107`; `weather/forecast.go:107`) |
| Alternatives | `ListNotWornLately` (`service/outfit.go:541`) → `ListOutfits` + hydrate + min-fit | ~4–5 |
| Week | `CalendarService.ListRange` (`service/calendar.go:102`) → `ListOutfitDays` + `ListOutfitDayItems` | 2 |
| Worn count | `GetOutfit` (`service/outfit.go:684`), only when there is an entry today | ~7 (tags, items, cover, photos, wear stats, occasions), used only for `WornCount` |
| Stale chip | `WearStore.ListLastWornDates` (`store/wear_store.go:106`) | 1 |
| Trip wash | `TripService.WashPrompt` (`service/trip_wash.go:45`) | 1 |
| Repairs | `RepairService.ListRepairs` (`service/repair.go:337`) | 1+ |

**Every Sentence clause below can be built from data `ShowHome` already loads, so the Sentence adds no DB or API calls.** The only new work is pure Go over `items`, `lastWorn`, `day` and `report`.

## Clause by clause

### 1. Date and location: "Thursday 24 December · London"

| | |
|---|---|
| Source | `HomeView.Today` from `todayUTC()` (`handlers/calendar.go:582`, used at `wardrobe.go:289`); `HomeView.shortLocation()` (`home.templ:31`) cuts `Location.Name` at the first comma |
| In HomeView? | Yes, already rendered at `home.templ:66-71` (`Format("Monday 2 January")`) |
| Missing | Nothing |
| Empty / edge | No location set → `shortLocation()` returns `""` and the clause should drop "· London" (today the header just hides it). The date is the **UTC** date, but the forecast's `days[0]` is the location's local day (`timezone=auto`, `forecast.go:53`) and "worn" writes use the browser-local `today`. Around midnight, away from UTC±0, these three can disagree. |
| Extra cost | 0 |

### 2. Weather: "It's ☁️ 10–13° and grey out"

| | |
|---|---|
| Source | `HomeView.Weather` (`service.WeatherReport`, `weather.go:70`); `Weather.Condition()` → emoji + label (`weather.go:17`); `TempMin`/`TempMax`/`PrecipChance`; hourly `report.Hours` |
| In HomeView? | Yes. `weatherLine()` (`home.templ:39`) renders `Summary()`: "Overcast, 10–13°C, 0% chance of rain." The sticker (`home.templ:111`) renders the emoji and range. |
| Missing | **Conversational words.** `Condition()` returns formal labels ("Overcast", "Partly cloudy", "Fog", "Drizzle", …). Nothing produces "grey out", "sunny", "wet". Smallest fix: a pure `func (w Weather) Phrase() string` in `service/weather.go`, switching on `Code` (the same code bands as `Condition`) plus `PrecipChance >= rainPrecipThreshold` (40, `home.go:16`) for "rain likely", with a table test. |
| Empty / edge | Three states already exist: no location (`Location == nil`), forecast down (`Unavailable()`: location set, `Weather == nil`), and OK. The first two should drop the clause or turn it into a "set your location" link. Code outside the known bands gives "Unknown" and 🌡️, so the phrase should fall back to the temperature only. **Units:** `Settings.Units` (metric/imperial) exists but is never applied; Open-Meteo is called without `temperature_unit` and `Summary()` hard-codes °C. Imperial users already see Celsius. |
| Extra cost | 0 (the forecast is cached) |

### 3. Today's outfit as item chips: "your orange bomber, white tee, dark jeans, tan sneakers and your cap"

| | |
|---|---|
| Source | `HomeView.Day *service.OutfitDay` (`calendar.go:28`), the first entry for today from `WeekOf(...)` (`wardrobe.go:313-318`). `Day.Items` comes from `ListOutfitDayItems` (`queries/wear.sql:66`), which already resolves per-day swaps (`outfit_day_items`) ahead of the outfit's own items, ordered by position. |
| Item fields available | Only `id, name, category, image_url, in_wash, at_repair, repair_due_on, color, color_swatch, outerwear_type, pattern`. **No** `AccessoryType`, laundry, wear count or last-worn on day items. |
| In HomeView? | Yes, but rendered as a preview image plus colour bar, not as names |
| Missing | **No short name.** There is no `ShortName`/display-name helper or column anywhere. The mockup's "orange bomber" is roughly `lower(Color) + lower(OuterwearType)`, but most categories have no type noun, and `Item.Name` is free text that can be long ("Uniqlo Supima Cotton Crew Neck T-Shirt"). The only related helper is `layerWord` (`home.go:271`), which takes the outerwear/accessory type or the last word of the name. Smallest option: use `strings.ToLower(item.Name)` as the chip label, truncated, with the full name in `title`/`aria-label`. A real short name needs a nullable `items.short_name` column (or an AI-filled field), so it gets its own ticket. Also missing: an Oxford-style "a, b and c" joiner (pure Go, trivial). |
| Multiple entries | A day can have several entries (`WeekDay.Entries`, "+N more" in the week strip). The Sentence would only describe `Entries[0]`. |
| Empty / edge | `Day == nil` with outfits → the mockup has no copy for this; the card currently shows "Or change to" alternatives plus "Suggest". `Day == nil` with no outfits (`HasOutfits == false`) → "Build your first outfit". `Day` set with 0 items is possible (`homePreview` handles it), so the clause needs a fallback to `OutfitName`. Items can be `InWash`/`AtRepair` while still in today's outfit. |
| Extra cost | 0 |

#### "↻ Swap a piece" chip

`CalendarService.SetDayItems` (`calendar.go:255`) and `SetEntryItems` (`calendar.go:181`) → `SetCalendarEntryItems` (`store/wear_store.go:223`) already store a per-day item override, and `OutfitDay.Swapped` (`calendar.go:38`) is shown in the calendar as a "swapped" badge (`calendar.templ:431`). **No HTTP route calls them.** Only trip days write swaps (`store/trip_day.go:195`). A swap UI needs a new route (e.g. `PUT /calendar/days/{date}/entries/{entry}/items`) that sets `HX-Trigger: calendar-day-changed`, plus a picker. This is a separate slice.

### 4. Worn state: "Today you're wearing…"

| | |
|---|---|
| Source | `Day.Status` (`OutfitDayPlanned` / `OutfitDayWorn`, `calendar.go:24-25`). `HomeView.WornCount` is the outfit's total wear count from `GetOutfit` (`wardrobe.go:320-327`). |
| In HomeView? | Yes. The badge shows "Worn today ✓" / "Planned today" (`home.templ:152-158`). |
| Missing | Nothing for the verb ("you're wearing" vs "you've planned"). "Mark as worn" is `POST /calendar/days/{date}/worn` (`home.templ:169`). |
| Empty / edge | Planned → the copy must not say "wearing" as a fact. Planned for a past day is impossible on home (today only). `ConfirmDay` rejects future days (`ErrFutureDay`); UTC vs browser-local `today` can make this fire near midnight. |
| Extra cost | 0. **Saving:** if the Sentence drops "Worn N×", the ~7-query `GetOutfit` call could go. |

### 5. "Your grey tee needs a wash"

| | |
|---|---|
| Source | `service.DueForWash(items, limit)` (`home.go:33`): `InWash` items **or** `WearsSinceWash >= Threshold` (with `Threshold > NeverWashThreshold (0)`). In-wash items sort first, then by how far each item is over its threshold. The threshold comes from the item, then the category, then the user (resolved in `ListItems` SQL, `queries/item.sql:32`). |
| In HomeView? | **Count only**: `HomeView.Chips` gets "🫧 N to wash" → `/wardrobe?due=1` (`wardrobe.go:331-333`). The item list isn't kept. |
| Missing | Keep the items, not just the count, and **split the two meanings**: "needs a wash" = over threshold and not `InWash`; `InWash` = "in the wash" (already washing). `DueForWash` mixes them, so the first-ranked item would be one already in the wash. Smallest fix: filter `!item.InWash` before `DueForWash`, or add `NeedsWash(items)` in `home.go`. Also exclude drafts (`ListItems` includes them). |
| Empty / edge | None due → drop the clause. One → "Your X needs a wash". Several → "Your X and N others need a wash", linking to `/wardrobe?due=1` (which works: `wardrobe.go:186`). An item in today's outfit can be over its threshold, which should probably be phrased differently or excluded. |
| Extra cost | 0 (reuses `items`) |

### 6. "32 things haven't left the wardrobe in a month, like your chambray shirt and leather jacket"

| | |
|---|---|
| Source | `ListLastWornDates` (`queries/wear.sql:19`: `MAX(worn_on)` per item from `wear_history`) → `map[itemID]date`. `NotWornSince(items, lastWorn, cutoff, limit)` (`home.go:182`) puts never-worn items first (zero time), then oldest. `NotWornItems(NotWornItemsInput)` (`home.go:162`) also drops `InWash`, `AtRepair` and an `Exclude` list, applies `InSeason` (no drafts; matches season if set), and returns `Days`/`Never`. `NotWornDays = 30` (`home.go:15`). |
| In HomeView? | **Count only**: "👕 N not worn lately" (`wardrobe.go:341-346`), built with `NotWornSince(InSeason(items, season), …)`. That count includes in-wash and at-repair items, so it differs from `NotWornItems`. |
| Missing | (a) **Recently added items count as unworn.** Neither helper checks `Item.CreatedAt`, so something added yesterday "hasn't left the wardrobe in a month". Fix: drop items with `CreatedAt.After(cutoff)` (pure Go, `CreatedAt` is loaded). (b) Use `NotWornItems` with `Exclude: Day.Items` and `Limit: len(items)` so one call gives the count and the first two examples. (c) **`/wardrobe?notworn=1` is a dead link**: `wardrobeFilter` (`wardrobe.go:205`) never reads `notworn`, so the chip opens the unfiltered wardrobe. A "32 things" link needs an `ItemFilter.NotWorn` (or a reuse of the builder's not-worn list). No new SQL query is needed for the count. |
| Empty / edge | 0 → drop the clause. 1 → "1 thing … like your X". New user with no wear history → **every** item counts as never worn, so the clause would claim the whole wardrobe; the `CreatedAt` guard fixes most of this. Season is `""` when no location is set (`wardrobe.go:290-293`), and `InSeason` then keeps only items with no seasons. Example ordering puts never-worn first; consider preferring worn-long-ago items for "like your…" because they read more naturally. `wear_history` holds only confirmed wears, so planned-only days don't count. |
| Extra cost | 0 (`lastWorn` is already fetched) |

### 7. "Hey threads, [Ask]"

| | |
|---|---|
| Source | `AskCard()` (`pages/ask.templ:25`): Alpine `x-data="{ message: '' }"`, form `hx-post="/ask" hx-ext="ignore:json-enc" hx-target="#ask-answer" hx-swap="beforeend"`, the four `askSuggestions` chips (`ask.templ:18-23`), and the "Open full chat" link to `/ask`. `POST /ask` → `Stylist.Ask` (`server.go:236`), with the SSE stream at `/ask/stream`. |
| In HomeView? | Static; it needs no view data |
| Missing | Nothing for the data. The Sentence version is an inline input plus "Ask". It can reuse the same form contract (`message` field, target `#ask-answer`), but `#ask-answer`, `#ask-errors` and `x-ref="composer"` are fixed IDs. Two copies on one page would clash, so the Sentence's Ask must **replace** `AskCard` or share one answer target. |
| Empty / edge | An empty message is rejected server-side. The answer streams in below, so the layout needs somewhere to put it. |
| Extra cost | 0 on load; 1 LLM turn per ask |

## Gaps (ordered by size)

1. **Weather phrase.** Only formal `Condition()` labels exist. Add a pure `Weather.Phrase()`.
2. **Item short names.** No field or helper. v1: lower-cased `Name`, truncated. A real short name (column or AI) is a separate ticket.
3. **Not-worn accuracy.** No `CreatedAt` guard (new items count as stale). The home count and `NotWornItems` disagree (in-wash and at-repair items, today's outfit). Use `NotWornItems` plus a created-before-cutoff filter.
4. **`/wardrobe?notworn=1` is dead.** `wardrobeFilter` ignores it. This is an existing bug that the Sentence link would inherit.
5. **"Needs a wash" mixes in-wash items.** Split `InWash` from over-threshold.
6. **Swap a piece has no route.** The service and store (`SetEntryItems`) and the `Swapped` flag exist, but no handler or UI does.
7. **Header isn't in the refresh target.** `calendar-day-changed` only re-selects `#today-card`, so the Sentence must join that target or use `hx-select-oob`.
8. **Ask ID clash.** `AskCard`'s fixed IDs mean the Sentence's Ask must replace the card, not duplicate it.
9. **Minor.** The UTC date vs the location-local forecast day vs the browser-local "today". `Settings.Units` is ignored for temperatures. Only the first of several day entries is described.

## Recommendations

- Build the Sentence as one templ component fed by a new `HomeView` field, for example `Sentence service.HomeSentence`, computed in a pure `service.BuildHomeSentence(in)` in `home.go` from `items`, `lastWorn`, `day`, `report` and `today`. Unit-test it with tables for every empty state. This adds no queries.
- Put the Sentence inside the refresh target: wrap the header and `TodayCard` in one `hx-select` id. Each outfit change then re-renders the outfit clause, the worn verb, and the wash and not-worn counts together.
- Drop any clause whose source is empty instead of showing a zero (map rule: real data only).
- Optional saving: if "Worn N×" leaves the page, remove the `GetOutfit` call (~7 queries).
- Separate tickets: the swap-a-piece route and picker, item short names, the `notworn` wardrobe filter, and temperature units.
