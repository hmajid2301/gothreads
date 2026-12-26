package e2e

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"os"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EImport_ReplacesWardrobe(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("import-replace@example.com")
	page := setupTestWithLogin(t, email)
	seedUser(t, email)
	exported := downloadExport(t, page)
	extra := "Extra Tee " + uuid.Must(uuid.NewV4()).String()[:8]
	createItemViaAPI(t, page, extra, "Tops")

	uploadImport(t, page, exported)
	summary := page.Locator("#import-summary")
	require.NoError(t, expect.Locator(summary).ToContainText("Ready to import"))
	require.NoError(t, expect.Locator(summary).ToContainText("Export version 4"))
	require.NoError(t, expect.Locator(summary.Locator("dd").First()).Not().ToHaveText("0"))

	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Remove file"}).Click())
	require.NoError(t, expect.Locator(summary).ToHaveCount(0))

	uploadImport(t, page, exported)
	replaceWardrobe(t, page)

	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Wardrobe replaced from your import"))
	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	require.NoError(t, expect.Locator(page.Locator("#wardrobe-grid")).ToContainText("Rust Bomber Jacket"))
	require.NoError(t, expect.Locator(page.Locator("#wardrobe-grid")).Not().ToContainText(extra))
}

func TestE2EImport_RejectsUnsafeZip(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("import-unsafe@example.com"))
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range map[string]string{"export.json": `{"version": 4}`, "../evil.sh": "rm -rf /"} {
		f, err := zw.Create(name)
		require.NoError(t, err)
		_, err = f.Write([]byte(body))
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())

	uploadImport(t, page, buf.Bytes())

	summary := page.Locator("#import-summary")
	require.NoError(t, expect.Locator(summary).ToContainText("This file can't be imported"))
	require.NoError(t, expect.Locator(summary).ToContainText("Unsafe file name"))
	require.NoError(t, expect.Locator(summary.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Replace my wardrobe"})).ToHaveCount(0))
}

func TestE2EImport_DownloadBackup(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("import-backup@example.com"))
	kept := "Kept Tee " + uuid.Must(uuid.NewV4()).String()[:8]
	createItemViaAPI(t, page, kept, "Tops")
	exported := downloadExport(t, page)
	doomed := "Doomed Tee " + uuid.Must(uuid.NewV4()).String()[:8]
	createItemViaAPI(t, page, doomed, "Tops")

	uploadImport(t, page, exported)
	replaceWardrobe(t, page)
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Wardrobe replaced from your import"))

	gotoAndWait(t, page, fmt.Sprintf("%s/settings#data", webappURL))
	download, err := page.ExpectDownload(func() error {
		return page.Locator("#data").GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Download", Exact: playwright.Bool(true)}).Click()
	})
	require.NoError(t, err)
	require.Regexp(t, `^gothreads-backup-\d{4}-\d{2}-\d{2}\.zip$`, download.SuggestedFilename())
	path, err := download.Path()
	require.NoError(t, err)
	require.Contains(t, exportJSON(t, path), doomed, "the backup holds the wardrobe from before the import")
}

func TestE2EImport_DropsFile(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("import-drop@example.com"))
	gotoAndWait(t, page, fmt.Sprintf("%s/settings#data", webappURL))
	waitForAlpine(t, page)
	label := page.Locator("#data form label")

	_, err := label.Evaluate(`label => {
		const dataTransfer = new DataTransfer();
		dataTransfer.items.add(new File(['zip'], '<shirt>.zip', { type: 'application/zip' }));
		label.dispatchEvent(new DragEvent('drop', { bubbles: true, cancelable: true, dataTransfer }));
	}`, nil)
	require.NoError(t, err)

	require.NoError(t, expect.Locator(page.GetByText("<shirt>.zip", playwright.PageGetByTextOptions{Exact: playwright.Bool(true)})).ToBeVisible())
	require.NoError(t, expect.Locator(page.GetByText("3 bytes", playwright.PageGetByTextOptions{Exact: playwright.Bool(true)})).ToBeVisible())
	require.NoError(t, expect.Locator(page.Locator(`#data input[type="file"]`)).ToHaveValue(`C:\fakepath\<shirt>.zip`))
	require.NoError(t, expect.Locator(page.Locator("#import-summary")).ToHaveCount(0))
}

func downloadExport(t *testing.T, page playwright.Page) []byte {
	t.Helper()

	gotoAndWait(t, page, fmt.Sprintf("%s/settings", webappURL))
	download, err := page.ExpectDownload(func() error {
		return page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Download (zip with photos)"}).Click()
	})
	require.NoError(t, err)
	path, err := download.Path()
	require.NoError(t, err)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return data
}

func uploadImport(t *testing.T, page playwright.Page, data []byte) {
	t.Helper()

	gotoAndWait(t, page, fmt.Sprintf("%s/settings#data", webappURL))
	waitForAlpine(t, page)
	form := page.Locator(`#data form[hx-post="/settings/import"]`)
	input := form.Locator(`input[type="file"]`)
	picker := form.GetByText("Drop an export ZIP here or choose a file")
	review := form.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Review import →", IncludeHidden: playwright.Bool(true)})
	remove := form.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Remove file"})
	fileName := form.GetByText("gothreads-export.zip", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(true)})
	files := []playwright.InputFile{{Name: "gothreads-export.zip", MimeType: "application/zip", Buffer: data}}

	require.NoError(t, expect.Locator(picker).ToBeVisible())
	require.NoError(t, expect.Locator(review).ToBeHidden())
	require.NoError(t, input.SetInputFiles(files))
	require.NoError(t, expect.Locator(fileName).ToBeVisible())
	require.NoError(t, expect.Locator(form.GetByText(fmt.Sprintf("%d bytes", len(data)))).ToBeVisible())
	require.NoError(t, expect.Locator(review).ToBeVisible())
	require.NoError(t, expect.Locator(picker).ToBeHidden())

	require.NoError(t, remove.Click())
	require.NoError(t, expect.Locator(picker).ToBeVisible())
	require.NoError(t, expect.Locator(review).ToBeHidden())
	require.NoError(t, expect.Locator(input).ToHaveValue(""))
	require.NoError(t, input.SetInputFiles(files))
	require.NoError(t, expect.Locator(fileName).ToBeVisible())

	require.NoError(t, review.Click())
	require.NoError(t, expect.Locator(page.Locator("#import-summary")).ToBeVisible())
}

func replaceWardrobe(t *testing.T, page playwright.Page) {
	t.Helper()

	summary := page.Locator("#import-summary")
	confirm := summary.GetByLabel("to confirm")
	submit := summary.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Replace my wardrobe"})
	require.NoError(t, confirm.Fill("replace"))
	require.NoError(t, expect.Locator(submit).ToBeDisabled())
	require.NoError(t, confirm.Fill("REPLACE"))
	require.NoError(t, submit.Click())
	require.NoError(t, page.WaitForURL("**/settings#data", playwright.PageWaitForURLOptions{Timeout: playwright.Float(120_000)}))
}

func exportJSON(t *testing.T, path string) string {
	t.Helper()

	zr, err := zip.OpenReader(path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = zr.Close() })
	for _, f := range zr.File {
		if f.Name != "export.json" {
			continue
		}
		rc, err := f.Open()
		require.NoError(t, err)
		raw, err := io.ReadAll(rc)
		require.NoError(t, err)
		require.NoError(t, rc.Close())
		return string(raw)
	}
	require.Fail(t, "no export.json in the zip")
	return ""
}
