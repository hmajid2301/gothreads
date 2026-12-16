package e2e

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"
)

func TestE2EWardrobe(t *testing.T) {
	t.Parallel()

	t.Run("EmptyState", func(t *testing.T) {
		t.Parallel()

		page := setupTestWithLogin(t, "wardrobe-empty@example.com")

		gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))

		err := expect.Locator(page.Locator("body")).ToContainText("Your wardrobe is empty")
		require.NoError(t, err)

		uploadBtn := page.Locator("button:has-text('Upload First Item')")
		count, err := uploadBtn.Count()
		require.NoError(t, err)
		require.Equal(t, 1, count)
	})

	t.Run("OpenUploadModal", func(t *testing.T) {
		t.Parallel()

		page := setupTestWithLogin(t, "wardrobe-modal@example.com")

		gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))

		addBtn := page.Locator("button:has-text('+ Add Item')")
		require.NoError(t, addBtn.First().Click())

		modal := page.Locator("form[hx-post='/items/upload']")
		require.NoError(t, expect.Locator(modal).ToBeVisible())
	})

	t.Run("ModalClosesOnCancel", func(t *testing.T) {
		t.Parallel()

		page := setupTestWithLogin(t, "wardrobe-cancel@example.com")

		gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))

		addBtn := page.Locator("button:has-text('+ Add Item')")
		require.NoError(t, addBtn.First().Click())

		modal := page.Locator("form[hx-post='/items/upload']")
		require.NoError(t, expect.Locator(modal).ToBeVisible())

		cancelBtn := page.Locator("button:has-text('Cancel')")
		require.NoError(t, cancelBtn.Click())

		require.NoError(t, expect.Locator(modal).ToBeHidden())
	})

	t.Run("ModalClosesOnEscape", func(t *testing.T) {
		t.Parallel()

		page := setupTestWithLogin(t, "wardrobe-escape@example.com")

		gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))

		addBtn := page.Locator("button:has-text('+ Add Item')")
		require.NoError(t, addBtn.First().Click())

		modal := page.Locator("form[hx-post='/items/upload']")
		require.NoError(t, expect.Locator(modal).ToBeVisible())

		require.NoError(t, page.Keyboard().Press("Escape"))

		require.NoError(t, expect.Locator(modal).ToBeHidden())
	})

	t.Run("FilterChipsRender", func(t *testing.T) {
		t.Parallel()

		page := setupTestWithLogin(t, "wardrobe-filters@example.com")

		createItemViaAPI(t, page, "Test Tee", "Tops")
		gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
		openGridView(t, page)

		topsChip := page.Locator("#wardrobe-filters label:has-text('Tops')")
		require.NoError(t, expect.Locator(topsChip).ToBeVisible())

		allChip := page.Locator("#wardrobe-filters label:has-text('All')")
		require.NoError(t, expect.Locator(allChip).ToBeVisible())
	})

	t.Run("FilterChipsFilterGrid", func(t *testing.T) {
		t.Parallel()

		page := setupTestWithLogin(t, "wardrobe-filter-grid@example.com")

		suffix := uuid.Must(uuid.NewV4()).String()[:8]
		teeName := fmt.Sprintf("Filter Tee %s", suffix)
		jeansName := fmt.Sprintf("Filter Jeans %s", suffix)
		createItemViaAPI(t, page, teeName, "Tops")
		createItemViaAPI(t, page, jeansName, "Bottoms")
		gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
		openGridView(t, page)

		tee := page.Locator(fmt.Sprintf("#wardrobe-grid a[href*='/items/']:has-text('%s')", teeName))
		jeans := page.Locator(fmt.Sprintf("#wardrobe-grid a[href*='/items/']:has-text('%s')", jeansName))

		require.NoError(t, page.Locator("#wardrobe-filters label:has-text('Tops')").Click())
		require.NoError(t, expect.Locator(jeans).ToHaveCount(0))
		require.NoError(t, expect.Locator(tee).ToBeVisible())

		require.NoError(t, page.Locator("#wardrobe-filters label:has-text('All')").Click())
		require.NoError(t, expect.Locator(jeans).ToBeVisible())
		require.NoError(t, expect.Locator(tee).ToBeVisible())
	})

	t.Run("TakePhotoFillsUpload", func(t *testing.T) {
		t.Parallel()

		page := setupTestWithLogin(t, "wardrobe-camera@example.com")

		gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
		require.NoError(t, page.Locator("button:has-text('+ Add Item')").First().Click())

		camera := page.Locator("input[type='file'][capture='environment']")
		require.NoError(t, camera.SetInputFiles([]playwright.InputFile{
			{Name: "camera.png", MimeType: "image/png", Buffer: testUploadPNGBytes()},
		}))

		require.NoError(t, expect.Locator(page.Locator("#upload-form").GetByText("camera.png")).ToBeVisible())
		count, err := page.Locator("input[type='file'][name='image']").Evaluate("el => el.files.length", nil)
		require.NoError(t, err)
		require.EqualValues(t, 1, count)
	})

	t.Run("QueuesMultipleUploads", func(t *testing.T) {
		t.Parallel()

		page := setupTestWithLogin(t, "wardrobe-uploads@example.com")

		gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))

		addBtn := page.Locator("button:has-text('+ Add Item')")
		require.NoError(t, addBtn.First().Click())

		fileInput := page.Locator("input[type='file'][name='image']")
		require.NoError(t, fileInput.SetInputFiles([]playwright.InputFile{
			{Name: "upload-1.png", MimeType: "image/png", Buffer: testUploadPNGBytes()},
			{Name: "upload-2.png", MimeType: "image/png", Buffer: testUploadPNGBytes()},
		}))
		require.NoError(t, expect.Locator(page.Locator("text=2 photos selected")).ToBeVisible())

		submit := page.Locator("button:has-text('AI Analyse')")
		require.NoError(t, submit.Click())

		queuePanel := page.Locator("#item-upload-queue-panel")
		require.NoError(t, expect.Locator(queuePanel).ToContainText("Uploads"))
		require.NoError(t, expect.Locator(queuePanel).ToContainText("upload-1.png"))
		require.NoError(t, expect.Locator(queuePanel).ToContainText("upload-2.png"))

		modal := page.Locator("form[hx-post='/items/upload']")
		require.NoError(t, expect.Locator(modal).ToBeHidden())
	})
}

func testUploadPNGBytes() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 256, 256))
	for y := range 256 {
		for x := range 256 {
			img.Set(x, y, color.RGBA{R: uint8(x * 8), G: uint8(y * 8), B: 200, A: 255})
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic(err)
	}

	return buf.Bytes()
}
