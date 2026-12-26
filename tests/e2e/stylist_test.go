package e2e

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/mxschmitt/playwright-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/seed"
)

func TestE2EStylistAsk(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("stylist@example.com")
	page := setupTestWithLogin(t, email)
	owner := resolveUser(t, email).ID

	items, err := seed.LoadItems(t.Context(), seedPool, seedS3, owner, "white-tee", "dark-jeans")
	require.NoError(t, err)
	require.Len(t, items, 2)

	message := "suggest an outfit for " + email
	chunks := []string{
		"Try this ",
		fmt.Sprintf("[[outfit: %s,%s]]", items["white-tee"], items["dark-jeans"]),
		" for your interview.",
	}
	registerSmockerMocks(t, stylistStreamMock(message, chunks))

	gotoAndWait(t, page, webappURL+"/")
	waitForAlpine(t, page)

	box := page.GetByRole("textbox", playwright.PageGetByRoleOptions{Name: "Ask threads question", Exact: playwright.Bool(true)})
	require.NoError(t, expect.Locator(box).ToBeVisible())
	require.NoError(t, box.Fill(message))
	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Ask", Exact: playwright.Bool(true)}).Click())

	require.NoError(t, expect.Locator(page.GetByText("Try this", playwright.PageGetByTextOptions{Exact: playwright.Bool(false)})).ToBeVisible(playwright.LocatorAssertionsToBeVisibleOptions{Timeout: playwright.Float(30000)}))
	require.NoError(t, expect.Locator(page.GetByText("Suggested outfit", playwright.PageGetByTextOptions{Exact: playwright.Bool(false)})).ToBeVisible())
	require.NoError(t, expect.Locator(page.GetByText("White Crew Tee", playwright.PageGetByTextOptions{Exact: playwright.Bool(false)})).ToBeVisible())

	require.NoError(t, page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Wear this", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Worn today"))
}

func TestE2EStylistAskCardChip(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("stylist-chip@example.com")
	page := setupTestWithLogin(t, email)
	seedOutfitWithItems(t, email, "Office Monday", "white-tee", "dark-jeans")
	planOccasionDay(t, occasionDayInput{Email: email, Outfit: "Office Monday", Day: utcDay(1), Occasion: "Work"})
	gotoAndWait(t, page, webappURL+"/")
	waitForAlpine(t, page)

	const prompt = "What should I wear for Work tomorrow?"
	chip := page.GetByRole("button", playwright.PageGetByRoleOptions{Name: prompt, Exact: playwright.Bool(true)})
	require.NoError(t, expect.Locator(chip).ToBeVisible())

	req, err := page.ExpectRequest(webappURL+"/ask", func() error { return chip.Click() })
	require.NoError(t, err)
	body, err := req.PostData()
	require.NoError(t, err)
	form, err := url.ParseQuery(body)
	require.NoError(t, err)
	require.Equal(t, prompt, form.Get("message"))
	require.NoError(t, expect.Locator(page.GetByRole("textbox", playwright.PageGetByRoleOptions{Name: "Ask threads question", Exact: playwright.Bool(true)})).ToHaveValue(prompt))
}

func TestE2EStylistItemMention(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("stylist-mention@example.com")
	page := setupTestWithLogin(t, email)
	owner := resolveUser(t, email).ID

	items, err := seed.LoadItems(t.Context(), seedPool, seedS3, owner, "white-tee", "dark-jeans")
	require.NoError(t, err)
	tee := items["white-tee"]

	message := "what have I not worn, " + email
	chunks := []string{"Your **White Crew Tee** ", fmt.Sprintf("[[%s]]", tee), " is waiting."}
	registerSmockerMocks(t, stylistStreamMock(message, chunks))

	for _, reload := range []bool{false, true} {
		if !reload {
			gotoAndWait(t, page, webappURL+"/ask")
			waitForAlpine(t, page)
			box := page.GetByRole("textbox", playwright.PageGetByRoleOptions{Name: "Message threads", Exact: playwright.Bool(true)})
			require.NoError(t, box.Fill(message))
			waitForStylistReplySaved(t, page, func() error { return box.Press("Enter") })
		} else {
			require.NoError(t, expect.Locator(page.Locator("#ask-conversations > li")).ToHaveCount(1))
			_, err := page.Reload()
			require.NoError(t, err)
			waitForAlpine(t, page)
		}

		thread := page.Locator("#ask-thread")
		link := thread.GetByRole("link", playwright.LocatorGetByRoleOptions{Name: "White Crew Tee", Exact: playwright.Bool(true)})
		require.NoError(t, expect.Locator(link).ToBeVisible(playwright.LocatorAssertionsToBeVisibleOptions{Timeout: playwright.Float(30000)}))
		require.NoError(t, expect.Locator(link).ToHaveAttribute("href", fmt.Sprintf("/items/%s", tee)))
		require.NoError(t, expect.Locator(thread.GetByText("Suggested outfit")).ToHaveCount(0))
		require.NoError(t, expect.Locator(thread.GetByText("[[", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(false)})).ToHaveCount(0))
	}
}

func TestE2EStylistAskChatPage(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("stylist-chat@example.com")
	page := setupTestWithLogin(t, email)
	require.NoError(t, page.SetViewportSize(1440, 900))
	owner := resolveUser(t, email).ID

	items, err := seed.LoadItems(t.Context(), seedPool, seedS3, owner, "white-tee", "dark-jeans")
	require.NoError(t, err)
	require.Len(t, items, 2)

	message := "chat outfit for " + email
	chunks := []string{
		"Go with **th",
		"is** ",
		fmt.Sprintf("[[outfit: %s,%s]]", items["white-tee"], items["dark-jeans"]),
		" for the weekend.",
	}
	registerSmockerMocks(t, stylistStreamMock(message, chunks))

	gotoAndWait(t, page, webappURL+"/")
	waitForAlpine(t, page)
	require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Open full chat", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL(webappURL+"/ask"))
	waitForAlpine(t, page)

	require.NoError(t, expect.Locator(page.GetByRole("heading", playwright.PageGetByRoleOptions{Name: "What are we dressing for?"})).ToBeVisible())
	require.NoError(t, expect.Locator(page.Locator("#ask-sidebar")).ToHaveCount(0))

	box := page.GetByRole("textbox", playwright.PageGetByRoleOptions{Name: "Message threads", Exact: playwright.Bool(true)})
	require.NoError(t, box.Fill(message))
	waitForStylistReplySaved(t, page, func() error { return box.Press("Enter") })

	thread := page.Locator("#ask-thread")
	require.NoError(t, expect.Locator(thread.GetByText(message, playwright.LocatorGetByTextOptions{Exact: playwright.Bool(true)})).ToBeVisible())
	require.NoError(t, expect.Locator(box).ToHaveValue(""))
	require.NoError(t, expect.Locator(thread.GetByText("Go with this", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(false)})).ToBeVisible(playwright.LocatorAssertionsToBeVisibleOptions{Timeout: playwright.Float(30000)}))
	require.NoError(t, expect.Locator(thread.Locator("strong", playwright.LocatorLocatorOptions{HasText: "this"})).ToBeVisible())
	require.NoError(t, expect.Locator(thread.GetByText("**", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(false)})).ToHaveCount(0))
	require.NoError(t, expect.Locator(thread.GetByText("White Crew Tee", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(false)})).ToBeVisible())

	require.NoError(t, thread.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Wear this", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Worn today"))

	rows := page.Locator("#ask-conversations > li")
	require.NoError(t, expect.Locator(rows).ToHaveCount(1))

	gotoAndWait(t, page, webappURL+"/ask")
	waitForAlpine(t, page)
	require.NoError(t, expect.Locator(thread.GetByText(message, playwright.LocatorGetByTextOptions{Exact: playwright.Bool(true)})).ToBeVisible())
	require.NoError(t, expect.Locator(thread.GetByText("Go with this", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(false)})).ToBeVisible())
	require.NoError(t, expect.Locator(thread.Locator("strong", playwright.LocatorLocatorOptions{HasText: "this"})).ToBeVisible())
	require.NoError(t, expect.Locator(thread.GetByText("White Crew Tee", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(false)})).ToBeVisible())

	second := "second chat for " + email
	registerSmockerMocks(t, stylistStreamMock(second, []string{"Layer up with a knit."}))

	require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "+ New chat", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL(webappURL+"/ask/new"))
	waitForAlpine(t, page)
	require.NoError(t, expect.Locator(thread).ToHaveCount(0))
	require.NoError(t, expect.Locator(page.Locator("aside", playwright.PageLocatorOptions{HasText: "Recent chats"})).ToContainText("chat outfit for"))

	require.NoError(t, box.Fill(second))
	require.NoError(t, box.Press("Enter"))
	require.NoError(t, expect.Locator(thread.GetByText("Layer up with a knit.", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(false)})).ToBeVisible(playwright.LocatorAssertionsToBeVisibleOptions{Timeout: playwright.Float(30000)}))
	require.NoError(t, expect.Page(page).ToHaveURL(regexp.MustCompile(`/ask/[0-9a-f-]{36}$`)))
	require.NoError(t, expect.Locator(page.Locator("#ask-heading")).ToContainText("second chat for"))
	require.NoError(t, expect.Locator(rows).ToHaveCount(2))
	require.NoError(t, expect.Locator(rows.First().Locator("a[aria-current=page]")).ToBeVisible())

	newest := rows.First()
	require.NoError(t, newest.Locator("button[aria-label^='Rename']").Click())
	title := newest.GetByRole("textbox", playwright.LocatorGetByRoleOptions{Name: "Chat title", Exact: playwright.Bool(true)})
	require.NoError(t, title.Fill("Winter layers"))
	require.NoError(t, newest.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Save", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Chat renamed"))
	require.NoError(t, expect.Locator(rows.First()).ToContainText("Winter layers"))

	search := page.GetByRole("searchbox", playwright.PageGetByRoleOptions{Name: "Search chats", Exact: playwright.Bool(true)})
	require.NoError(t, search.Fill("winter"))
	require.NoError(t, expect.Locator(rows).ToHaveCount(1))
	require.NoError(t, expect.Locator(rows.First()).ToContainText("Winter layers"))
	require.NoError(t, search.Fill(strings.TrimSuffix(email, "@example.com")))
	require.NoError(t, expect.Locator(rows).ToHaveCount(2), "both messages mention the email")
	require.NoError(t, search.Fill("chat outfit"))
	require.NoError(t, expect.Locator(rows).ToHaveCount(1))
	require.NoError(t, expect.Locator(rows.First()).ToContainText("chat outfit for"))
	require.NoError(t, search.Fill(""))
	require.NoError(t, expect.Locator(rows).ToHaveCount(2))

	page.OnDialog(func(dialog playwright.Dialog) { _ = dialog.Accept() })
	require.NoError(t, rows.Nth(1).Locator("button[aria-label^='Delete']").Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Chat deleted"))
	require.NoError(t, expect.Locator(rows).ToHaveCount(1))
	require.NoError(t, expect.Locator(rows.First()).ToContainText("Winter layers"))

	require.NoError(t, rows.First().Locator("button[aria-label^='Delete']").Click())
	require.NoError(t, page.WaitForURL(webappURL+"/ask"))
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Chat deleted"))
	require.NoError(t, expect.Locator(page.GetByRole("heading", playwright.PageGetByRoleOptions{Name: "What are we dressing for?"})).ToBeVisible())
	require.NoError(t, expect.Locator(page.Locator("#ask-sidebar")).ToHaveCount(0))
}

func TestE2EStylistStartScreen(t *testing.T) {
	t.Parallel()

	page := setupTestWithLogin(t, uniqueEmail("stylist-start@example.com"))
	require.NoError(t, page.SetViewportSize(390, 844))
	gotoAndWait(t, page, webappURL+"/ask")
	waitForAlpine(t, page)

	composer := page.GetByRole("textbox", playwright.PageGetByRoleOptions{Name: "Message threads", Exact: playwright.Bool(true)})
	require.NoError(t, expect.Locator(composer).ToBeInViewport())
	box, err := composer.BoundingBox()
	require.NoError(t, err)
	require.Less(t, box.Y+box.Height, 844.0, "composer sits on the first screen")

	cards := page.GetByRole("list", playwright.PageGetByRoleOptions{Name: "Try asking"}).GetByRole("button")
	require.NoError(t, expect.Locator(cards).ToHaveCount(2))
	first, err := cards.Nth(0).BoundingBox()
	require.NoError(t, err)
	second, err := cards.Nth(1).BoundingBox()
	require.NoError(t, err)
	assert.InDelta(t, first.X, second.X, 0.5, "cards stack one per row")
	assert.Greater(t, second.Y, first.Y+first.Height-1)
	require.NoError(t, expect.Locator(page.GetByText("threads sees your wardrobe", playwright.PageGetByTextOptions{Exact: playwright.Bool(false)})).ToBeVisible())

	card := cards.Filter(playwright.LocatorFilterOptions{HasText: "What haven't I worn lately?"})
	req, err := page.ExpectRequest(webappURL+"/ask", func() error { return card.Click() })
	require.NoError(t, err)
	body, err := req.PostData()
	require.NoError(t, err)
	form, err := url.ParseQuery(body)
	require.NoError(t, err)
	require.Equal(t, "What haven't I worn lately?", form.Get("message"))
	require.Equal(t, "start", form.Get("view"))
}

// The stream handler saves the reply before it sends the sse-close "done" event, so a reload
// after htmx:sseClose sees the saved reply. Seeing the streamed text is not enough.
func waitForStylistReplySaved(t *testing.T, page playwright.Page, send func() error) {
	t.Helper()

	_, err := page.Evaluate(`() => {
		window.__stylistReplySaved = false;
		document.addEventListener('htmx:sseClose', (e) => {
			if (e.detail.type === 'message') window.__stylistReplySaved = true;
		});
	}`)
	require.NoError(t, err)

	require.NoError(t, send())

	_, err = page.WaitForFunction("() => window.__stylistReplySaved === true", nil)
	require.NoError(t, err, "failed to wait for the stylist stream to close")
}

func stylistStreamMock(message string, chunks []string) string {
	var sse strings.Builder
	for _, c := range chunks {
		payload, _ := json.Marshal(map[string]any{
			"id":      "chatcmpl-stylist",
			"object":  "chat.completion.chunk",
			"model":   "test-text",
			"choices": []map[string]any{{"index": 0, "delta": map[string]string{"content": c}}},
		})
		fmt.Fprintf(&sse, "data: %s\n\n", payload)
	}
	sse.WriteString("data: [DONE]\n\n")

	var b strings.Builder
	b.WriteString("- request:\n")
	b.WriteString("    method: POST\n")
	b.WriteString("    path: /v1/chat/completions\n")
	b.WriteString("    body:\n")
	b.WriteString("      matcher: ShouldMatch\n")
	fmt.Fprintf(&b, "      value: %q\n", message)
	b.WriteString("  response:\n")
	b.WriteString("    status: 200\n")
	b.WriteString("    headers:\n")
	b.WriteString("      Content-Type: text/event-stream\n")
	b.WriteString("    body: |\n")
	for _, line := range strings.Split(strings.TrimSuffix(sse.String(), "\n"), "\n") {
		b.WriteString("      " + line + "\n")
	}
	return b.String()
}
