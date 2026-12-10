package e2e

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EPWA_ManifestInstallable(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, "pwa-manifest@example.com")
	gotoAndWait(t, page, webappURL)

	href, err := page.Locator(`link[rel="manifest"]`).GetAttribute("href")
	require.NoError(t, err)
	require.Equal(t, "/static/manifest.webmanifest", href)

	res, err := page.Request().Get(fmt.Sprintf("%s%s", webappURL, href))
	require.NoError(t, err)
	require.Equal(t, 200, res.Status())
	require.Contains(t, res.Headers()["content-type"], "application/manifest+json")

	var manifest struct {
		Icons []struct {
			Src string `json:"src"`
		} `json:"icons"`
	}
	body, err := res.Body()
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(body, &manifest))
	require.NotEmpty(t, manifest.Icons)

	for _, icon := range manifest.Icons {
		iconRes, err := page.Request().Get(fmt.Sprintf("%s%s", webappURL, icon.Src), playwright.APIRequestContextGetOptions{})
		require.NoError(t, err)
		require.Equal(t, 200, iconRes.Status(), icon.Src)
		require.Equal(t, "image/png", iconRes.Headers()["content-type"], icon.Src)
	}
}
