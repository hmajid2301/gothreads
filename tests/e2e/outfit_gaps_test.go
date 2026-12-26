package e2e

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/service/outfitformula"
	"gothreads/internal/store/db"
)

func TestE2EOutfitGapsLiveOnWishlistOnly(t *testing.T) {
	t.Parallel()
	email := uniqueEmail("gaps-wishlist-only@example.com")
	page := setupTestWithLogin(t, email)
	seedUser(t, email)

	gotoAndWait(t, page, fmt.Sprintf("%s/insights/stats", webappURL))
	require.NoError(t, expect.Locator(page.Locator("#by-category")).ToBeVisible())
	require.NoError(t, expect.Locator(page.Locator("li[data-gap]")).ToHaveCount(0))

	gotoAndWait(t, page, fmt.Sprintf("%s/wishlist", webappURL))
	card := page.Locator("section#look-for")
	rows := card.Locator("li[data-gap]")
	require.NoError(t, expect.Locator(card.GetByRole("heading", playwright.LocatorGetByRoleOptions{Name: "What to look for"})).ToBeVisible())
	require.NoError(t, expect.Locator(rows.First()).ToBeVisible())
	require.NoError(t, expect.Locator(card.Locator("li[data-gap]:visible")).ToHaveCount(5))

	more := card.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: regexp.MustCompile(`^Show more`)})
	require.NoError(t, more.Click())
	require.NoError(t, expect.Locator(rows.Nth(5)).ToBeVisible())

	row := card.Locator("li[data-gap]:has(button:text-is('Add to wishlist'))").First()
	rowID, err := row.GetAttribute("data-gap-row")
	require.NoError(t, err)
	name, err := row.Locator("[data-gap-name]").TextContent()
	require.NoError(t, err)
	require.NoError(t, row.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: fmt.Sprintf("Add %s to your wishlist", name)}).Click())

	added := card.Locator(fmt.Sprintf("li[data-gap-row=%q]", rowID))
	require.NoError(t, expect.Locator(added).ToContainText("✓ On your wishlist"))
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Added to your wishlist"))

	gotoAndWait(t, page, fmt.Sprintf("%s/wishlist", webappURL))
	require.NoError(t, page.Locator("#wishlist-styles").GetByRole("link", playwright.LocatorGetByRoleOptions{Name: name}).Click())
	summary := page.Locator(`[id^="want-summary-"]`)
	require.NoError(t, expect.Locator(summary.GetByRole("heading", playwright.LocatorGetByRoleOptions{Name: name})).ToBeVisible())
	swatch, level := gapNameParts(name)
	if swatch != "" {
		require.NoError(t, expect.Locator(summary).ToContainText(swatch))
	}
	require.NoError(t, expect.Locator(summary).ToContainText(level))
}

func TestE2EOutfitGapsCardsOnPhone(t *testing.T) {
	t.Parallel()
	email := uniqueEmail("gaps-phone@example.com")
	page := setupTestWithLogin(t, email)
	seedUser(t, email)
	require.NoError(t, page.SetViewportSize(390, 844))

	gotoAndWait(t, page, fmt.Sprintf("%s/wishlist", webappURL))
	row := page.Locator("section#look-for li[data-gap]:has(button:text-is('Add to wishlist'))").First()
	require.NoError(t, expect.Locator(row).ToBeVisible())

	box, err := row.BoundingBox()
	require.NoError(t, err)
	require.Less(t, box.Height, 200.0, "a card stays compact at 390")
	require.LessOrEqual(t, box.Width, 390.0)
	name, err := row.Locator("[data-gap-name]").BoundingBox()
	require.NoError(t, err)
	require.Greater(t, name.Width, 120.0, "the title keeps room next to the tile")
	require.NoError(t, expect.Locator(row.GetByRole("list", playwright.LocatorGetByRoleOptions{Name: regexp.MustCompile(`^Makes \d+ outfits with$`)}).Locator("li").First()).ToBeVisible())
	button, err := row.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: regexp.MustCompile(`^Add .* to your wishlist$`)}).Last().BoundingBox()
	require.NoError(t, err)
	require.Greater(t, button.Width, box.Width*0.8, "Add to wishlist spans the card")
}

func TestE2EOutfitGapsRedirect(t *testing.T) {
	t.Parallel()
	email := uniqueEmail("gaps-redirect@example.com")
	page := setupTestWithLogin(t, email)
	seedUser(t, email)

	gotoAndWait(t, page, fmt.Sprintf("%s/gaps", webappURL))
	require.NoError(t, expect.Page(page).ToHaveURL(fmt.Sprintf("%s/wishlist#look-for", webappURL)))
	require.NoError(t, expect.Locator(page.Locator("section#look-for li[data-gap]").First()).ToBeVisible())
}

func TestE2EOutfitGapsWishlist(t *testing.T) {
	t.Parallel()
	email := uniqueEmail("gaps-wishlist@example.com")
	page := setupTestWithLogin(t, email)
	seedUser(t, email)

	gotoAndWait(t, page, fmt.Sprintf("%s/wishlist", webappURL))
	section := page.Locator("section#look-for")
	require.NoError(t, expect.Locator(section.GetByRole("heading", playwright.LocatorGetByRoleOptions{Name: "What to look for"})).ToBeVisible())
	rows := section.Locator("li[data-gap]")
	require.NoError(t, expect.Locator(rows.First()).ToBeVisible())

	row := section.Locator("li[data-gap]:has(button:text-is('Add to wishlist'))").First()
	rowID, err := row.GetAttribute("data-gap-row")
	require.NoError(t, err)
	name, err := row.Locator("[data-gap-name]").TextContent()
	require.NoError(t, err)
	plus, err := row.Locator("[data-gap-outfits]").TextContent()
	require.NoError(t, err)
	require.NoError(t, row.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: fmt.Sprintf("Add %s to your wishlist", name)}).Click())
	require.NoError(t, expect.Locator(section.Locator(fmt.Sprintf("li[data-gap-row=%q]", rowID))).ToContainText("✓ On your wishlist"))

	gotoAndWait(t, page, fmt.Sprintf("%s/wishlist", webappURL))
	require.NoError(t, page.Locator("#wishlist-styles").GetByRole("link", playwright.LocatorGetByRoleOptions{Name: name}).Click())
	require.NoError(t, expect.Locator(page.Locator("[data-want-outfits]")).ToHaveText(fmt.Sprintf("Would add %s", plus)))
}

func TestE2EWantEditUpdatesNewOutfits(t *testing.T) {
	t.Parallel()
	email := uniqueEmail("gaps-want-edit@example.com")
	page := setupTestWithLogin(t, email)
	seedUser(t, email)

	gotoAndWait(t, page, fmt.Sprintf("%s/wishlist", webappURL))
	require.NoError(t, page.Locator("#wishlist-styles").GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Navy chinos"}).Click())
	line := page.Locator("[data-want-outfits]")
	require.NoError(t, expect.Locator(line).ToHaveText(regexp.MustCompile(`^Would add \+\d+ outfits?$`)))

	editWant(t, page, "None", "")
	require.NoError(t, expect.Locator(line).ToHaveText(regexp.MustCompile(`^Would add up to \+\d+ outfits? · set a formality for an exact count$`)))

	editWant(t, page, "Smart casual", "Black")
	require.NoError(t, expect.Locator(line).ToHaveText(regexp.MustCompile(`^Would add \+\d+ outfits?$`)))
	summary := page.Locator(`[id^="want-summary-"]`)
	require.NoError(t, expect.Locator(summary).ToContainText("Black"))
	require.NoError(t, expect.Locator(summary).ToContainText("Smart casual"))
}

func TestE2EOutfitGapsRankWithAI(t *testing.T) {
	email := uniqueEmail("gaps-rank@example.com")
	page := setupTestWithLogin(t, email)
	seedUser(t, email)
	registerSmockerMocks(t, aiModelsMock)

	gotoAndWait(t, page, fmt.Sprintf("%s/wishlist", webappURL))
	card := page.Locator("section#look-for")
	rows := card.Locator("li[data-gap]")
	require.NoError(t, expect.Locator(rows.First()).ToBeVisible())
	count, err := rows.Count()
	require.NoError(t, err)
	require.Greater(t, count, 5, "enough rows that some sit behind Show more")
	keys := make([]string, 0, count)
	for i := range min(count, 10) {
		key, err := rows.Nth(i).GetAttribute("data-gap")
		require.NoError(t, err)
		keys = append(keys, key)
	}
	registerSmockerMocks(t, rankGapsMock(keys[len(keys)-1], keys[0]))

	require.NoError(t, card.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Rank with AI"}).Click())
	require.NoError(t, expect.Locator(card.GetByText("Ranking…")).ToBeVisible())
	require.NoError(t, expect.Locator(rows.First()).ToContainText("E2E ranked garment", playwright.LocatorAssertionsToContainTextOptions{Timeout: playwright.Float(30000)}))
	require.NoError(t, expect.Locator(rows.First()).ToContainText("Picked first by the stylist."))
	require.NoError(t, expect.Locator(rows.Nth(1)).ToContainText("E2E second garment"))
	require.NoError(t, expect.Locator(card.Locator("li[data-gap]:visible")).ToHaveCount(5), "rows 6+ stay behind Show more after polling")

	archiveSeededItem(t, page, email, "White Crew Tee")
	gotoAndWait(t, page, fmt.Sprintf("%s/wishlist", webappURL))
	require.NoError(t, expect.Locator(card.GetByText("AI ranking is out of date")).ToBeVisible())
	require.NoError(t, expect.Locator(card.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Re-rank"})).ToBeVisible())
}

func TestE2EOutfitGapsCollection(t *testing.T) {
	t.Parallel()
	email := uniqueEmail("gaps-collection@example.com")
	page := setupTestWithLogin(t, email)
	members := map[string]gapSeed{
		"white-tee":  {Name: "White Crew Tee", Category: "Tops", Swatch: "White", Level: "casual"},
		"dark-jeans": {Name: "Dark Straight Jeans", Category: "Bottoms", Swatch: "Navy", Level: "casual"},
		"court":      {Name: "White Court Sneakers", Category: "Shoes", Swatch: "White", Level: "casual"},
	}
	outside := map[string]gapSeed{
		"chambray":     {Name: "Chambray Shirt", Category: "Tops", Swatch: "Light blue", Level: "smart_casual"},
		"grey-tee":     {Name: "Grey Everyday Tee", Category: "Tops", Swatch: "Grey", Level: "casual"},
		"levis":        {Name: "Levi's 501 Stack", Category: "Bottoms", Swatch: "Blue", Level: "casual"},
		"tan-sneakers": {Name: "Tan Leather Sneakers", Category: "Shoes", Swatch: "Brown", Level: "smart_casual"},
	}
	names := make([]string, 0, len(members))
	for key, item := range members {
		seedItem(t, email, key)
		names = append(names, item.Name)
	}
	for key := range outside {
		seedItem(t, email, key)
	}
	createCollectionViaBulk(t, page, fmt.Sprintf("Gaps capsule %d", time.Now().UnixNano()), names...)

	section := page.Locator("section[data-collection-gaps]")
	rows := section.Locator("li[data-gap]")
	require.NoError(t, expect.Locator(section.GetByRole("heading", playwright.LocatorGetByRoleOptions{Name: "Gaps"})).ToBeVisible())
	require.NoError(t, expect.Locator(rows.First()).ToBeVisible())
	n, err := rows.Count()
	require.NoError(t, err)
	memberPieces := outfitformula.Input{Pieces: service.FormulaPieces(seedItems(members), service.FitNone)}
	wardrobePieces := outfitformula.Input{Pieces: service.FormulaPieces(append(seedItems(members), seedItems(outside)...), service.FitNone)}
	differs := false
	for i := range n {
		key, err := rows.Nth(i).GetAttribute("data-gap")
		require.NoError(t, err)
		plus, err := rows.Nth(i).Locator("[data-gap-outfits]").TextContent()
		require.NoError(t, err)
		piece := gapPiece(t, key)
		require.Equal(t, service.PlusOutfits(outfitformula.NewCores(memberPieces, piece)), plus, key)
		differs = differs || outfitformula.NewCores(wardrobePieces, piece) != outfitformula.NewCores(memberPieces, piece)
	}
	require.True(t, differs, "the whole wardrobe would score at least one row differently")

	row := section.Locator("li[data-gap]:has(button:text-is('Add to wishlist'))").First()
	rowID, err := row.GetAttribute("data-gap-row")
	require.NoError(t, err)
	key, err := row.GetAttribute("data-gap")
	require.NoError(t, err)
	require.NoError(t, row.Locator("button:text-is('Add to wishlist')").Click())
	require.NoError(t, expect.Locator(section.Locator(fmt.Sprintf("li[data-gap-row=%q]", rowID))).ToContainText("✓ On your wishlist"))
	whole := service.PlusOutfits(outfitformula.NewCores(wardrobePieces, gapPiece(t, key)))
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText(fmt.Sprintf("Added to your wishlist: %s across your wardrobe", whole)))
}

func editWant(t *testing.T, page playwright.Page, level, swatch string) {
	t.Helper()

	card := page.Locator("article").First()
	form := card.Locator(`form[action$="/edit"]`)
	if visible, _ := form.IsVisible(); !visible {
		require.NoError(t, card.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "Edit", Exact: playwright.Bool(true)}).Click())
		require.NoError(t, expect.Locator(form).ToBeVisible())
	}
	formality := form.Locator("fieldset", playwright.LocatorLocatorOptions{HasText: "Formality (optional)"})
	require.NoError(t, formality.Locator("label", playwright.LocatorLocatorOptions{HasText: level}).First().Click())
	if swatch != "" {
		colour := form.Locator("fieldset", playwright.LocatorLocatorOptions{HasText: "Colour (optional)"})
		require.NoError(t, colour.Locator(fmt.Sprintf(`label[title=%q]`, swatch)).Click())
	}
	require.NoError(t, form.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Save changes"}).Click())
	require.NoError(t, expect.Locator(form).ToBeHidden())
}

func archiveSeededItem(t *testing.T, page playwright.Page, email, name string) {
	t.Helper()

	user := resolveUser(t, email)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: user.ID, IsAuthenticated: true})
	items, err := db.New(seedPool).ListItems(ctx, false)
	require.NoError(t, err)
	var id uuid.UUID
	for _, row := range items {
		if row.Item.Name == name {
			id = row.Item.ID
		}
	}
	require.NotEqual(t, uuid.Nil, id, "seeded item %q", name)
	status, err := page.Evaluate(fmt.Sprintf(`async () => (await fetch('%s/items/%s/archive', { method: 'POST' })).status`, webappURL, id))
	require.NoError(t, err)
	require.EqualValues(t, 200, status)
}

type gapSeed struct {
	Name, Category, Swatch, Level string
}

func seedItems(seeds map[string]gapSeed) []service.Item {
	items := make([]service.Item, 0, len(seeds))
	for _, s := range seeds {
		items = append(items, service.Item{ID: uuid.Must(uuid.NewV7()), Name: s.Name, Category: s.Category, ColorSwatch: s.Swatch, Formality: s.Level})
	}
	return items
}

func gapPiece(t *testing.T, key string) outfitformula.Piece {
	t.Helper()

	parts := strings.Split(key, ":")
	require.Len(t, parts, 3, key)
	slots := map[string]outfitformula.Slot{
		"top": outfitformula.SlotTop, "bottom": outfitformula.SlotBottom, "dress": outfitformula.SlotDress, "shoes": outfitformula.SlotShoes,
	}
	slot, ok := slots[parts[0]]
	require.True(t, ok, key)
	return outfitformula.Piece{Slot: slot, Swatch: parts[1], Formality: parts[2]}
}

func gapNameParts(name string) (string, string) {
	head, level, ok := strings.Cut(name, " · ")
	if !ok {
		return "", strings.TrimSuffix(strings.TrimSuffix(name, " shoes"), " dresses")
	}
	swatch := strings.TrimSuffix(strings.TrimSuffix(head, " tops"), " bottoms")
	return swatch, strings.ToUpper(level[:1]) + level[1:]
}

func rankGapsMock(first, second string) string {
	return fmt.Sprintf(`
- request:
    method: POST
    path: /v1/chat/completions
    body:
      matcher: ShouldContainSubstring
      value: Rank these wardrobe gaps
  response:
    status: 200
    delay: 2s
    headers:
      Content-Type: application/json
    body: >
      {"id":"chatcmpl-gaps","object":"chat.completion","model":"test-text","choices":[{"index":0,"message":{"role":"assistant","content":"{\"ranked\":[{\"key\":\"%s\",\"name\":\"E2E ranked garment\",\"reason\":\"Picked first by the stylist.\"},{\"key\":\"%s\",\"name\":\"E2E second garment\",\"reason\":\"A close second.\"}]}"},"finish_reason":"stop"}]}
`, first, second)
}

const aiModelsMock = `
- request:
    method: GET
    path: /v1/models
  response:
    status: 200
    headers:
      Content-Type: application/json
    body: >
      {"object":"list","data":[{"id":"test-text","object":"model","created":0,"owned_by":"e2e"}]}
`
