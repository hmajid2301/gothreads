package e2e

import (
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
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
