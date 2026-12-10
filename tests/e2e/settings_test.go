package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2ESettings_WeatherLocation(t *testing.T) {
	page := setupTestWithLogin(t, "settings-location@example.com")
	setupSmockerMocks(t, "docker/smocker/geocoding.yaml")

	gotoAndWait(t, page, fmt.Sprintf("%s/settings", webappURL))
	waitForAlpine(t, page)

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

	require.NoError(t, location.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Clear"}).Click())
	require.NoError(t, expect.Locator(location).ToContainText("No location set"))
}

func mustCount(t *testing.T, l playwright.Locator) int {
	t.Helper()

	n, err := l.Count()
	require.NoError(t, err)
	return n
}

func TestE2ESettings_ExportData(t *testing.T) {
	t.Parallel()

	tag := uuid.Must(uuid.NewV7()).String()[:8]
	page := setupTestWithLogin(t, fmt.Sprintf("settings-export-%s@example.com", tag))
	itemName := "Export Tee " + tag
	createItemViaAPI(t, page, itemName, "Tops")

	gotoAndWait(t, page, fmt.Sprintf("%s/settings", webappURL))
	download, err := page.ExpectDownload(func() error {
		return page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Download my data"}).Click()
	})
	require.NoError(t, err)
	require.Regexp(t, `^gothreads-export-\d{4}-\d{2}-\d{2}\.json$`, download.SuggestedFilename())

	path, err := download.Path()
	require.NoError(t, err)
	raw, err := os.ReadFile(path)
	require.NoError(t, err)

	var export struct {
		Version int `json:"version"`
		Items   []struct {
			Name string `json:"name"`
		} `json:"items"`
	}
	require.NoError(t, json.Unmarshal(raw, &export))
	require.Equal(t, 1, export.Version)
	require.Len(t, export.Items, 1)
	require.Equal(t, itemName, export.Items[0].Name)
}

func TestE2ESettings_DeleteAccount(t *testing.T) {
	t.Parallel()

	tag := uuid.Must(uuid.NewV7()).String()[:8]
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
