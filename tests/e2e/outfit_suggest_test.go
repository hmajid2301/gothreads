package e2e

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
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

func TestE2EOutfitSuggestionCancel(t *testing.T) {
	t.Parallel()
	email := uniqueEmail("outfit-suggest-cancel@example.com")
	page := setupTestWithLogin(t, email)
	owner := resolveUser(t, email).ID
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: owner, IsAuthenticated: true})
	createItemViaAPI(t, page, "Oxford Shirt", "Tops")
	var shirtID uuid.UUID
	require.NoError(t, seedPool.QueryRow(ctx, "SELECT id FROM items WHERE user_id = $1 AND name = 'Oxford Shirt'", owner).Scan(&shirtID))
	lateBrief, freshBrief := fmt.Sprintf("Cancel me %s", uuid.Must(uuid.NewV7())), fmt.Sprintf("Keep me %s", uuid.Must(uuid.NewV7()))
	registerSuggestionMock(t, suggestionMock{Brief: lateBrief, Delay: "6s", Name: "Too Late Look", ItemID: shirtID})
	registerSuggestionMock(t, suggestionMock{Brief: freshBrief, Name: "Fresh Look", ItemID: shirtID})

	gotoAndWait(t, page, webappURL+"/outfits/new")
	waitForAlpine(t, page)
	_, err := page.Evaluate(`() => { window.sseMessages = 0; document.body.addEventListener('htmx:sseMessage', () => window.sseMessages++) }`)
	require.NoError(t, err)
	openBuilderDetails(t, page)
	brief := page.GetByRole("textbox", playwright.PageGetByRoleOptions{Name: "What are you dressing for? (optional)", Exact: playwright.Bool(true)})
	require.NoError(t, brief.Fill(lateBrief))
	finish := page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Finish with AI", Exact: playwright.Bool(true)})
	require.NoError(t, finish.Click())

	cancel := page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Cancel", Exact: playwright.Bool(true)})
	require.NoError(t, expect.Locator(page.Locator(`[aria-busy="true"]`).First()).ToContainText("Thinking…"))
	require.NoError(t, expect.Locator(cancel).ToBeEnabled())
	require.NoError(t, cancel.Click())

	require.NoError(t, expect.Locator(finish).ToBeEnabled())
	require.NoError(t, expect.Locator(cancel).ToHaveCount(0))
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("AI suggestion cancelled"))
	require.Eventually(t, func() bool {
		var status, riverState string
		var dismissed, noResult bool
		err := seedPool.QueryRow(ctx, `SELECT j.status, r.state, j.payload ? 'ai_dismissed', j.result IS NULL
			FROM jobs j JOIN river_job r ON r.id = j.river_job_id WHERE j.user_id = $1 AND j.kind = 'outfit.suggest'`, owner).
			Scan(&status, &riverState, &dismissed, &noResult)
		return err == nil && status == "cancelled" && riverState == "cancelled" && dismissed && noResult
	}, 10*time.Second, 100*time.Millisecond, "cancellation should stop the River job without saving the suggestion")
	require.NoError(t, expect.Locator(page.Locator("#outfit-name")).Not().ToHaveValue("Too Late Look"))
	require.NoError(t, expect.Locator(page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Remove Oxford Shirt", Exact: playwright.Bool(true)})).ToHaveCount(0))

	require.NoError(t, brief.Fill(freshBrief))
	require.NoError(t, finish.Click())
	require.NoError(t, expect.Locator(page.Locator("#outfit-name")).ToHaveValue("Fresh Look", playwright.LocatorAssertionsToHaveValueOptions{Timeout: playwright.Float(20000)}))
	require.NoError(t, expect.Locator(page.Locator("#outfit-description")).ToHaveValue("From the AI."))
	messages, err := page.Evaluate("() => window.sseMessages")
	require.NoError(t, err)
	require.Equal(t, 1, messages, "only the fresh suggestion reaches the builder; the cancelled one never does")
}

type suggestionMock struct {
	Brief  string
	Delay  string
	Name   string
	ItemID uuid.UUID
}

func registerSuggestionMock(t *testing.T, in suggestionMock) {
	t.Helper()

	reply, err := json.Marshal(ai.OutfitSuggestion{Name: in.Name, Description: "From the AI.", Items: []ai.SuggestedItem{{ID: in.ItemID.String(), Name: "Oxford Shirt", Category: "Tops", Reason: "Crisp base."}}})
	require.NoError(t, err)
	delay := ""
	if in.Delay != "" {
		delay = fmt.Sprintf("delay: %s", in.Delay)
	}
	registerSmockerMocks(t, fmt.Sprintf(`
- request:
    method: POST
    path: /v1/chat/completions
    body:
      matcher: ShouldMatch
      value: %q
  response:
    %s
    status: 200
    headers:
      Content-Type: application/json
    body: >
      {"id":"chatcmpl-cancel","object":"chat.completion","model":"test-text","choices":[{"index":0,"message":{"role":"assistant","content":%q},"finish_reason":"stop"}]}
`, fmt.Sprintf("(?s)%s", in.Brief), delay, string(reply)))
}
