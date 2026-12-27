package pages_test

import (
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitAskCardRenders(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name    string
		next    *service.UpcomingOccasion
		want    []string
		missing []string
	}{
		{
			name:    "no upcoming occasion falls back to today",
			want:    []string{`data-prompt="What should I wear today?"`},
			missing: []string{"tomorrow?"},
		},
		{
			name: "tomorrow",
			next: &service.UpcomingOccasion{Day: today.AddDate(0, 0, 1), Name: "Work"},
			want: []string{`data-prompt="What should I wear for Work tomorrow?"`},
		},
		{
			name: "later this week uses the weekday",
			next: &service.UpcomingOccasion{Day: today.AddDate(0, 0, 4), Name: "Friday prayer"},
			want: []string{`data-prompt="What should I wear for Friday prayer on Monday?"`},
		},
		{
			name: "a week or more away uses the date",
			next: &service.UpcomingOccasion{Day: today.AddDate(0, 0, 9), Name: "Date"},
			want: []string{`data-prompt="What should I wear for Date on Saturday 2 January?"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.AskCard(today, tt.next))

			for _, s := range append([]string{
				`hx-post="/ask"`, `name="message"`, `id="ask-answer"`, `href="/ask"`, `x-model="message"`,
				`placeholder="What should I wear to…"`, `hx-disinherit="hx-target hx-swap"`,
			}, tt.want...) {
				assert.Contains(t, html, s)
			}
			for _, s := range append([]string{"Plan an outfit for tomorrow", "Dress me for a job interview"}, tt.missing...) {
				assert.NotContains(t, html, s)
			}
			assert.LessOrEqual(t, strings.Count(html, "data-prompt="), 1)
		})
	}
}

func TestUnitAskPageRenders(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 24, 15, 0, 0, 0, time.UTC)
	active := service.StylistConversation{ID: uuid.Must(uuid.NewV7()), Title: "Interview outfit", UpdatedAt: now}
	other := service.StylistConversation{ID: uuid.Must(uuid.NewV7()), Title: "Weekend brunch", UpdatedAt: now.AddDate(0, 0, -1)}
	shirt := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Blue shirt", Category: "Tops"}
	turnID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		in         pages.AskPageInput
		want       []string
		notContain []string
	}{
		{
			name: "empty chat without history shows the start screen in one column",
			in: pages.AskPageInput{Now: now, Prompts: []pages.AskPrompt{
				{Icon: "📅", Title: "Thursday: Interview", Detail: "From your calendar", Message: "What should I wear to Interview on Thursday?", Tone: pages.AskToneInfo},
				{Icon: "🫧", Title: "Dress me around the laundry", Detail: "3 pieces need a wash", Message: "Dress me around the laundry.", Tone: pages.AskTonePink},
			}},
			want: []string{
				">Afternoon! What are we dressing for?</h1>",
				"threads · your stylist",
				`src="/static/img/gopher/happy.svg"`,
				`id="ask-root"`,
				`hx-target="#ask-root" hx-swap="outerHTML"`,
				`name="view" value="start"`,
				`aria-label="Message threads"`,
				`id="ask-errors"`,
				`data-prompt="What should I wear to Interview on Thursday?"`,
				"Thursday: Interview",
				"3 pieces need a wash",
				`class="border-border bg-info text-ink flex size-9`,
				`class="border-border bg-accent text-ink flex size-9`,
				"threads sees your wardrobe, calendar, wishlist, this week&#39;s weather and your taste notes. Photos aren&#39;t sent.",
				`x-data="{ message: &#34;&#34;, drawer: false }"`,
			},
			notContain: []string{`id="ask-sidebar"`, "Recent chats", "☰ Chats", `id="ask-thread"`, "🧵", `name="conversation_id"`},
		},
		{
			name: "empty chat with history keeps the drawer and lists three recent chats",
			in: pages.AskPageInput{Now: now, Conversations: []service.StylistConversation{
				active, other,
				{ID: uuid.Must(uuid.NewV7()), Title: "Gig night", UpdatedAt: now.AddDate(0, 0, -2)},
				{ID: uuid.Must(uuid.NewV7()), Title: "Lisbon packing", UpdatedAt: now.AddDate(0, 0, -3)},
			}},
			want: []string{
				"Recent chats",
				"All chats →",
				"☰ Chats",
				`id="ask-sidebar"`,
				`:data-open="drawer"`,
				"-translate-x-full flex-col gap-3 overflow-y-auto border-r-3 p-4 transition-transform duration-200 data-open:translate-x-0\"",
				`class="bg-ink/50 fixed inset-0 z-50"`,
			},
			notContain: []string{"lg:sticky", ":class="},
		},
		{
			name: "a pending first turn renders the chat with the user's message streaming",
			in: pages.AskPageInput{
				Now:           now,
				Active:        active,
				Pending:       &pages.AskPendingTurn{Message: "What for Thursday?", TurnID: turnID},
				Conversations: []service.StylistConversation{active},
			},
			want: []string{
				`id="ask-root"`,
				"What for Thursday?",
				`sse-connect="/ask/stream?turn=` + turnID.String() + `"`,
				">Interview outfit</h2>",
				`value="` + active.ID.String() + `"`,
				"$refs.end.scrollIntoView({ block: 'end' })",
				"lg:sticky",
			},
			notContain: []string{"What are we dressing for?", `hx-swap-oob="innerHTML"`},
		},
		{
			name: "saved conversation renders its messages and highlights the sidebar row",
			in: pages.AskPageInput{
				Now:    now,
				Active: active,
				Messages: []pages.AskThreadMessage{
					{FromUser: true, Parts: []pages.AskThreadPart{{Text: "What for Thursday?"}}},
					{Parts: []pages.AskThreadPart{{Text: "Try this"}, {Items: []service.Item{shirt}}}},
				},
				Conversations: []service.StylistConversation{active, other},
			},
			want: []string{
				"What for Thursday?",
				"Try this",
				"Blue shirt",
				"Suggested outfit",
				">Interview outfit</h2>", ">Ask threads</h1>",
				`value="` + active.ID.String() + `"`,
				`href="/ask/` + active.ID.String() + `" aria-current="page"`,
				`hx-delete="/ask/conversations/` + active.ID.String() + `?active=true"`,
				`hx-delete="/ask/conversations/` + other.ID.String() + `"`,
				`hx-include="#ask-conversation-id"`,
				"Weekend brunch",
				"$refs.end.scrollIntoView({ block: 'end' })",
				`src="/static/img/gopher/happy.svg" alt="" class="size-8 sm:size-10"`,
				`:data-open="drawer"`,
			},
			notContain: []string{"What are we dressing for?", "No chats yet", "🧵", ":class="},
		},
		{
			name: "saved replies render markdown while user messages stay literal",
			in: pages.AskPageInput{
				Now:    now,
				Active: active,
				Messages: []pages.AskThreadMessage{
					{FromUser: true, Parts: []pages.AskThreadPart{{Text: "make it **pop**"}}},
					{Parts: []pages.AskThreadPart{{Text: "Go **bold**:\n- red tee\n- jeans\n\n<script>alert(1)</script>"}}},
				},
			},
			want: []string{
				"make it **pop**",
				`<div class="chat-prose text-foreground text-sm leading-relaxed"><p>Go <strong>bold</strong>:</p>`,
				"<ul>\n<li>red tee</li>\n<li>jeans</li>\n</ul>",
			},
			notContain: []string{"<strong>pop</strong>", "<script>alert(1)</script>"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.AskPage(tt.in))

			for _, want := range tt.want {
				assert.Contains(t, html, want)
			}
			for _, unwanted := range tt.notContain {
				assert.NotContains(t, html, unwanted)
			}
		})
	}
}

func TestUnitAskConversationList(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 24, 15, 0, 0, 0, time.UTC)
	at := func(updated time.Time) []service.StylistConversation {
		return []service.StylistConversation{{ID: uuid.Must(uuid.NewV7()), Title: "Chat", UpdatedAt: updated}}
	}

	tests := []struct {
		name string
		in   pages.AskConversationListInput
		want string
	}{
		{name: "today shows the time", in: pages.AskConversationListInput{Now: now, Conversations: at(now.Add(-2 * time.Hour))}, want: "13:00"},
		{name: "yesterday", in: pages.AskConversationListInput{Now: now, Conversations: at(now.AddDate(0, 0, -1))}, want: "Yesterday"},
		{name: "this week shows the weekday", in: pages.AskConversationListInput{Now: now, Conversations: at(now.AddDate(0, 0, -3))}, want: "Monday"},
		{name: "this year shows the date", in: pages.AskConversationListInput{Now: now, Conversations: at(now.AddDate(0, -2, 0))}, want: "24 Oct"},
		{name: "older shows the year", in: pages.AskConversationListInput{Now: now, Conversations: at(now.AddDate(-1, 0, 0))}, want: "24 Dec 2025"},
		{name: "no search results", in: pages.AskConversationListInput{Now: now, Query: "tux"}, want: "No chats match “tux”."},
		{name: "rename form", in: pages.AskConversationListInput{Now: now, Conversations: at(now)}, want: `name="title"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Contains(t, render(t, pages.AskConversationList(tt.in)), tt.want)
		})
	}
}

func TestUnitAskConversationFieldRenders(t *testing.T) {
	t.Parallel()

	id := uuid.Must(uuid.NewV7())

	tests := []struct {
		name string
		id   uuid.UUID
		oob  bool
		want string
	}{
		{name: "new chat has no id", id: uuid.Nil, want: `value=""`},
		{name: "swaps out of band with the new id", id: id, oob: true, want: `value="` + id.String() + `" hx-swap-oob="true"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Contains(t, render(t, pages.AskConversationField(tt.id, tt.oob)), tt.want)
		})
	}
}

func TestUnitAskChatTurnRenders(t *testing.T) {
	t.Parallel()

	turnID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name    string
		message string
		want    []string
	}{
		{
			name:    "echoes the message and streams the reply",
			message: "dress me",
			want: []string{
				"dress me",
				`sse-connect="/ask/stream?turn=` + turnID.String() + `"`,
				`aria-label="threads is typing"`,
				`id="ask-errors" hx-swap-oob="innerHTML"`,
			},
		},
		{
			name:    "escapes markup in the message",
			message: "<b>hi</b>",
			want:    []string{"&lt;b&gt;hi&lt;/b&gt;"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.AskChatTurn(tt.message, turnID))

			for _, want := range tt.want {
				assert.Contains(t, html, want)
			}
			assert.NotContains(t, html, "<b>hi</b>")
		})
	}
}

func TestUnitAskConnectRenders(t *testing.T) {
	t.Parallel()

	turnID := uuid.Must(uuid.NewV7())
	html := render(t, pages.AskConnect(turnID))
	assert.Contains(t, html, `hx-ext="sse"`)
	assert.Contains(t, html, `sse-connect="/ask/stream?turn=`+turnID.String()+`"`)
	assert.Contains(t, html, `sse-close="done"`)
	assert.Contains(t, html, `hx-swap="beforeend"`)
}

func TestUnitAskOutfitCardRenders(t *testing.T) {
	t.Parallel()

	items := []service.Item{
		{Name: "Blue shirt", Category: "Tops"},
		{Name: "Jeans", Category: "Bottoms"},
	}
	html := render(t, pages.AskOutfitCard(items))
	assert.Contains(t, html, "Blue shirt")
	assert.Contains(t, html, "Jeans")
}

func TestUnitAskOutfitCardWearForm(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	items := []service.Item{{ID: itemID, Name: "Blue shirt", Category: "Tops"}}
	html := render(t, pages.AskOutfitCard(items))

	assert.Contains(t, html, `hx-post="/ask/wear"`)
	assert.Contains(t, html, `name="item_ids"`)
	assert.Contains(t, html, itemID.String())
	assert.Contains(t, html, `type="date"`)
	assert.Contains(t, html, "Wear this")
}

func TestUnitAskWearDoneRenders(t *testing.T) {
	t.Parallel()

	html := render(t, pages.AskWearDone("Planned for Thu 26 Dec"))
	assert.Contains(t, html, "Planned for Thu 26 Dec")
}
