package e2e

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	jobprocessors "gothreads/internal/jobs/processors"
	"gothreads/internal/seed"
	"gothreads/internal/service"
	"gothreads/internal/store/queue"
)

const analyzeChambrayMock = `
- request:
    method: POST
    path: /v1/chat/completions
    body:
      matcher: ShouldContainSubstring
      value: Look at this clothing item. Tell me
  response:
    status: 200
    headers:
      Content-Type: application/json
    body: >
      {"id":"chatcmpl-visual","object":"chat.completion","model":"test-vision","choices":[{"index":0,"message":{"role":"assistant","content":"{\"name\":\"Mystery Blue Shirt\",\"description\":\"\",\"category\":\"Tops\",\"color\":\"Blue\",\"color_swatch\":\"Blue\",\"brand\":\"\",\"tags\":[],\"materials\":[],\"care_instructions\":[],\"formality\":\"casual\"}"},"finish_reason":"stop"}]}
`

func TestE2EVisualSimilarItems(t *testing.T) {
	t.Parallel()
	base := visualURL(t)
	email := uniqueEmail("visual-similar@example.com")
	page := setupVisualLogin(t, base, email)
	ids := seedEmbeddedItems(t, email, "cat-tee", "chambray", "white-tee")

	gotoAndWait(t, page, fmt.Sprintf("%s/items/%s", base, ids["cat-tee"]))
	require.NoError(t, page.Locator("#item-similar").ScrollIntoViewIfNeeded())

	similar := page.Locator("#item-similar")
	require.NoError(t, expect.Locator(similar.GetByRole("heading", playwright.LocatorGetByRoleOptions{Name: "Looks similar"})).ToBeVisible())
	require.NoError(t, expect.Locator(similar.GetByText("Chambray Shirt")).ToBeVisible())
	require.NoError(t, expect.Locator(similar.GetByText("Graphic Cat Tee")).ToHaveCount(0))
}

func TestE2EVisualDuplicateUpload(t *testing.T) {
	t.Parallel()
	base := visualURL(t)
	email := uniqueEmail("visual-duplicate@example.com")
	page := setupVisualLogin(t, base, email)
	ids := seedEmbeddedItems(t, email, "chambray")
	registerSmockerMocks(t, analyzeChambrayMock)

	gotoAndWait(t, page, fmt.Sprintf("%s/items/new", base))
	// Keep the photo as uploaded so a local rembg can't change it; CI has no rembg.
	_, err := page.Evaluate(`() => document.querySelector("#upload-form input[name='remove_background']")?.remove()`, nil)
	require.NoError(t, err)
	require.NoError(t, page.Locator("input[type='file'][name='image']").SetInputFiles([]playwright.InputFile{
		{Name: "chambray.jpg", MimeType: "image/jpeg", Buffer: seedPhoto(t, "chambray.jpg")},
	}))
	require.NoError(t, page.Locator("#upload-form button[type=submit]").Click())
	draftID := awaitDraft(t, email)

	gotoAndWait(t, page, fmt.Sprintf("%s/items/%s", base, draftID))
	banner := page.Locator("#item-duplicates")
	require.NoError(t, expect.Locator(banner).ToContainText("Looks like your Chambray Shirt", playwright.LocatorAssertionsToContainTextOptions{Timeout: playwright.Float(40000)}))
	require.NoError(t, banner.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Mark as copy"}).Click())
	require.NoError(t, expect.Locator(banner).ToContainText("Marked as a copy of Chambray Shirt"))
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Marked as a copy"))

	gotoAndWait(t, page, fmt.Sprintf("%s/items/%s", base, ids["chambray"]))
	require.NoError(t, expect.Locator(page.Locator("section[aria-label='Copies']")).ToContainText("Copies · 2"))
}

func TestE2EVisualSearchByPhoto(t *testing.T) {
	t.Parallel()
	base := visualURL(t)
	email := uniqueEmail("visual-photo@example.com")
	page := setupVisualLogin(t, base, email)
	seedEmbeddedItems(t, email, "chambray", "boots")

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", base))
	require.NoError(t, page.Locator("header button:has-text('Search')").Click())
	palette := page.Locator("#global-search")
	require.NoError(t, palette.Locator("input[type='file'][name='photo']").SetInputFiles([]playwright.InputFile{
		{Name: "shop.jpg", MimeType: "image/jpeg", Buffer: seedPhoto(t, "chambray.jpg")},
	}))

	results := palette.Locator("[data-photo-results]")
	require.NoError(t, expect.Locator(results).ToContainText("Tops"))
	require.NoError(t, expect.Locator(results.Locator("a[data-search-result]").First()).ToContainText("Chambray Shirt"))
}

func TestE2EVisualPaletteLooksLike(t *testing.T) {
	t.Parallel()
	base := visualURL(t)
	email := uniqueEmail("visual-looks-like@example.com")
	page := setupVisualLogin(t, base, email)
	seedEmbeddedItems(t, email, "boots", "levis")

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", base))
	require.NoError(t, page.Locator("header button:has-text('Search')").Click())
	require.NoError(t, page.Locator("#global-search input[name='q']").Fill("brown boots"))

	results := page.Locator("#search-results")
	require.NoError(t, expect.Locator(results).ToContainText("Brown Work Boots"))
	looksLike := results.Locator("[data-looks-like]")
	require.NoError(t, expect.Locator(looksLike).ToContainText("Looks like"))
	require.NoError(t, expect.Locator(looksLike).ToContainText("Levi's 501 Stack"))
	require.NoError(t, expect.Locator(looksLike).Not().ToContainText("Brown Work Boots"))
}

func TestE2EVisualSearchHiddenWhenOff(t *testing.T) {
	t.Parallel()
	email := uniqueEmail("visual-off@example.com")
	page := setupTestWithLogin(t, email)
	ids := seedItemIDs(t, email, "cat-tee")

	gotoAndWait(t, page, fmt.Sprintf("%s/items/%s", webappURL, ids["cat-tee"]))
	require.NoError(t, expect.Locator(page.GetByText("Find style matches")).ToBeVisible())
	require.NoError(t, expect.Locator(page.Locator("#item-similar")).ToHaveCount(0))
	require.NoError(t, expect.Locator(page.Locator("input[name='photo']")).ToHaveCount(0))

	gotoAndWait(t, page, fmt.Sprintf("%s/wardrobe", webappURL))
	require.NoError(t, expect.Locator(page.Locator("#wardrobe-search")).ToBeVisible())
	require.NoError(t, expect.Locator(page.Locator("input[name='photo']")).ToHaveCount(0))
	require.NoError(t, page.Locator("header button:has-text('Search')").Click())
	require.NoError(t, page.Locator("#global-search input[name='q']").Fill("graphic cat"))
	require.NoError(t, expect.Locator(page.Locator("#search-results")).ToContainText("Graphic Cat Tee"))
	require.NoError(t, expect.Locator(page.Locator("#search-results [hx-get^='/search/looks-like']")).ToHaveCount(0))

	gotoAndWait(t, page, fmt.Sprintf("%s/settings", webappURL))
	require.NoError(t, expect.Locator(page.Locator("#visual-search")).ToHaveCount(0))
}

func visualURL(t *testing.T) string {
	t.Helper()
	url := os.Getenv("GOTHREADS_PLAYWRIGHT_VISUAL_URL")
	if url == "" {
		t.Skip("GOTHREADS_PLAYWRIGHT_VISUAL_URL is not set, so no visual search server is running")
	}
	return url
}

func setupVisualLogin(t *testing.T, base, email string) playwright.Page {
	t.Helper()
	page := setupBrowserPage(t, t.Name())
	interactiveLoginAt(t, page, base, email)
	return page
}

func seedItemIDs(t *testing.T, email string, keys ...string) map[string]uuid.UUID {
	t.Helper()
	ids, err := seed.LoadItems(t.Context(), seedPool, seedS3, resolveUser(t, email).ID, keys...)
	require.NoError(t, err)
	return ids
}

// seedEmbeddedItems queues the seeded items ahead of the server's backfill and waits until the stub has embedded them.
func seedEmbeddedItems(t *testing.T, email string, keys ...string) map[string]uuid.UUID {
	t.Helper()
	ids := seedItemIDs(t, email, keys...)
	userID := resolveUser(t, email).ID
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
	q, err := queue.New(seedPool)
	require.NoError(t, err)
	enqueuer := jobprocessors.NewJobEnqueuer(seedPool, q)
	itemIDs := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		require.NoError(t, enqueuer.EnqueueItemEmbed(ctx, service.EnqueueItemEmbedInput{UserID: userID, ItemID: id}))
		itemIDs = append(itemIDs, id)
	}
	require.Eventually(t, func() bool {
		var n int
		err := seedPool.QueryRow(ctx, `SELECT count(*) FROM item_embeddings WHERE item_id = ANY($1)`, itemIDs).Scan(&n)
		return err == nil && n == len(itemIDs)
	}, 90*time.Second, 500*time.Millisecond, "the visual server should embed the seeded items")
	return ids
}

func awaitDraft(t *testing.T, email string) uuid.UUID {
	t.Helper()
	userID := resolveUser(t, email).ID
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
	var id uuid.UUID
	require.Eventually(t, func() bool {
		err := seedPool.QueryRow(ctx, `SELECT id FROM items WHERE is_draft AND name = 'Mystery Blue Shirt'`).Scan(&id)
		return err == nil
	}, 90*time.Second, 500*time.Millisecond, "the upload should become a draft")
	return id
}

func seedPhoto(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(testdataPath("..", "internal", "seed", "images", name))
	require.NoError(t, err)
	return data
}
