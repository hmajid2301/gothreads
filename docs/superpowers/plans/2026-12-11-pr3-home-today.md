# PR 3: Home "Today" and AI outfit naming, implementation plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Logging today's outfit takes one tap from Home when it's planned, and at most two when it isn't. Home also surfaces laundry and neglected items, and the outfit builder can name an outfit with AI.

**Architecture:**
- `WardrobeHandler.ShowHome` gains a calendar dependency (`HomeCalendar`: `GetDay`, `ListRange`) and builds a `pages.HomeView`.
- "Due for a wash" and "Not worn in 30+ days" are computed in the service from `ListItems` plus one new query for last-worn dates.
- AI naming is a synchronous `POST /outfits/name` that calls a new `ai` client method. It falls back to the rule-based name.
- The branch `feat/home-today` is **stacked on `feat/calendar-mobile` (PR #91)**. Rebase onto `main` once #91 merges.

**Tech Stack:** Go 1.24, templ, HTMX 2, Alpine 3, Tailwind v4, sqlc, openai-go.

**Spec:** `docs/superpowers/specs/2026-12-11-ui-ux-round-design.md`, section "PR 3". AI naming was added by the user on 2026-12-11. It's a ✨ button next to Name that fills the field synchronously, with the rule-based name as the fallback.

## Global Constraints

- Tailwind tokens only, `text-ink` on pastels, Alpine only, `x-cloak` on every `x-show`.
- Table-driven tests, `t.Context()`, mockery `EXPECT()` (add new interfaces to `.mockery.yaml`, then run `task generate`), and helpers at the bottom of the file.
- Errors use the `failed to …` form with `%w`.
- `task generate` leaves no diff. Commit `output.css`.
- The recent-outfit logic from PR 2 (`recentOutfits` in `handlers/calendar.go`) is reused, not duplicated. Move it to `service.RecentOutfits(days []OutfitDay, limit int) []Outfit` in Task 1.

## Review Focus

- **Today in the user's timezone.** The server uses UTC. Between 00:00 and the user's local midnight, "today" may be off by one; this is unchanged from the calendar. Document it, and don't fix it here.
- **A planned outfit with archived items.** It still shows and "Mark as worn" works. This is covered in Task 2's view test with an archived item in `Items`.
- **"Due for a wash" with `NeverWashThreshold` (0).** These items never appear. Covered in Task 1's table.
- **AI naming with no items selected.** It returns 400 with a toast, and the button is disabled client-side when `selectedItems.length === 0`. Covered in Task 4.
- **AI naming when AI is down or slow.** It returns the rule-based name with 200 and a toast "Used a simple name". The request has a 10s context timeout. Covered in Task 4.

---

### Task 1: Home data (service and store)

**Files:**
- Create: `internal/service/home.go`
- Modify: `internal/store/db/sqlc/queries/wear.sql`: add `ListLastWornDates`.
- Modify: `internal/store/wear_store.go` (or wherever `ListOutfitDays` lives): add `ListLastWornDates`.
- Modify: `internal/transport/http/handlers/calendar.go`: use `service.RecentOutfits` and delete the local copy.
- Test: `internal/service/home_test.go`, `internal/store/wear_store_integration_test.go`

**Interfaces:**
- Produces:
  - `func RecentOutfits(days []OutfitDay, limit int) []Outfit` in `service`, moved from handlers. Same behaviour: newest first, distinct, at most `limit`.
  - `func DueForWash(items []Item, limit int) []Item`: items where `Laundry.Threshold > NeverWashThreshold && Laundry.WearsSinceWash >= Laundry.Threshold`, most over threshold first, at most `limit`.
  - `func NotWornSince(items []Item, lastWorn map[uuid.UUID]time.Time, cutoff time.Time, limit int) []Item`: active items whose last wear is before `cutoff` or never. Never-worn items come first, then oldest last wear. At most `limit`.
  - The SQL query: `-- name: ListLastWornDates :many` → `SELECT item_id, MAX(worn_on)::date AS last_worn FROM wear_history GROUP BY item_id;`
  - The store method: `ListLastWornDates(ctx context.Context) (map[uuid.UUID]time.Time, error)`.
  - The constants `HomeListLimit = 6` and `NotWornDays = 30`.

- [ ] **Step 1: Write the failing tests.**
  - `TestUnitDueForWash` is table-driven. It covers over threshold, exactly at threshold, below threshold, `NeverWashThreshold` and a cap of 6, and asserts the order (`WearsSinceWash - Threshold` descending).
  - `TestUnitNotWornSince` covers never worn first, then oldest. An item worn 10 days ago is excluded and the list is capped at 6.
  - `TestUnitRecentOutfits` moves the cases from `TestUnitCalendarHandler_EditDayRecent`. Keep the handler test as it is.
  - `TestIntegrationListLastWornDates` sets up two items with three wears, checks each item's max date and checks that an item with no wears is absent.
- [ ] **Step 2:** Run the tests. They fail.
- [ ] **Step 3:** Implement. Run `task sqlc` for the query.
- [ ] **Step 4:** Run `task unit:tests` and `task integration:tests -- -run LastWorn`. Both pass.
- [ ] **Step 5:** Commit `feat(home): due-for-wash and not-worn-lately helpers`.

### Task 2: The Home "Today" card

**Files:**
- Modify: `internal/transport/http/handlers/wardrobe.go`:
  - New `HomeCalendar` interface (`GetDay`, `ListRange`) and `LastWornLister` (`ListLastWornDates`).
  - `NewWardrobeHandler` switches to an input struct (CS-5), `NewWardrobeHandlerInput{Logger, Service, Outfits, Calendar, Wear}`.
  - `ShowHome` builds a `pages.HomeView`.
- Modify: `main.go`: wire `service.NewCalendarService(wearStore)` and `wearStore`.
- Modify: `.mockery.yaml`: `HomeCalendar`, `LastWornLister`.
- Modify: `internal/transport/http/views/pages/home.templ`:
  - `Home(view HomeView)`.
  - New `templ TodayCard(view HomeView)`.
  - Remove the Total items and Outfits tiles.
- Test: `internal/transport/http/handlers/wardrobe_test.go` (update the `Total Items` assertion), `internal/transport/http/views/pages/home_test.go` (new)

**Interfaces:**
- Consumes: `service.RecentOutfits`, `service.DueForWash` and `service.NotWornSince` (Task 1). `pages.DayCellInput`'s `dayTiles` (PR 2) is used for the 2×2 preview. Export it as `DayTiles` if it's needed from `home.templ`; both files are in `pages`, so no export is needed.
- Produces:
  ```go
  type HomeView struct {
      Today     time.Time
      Day       *service.OutfitDay
      Recent    []service.Outfit
      DueWash   []service.Item
      NotWorn   []service.Item
      Recently  []components.ItemThumbData
  }
  ```

- [ ] **Step 1: Write the failing tests.** `TestUnitTodayCard` is table-driven over `pages.Home(view)`:
  - "planned today" contains the outfit name, the 2×2 tiles, `hx-post="/calendar/days/<today>/worn"` and `Mark as worn`.
  - "worn today" contains the name and `Worn today`, but not `/worn"`.
  - "nothing today" contains `aria-label="Recent outfits"`, a chip with `hx-put="/calendar/days/<today>"` and `hx-vals` for the outfit, and `href="/outfits/new?ai=1"` with the text `Dress with AI`.
  - "no outfits at all" contains `/outfits/new` and doesn't contain `Recent outfits`.
  - Every case contains `id="weather-badge"` (the existing `components.WeatherBadge` loader) and doesn't contain `Total Items`.

  `TestUnitWardrobeHandler_ShowHome`:
  - `GetDay(today)` and `ListRange(today-30, today)` are expected.
  - When `GetDay` errors, the response is still 200 with no Today outfit section, and the error is logged.
- [ ] **Step 2:** Run the tests. They fail.
- [ ] **Step 3: Implement.** Chips and "Mark as worn" use `hx-swap="none"`. The card refreshes itself: wrap it in `<section id="today-card" hx-get="/" hx-select="#today-card" hx-swap="outerHTML" hx-trigger="calendar-day-changed from:body">`. The existing calendar handlers already send `HX-Trigger: calendar-day-changed`. They also return an OOB `DayCell`, which is harmless here because no matching `id` exists on Home.
- [ ] **Step 4:** Run the tests. They pass.
- [ ] **Step 5:** Commit `feat(home): today card with one-tap logging`.

### Task 3: Home "Due for a wash" and "Not worn in 30+ days"

**Files:**
- Modify: `home.templ`: `templ homeItemRow(item service.Item)`, two sections below the Today card and above Recent Items.
- Modify: `internal/transport/http/handlers/wardrobe.go`: `wardrobeFilter` reads `due=1`. `ShowWardrobe` filters to `service.DueForWash(items, len(items))` when it's set.
- Modify: `wardrobe.templ`: when `Filter.Due` is set, show a removable chip "Due for a wash ✕".
- Modify: `internal/service/item.go`: `ItemFilter.Due bool`. `Active()` includes it.
- Test: `home_test.go`, `internal/transport/http/handlers/wardrobe_test.go`

- [ ] **Step 1: Write the failing tests.**
  - `TestUnitHomeLists`:
    - With 2 due items, the output contains the `Due for a wash` heading, both names, `hx-post="/items/<id>/wash"` and `href="/wardrobe?due=1"` with the text `See all`.
    - With 0 due items, it contains no `Due for a wash`.
    - Not-worn rows contain the name, `Never worn` or `Last worn 12 Nov`, and `href="/items/<id>"`.
  - `TestUnitWardrobeHandler_DueFilter`: `?due=1` returns only due items and the chip `Due for a wash`.
- [ ] **Step 2:** Run the tests. They fail.
- [ ] **Step 3: Implement.**
  - Each row is a 40px thumbnail (`ImageURL` or `CategoryEmoji`), then the name, then the action.
  - Mark washed uses `hx-swap="none"`. On success the row is hidden with Alpine (`x-data="{ done: false }"`, `x-show="!done"`, `x-cloak`, `@htmx:after-request="if ($event.detail.successful) done = true"`).
  - `ShowHome` needs `lastWorn`, so call `ListLastWornDates`. On error, log it and hide the section.
- [ ] **Step 4:** Run the tests and `TestUnitThemeTokens`. All pass.
- [ ] **Step 5:** Commit `feat(home): due for a wash and not worn lately`.

### Task 4: Readable quick-action icons on Home

The user reported that the 📷 and 🔗 icons in the Home quick actions are hard to see on the orange chip.

**Files:**
- Modify: `internal/transport/http/views/pages/home.templ`: `quickAction` icon chip.
- Test: `internal/transport/http/views/pages/home_test.go`

- [ ] **Step 1: Write the failing test.** `TestUnitQuickActionIcons` renders `pages.Home(pages.HomeView{})`. The icon chip for `Upload Item` and `Add from link` uses `bg-highlight` (butter) with no `bg-primary`, and the emoji span has `text-2xl`.
- [ ] **Step 2:** Run the test. It fails.
- [ ] **Step 3: Implement.** In `quickAction`, change the chip from `bg-primary` to `bg-highlight` and the emoji from `text-xl` to `text-2xl`. Keep `text-ink` and `border-border`. The orange stays on the primary buttons only, which matches the palette rules (butter is used for sticker tiles).
- [ ] **Step 4:** Run the tests and `TestUnitThemeTokens`. Check light and dark at 390px.
- [ ] **Step 5:** Commit `fix(home): readable quick action icons`.

### Task 5: AI outfit naming

**Files:**
- Modify: `internal/service/ai/client.go`:
  - `const nameOutfitPrompt`.
  - `func (c *AIClient) NameOutfit(ctx context.Context, items []ItemSummary) (OutfitName, error)`.
  - `type OutfitName struct { Name, Description string }`.
  - A parser that reuses the existing `JSON:` or plain-JSON extraction helper.
- Modify: `internal/service/outfit.go`:
  - New `OutfitNamer` interface (`NameOutfit`).
  - `WithNamer(n OutfitNamer) *OutfitService`.
  - `func (s *OutfitService) NameOutfit(ctx context.Context, itemIDs []uuid.UUID) (ai.OutfitName, bool, error)`, where the bool is `true` when AI produced it.
  - `func DefaultOutfitName(items []Item) string`: the rule-based name.
- Modify: `main.go`: `.WithNamer(aiClient)`.
- Modify: `.mockery.yaml`: `OutfitNamer`.
- Modify: `internal/transport/http/handlers/outfit.go`: `OutfitService` gains `NameOutfit`, and a new `func (h *OutfitHandler) NameOutfit(w, r)`.
- Modify: `internal/transport/http/server.go`: `authed.HandleFunc("POST /outfits/name", s.handlers.Outfit.NameOutfit)`.
- Modify: `outfit_builder.templ`: a ✨ button beside the Name input.
- Test: `internal/service/ai/client_test.go`, `internal/service/outfit_test.go`, `internal/transport/http/handlers/outfit_test.go`, `internal/transport/http/views/pages/outfit_builder_test.go`

**Interfaces:**
- Produces:
  - `DefaultOutfitName(items []Item) string` takes the first two items by category order Outerwear, Tops, Dresses, Bottoms, Shoes, Accessories (stable within a category). It returns `"<A> + <B>"`, `"<A>"` for one item and `""` for none. PR 5 reuses this for the empty-name server fallback.
  - The prompt rules: name ≤ 40 chars, 2–5 words, no emoji, no quotes, no brand names. Description ≤ 120 chars, one sentence. Return ONLY `{"name":"…","description":"…"}`.
  - The response is an HTML fragment, not JSON (HTMX-2). It's two OOB elements:
    - `<input id="outfit-name" … value="…" hx-swap-oob="true">`
    - `<textarea id="outfit-description" … hx-swap-oob="true">` **only if** the request's `description` was empty.

    Extract both inputs from the builder into `templ OutfitNameInput(value string, oob bool)` and `templ OutfitDescriptionInput(value string, oob bool)` so the page and the fragment share markup.

- [ ] **Step 1: Write the failing tests.**
  - `TestUnitDefaultOutfitName`: Tops + Outerwear → `"Coat + Tee"` (Outerwear first). One item → its name. None → `""`. Accessories only → the first two accessories.
  - `TestUnitParseOutfitName`: plain JSON, `JSON:`-prefixed, fenced in ```json, and garbage → `ErrUnparsableResponse`. A name over 40 chars is truncated at a word boundary.
  - `TestUnitOutfitService_NameOutfit`:
    - The AI succeeds → `(name, true, nil)`.
    - The AI errors → `(DefaultOutfitName, false, nil)`.
    - No items match the IDs → `ErrNoItemsSelected` (new sentinel).
    - The context timeout is 10s: assert via a mock that checks `ctx.Deadline()` is set.
  - `TestUnitOutfitHandler_NameOutfit`:
    - Form `item_ids=a&item_ids=b` → 200, the body contains `id="outfit-name"`, `hx-swap-oob="true"` and `value="Rainy Commute"`.
    - With an empty `description`, the body also contains `id="outfit-description"`. With a non-empty one, it doesn't.
    - Fallback → 200 plus the `HX-Trigger` toast `Used a simple name`.
    - No `item_ids` → 400 `Pick some items first`.
  - `TestUnitOutfitBuilderNameButton`: the builder contains `hx-post="/outfits/name"`, `hx-include="#selected-items-list input[name='item_ids'], [name='description']"`, `:disabled="selectedItems.length === 0 || naming"` and `aria-label="Name with AI"`.
- [ ] **Step 2:** Run the tests. They fail.
- [ ] **Step 3: Implement.**
  - The button is `type="button"`, `hx-swap="none"`, inside the Name label row and right-aligned. Its text is `✨ Name it` and `Naming…` while loading.
  - Add `naming: false` to the builder's `x-data`. Use `@click="naming = true"` and `@htmx:after-request="naming = false"`.
  - Parse the form like `RateOutfit` does, reusing `nonEmpty` and `rateOutfitRequest`-style validation. If needed, rename `rateOutfitRequest` to `itemIDsRequest` and use it for both.
- [ ] **Step 4:** Run the tests, `task lint` and `TestUnitThemeTokens`. All pass.
- [ ] **Step 5: Manual check** with the dev AI on `/outfits/new`:
  - Select 3 items and press ✨. The Name fills, and so does the Description if it was empty.
  - Stop the AI endpoint (or point `GOTHREADS_AI_BASE_URL` at a closed port). It falls back to `"<A> + <B>"` with the toast.
- [ ] **Step 6:** Commit `feat(outfits): name an outfit with AI`.

### Task 6: Verify, PR, screenshots

- [ ] Run `nix develop -c task generate`. The diff is clean apart from intended files.
- [ ] Run `task lint`, `task unit:tests` and `task integration:tests`. All green.
- [ ] Stop nothing (e2e uses :8081). Run `task e2e:test` for the full suite, because Home and the builder are shared.
- [ ] Seed: plan today's outfit for the seed user, set two items over their wash threshold and leave some items unworn for 30+ days. Rebuild `./tmp/main`, restart it and log in.
- [ ] Take screenshots at light 1440 and 390:
  - Home with the outfit planned today.
  - Home with nothing today (recent chips).
  - `/wardrobe?due=1`.
  - The builder after ✨ has filled the name.

  Review each one.
- [ ] Self-review the diff against this plan. Push `feat/home-today` and run `fj pr create --base feat/calendar-mobile --head feat/home-today`. State in the body that it's stacked on #91 and the base will be retargeted to `main` after #91 merges. Upload the screenshots.
