# Calendar week rail (3b)

## Goal

Make the week easy to scan by outfit and keep an individual day's actions close to its clothes. Replace the short week strip and tall sidebar without creating a new calendar mode.

## Approaches

- Keep the current strip and move the day pane below it. This keeps the layout compact but still separates a day from its outfits.
- Use the original Rail with a separate night shelf. This aligns night outfits across days but leaves gaps and splits each day's outfits across the page.
- Use revised Rail **3b**, with outfit grids inside each day and the gopher preview. This is the selected approach. Keep the desktop layout, but order the phone view around outfits first.

## Layout and behavior

**Desktop:** Put the full mini month, selected-day gopher, Plan ahead, and trip forecast above the rail as in 3b. Hang seven day columns from the rail. The selected column expands in place; the other six still show their outfit previews. Use quiet headers and compact grids. Show the main outfit first and other outfits below it in the same column, not on a shared night shelf. Keep garment photos, day badges, trip and weather context, and existing warning and outfit actions. Make the hanger decoration independent of selection semantics: an active day still reads as selected without relying on its orange hanger.

**Phone:** Put the week controls, day selector, and selected day's outfits and actions first. The gopher sits immediately below that outfit section, followed by the mini month, Plan ahead, and forecast. Keep all seven dates reachable without horizontal page overflow. Do not make somebody scroll past the planning cards to change an outfit. Keep keyboard and screen-reader navigation consistent with the usable order.

**Mini month:** Keep the full month grid and the visible-week and today highlights. Make the tiny circles under dates noticeably larger: aim for a 12 px mark in the existing row without making the dates or click targets smaller. Use distinct worn, planned and attention styles (not colour alone), with consistent legend and accessible date/status labels. Empty days have no visible status circle.

**Gopher:** Reuse the dressed-gopher view with the selected day's persisted main outfit, not a suggested outfit. Distinguish an empty day from an outfit the gopher cannot depict. Do not show a previous day's clothes while a different day is selected. Reuse existing weather variants when data is available.

**Plan ahead:** Show up to the next three dates without an outfit, from today through the existing 16-day forecast window, regardless of the week being browsed. Include dates even when weather is unavailable. Reuse exact-date suggestions for dates already covered by the existing visible-week suggestions; offer Pick outfit alone for other dates. Confirm the target date in the existing planning flow. Keep trip links and leave scheduling and packing rules unchanged.

## Scope and implementation notes

- Keep current calendar week/month URLs and `date`/`day` deep links. Reuse `DayPane` as the single live editor for the selected date; don't duplicate controls or IDs between breakpoints. Use server-rendered templ, Tailwind tokens and only declarative Alpine for local interaction.
- Date selection and outfit mutations must keep the rail, editor, gopher, mini month and Plan ahead consistent. Planning or undoing an off-week entry refreshes the affected displays without replacing the editor or shifting the selected date.
- Reuse the existing month-grid status data and dressed gopher. Render day previews from the existing day entries and their ordered outfit items; keep photo fallbacks and existing planned/worn/unconfirmed distinctions.
- Preserve main-outfit selection, warnings, occasion filters and actions, date navigation, trip links and empty-day actions. Do not change trip summary rows, packing, or the outfit data model for the redesign.
- This is not a drag-and-drop planner or a new recommendation algorithm. The raw mockup's design notes, sample URLs and toggles are not product controls.

## Verification

- Test a selected day with multiple outfits, an unplanned day, and month markers for worn/planned/attention/empty days. Verify week navigation, date-correct suggestions, missing weather, and planning then undoing an off-week outfit while another day stays selected.
- Cover the responsive order at phone width, selection and existing mutations, light/dark token contrast, keyboard operation and no page overflow. Capture populated app screenshots at 1440 px light mode and 390 px.
- Run `task lint`, `task unit:tests`, and `task integration:tests` with `CGO_ENABLED=0`.
