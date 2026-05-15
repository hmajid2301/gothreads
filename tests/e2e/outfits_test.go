package e2e

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestE2EOutfits(t *testing.T) {
	t.Parallel()

	t.Run("EmptyState", func(t *testing.T) {
		t.Parallel()

		page := setupTestWithLogin(t, "outfits-empty@example.com")

		gotoAndWait(t, page, fmt.Sprintf("%s/outfits", webappURL))

		err := expect.Locator(page.Locator("body")).ToContainText("No outfits yet")
		require.NoError(t, err)

		buildBtn := page.Locator("a:has-text('Build First Outfit')")
		count, err := buildBtn.Count()
		require.NoError(t, err)
		require.Equal(t, 1, count)
	})

	t.Run("OutfitBuilderPageWithItems", func(t *testing.T) {
		t.Parallel()

		page := setupTestWithLogin(t, "outfits-builder@example.com")

		gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new", webappURL))

		require.NoError(t, expect.Locator(page.Locator("body")).ToContainText("Build Outfit"))
	})

	t.Run("OutfitsListShowsNav", func(t *testing.T) {
		t.Parallel()

		page := setupTestWithLogin(t, "outfits-nav@example.com")

		gotoAndWait(t, page, webappURL)

		outfitsLink := page.Locator("a:has-text('Outfits')")
		count, err := outfitsLink.Count()
		require.NoError(t, err)
		require.GreaterOrEqual(t, count, 1)

		require.NoError(t, outfitsLink.First().Click())

		require.NoError(t, expect.Page(page).ToHaveURL(fmt.Sprintf("%s/outfits", webappURL)))
	})
}

func TestE2EOutfits_RateOutfitWithSmocker(t *testing.T) {
	page := setupTestWithLogin(t, "outfits-rate-smocker@example.com")
	setupSmockerMocks(t, "docker/smocker/outfit_rating_success.yaml")
	createItemViaAPI(t, page, "Rating Blue Shirt", "Tops")

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new", webappURL))

	itemButton := page.Locator("button:has-text('Rating Blue Shirt')")
	require.NoError(t, expect.Locator(itemButton).ToBeVisible())
	require.NoError(t, itemButton.Click())
	require.NoError(t, expect.Locator(page.Locator("#selected-items-list")).ToContainText("Rating Blue Shirt"))

	rateButton := page.Locator("button:has-text('Rate This Outfit')")
	require.NoError(t, expect.Locator(rateButton).ToBeVisible())
	require.NoError(t, rateButton.Click())

	rating := page.Locator("#rating-result")
	require.NoError(t, expect.Locator(rating).ToContainText("AI Outfit Rating"))
	require.NoError(t, expect.Locator(rating).ToContainText("8"))
	require.NoError(t, expect.Locator(rating).ToContainText("Smocker says this is a balanced outfit."))
	require.NoError(t, expect.Locator(rating).ToContainText("Strong color harmony"))
	require.NoError(t, expect.Locator(rating).ToContainText("Add a textured accessory"))
}

func TestE2EOutfits_RateOutfitSmockerError(t *testing.T) {
	page := setupTestWithLogin(t, "outfits-rate-error@example.com")
	setupSmockerMocks(t, "docker/smocker/outfit_rating_error.yaml")
	createItemViaAPI(t, page, "Rating Error Shirt", "Tops")

	gotoAndWait(t, page, fmt.Sprintf("%s/outfits/new", webappURL))

	itemButton := page.Locator("button:has-text('Rating Error Shirt')")
	require.NoError(t, expect.Locator(itemButton).ToBeVisible())
	require.NoError(t, itemButton.Click())
	require.NoError(t, expect.Locator(page.Locator("#selected-items-list")).ToContainText("Rating Error Shirt"))

	rateButton := page.Locator("button:has-text('Rate This Outfit')")
	require.NoError(t, expect.Locator(rateButton).ToBeVisible())
	require.NoError(t, rateButton.Click())

	require.NoError(t, expect.Locator(page.Locator("#rating-result")).ToContainText("AI rating unavailable"))
}

func setupSmockerMocks(t *testing.T, path string) {
	t.Helper()

	body, err := os.ReadFile(testdataPath("..", path))
	require.NoError(t, err)

	url := fmt.Sprintf("%s/mocks?reset=true", smockerAdminURL())
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, strings.NewReader(string(body)))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/x-yaml")

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	respBody, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, resp.StatusCode, "smocker register response: %s", string(respBody))
}

func smockerAdminURL() string {
	host := os.Getenv("GOTHREADS_SMOCKER_HOST")
	if host == "" {
		host = "localhost"
	}
	return fmt.Sprintf("http://%s:9025", host)
}
