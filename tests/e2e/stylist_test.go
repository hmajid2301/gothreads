package e2e

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/mxschmitt/playwright-go"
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

func TestE2EStylistAskChatPage(t *testing.T) {
	t.Parallel()

	email := uniqueEmail("stylist-chat@example.com")
	page := setupTestWithLogin(t, email)
	owner := resolveUser(t, email).ID

	items, err := seed.LoadItems(t.Context(), seedPool, seedS3, owner, "white-tee", "dark-jeans")
	require.NoError(t, err)
	require.Len(t, items, 2)

	message := "chat outfit for " + email
	chunks := []string{
		"Go with this ",
		fmt.Sprintf("[[outfit: %s,%s]]", items["white-tee"], items["dark-jeans"]),
		" for the weekend.",
	}
	registerSmockerMocks(t, stylistStreamMock(message, chunks))

	gotoAndWait(t, page, webappURL+"/")
	waitForAlpine(t, page)
	require.NoError(t, page.GetByRole("link", playwright.PageGetByRoleOptions{Name: "Open full chat", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, page.WaitForURL(webappURL+"/ask"))
	waitForAlpine(t, page)

	require.NoError(t, expect.Locator(page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Plan an outfit for tomorrow", Exact: playwright.Bool(true)})).ToBeVisible())

	box := page.GetByRole("textbox", playwright.PageGetByRoleOptions{Name: "Message threads", Exact: playwright.Bool(true)})
	require.NoError(t, box.Fill(message))
	require.NoError(t, box.Press("Enter"))

	thread := page.Locator("#ask-thread")
	require.NoError(t, expect.Locator(thread.GetByText(message, playwright.LocatorGetByTextOptions{Exact: playwright.Bool(true)})).ToBeVisible())
	require.NoError(t, expect.Locator(box).ToHaveValue(""))
	require.NoError(t, expect.Locator(thread.GetByText("Go with this", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(false)})).ToBeVisible(playwright.LocatorAssertionsToBeVisibleOptions{Timeout: playwright.Float(30000)}))
	require.NoError(t, expect.Locator(thread.GetByText("White Crew Tee", playwright.LocatorGetByTextOptions{Exact: playwright.Bool(false)})).ToBeVisible())

	require.NoError(t, thread.GetByRole("button", playwright.LocatorGetByRoleOptions{Name: "Wear this", Exact: playwright.Bool(true)}).Click())
	require.NoError(t, expect.Locator(page.Locator("#toast-container")).ToContainText("Worn today"))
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
