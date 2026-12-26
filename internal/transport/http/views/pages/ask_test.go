package pages_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitAskCardRenders(t *testing.T) {
	t.Parallel()

	html := render(t, pages.AskCard())
	assert.Contains(t, html, `hx-post="/ask"`)
	assert.Contains(t, html, `name="message"`)
	assert.Contains(t, html, `id="ask-answer"`)
	assert.Contains(t, html, `href="/ask"`)
	assert.Contains(t, html, `x-model="message"`)
	for _, prompt := range []string{"What should I wear today?", "Plan an outfit for tomorrow", "Dress me for a job interview", "What haven&#39;t I worn lately?"} {
		assert.Contains(t, html, `data-prompt="`+prompt+`"`)
	}
	assert.Contains(t, html, `$refs.composer.requestSubmit()`)
}

func TestUnitAskPageRenders(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 24, 15, 0, 0, 0, time.UTC)
	active := service.StylistConversation{ID: uuid.Must(uuid.NewV7()), Title: "Interview outfit", UpdatedAt: now}
	other := service.StylistConversation{ID: uuid.Must(uuid.NewV7()), Title: "Weekend brunch", UpdatedAt: now.AddDate(0, 0, -1)}
	shirt := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Blue shirt", Category: "Tops"}

	tests := []struct {
		name       string
		in         pages.AskPageInput
		want       []string
		notContain []string
	}{
		{
			name: "new chat shows the greeting and an empty conversation field",
			in:   pages.AskPageInput{Now: now},
			want: []string{
				"Thursday 24 December",
				"Ask me what to wear and I",
				`id="ask-thread"`,
				`hx-post="/ask"`,
				`hx-target="#ask-thread"`,
				`name="view" value="chat"`,
				`name="message"`,
				`id="ask-errors"`,
				`data-prompt="Plan an outfit for tomorrow"`,
				`id="ask-conversation-id" name="conversation_id" value=""`,
				`id="ask-heading" class="text-foreground min-w-0 flex-1 truncate text-lg font-bold">New chat</h2>`,
				`x-data="{ message: &#34;&#34;, drawer: false }"`,
				"No chats yet",
				`href="/ask/new"`,
				`hx-get="/ask/conversations"`,
			},
			notContain: []string{"$refs.end.scrollIntoView({ block: 'end' })"},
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
			},
			notContain: []string{"Ask me what to wear and I", "No chats yet"},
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
