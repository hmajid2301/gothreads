package e2e

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/seed"
	"gothreads/internal/service/ai"
	"gothreads/internal/store/db"
)

func TestE2EOutfitSuggestionBrief(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ name, brief, matcher string }{
		{name: "blank still reuses a saved look", matcher: "SAVED LOOKS"},
		{name: "brief steers the suggestion", brief: "Rainy brunch without heels", matcher: "Rainy brunch without heels"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			email := uniqueEmail("outfit-brief@example.com")
			page := setupTestWithLogin(t, email)
			owner := resolveUser(t, email).ID
			outfits, err := seed.LoadOutfits(t.Context(), seedPool, seedS3, owner, "brunch")
			require.NoError(t, err)
			ctx := identity.SetInContext(t.Context(), identity.User{UserID: owner, IsAuthenticated: true})
			rows, err := db.New(seedPool).GetOutfitItems(ctx, outfits["brunch"])
			require.NoError(t, err)
			require.Len(t, rows, 4)
			result := ai.OutfitSuggestion{Name: "Brunch Layers", Description: "An easy weekend look."}
			for _, row := range rows {
				result.Items = append(result.Items, ai.SuggestedItem{ID: row.Item.ID.String(), Name: row.Item.Name, Category: row.Item.Category, Reason: "A relaxed weekend piece."})
			}
			reply, err := json.Marshal(result)
			require.NoError(t, err)
			matcher := fmt.Sprintf("(?s)%s.*%s", tt.matcher, rows[0].Item.ID)
			registerSmockerMocks(t, fmt.Sprintf(`
- request:
    method: POST
    path: /v1/chat/completions
    body:
      matcher: ShouldMatch
      value: %q
  response:
    status: 200
    headers:
      Content-Type: application/json
    body: >
      {"id":"chatcmpl-brief","object":"chat.completion","model":"test-text","choices":[{"index":0,"message":{"role":"assistant","content":%q},"finish_reason":"stop"}]}
`, matcher, string(reply)))

			gotoAndWait(t, page, webappURL+"/outfits/new")
			waitForAlpine(t, page)
			openBuilderDetails(t, page)
			field := page.GetByRole("textbox", playwright.PageGetByRoleOptions{Name: "What are you dressing for? (optional)", Exact: playwright.Bool(true)})
			require.NoError(t, expect.Locator(field).ToBeVisible())
			require.NoError(t, expect.Locator(field).ToHaveValue(""))
			if tt.brief != "" {
				require.NoError(t, field.Fill(tt.brief))
			}
			require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Finish with AI", Exact: playwright.Bool(true)}).Click())

			require.NoError(t, expect.Locator(page.Locator("#outfit-name")).ToHaveValue("Brunch Layers", playwright.LocatorAssertionsToHaveValueOptions{Timeout: playwright.Float(20000)}))
			for _, row := range rows {
				require.NoError(t, expect.Locator(page.GetByRole("button", playwright.PageGetByRoleOptions{Name: fmt.Sprintf("Remove %s", row.Item.Name), Exact: playwright.Bool(true)})).ToBeVisible())
			}
			require.NoError(t, expect.Locator(field).ToHaveValue(tt.brief))

			original, err := db.New(seedPool).GetOutfit(ctx, outfits["brunch"])
			require.NoError(t, err)
			require.Equal(t, "Brunch with Sam", original.Name)
		})
	}
}
