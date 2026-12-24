package pages_test

import (
	"testing"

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
