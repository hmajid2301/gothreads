package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EAuth_CrossUserIsolation(t *testing.T) {
	t.Parallel()

	t.Run("UserBCannotSeeUserAItem", func(t *testing.T) {
		t.Parallel()

		pageA := setupTestWithLogin(t, uniqueEmail("auth-isolate-a@example.com"))

		itemName := "Secret Jacket Auth A"
		createItemViaAPI(t, pageA, itemName, "Outerwear")

		gotoAndWait(t, pageA, fmt.Sprintf("%s/wardrobe", webappURL))
		require.NoError(t, expect.Locator(pageA.Locator("body")).ToContainText(itemName))

		itemLink := pageA.Locator(fmt.Sprintf("#wardrobe-grid a[href*='/items/']:has-text('%s')", itemName))
		href, err := itemLink.First().GetAttribute("href")
		require.NoError(t, err)
		itemURL := webappURL + href

		pageB := setupSecondUser(t, uniqueEmail("auth-isolate-b@example.com"))
		gotoAndWait(t, pageB, fmt.Sprintf("%s/wardrobe", webappURL))

		require.NoError(t, expect.Locator(pageB.Locator("body")).Not().ToContainText(itemName))

		resp, err := pageB.Goto(itemURL, playwright.PageGotoOptions{
			WaitUntil: playwright.WaitUntilStateDomcontentloaded,
		})
		require.NoError(t, err)
		require.Equal(t, http.StatusNotFound, resp.Status())

		require.NoError(t, expect.Locator(pageB.Locator("body")).Not().ToContainText(itemName))
	})

	t.Run("UserASeesOnlyOwnItems", func(t *testing.T) {
		t.Parallel()

		pageA := setupTestWithLogin(t, uniqueEmail("auth-list-a@example.com"))

		itemNameA := "Alice Dress Auth"
		createItemViaAPI(t, pageA, itemNameA, "Dresses")

		pageB := setupSecondUser(t, uniqueEmail("auth-list-b@example.com"))

		itemNameB := "Bob Shoes Auth"
		createItemViaAPI(t, pageB, itemNameB, "Shoes")

		gotoAndWait(t, pageA, fmt.Sprintf("%s/wardrobe", webappURL))
		require.NoError(t, expect.Locator(pageA.Locator("body")).ToContainText(itemNameA))
		require.NoError(t, expect.Locator(pageA.Locator("body")).Not().ToContainText(itemNameB))

		gotoAndWait(t, pageB, fmt.Sprintf("%s/wardrobe", webappURL))
		require.NoError(t, expect.Locator(pageB.Locator("body")).ToContainText(itemNameB))
		require.NoError(t, expect.Locator(pageB.Locator("body")).Not().ToContainText(itemNameA))
	})
}

func createItemViaAPI(t *testing.T, page playwright.Page, name, category string) {
	t.Helper()
	createItemWithBrandViaAPI(t, page, itemSeed{Name: name, Category: category})
}

type itemSeed struct {
	Name     string `json:"name"`
	Category string `json:"category"`
	Brand    string `json:"brand,omitempty"`
	Color    string `json:"color,omitempty"`
	Price    string `json:"price,omitempty"`
	Currency string `json:"currency,omitempty"`
}

func createItemWithBrandViaAPI(t *testing.T, page playwright.Page, item itemSeed) {
	t.Helper()

	cookies, err := page.Context().Cookies()
	require.NoError(t, err)

	var accessToken string
	for _, c := range cookies {
		if c.Name == "access_token" {
			accessToken = c.Value
			break
		}
	}
	require.NotEmpty(t, accessToken, "expected access_token cookie")

	body, err := json.Marshal(item)
	require.NoError(t, err)
	js := fmt.Sprintf(`async () => {
		const resp = await fetch('%s/items', {
			method: 'POST',
			headers: { 'Content-Type': 'application/json' },
			body: %q
		});
		return resp.status;
	}`, webappURL, body)

	result, err := page.Evaluate(js)
	require.NoError(t, err)

	var status int
	switch v := result.(type) {
	case float64:
		status = int(v)
	case int:
		status = v
	default:
		t.Fatalf("unexpected type %T from page.Evaluate", result)
	}
	require.Equal(t, 201, status, "expected 201 from POST /items")
}
