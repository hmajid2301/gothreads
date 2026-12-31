package e2e

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EPWAShareTargetPhotos(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("pwa-share-photos@example.com"))
	require.NoError(t, page.SetViewportSize(390, 844))

	submitShare(t, page, shareSubmission{
		fields: map[string]any{"title": "Two shirts"},
		files: []playwright.InputFile{
			{Name: "shared-oxford.png", MimeType: "image/png", Buffer: testUploadPNGBytes()},
			{Name: "shared-flannel.png", MimeType: "image/png", Buffer: testUploadPNGBytes()},
		},
	})

	require.NoError(t, expect.Page(page).ToHaveURL(regexp.MustCompile(`/items/new\?shared=1$`)))
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("2 photos shared · analysing now"))
	queueCard := page.Locator("#item-upload-queue-card")
	require.NoError(t, expect.Locator(queueCard).ToContainText("shared-oxford.png"))
	require.NoError(t, expect.Locator(queueCard).ToContainText("shared-flannel.png"))

	feedTop, err := page.Locator("#new-item-uploads").BoundingBox()
	require.NoError(t, err)
	formTop, err := page.Locator("#upload-form").BoundingBox()
	require.NoError(t, err)
	require.Less(t, feedTop.Y, formTop.Y, "the upload feed comes first on mobile after a share")
}

func TestE2EPWAShareTargetLink(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("pwa-share-link@example.com"))

	submitShare(t, page, shareSubmission{
		fields: map[string]any{"title": "Navy chinos", "url": "https://shop.example/navy-chinos"},
	})

	require.NoError(t, expect.Page(page).ToHaveURL(regexp.MustCompile(`/items/new\?url=`)))
	require.NoError(t, expect.Locator(page.Locator("#import-urls")).ToHaveValue("https://shop.example/navy-chinos"))
}

func TestE2EPWAShareTargetRejectsNonImage(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("pwa-share-bad@example.com"))

	submitShare(t, page, shareSubmission{
		files: []playwright.InputFile{{Name: "receipt.png", MimeType: "image/png", Buffer: []byte("not really a photo")}},
	})

	require.NoError(t, expect.Locator(page.GetByRole("heading", playwright.PageGetByRoleOptions{Name: "Couldn't add that"})).ToBeVisible())
	require.NoError(t, expect.Locator(page.GetByRole("alert")).ToContainText("Only JPG, PNG or WebP allowed"))
	require.NoError(t, expect.Locator(page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Add items"})).ToHaveAttribute("href", "/items/new"))
}

func TestE2EPWAShareTargetWithServiceWorker(t *testing.T) {
	t.Parallel()

	page := setupTestWithLoginServiceWorker(t, uniqueEmail("pwa-share-sw@example.com"))
	gotoAndWait(t, page, fmt.Sprintf("%s/", webappURL))
	waitForTrue(t, page, trueWait{
		Expression: `() => 'serviceWorker' in navigator && navigator.serviceWorker.ready.then(() => true)`,
		Timeout:    15000,
		Message:    "service worker did not become ready",
	})
	gotoAndWait(t, page, fmt.Sprintf("%s/", webappURL))
	controlled, err := page.Evaluate(`() => !!navigator.serviceWorker.controller`)
	require.NoError(t, err)
	require.Equal(t, true, controlled, "page is controlled before sharing")

	submitShare(t, page, shareSubmission{
		files: []playwright.InputFile{{Name: "shared-overshirt.png", MimeType: "image/png", Buffer: testUploadPNGBytes()}},
	})

	require.NoError(t, expect.Page(page).ToHaveURL(regexp.MustCompile(`/items/new\?shared=1$`)))
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("1 photo shared · analysing now"))
	require.NoError(t, expect.Locator(page.Locator("#item-upload-queue-card")).ToContainText("shared-overshirt.png"))
	controlled, err = page.Evaluate(`() => !!navigator.serviceWorker.controller`)
	require.NoError(t, err)
	require.Equal(t, true, controlled, "landing page is still controlled by the service worker")
}

type shareSubmission struct {
	fields map[string]any
	files  []playwright.InputFile
}

func submitShare(t *testing.T, page playwright.Page, share shareSubmission) {
	t.Helper()

	if share.fields == nil {
		share.fields = map[string]any{}
	}
	gotoAndWait(t, page, fmt.Sprintf("%s/items/new", webappURL))
	_, err := page.Evaluate(`(fields) => {
		const form = document.createElement("form");
		form.id = "e2e-share";
		form.method = "post";
		form.action = "/share-target";
		form.enctype = "multipart/form-data";
		for (const [name, value] of Object.entries(fields)) {
			const input = document.createElement("input");
			input.type = "hidden";
			input.name = name;
			input.value = value;
			form.append(input);
		}
		const files = document.createElement("input");
		files.type = "file";
		files.name = "files";
		files.multiple = true;
		form.append(files);
		document.body.append(form);
	}`, share.fields)
	require.NoError(t, err)

	if len(share.files) > 0 {
		require.NoError(t, page.Locator("#e2e-share input[type=file]").SetInputFiles(share.files))
	}
	_, err = page.Locator("#e2e-share").Evaluate("(form) => form.submit()", nil)
	require.NoError(t, err)
	require.NoError(t, page.WaitForLoadState(playwright.PageWaitForLoadStateOptions{State: playwright.LoadStateDomcontentloaded}))
}
