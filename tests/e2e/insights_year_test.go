package e2e

import (
	"fmt"
	"net/http"
	"regexp"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestE2EInsightsYear_ChaptersAndSwitcher(t *testing.T) {
	t.Parallel()
	year := seededYearOrSkip(t)

	email := uniqueEmail("insights-year@example.com")
	page := setupTestWithLogin(t, email)
	seedYear(t, email)
	seedYearWeather(t, email)
	logWear(t, email, time.Date(year-1, time.December, 1, 0, 0, 0, 0, time.UTC))
	require.NoError(t, page.SetViewportSize(1440, 900))

	gotoAndWait(t, page, fmt.Sprintf("%s/insights/%d", webappURL, year))

	require.NoError(t, expect.Locator(page.GetByRole("heading", playwright.PageGetByRoleOptions{Level: playwright.Int(1)})).ToContainText(fmt.Sprint(year)))
	tripEnded := time.Now().UTC().After(time.Date(year, time.May, 20, 0, 0, 0, 0, time.UTC))
	chapters := []string{"Days you got dressed", "Your uniform", "Your colour", "Money well worn"}
	if tripEnded {
		chapters = append(chapters, "On the road")
	}
	chapters = append(chapters, "Your weather")
	for i, title := range append(chapters, "Goodbyes", "Next year") {
		eyebrow := fmt.Sprintf("%02d · %s", i+1, title)
		require.NoError(t, expect.Locator(page.GetByText(eyebrow, playwright.PageGetByTextOptions{Exact: playwright.Bool(true)})).ToBeVisible())
	}
	require.NoError(t, expect.Locator(page.Locator("[data-uniform-line]")).ToContainText("Chambray Shirt, Dark Straight Jeans, Brown Work Boots."))
	require.NoError(t, expect.Locator(page.Locator("[data-month-bar]")).ToHaveCount(12))
	require.NoError(t, expect.Locator(page.Locator("#money")).ToContainText(regexp.MustCompile(`average cost per wear, (down|up) from £\d+\.\d\d\.`)))
	require.NoError(t, expect.Locator(page.Locator("#money")).ToContainText("Hardest workers"))
	require.NoError(t, expect.Locator(page.Locator("[data-goodbyes-line]")).ToContainText("1 was worn out, which is the good way to go."))
	require.NoError(t, expect.Locator(page.Locator("#goodbyes")).ToContainText("Worn-out Runners · worn out"))
	if tripEnded {
		require.NoError(t, expect.Locator(page.Locator("[data-road-line]")).ToContainText(regexp.MustCompile(`^\d trips?, \d+ pieces packed, \d+ never worn\.$`)))
		require.NoError(t, expect.Locator(page.Locator("#road")).ToContainText("The Grey Runners came along"))
		require.NoError(t, expect.Locator(page.Locator("[data-resolutions]")).ToContainText("Pack one pair of shoes fewer. You never wore the Grey Runners."))
	}
	rail := page.GetByRole("navigation", playwright.PageGetByRoleOptions{Name: "Chapters"}).Last()
	require.NoError(t, expect.Locator(rail.Locator(`[aria-current="location"]`)).ToContainText("Days you got dressed"))

	for _, title := range []string{"Your colour", "Your weather", "Next year"} {
		require.NoError(t, rail.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: title}).Click())
		require.NoError(t, expect.Locator(rail.Locator(`[aria-current="location"]`)).ToContainText(title))
	}

	years := page.GetByRole("navigation", playwright.PageGetByRoleOptions{Name: "Year"})
	require.NoError(t, years.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: fmt.Sprint(year - 1), Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL(fmt.Sprintf("**/insights/%d", year-1)))
	require.NoError(t, expect.Locator(page.GetByRole("heading", playwright.PageGetByRoleOptions{Level: playwright.Int(1)})).ToHaveText(fmt.Sprintf("%d, threaded", year-1)))
	require.NoError(t, expect.Locator(years.Locator(`[aria-current="page"]`)).ToHaveText(fmt.Sprint(year - 1)))
}

func TestE2EInsightsYear_OutOfRangeIs404(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("insights-year-404@example.com"))

	for _, path := range []string{"/insights/1999", "/insights/abcd", "/insights/20261"} {
		resp, err := page.Goto(fmt.Sprintf("%s%s", webappURL, path))
		require.NoError(t, err)
		assert.Equal(t, http.StatusNotFound, resp.Status(), path)
	}
}

func TestE2EInsightsYear_MobileChapterBar(t *testing.T) {
	t.Parallel()
	year := seededYearOrSkip(t)

	email := uniqueEmail("insights-year-mobile@example.com")
	page := setupTestWithLogin(t, email)
	seedYear(t, email)
	require.NoError(t, page.SetViewportSize(390, 844))
	gotoAndWait(t, page, fmt.Sprintf("%s/insights/%d", webappURL, year))

	bar := page.Locator("[data-chapter-bar]")
	require.NoError(t, expect.Locator(bar).ToBeVisible())
	require.NoError(t, page.Locator("#colour").ScrollIntoViewIfNeeded())
	require.NoError(t, expect.Locator(bar.Locator(`[aria-current="location"]`)).ToHaveAttribute("aria-label", "03 · Your colour"))

	result, err := page.Evaluate(`async () => {
		await document.fonts.ready;
		const bar = document.querySelector('[data-chapter-bar]').getBoundingClientRect();
		const heatmap = document.querySelector('[data-heatmap]');
		const { scrollWidth, clientWidth } = document.documentElement;
		return {
			scrolled: window.scrollY > 0, barTop: bar.top, barBottom: bar.bottom,
			barInView: bar.top >= 0 && bar.bottom <= 160,
			heatmapScrolls: heatmap.scrollWidth > heatmap.clientWidth,
			pageFits: scrollWidth <= clientWidth,
		};
	}`)
	require.NoError(t, err)
	layout, ok := result.(map[string]any)
	require.True(t, ok, "unexpected layout result: %v", result)
	assert.Equal(t, true, layout["scrolled"], "scrolled down the page")
	assert.Equal(t, true, layout["barInView"], "the chapter bar sticks under the header: %v", layout)
	assert.Equal(t, true, layout["heatmapScrolls"], "the heatmap scrolls inside its slab")
	assert.Equal(t, true, layout["pageFits"], "no page-level horizontal overflow")
}

func TestE2EInsightsYear_LinkFromInsights(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("insights-year-link@example.com")
	page := setupTestWithLogin(t, email)
	seedYear(t, email)
	require.NoError(t, page.SetViewportSize(1440, 900))
	gotoAndWait(t, page, fmt.Sprintf("%s/insights", webappURL))

	link := page.GetByRole("link", playwright.PageGetByRoleOptions{Name: regexp.MustCompile(`^Your \d{4}(, threaded| so far) →$`)})
	require.NoError(t, expect.Locator(link).ToBeVisible())
	if month := time.Now().Month(); month == time.December || month == time.January {
		require.NoError(t, expect.Locator(link).ToHaveClass(regexp.MustCompile(`\bbg-highlight\b`)))
	} else {
		require.NoError(t, expect.Locator(link).Not().ToHaveClass(regexp.MustCompile(`\bbg-highlight\b`)))
	}

	require.NoError(t, link.Click())
	require.NoError(t, page.WaitForURL(regexp.MustCompile(`/insights/\d{4}$`)))
	require.NoError(t, expect.Locator(page.GetByText("01 · Days you got dressed")).ToBeVisible())
}

func TestE2EInsightsYear_WeatherChapter(t *testing.T) {
	t.Parallel()
	year := seededYearOrSkip(t)

	email := uniqueEmail("insights-year-weather@example.com")
	page := setupTestWithLogin(t, email)
	seedYear(t, email)
	seedYearWeather(t, email)
	require.NoError(t, page.SetViewportSize(1440, 900))
	gotoAndWait(t, page, fmt.Sprintf("%s/insights/%d", webappURL, year))

	chapter := page.Locator("#weather")
	require.NoError(t, expect.Locator(chapter).ToHaveClass(regexp.MustCompile(`\bbg-info\b.*\btext-ink\b`)))
	require.NoError(t, expect.Locator(chapter.Locator("[data-weather-line]")).ToHaveText(regexp.MustCompile(`^You’re a −?\d+° man\.$`)))
	require.NoError(t, expect.Locator(chapter).ToContainText(regexp.MustCompile(`−?\d+°C was the median daily high on days you logged a wear\.`)))
	require.NoError(t, expect.Locator(chapter.Locator("[data-weather-coverage]")).ToHaveText(regexp.MustCompile(`^Weather for (\d+) of (\d+) logged days\.$`)))
	require.NoError(t, expect.Locator(chapter).ToContainText(regexp.MustCompile(`Coldest logged day\s*−?\d+°C · \d{1,2} [A-Z][a-z]{2}`)))
	require.NoError(t, expect.Locator(chapter).ToContainText(regexp.MustCompile(`Wet days\s*\d+ of \d+`)))
	require.NoError(t, expect.Locator(chapter).ToContainText("Some past days use your saved home location."))
	require.NoError(t, expect.Locator(chapter.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Weather data: Open-Meteo"})).ToHaveAttribute("href", "https://open-meteo.com/"))

	coverage, err := chapter.Locator("[data-weather-coverage]").TextContent()
	require.NoError(t, err)
	var covered, logged int
	_, err = fmt.Sscanf(coverage, "Weather for %d of %d logged days.", &covered, &logged)
	require.NoError(t, err)
	assert.Less(t, covered, logged, "the seeded February gap leaves logged days without weather")

	rail := page.GetByRole("navigation", playwright.PageGetByRoleOptions{Name: "Chapters"}).Last()
	require.NoError(t, rail.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Your weather"}).Click())
	require.NoError(t, expect.Locator(rail.Locator(`[aria-current="location"]`)).ToContainText("Your weather"))

	setUnits(t, email, "imperial")
	gotoAndWait(t, page, fmt.Sprintf("%s/insights/%d", webappURL, year))
	require.NoError(t, expect.Locator(chapter).ToContainText(regexp.MustCompile(`−?\d+°F was the median daily high`)))
	require.NoError(t, expect.Locator(chapter.Locator("[data-weather-coverage]")).ToHaveText(coverage), "a units switch only changes the display")

	require.NoError(t, page.SetViewportSize(390, 844))
	gotoAndWait(t, page, fmt.Sprintf("%s/insights/%d", webappURL, year))
	bar := page.Locator("[data-chapter-bar]")
	require.NoError(t, expect.Locator(bar.Locator(`a[href="#weather"]`)).ToHaveAttribute("aria-label", regexp.MustCompile(`^\d{2} · Your weather$`)))
}

func TestE2EInsightsYear_WeatherNeedsThreeDays(t *testing.T) {
	t.Parallel()
	year := seededYearOrSkip(t)

	email := uniqueEmail("insights-year-weather-sparse@example.com")
	page := setupTestWithLogin(t, email)
	seedYear(t, email)
	seedWeatherOnLoggedDays(t, email, 2)
	require.NoError(t, page.SetViewportSize(390, 844))
	gotoAndWait(t, page, fmt.Sprintf("%s/insights/%d", webappURL, year))

	require.NoError(t, expect.Locator(page.Locator("[data-chapter-bar]")).ToBeVisible())
	require.NoError(t, expect.Locator(page.Locator("#weather")).ToHaveCount(0))
	require.NoError(t, expect.Locator(page.Locator(`a[href="#weather"]`)).ToHaveCount(0))
	require.NoError(t, expect.Locator(page.GetByText("Open-Meteo")).ToHaveCount(0))

	seedWeatherOnLoggedDays(t, email, 3)
	gotoAndWait(t, page, fmt.Sprintf("%s/insights/%d", webappURL, year))
	require.NoError(t, expect.Locator(page.Locator("[data-chapter-bar] a[href=\"#weather\"]")).ToHaveCount(1))
	require.NoError(t, expect.Locator(page.Locator("[data-weather-line]")).ToHaveText("You’re a 9° man."))
	require.NoError(t, expect.Locator(page.Locator("[data-weather-coverage]")).ToContainText("Weather for 3 of "))
}

func seededYearOrSkip(t *testing.T) int {
	t.Helper()
	now := time.Now().UTC()
	if now.YearDay() < 15 {
		t.Skip("the seeded year needs a couple of weeks of wears")
	}
	return now.Year()
}
