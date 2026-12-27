package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/seed"
	"gothreads/internal/service/ai"
	"gothreads/internal/store/db"
)

func TestE2ETasteEditPersists(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("taste-edit@example.com"))
	require.NoError(t, page.SetViewportSize(1440, 1000))
	gotoAndWait(t, page, webappURL+"/taste")

	require.NoError(t, page.Locator("#taste-summary").Fill("- I lean towards navy and olive\n- No loafers"))
	require.NoError(t, expect.Locator(page.Locator("#taste-summary-status")).ToContainText("Saved"))

	gotoAndWait(t, page, webappURL+"/taste")
	require.NoError(t, expect.Locator(page.Locator("#taste-summary")).ToHaveValue("- I lean towards navy and olive\n- No loafers"))
	require.NoError(t, expect.Locator(page.Locator("#taste-built-from")).ToHaveText("Written by you"))
}

func TestE2ETasteAcceptPending(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("taste-pending@example.com")
	page := setupTestWithLogin(t, email)
	require.NoError(t, page.SetViewportSize(1440, 1000))
	seedTasteProfile(t, tasteSeed{email: email, summary: "- My own note", pending: "- You favour olive chinos\n- You skip loafers"})
	gotoAndWait(t, page, webappURL+"/taste")

	pending := page.GetByRole("region", playwright.PageGetByRoleOptions{Name: "threads noticed something new"})
	require.NoError(t, expect.Locator(pending).ToContainText("You favour olive chinos"))
	require.NoError(t, expect.Locator(page.Locator("#taste-summary")).ToHaveValue("- My own note"))

	require.NoError(t, pending.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Accept"}).Click())
	require.NoError(t, expect.Locator(pending).ToBeHidden())
	require.NoError(t, expect.Locator(page.Locator("#taste-summary")).ToHaveValue("- You favour olive chinos\n- You skip loafers"))

	gotoAndWait(t, page, webappURL+"/taste")
	require.NoError(t, expect.Locator(page.Locator("#taste-summary")).ToHaveValue("- You favour olive chinos\n- You skip loafers"))
	require.NoError(t, expect.Locator(pending).ToBeHidden())
}

func TestE2ETasteForgetEverything(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("taste-forget@example.com")
	page := setupTestWithLogin(t, email)
	require.NoError(t, page.SetViewportSize(1440, 1000))
	seedTasteProfile(t, tasteSeed{email: email, summary: "- You lean towards navy", signals: 3})
	gotoAndWait(t, page, webappURL+"/taste")
	require.NoError(t, expect.Locator(page.Locator("#taste-summary")).ToHaveValue("- You lean towards navy"))

	page.OnDialog(func(dialog playwright.Dialog) { _ = dialog.Accept() })
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Forget everything"}).Click())
	require.NoError(t, expect.Locator(page.Locator("#taste-summary")).ToHaveValue(""))
	require.NoError(t, expect.Locator(page.Locator("#taste-built-from")).ToContainText("fills this in overnight"))
	require.Zero(t, tasteSignalCount(t, email))

	gotoAndWait(t, page, webappURL+"/taste")
	require.NoError(t, expect.Locator(page.Locator("#taste-summary")).ToHaveValue(""))
}

func TestE2ETasteRefreshKeepsTyping(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("taste-refresh@example.com")
	page := setupTestWithLogin(t, email)
	require.NoError(t, page.SetViewportSize(1440, 1000))
	setupSmockerMocks(t, "docker/smocker/taste_summary.yaml")
	seedTasteProfile(t, tasteSeed{email: email, summary: "- My own note", edited: true, skippedOutfit: "Taste Refresh Charcoal Suit"})
	gotoAndWait(t, page, webappURL+"/taste")
	summary := page.Locator("#taste-summary")
	_, err := summary.Evaluate("el => { el.dataset.beforeRefresh = '1' }", nil)
	require.NoError(t, err)

	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Refresh now"}).Click())
	require.NoError(t, summary.Fill("- My own note\n- Still typing"))

	pending := page.GetByRole("region", playwright.PageGetByRoleOptions{Name: "threads noticed something new"})
	require.NoError(t, expect.Locator(pending).ToContainText("You keep skipping the charcoal suit."))
	require.NoError(t, expect.Locator(page.Locator("#taste-built-from")).ToContainText("Edited by you · refreshed"))
	require.NoError(t, expect.Locator(summary).ToHaveValue("- My own note\n- Still typing"))
	marker, err := summary.GetAttribute("data-before-refresh")
	require.NoError(t, err)
	require.Equal(t, "1", marker, "the refresh replaced the textarea the user was typing in")
}

func TestE2ETasteFeedsSuggestions(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("taste-prompts@example.com")
	page := setupTestWithLogin(t, email)
	owner := resolveUser(t, email).ID
	outfits, err := seed.LoadOutfits(t.Context(), seedPool, seedS3, owner, "brunch")
	require.NoError(t, err)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: owner, IsAuthenticated: true})
	rows, err := db.New(seedPool).GetOutfitItems(ctx, outfits["brunch"])
	require.NoError(t, err)
	note := fmt.Sprintf("You favour olive chinos %s", owner)
	seedTasteProfile(t, tasteSeed{email: email, summary: fmt.Sprintf("- %s", note), edited: true})
	result := ai.OutfitSuggestion{Name: "Olive Weekend", Description: "Built around your olive chinos."}
	for _, row := range rows {
		result.Items = append(result.Items, ai.SuggestedItem{ID: row.Item.ID.String(), Name: row.Item.Name, Category: row.Item.Category, Reason: "Suits your taste."})
	}
	registerTasteSuggestMock(t, tasteSuggestMock{match: fmt.Sprintf("(?s)USER TASTE PROFILE.*%s.*%s", note, rows[0].Item.ID), result: result})

	gotoAndWait(t, page, webappURL+"/outfits/new")
	waitForAlpine(t, page)
	openBuilderDetails(t, page)
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Finish with AI", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(page.Locator("#outfit-name")).ToHaveValue("Olive Weekend", playwright.LocatorAssertionsToHaveValueOptions{Timeout: playwright.Float(20000)}))

	gotoAndWait(t, page, webappURL+"/settings")
	waitForAlpine(t, page)
	row := page.Locator("#suggestions")
	require.NoError(t, row.Locator("summary").Click())
	toggle := row.GetByRole("switch", playwright.LocatorGetByRoleOptions{Name: "Use my taste in suggestions"})
	require.NoError(t, expect.Locator(toggle).ToBeChecked())
	resp, err := page.ExpectResponse("**/settings/taste", func() error {
		return row.Locator("label:has(input[name='taste_enabled'])").Click()
	})
	require.NoError(t, err)
	require.Equal(t, 200, resp.Status())

	gotoAndWait(t, page, webappURL+"/settings")
	require.NoError(t, row.Locator("summary").Click())
	require.NoError(t, expect.Locator(toggle).Not().ToBeChecked())

	result.Name = "Plain Weekend"
	registerTasteSuggestMock(t, tasteSuggestMock{match: fmt.Sprintf("(?s)ID %s", rows[0].Item.ID), result: result})
	gotoAndWait(t, page, webappURL+"/outfits/new")
	waitForAlpine(t, page)
	openBuilderDetails(t, page)
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Finish with AI", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(page.Locator("#outfit-name")).ToHaveValue("Plain Weekend", playwright.LocatorAssertionsToHaveValueOptions{Timeout: playwright.Float(20000)}))

	sent := smockerRequestBodies(t, rows[0].Item.ID.String())
	require.GreaterOrEqual(t, len(sent), 2)
	require.Contains(t, sent[0], note)
	last := sent[len(sent)-1]
	require.NotContains(t, last, note)
	require.NotContains(t, last, "USER TASTE PROFILE")
}

type tasteSeed struct {
	email         string
	summary       string
	pending       string
	edited        bool
	signals       int
	skippedOutfit string
}

func seedTasteProfile(t *testing.T, s tasteSeed) {
	t.Helper()
	user := resolveUser(t, s.email)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: user.ID, IsAuthenticated: true})
	_, err := seedPool.Exec(ctx, `
		INSERT INTO taste_profiles (user_id, summary, pending_summary, signal_count, generated_at, edited_at)
		VALUES ($1, $2, NULLIF($3, ''), $4, now(), CASE WHEN $3 = '' AND NOT $5 THEN NULL ELSE now() END)`,
		user.ID, s.summary, s.pending, s.signals, s.edited)
	require.NoError(t, err)
	for range s.signals {
		_, err = seedPool.Exec(ctx, `INSERT INTO taste_signals (user_id, kind, weight) VALUES ($1, 'reroll', -1)`, user.ID)
		require.NoError(t, err)
	}
	if s.skippedOutfit == "" {
		return
	}
	var outfitID uuid.UUID
	require.NoError(t, seedPool.QueryRow(ctx, `INSERT INTO outfits (user_id, name) VALUES ($1, $2) RETURNING id`, user.ID, s.skippedOutfit).Scan(&outfitID))
	for range 3 {
		_, err = seedPool.Exec(ctx, `INSERT INTO taste_signals (user_id, kind, outfit_id, weight) VALUES ($1, 'skip_suggestion', $2, 1)`, user.ID, outfitID)
		require.NoError(t, err)
	}
}

func tasteSignalCount(t *testing.T, email string) int {
	t.Helper()
	user := resolveUser(t, email)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: user.ID, IsAuthenticated: true})
	var n int
	require.NoError(t, seedPool.QueryRow(ctx, `SELECT count(*) FROM taste_signals WHERE user_id = $1`, user.ID).Scan(&n))
	return n
}

type tasteSuggestMock struct {
	match  string
	result ai.OutfitSuggestion
}

func registerTasteSuggestMock(t *testing.T, m tasteSuggestMock) {
	t.Helper()
	reply, err := json.Marshal(m.result)
	require.NoError(t, err)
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
      {"id":"chatcmpl-taste","object":"chat.completion","model":"test-text","choices":[{"index":0,"message":{"role":"assistant","content":%q},"finish_reason":"stop"}]}
`, m.match, string(reply)))
}

func smockerRequestBodies(t *testing.T, contains string) []string {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, fmt.Sprintf("%s/history", smockerAdminURL()), nil)
	require.NoError(t, err)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var history []struct {
		Request struct {
			Path       string `json:"path"`
			BodyString string `json:"body_string"`
		} `json:"request"`
	}
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&history))
	var bodies []string
	for _, h := range history {
		if h.Request.Path == "/v1/chat/completions" && strings.Contains(h.Request.BodyString, contains) {
			bodies = append(bodies, h.Request.BodyString)
		}
	}
	return bodies
}
