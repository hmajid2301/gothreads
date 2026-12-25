package e2e

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2ENetCost_RepairAndSale(t *testing.T) {
	t.Parallel()

	suffix := uuid.Must(uuid.NewV4()).String()[:8]
	jacket, tee := fmt.Sprintf("Net Jacket %s", suffix), fmt.Sprintf("Everyday Tee %s", suffix)
	page := setupTestWithLogin(t, uniqueEmail("net-cost@example.com"))
	require.NoError(t, page.SetViewportSize(1440, 1000))
	createItemWithBrandViaAPI(t, page, itemSeed{Name: jacket, Category: "Outerwear", Price: "80.00", Currency: "GBP"})
	createItemWithBrandViaAPI(t, page, itemSeed{Name: tee, Category: "Tops", Price: "20.00", Currency: "GBP"})
	jacketHref, teeHref := itemHref(t, page, jacket), itemHref(t, page, tee)
	logWears(t, page, jacketHref, 10)
	logWears(t, page, teeHref, 2)

	openRepairsTab(t, page, jacketHref)
	logDoneRepair(t, page, "25", "GBP")
	netCost := page.Locator("#item-net-cost")
	require.NoError(t, expect.Locator(netCost).ToHaveText("Price £80 + repairs £25 = net £105 · £10.50/wear"))
	require.NoError(t, expect.Locator(page.Locator("#wear-per-wear")).ToContainText("£10.50"))

	dialog := openArchiveDialog(t, page, "Archive")
	require.NoError(t, archiveChip(dialog, "Sold").Click())
	require.NoError(t, dialog.Locator(`input[name="amount"]`).Fill("30"))
	require.NoError(t, dialog.Locator(`input[name="left_on"]`).Fill(time.Now().UTC().Format(time.DateOnly)))
	require.NoError(t, dialog.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Archive", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL(webappURL+"/wardrobe"))

	gotoAndWait(t, page, webappURL+jacketHref)
	require.NoError(t, expect.Locator(netCost).ToHaveText("Price £80 + repairs £25 − sold £30 = net £75 · £7.50/wear"))

	gotoAndWait(t, page, webappURL+"/insights/stats?range=30d")
	require.NoError(t, expect.Locator(page.Locator("[data-money-subline]")).ToContainText("£125 spent · £30 recovered"))
	left := page.Locator("[data-leaving-recent]").Filter(playwright.LocatorFilterOptions{HasText: jacket})
	require.NoError(t, expect.Locator(left).ToContainText("net £75 · £7.50/wear"))
	require.NoError(t, expect.Locator(page.Locator("#leaving")).ToContainText("Left this period"))
	require.NoError(t, expect.Locator(page.Locator("#cost-per-wear")).ToContainText(tee))
	require.NoError(t, expect.Locator(page.Locator("#cost-per-wear")).Not().ToContainText(jacket))
}

func TestE2ENetCost_ProfitIsPaidOff(t *testing.T) {
	t.Parallel()

	coat := fmt.Sprintf("Flipped Coat %s", uuid.Must(uuid.NewV4()).String()[:8])
	page := setupTestWithLogin(t, uniqueEmail("net-cost-profit@example.com"))
	require.NoError(t, page.SetViewportSize(1440, 1000))
	createItemWithBrandViaAPI(t, page, itemSeed{Name: coat, Category: "Outerwear", Price: "30.00", Currency: "GBP"})
	href := itemHref(t, page, coat)
	logWears(t, page, href, 3)

	gotoAndWait(t, page, webappURL+href)
	dialog := openArchiveDialog(t, page, "Archive")
	require.NoError(t, archiveChip(dialog, "Sold").Click())
	require.NoError(t, dialog.Locator(`input[name="amount"]`).Fill("45"))
	require.NoError(t, dialog.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Archive", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL(webappURL+"/wardrobe"))

	gotoAndWait(t, page, webappURL+href)
	require.NoError(t, expect.Locator(page.Locator("#item-net-cost")).ToContainText("net −£15 (profit) · £0.00/wear"))
	require.NoError(t, expect.Locator(page.Locator("#wear-per-wear[data-paid-off]")).ToContainText("£0.00 a wear, and it's paid itself off."))
}

func TestE2ENetCost_OtherCurrencyRepair(t *testing.T) {
	t.Parallel()

	boots := fmt.Sprintf("Euro Boots %s", uuid.Must(uuid.NewV4()).String()[:8])
	page := setupTestWithLogin(t, uniqueEmail("net-cost-eur@example.com"))
	require.NoError(t, page.SetViewportSize(1440, 1000))
	createItemWithBrandViaAPI(t, page, itemSeed{Name: boots, Category: "Shoes", Price: "80.00", Currency: "GBP"})
	href := itemHref(t, page, boots)
	logWears(t, page, href, 4)

	openRepairsTab(t, page, href)
	logDoneRepair(t, page, "12", "EUR")
	require.NoError(t, expect.Locator(page.Locator("#item-net-cost [data-net-excluded]")).ToHaveText("1 repair in EUR not included"))

	gotoAndWait(t, page, webappURL+"/insights/stats?range=30d")
	row := page.Locator("[data-cost-per-wear-row]").Filter(playwright.LocatorFilterOptions{HasText: boots}).First()
	require.NoError(t, expect.Locator(row.Locator("[data-net-excluded]")).ToHaveAttribute("title", "1 repair in EUR not included"))
}

func logWears(t *testing.T, page playwright.Page, itemHref string, n int) {
	t.Helper()

	for i := range n {
		resp, err := page.Request().Post(fmt.Sprintf("%s%s/wear", webappURL, itemHref), playwright.APIRequestContextPostOptions{
			Data: map[string]string{"worn_on": time.Now().UTC().AddDate(0, 0, -i).Format(time.DateOnly)},
		})
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, resp.Status())
	}
}

func logDoneRepair(t *testing.T, page playwright.Page, cost, currency string) {
	t.Helper()

	modal := openRepairModal(t, page, "Already done")
	require.NoError(t, modal.GetByText("Repair", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(true)}).Click())
	require.NoError(t, modal.Locator(`input[name="description"]`).Fill("Replace the zip"))
	require.NoError(t, modal.Locator(`input[name="cost"]`).Fill(cost))
	_, err := modal.Locator(`select[name="currency"]`).SelectOption(playwright.SelectOptionValues{Values: playwright.StringSlice(currency)})
	require.NoError(t, err)
	require.NoError(t, modal.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Save", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Repair logged"))
}
