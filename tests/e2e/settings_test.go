package e2e

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2ESettings_WeatherLocation(t *testing.T) {
	t.Parallel()
	page := setupTestWithLogin(t, uniqueEmail("settings-location@example.com"))
	setupSmockerMocks(t, "docker/smocker/geocoding.yaml")

	gotoAndWait(t, page, fmt.Sprintf("%s/settings", webappURL))
	waitForAlpine(t, page)
	expandSettingsRow(t, page, "weather")

	location := page.Locator("#weather-location")
	city := page.GetByLabel("City")
	save := page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Save location"})

	if clear := location.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Clear"}); mustCount(t, clear) > 0 {
		require.NoError(t, clear.Click())
	}
	require.NoError(t, expect.Locator(location).ToContainText("No location set"))

	require.NoError(t, city.Fill("Nowhereville"))
	require.NoError(t, save.Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("couldn't find that place"))
	require.NoError(t, expect.Locator(location).ToContainText("No location set"))

	require.NoError(t, city.Fill("London"))
	require.NoError(t, save.Click())
	require.NoError(t, expect.Locator(location).ToContainText("London, England, United Kingdom"))
	require.NoError(t, expect.Locator(city).ToHaveValue(""))

	gotoAndWait(t, page, fmt.Sprintf("%s/settings", webappURL))
	require.NoError(t, expect.Locator(location).ToContainText("London, England, United Kingdom"))
	expandSettingsRow(t, page, "weather")

	require.NoError(t, location.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Clear"}).Click())
	require.NoError(t, expect.Locator(location).ToContainText("No location set"))
}

func TestE2ESettings_LaundryThreshold(t *testing.T) {
	t.Parallel()

	tag := uuid.Must(uuid.NewV4()).String()[:8]
	page := setupTestWithLogin(t, fmt.Sprintf("settings-laundry-%s@example.com", tag))
	itemName := "Laundry Tee " + tag
	createItemViaAPI(t, page, itemName, "Tops")

	gotoAndWait(t, page, fmt.Sprintf("%s/settings", webappURL))
	waitForAlpine(t, page)
	expandSettingsRow(t, page, "laundry")

	threshold := page.GetByLabel("Wears per wash")
	require.NoError(t, expect.Locator(threshold).ToHaveValue("5"))
	require.NoError(t, threshold.Fill("9"))
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Per category"}).Click())
	require.NoError(t, page.GetByLabel("Tops", playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)}).Fill("2"))
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Done"}).Click())
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Save thresholds"}).Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Laundry thresholds saved"))

	gotoAndWait(t, page, fmt.Sprintf("%s/settings", webappURL))
	require.NoError(t, expect.Locator(page.GetByLabel("Wears per wash")).ToHaveValue("9"))
	require.NoError(t, expect.Locator(page.GetByLabel("Tops", playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)})).ToHaveValue("2"))
	require.NoError(t, expect.Locator(page.GetByLabel("Bottoms", playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)})).ToHaveValue(""))

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	href, err := page.Locator(fmt.Sprintf("#wardrobe-grid a[href*='/items/']:has-text('%s')", itemName)).First().GetAttribute("href")
	require.NoError(t, err)
	gotoAndWait(t, page, webappURL+href)
	waitForAlpine(t, page)

	wearBtn := page.Locator("button:has-text('Wear today')")
	require.NoError(t, wearBtn.Click())
	require.NoError(t, expect.Locator(page.Locator("#wear-count")).ToHaveText("once"))
	logWearOn(t, page, href, time.Now().UTC().AddDate(0, 0, -1))

	gotoAndWait(t, page, webappURL+href)
	require.NoError(t, expect.Locator(page.Locator("#wear-count")).ToHaveText("twice"))
	require.NoError(t, expect.Locator(page.Locator("#laundry-status")).ToContainText("Due a wash"))
}

func mustCount(t *testing.T, l playwright.Locator) int {
	t.Helper()

	n, err := l.Count()
	require.NoError(t, err)
	return n
}

func expandSettingsRow(t *testing.T, page playwright.Page, id string) {
	t.Helper()

	require.NoError(t, page.Locator("#"+id+" summary").Click())
}

func TestE2ESettings_ExportData(t *testing.T) {
	t.Parallel()

	tag := uuid.Must(uuid.NewV4()).String()[:8]
	page := setupTestWithLogin(t, uniqueEmail("settings-export@example.com"))
	itemName := "Export Tee " + tag
	createItemViaAPI(t, page, itemName, "Tops")

	gotoAndWait(t, page, fmt.Sprintf("%s/settings", webappURL))
	download, err := page.ExpectDownload(func() error {
		return page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Download (zip with photos)"}).Click()
	})
	require.NoError(t, err)
	require.Regexp(t, `^gothreads-export-\d{4}-\d{2}-\d{2}\.zip$`, download.SuggestedFilename())

	path, err := download.Path()
	require.NoError(t, err)
	zr, err := zip.OpenReader(path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = zr.Close() })
	require.NotEmpty(t, zr.File)
	last := zr.File[len(zr.File)-1]
	require.Equal(t, "export.json", last.Name)
	rc, err := last.Open()
	require.NoError(t, err)
	raw, err := io.ReadAll(rc)
	require.NoError(t, err)
	require.NoError(t, rc.Close())

	var export struct {
		Version int `json:"version"`
		Items   []struct {
			Name string `json:"name"`
		} `json:"items"`
	}
	require.NoError(t, json.Unmarshal(raw, &export))
	require.Equal(t, 4, export.Version)
	require.Len(t, export.Items, 1)
	require.Equal(t, itemName, export.Items[0].Name)
}

func TestE2ESettings_DeleteAccount(t *testing.T) {
	t.Parallel()

	tag := uuid.Must(uuid.NewV4()).String()[:8]
	email := fmt.Sprintf("settings-delete-%s@example.com", tag)
	page := setupTestWithLogin(t, email)
	itemName := "Doomed Tee " + tag
	createItemViaAPI(t, page, itemName, "Tops")

	gotoAndWait(t, page, fmt.Sprintf("%s/settings", webappURL))
	waitForAlpine(t, page)

	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Delete account"}).Click())
	dialog := page.GetByRole("dialog")
	require.NoError(t, expect.Locator(dialog).ToContainText("fresh, empty account"))

	confirm := dialog.GetByLabel("to confirm")
	submit := dialog.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Delete my account"})
	require.NoError(t, confirm.Fill("wrong@example.com"))
	require.NoError(t, expect.Locator(submit).ToBeDisabled())

	require.NoError(t, confirm.Fill(email))
	require.NoError(t, expect.Locator(submit).ToBeEnabled())
	require.NoError(t, submit.Click())

	require.NoError(t, page.WaitForURL(fmt.Sprintf("%s/login", webappURL)))

	interactiveLogin(t, page, email)
	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	require.NoError(t, expect.Locator(page.Locator("body")).Not().ToContainText(itemName))
}
