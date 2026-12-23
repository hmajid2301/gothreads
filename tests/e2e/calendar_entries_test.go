package e2e

import (
	"fmt"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2ECalendar_MultipleEntriesPerDay(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("calendar-entries@example.com"))
	createItemViaAPI(t, page, "Entries Oxford", "Tops")
	createItemViaAPI(t, page, "Entries Joggers", "Bottoms")
	createItemViaAPI(t, page, "Entries Pyjamas", "Tops")
	createOutfitViaUI(t, page, "Office Oxford", "Entries Oxford")
	createOutfitViaUI(t, page, "Sofa Joggers", "Entries Joggers")
	createOutfitViaUI(t, page, "Night In", "Entries Pyjamas")

	day := time.Now().UTC().AddDate(0, 0, -1)
	gotoAndWait(t, page, fmt.Sprintf("%s/calendar?month=%s", webappURL, day.Format("2006-01")))
	waitForAlpine(t, page)
	cell := page.Locator(fmt.Sprintf("#day-%s", day.Format(time.DateOnly)))
	dialog := page.GetByRole("dialog")
	entries := dialog.GetByRole("region", playwright.LocatorGetByRoleOptions{Name: "Outfits for this day"})

	launcher := cell.Locator("button").First()
	require.NoError(t, launcher.Click())
	pickOutfit(t, dialog, "Office Oxford")
	require.NoError(t, dialog.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Log wear", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(dialog).ToBeHidden())
	require.NoError(t, expect.Locator(launcher).ToContainText("Office Oxford"))

	require.NoError(t, launcher.Click())
	require.NoError(t, dialog.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "+ Add another outfit"}).Click())
	addEntry(t, dialog, "Sofa Joggers", "Lounging")
	require.NoError(t, expect.Locator(entries).ToContainText("Sofa Joggers"))
	requireFocusInDialog(t, page)
	require.NoError(t, dialog.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "+ Add outfit"}).Click())
	addEntry(t, dialog, "Night In", "Sleep")
	require.NoError(t, expect.Locator(entries).ToContainText("Night In"))
	require.NoError(t, expect.Locator(dialog).ToBeVisible())
	require.NoError(t, expect.Locator(entries.Locator("> div")).ToHaveCount(3))
	require.NoError(t, expect.Locator(cell).ToContainText("+2"))

	require.NoError(t, entries.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Change Sofa Joggers"}).Click())
	label := dialog.GetByRole("textbox", playwright.LocatorGetByRoleOptions{Name: "Label (optional)"})
	require.NoError(t, expect.Locator(label).ToHaveValue("Lounging"))
	require.NoError(t, expect.Locator(dialog.GetByRole("heading", playwright.LocatorGetByRoleOptions{Name: "Editing Sofa Joggers"})).ToBeFocused())
	require.NoError(t, label.Fill("Gaming"))
	require.NoError(t, dialog.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Save outfit"}).Press("Enter"))
	require.NoError(t, expect.Locator(entries).ToContainText("Gaming"))
	requireFocusInDialog(t, page)
	occasion := dialog.GetByRole("checkbox", playwright.LocatorGetByRoleOptions{Name: "Gaming night"})
	newOccasion := dialog.GetByRole("textbox", playwright.LocatorGetByRoleOptions{Name: "New occasion"})
	require.NoError(t, newOccasion.Fill("Gaming night"))
	require.NoError(t, newOccasion.Press("Enter"))
	require.NoError(t, expect.Locator(occasion).ToBeChecked())
	require.NotContains(t, page.URL(), "new=")
	require.NoError(t, occasion.Press("Space"))
	require.NoError(t, expect.Locator(occasion).Not().ToBeChecked())
	// Toggling auto-saves and re-renders the editor out of band, so focus settles on the editor heading rather than the detached checkbox.
	require.NoError(t, expect.Locator(dialog.GetByRole("heading", playwright.LocatorGetByRoleOptions{Name: "Editing Sofa Joggers"})).ToBeFocused())
	require.NoError(t, dialog.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Clear"}).Click())
	require.NoError(t, expect.Locator(entries.Locator("> div")).ToHaveCount(2))
	require.NoError(t, expect.Locator(entries).ToContainText("Office Oxford"))
	require.NoError(t, expect.Locator(entries).ToContainText("Sleep"))
	require.NoError(t, expect.Locator(cell).ToContainText("+1"))
	requireFocusInDialog(t, page)
	require.NoError(t, expect.Locator(dialog).ToBeVisible())
}

func addEntry(t *testing.T, dialog playwright.Locator, name, label string) {
	t.Helper()

	pickOutfit(t, dialog, name)
	require.NoError(t, dialog.GetByRole("textbox", playwright.LocatorGetByRoleOptions{Name: "Label (optional)"}).Fill(label))
	require.NoError(t, dialog.Locator("form button[type=submit]").Click())
}

func pickOutfit(t *testing.T, dialog playwright.Locator, name string) {
	t.Helper()

	require.NoError(t, dialog.GetByRole("listitem").Filter(playwright.LocatorFilterOptions{HasText: name}).GetByRole("button").Click())
}

func requireFocusInDialog(t *testing.T, page playwright.Page) {
	t.Helper()

	require.Eventually(t, func() bool {
		inside, err := page.Evaluate(`() => !!document.activeElement?.closest("dialog[open]")`)
		return err == nil && inside == true
	}, 5*time.Second, 50*time.Millisecond, "focus left the open calendar drawer")
}
