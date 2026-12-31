package e2e

import (
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/transport/http/views/pages"
)

func TestE2ECalendar_LateSummaryDoesNotReplaceNewWeek(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("calendar-summary-race@example.com"))
	week := pages.WeekGrid(pinNow(t, page).AddDate(0, 0, 7))[0]
	next := week.AddDate(0, 0, 7)
	gotoAndWait(t, page, webappURL+pages.CalendarDayLink(week))
	waitForCalendarIdle(t, page)
	fill := page.Locator("#calendar-fill button[hx-post]")
	oldFill := fmt.Sprintf("/calendar/fill?date=%s", week.Format(time.DateOnly))
	newFill := fmt.Sprintf("/calendar/fill?date=%s", next.Format(time.DateOnly))
	require.NoError(t, expect.Locator(fill).ToHaveAttribute("hx-post", oldFill))

	requested := holdCalendarRequest(t, page, fmt.Sprintf("**/calendar/summary?date=%s&day=%s", week.Format(time.DateOnly), week.Format(time.DateOnly)))
	_, err := page.Evaluate(`() => {
		document.body.addEventListener('htmx:beforeRequest', ({detail}) => {
			if (detail.pathInfo.requestPath.startsWith('/calendar/summary?')) {
				detail.xhr.addEventListener('loadend', () => { window.summaryFinished = true; });
			}
		});
		htmx.trigger(document.body, 'calendar-day-changed');
	}`)
	require.NoError(t, err)
	delayed := heldCalendarRequest(t, requested)
	response, err := delayed.Fetch()
	require.NoError(t, err)
	require.Equal(t, 200, response.Status())

	require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Next week"}).Click())
	require.NoError(t, expect.Locator(fill).ToHaveAttribute("hx-post", newFill))
	waitForCalendarIdle(t, page)
	_, err = page.Evaluate(`() => {
		window.liveSummary = document.getElementById('calendar-summary');
		window.liveGopher = document.getElementById('calendar-gopher');
	}`)
	require.NoError(t, err)

	// Playwright may reject fulfillment if HTMX already canceled the request.
	if err := delayed.Fulfill(playwright.RouteFulfillOptions{Response: response}); err != nil {
		require.NotEmpty(t, delayed.Request().Failure(), "failed to release summary: %v", err)
	}
	_, err = page.WaitForFunction(`() => window.summaryFinished === true`, nil)
	require.NoError(t, err)
	sameSummary, err := page.Evaluate(`() => window.liveSummary === document.getElementById('calendar-summary')`)
	require.NoError(t, err)
	assert.Equal(t, true, sameSummary, "late response replaced the live summary")
	sameGopher, err := page.Evaluate(`() => window.liveGopher === document.getElementById('calendar-gopher')`)
	require.NoError(t, err)
	assert.Equal(t, true, sameGopher, "late response replaced the live gopher")
	require.NoError(t, expect.Locator(page.Locator("#calendar-gopher")).ToHaveAttribute("data-calendar-day", next.Format(time.DateOnly)))
	post, err := fill.GetAttribute("hx-post")
	require.NoError(t, err)
	assert.Equal(t, newFill, post, "late response restored the previous week's Fill action")
}

func TestE2ECalendar_FillCompletesAfterSelection(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name        string
		offset      int
		stallSettle bool
	}{
		{name: "filled date", offset: 0},
		{name: "immediately after page swap", offset: 0, stallSettle: true},
		{name: "unfilled date", offset: 2},
		{name: "another week", offset: 7},
	} {
		t.Run(tt.name, func(t *testing.T) {
			page := setupTestWithLogin(t, uniqueEmail("calendar-fill-race@example.com"))
			const outfit = "Spring Layers"
			createItemViaAPI(t, page, "Fill Race Shirt", "Tops")
			createOutfitViaUI(t, page, outfit, "Fill Race Shirt")
			monday := pages.WeekGrid(pinNow(t, page).AddDate(0, 0, 7))[0]
			selected := monday.AddDate(0, 0, tt.offset)
			gotoAndWait(t, page, webappURL+pages.CalendarDayLink(monday.AddDate(0, 0, 1)))
			waitForCalendarIdle(t, page)

			fill := page.Locator("#calendar-fill button[hx-post]")
			require.NoError(t, expect.Locator(fill).ToHaveAccessibleName("Fill 7 empty days"))
			requested := holdCalendarRequest(t, page, "**/calendar/fill?date=*")
			require.NoError(t, fill.Click())
			delayed := heldCalendarRequest(t, requested)
			if tt.stallSettle {
				holdDeferredCalendarSettle(t, page)
			}

			if tt.offset == 7 {
				require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Next week"}).Click())
			} else {
				require.NoError(t, page.Locator("#"+dayButtonID(selected)).Click())
			}
			title := page.Locator("#day-editor-title")
			require.NoError(t, expect.Locator(page.Locator("#"+dayButtonID(selected))).ToHaveAttribute("aria-current", "date"))
			if !tt.stallSettle {
				require.NoError(t, expect.Locator(title).ToHaveText(selected.Format("Monday 2 January")))
				waitForCalendarIdle(t, page)
			}
			require.NoError(t, expect.Locator(dayEntries(dayPanel(page))).ToHaveCount(0))
			_, err := page.Evaluate(`() => {
				window.fillEditorReads = [];
				document.body.addEventListener('htmx:beforeRequest', ({detail}) => {
					const path = detail.pathInfo.requestPath;
					if (/^\/calendar\/days\/[^/]+\/edit/.test(path)) window.fillEditorReads.push(path);
				});
			}`)
			require.NoError(t, err)

			response, err := delayed.Fetch()
			require.NoError(t, err)
			require.Equal(t, 200, response.Status())
			require.NoError(t, delayed.Fulfill(playwright.RouteFulfillOptions{Response: response}))
			require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Planned 1 empty days"))
			if tt.stallSettle {
				_, err := page.Evaluate(`() => window.finishCalendarSettle?.()`)
				require.NoError(t, err)
			}
			waitForCalendarIdle(t, page)

			if tt.offset < 7 {
				require.NoError(t, expect.Locator(calendarCell(page, monday).Locator("[data-week-outfit]")).ToContainText(outfit))
				require.NoError(t, expect.Locator(fill).ToHaveAccessibleName("Fill 6 empty days"))
			} else {
				require.NoError(t, expect.Locator(fill).ToHaveAccessibleName("Fill 7 empty days"))
			}
			if tt.offset == 0 {
				require.NoError(t, expect.Locator(dayEntries(dayPanel(page))).ToContainText(outfit))
			} else {
				require.NoError(t, expect.Locator(dayEntries(dayPanel(page))).ToHaveCount(0))
				reads, err := page.Evaluate(`() => window.fillEditorReads.length`)
				require.NoError(t, err)
				assert.EqualValues(t, 0, reads, "Fill refreshed an unaffected editor")
			}
			require.NoError(t, expect.Locator(title).ToHaveText(selected.Format("Monday 2 January")))
			require.NoError(t, expect.Locator(page.Locator("#"+dayButtonID(selected))).ToHaveAttribute("aria-current", "date"))
		})
	}
}

func TestE2ECalendar_StaleSelectionAfterFill(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name              string
		summaryBeforeSwap bool
	}{
		{name: "summary applied before swap", summaryBeforeSwap: true},
		{name: "summary released after swap"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			page := setupTestWithLogin(t, uniqueEmail("calendar-stale-selection@example.com"))
			const outfit = "Spring Layers"
			createItemViaAPI(t, page, "Fill Race Shirt", "Tops")
			createOutfitViaUI(t, page, outfit, "Fill Race Shirt")
			monday := pages.WeekGrid(pinNow(t, page).AddDate(0, 0, 7))[0]
			gotoAndWait(t, page, webappURL+pages.CalendarDayLink(monday.AddDate(0, 0, 1)))
			waitForCalendarIdle(t, page)

			fill := page.Locator("#calendar-fill button[hx-post]")
			preview := calendarCell(page, monday).Locator("[data-week-outfit]")
			month := page.Locator(fmt.Sprintf("#calendar-month [data-month-day='%s'] [data-day-status]", monday.Format(time.DateOnly)))
			require.NoError(t, expect.Locator(fill).ToHaveAccessibleName("Fill 7 empty days"))
			require.NoError(t, expect.Locator(month).ToHaveAttribute("data-day-status", ""))

			selectionRequested := holdCalendarRequest(t, page, "**"+pages.CalendarDayLink(monday))
			summaryRequested := holdCalendarRequest(t, page, "**/calendar/summary?date=*")
			selected := page.Locator("#" + dayButtonID(monday))
			require.NoError(t, selected.Click())
			selection := heldCalendarRequest(t, selectionRequested)
			stale, err := selection.Fetch()
			require.NoError(t, err)
			require.Equal(t, 200, stale.Status())
			body, err := stale.Text()
			require.NoError(t, err)
			require.Contains(t, body, "Fill 7 empty days")
			require.NotContains(t, body, "data-week-outfit")
			require.NotContains(t, body, `data-day-status="planned"`)

			require.NoError(t, fill.Click())
			require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Planned 1 empty days"))
			summary := heldCalendarRequest(t, summaryRequested)
			fresh, err := summary.Fetch()
			require.NoError(t, err)
			require.Equal(t, 200, fresh.Status())
			body, err = fresh.Text()
			require.NoError(t, err)
			require.Contains(t, body, "Fill 6 empty days")
			require.NoError(t, expect.Locator(preview).ToContainText(outfit))
			require.NoError(t, expect.Locator(month).ToHaveAttribute("data-day-status", "planned"))
			// Let the outgoing preview reads settle without waiting for the two held requests.
			_, err = page.WaitForFunction(`() => !document.querySelector(
				'[hx-target="#calendar-grid"].htmx-request, #calendar-grid.htmx-settling, #calendar-month:is(.htmx-request, .htmx-settling)'
			)`, nil)
			require.NoError(t, err)

			if tt.summaryBeforeSwap {
				require.NoError(t, summary.Fulfill(playwright.RouteFulfillOptions{Response: fresh}))
				require.NoError(t, expect.Locator(fill).ToHaveAccessibleName("Fill 6 empty days"))
			} else {
				require.NoError(t, expect.Locator(fill).ToHaveAccessibleName("Fill 7 empty days"))
			}
			require.NoError(t, selection.Fulfill(playwright.RouteFulfillOptions{Response: stale}))
			require.NoError(t, expect.Locator(selected).ToHaveAttribute("aria-current", "date"))
			if !tt.summaryBeforeSwap {
				// The old page may already have canceled its summary request.
				if err := summary.Fulfill(playwright.RouteFulfillOptions{Response: fresh}); err != nil {
					require.NotEmpty(t, summary.Request().Failure(), "failed to release summary: %v", err)
				}
			}

			require.NoError(t, expect.Locator(page.Locator("#day-editor")).ToHaveCount(1))
			require.NoError(t, expect.Locator(page.Locator("#day-editor-title")).ToHaveText(monday.Format("Monday 2 January")))
			require.NoError(t, expect.Locator(dayEntries(dayPanel(page))).ToContainText(outfit))
			assert.NoError(t, expect.Locator(fill).ToHaveAccessibleName("Fill 6 empty days"))
			assert.NoError(t, expect.Locator(page.Locator("#calendar-summary")).ToContainText("6 empty days to plan"))
			assert.NoError(t, expect.Locator(preview).ToContainText(outfit))
			assert.NoError(t, expect.Locator(month).ToHaveAttribute("data-day-status", "planned"))
		})
	}
}

func holdDeferredCalendarSettle(t *testing.T, page playwright.Page) {
	t.Helper()
	// HTMX initializes the inserted page during settle, after afterSwap fires.
	_, err := page.Evaluate(`() => {
		document.body.addEventListener('htmx:afterSwap', function holdSettle({target}) {
			if (target.id !== 'calendar-page') return;
			document.body.removeEventListener('htmx:afterSwap', holdSettle);
			const schedule = window.setTimeout;
			window.setTimeout = (callback, delay, ...args) => {
				if (delay !== htmx.config.defaultSettleDelay) return schedule(callback, delay, ...args);
				window.setTimeout = schedule;
				window.finishCalendarSettle = () => callback(...args);
				return 0;
			};
			queueMicrotask(() => { window.setTimeout = schedule; });
		});
	}`)
	require.NoError(t, err)
}

func holdCalendarRequest(t *testing.T, page playwright.Page, pattern string) <-chan playwright.Route {
	t.Helper()
	requested := make(chan playwright.Route, 1)
	var held atomic.Bool
	require.NoError(t, page.Route(pattern, func(route playwright.Route) {
		if held.Swap(true) {
			assert.NoError(t, route.Continue())
			return
		}
		requested <- route
	}))
	return requested
}

func heldCalendarRequest(t *testing.T, requested <-chan playwright.Route) playwright.Route {
	t.Helper()
	select {
	case route := <-requested:
		return route
	case <-time.After(5 * time.Second):
		t.Fatal("calendar request did not reach the hold point")
		return nil
	}
}
