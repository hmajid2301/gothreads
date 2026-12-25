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
}

func TestUnitAskPageRenders(t *testing.T) {
	t.Parallel()

	html := render(t, pages.AskPage(time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)))

	tests := []struct {
		name string
		want string
	}{
		{name: "date eyebrow", want: "Thursday 24 December"},
		{name: "greeting bubble", want: "Ask me what to wear and I"},
		{name: "thread target", want: `id="ask-thread"`},
		{name: "composer posts chat view", want: `hx-post="/ask"`},
		{name: "composer appends to thread", want: `hx-target="#ask-thread"`},
		{name: "chat view field", want: `name="view" value="chat"`},
		{name: "message field", want: `name="message"`},
		{name: "errors slot", want: `id="ask-errors"`},
		{name: "suggestion chip", want: `data-prompt="Plan an outfit for tomorrow"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Contains(t, html, tt.want)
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
