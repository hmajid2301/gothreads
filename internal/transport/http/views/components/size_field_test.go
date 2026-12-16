package components_test

import (
	"bytes"
	"html"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/components"
)

func TestUnitSizeFieldClearsFitWithSystem(t *testing.T) {
	t.Parallel()

	in := components.SizeFieldInput{
		Category: "Tops",
		Size: service.ItemSize{
			Main: &service.Size{System: service.SizeLetter, Value: "M"}, Fit: service.FitSmall, FitNote: "tight",
		},
	}

	var buf bytes.Buffer
	require.NoError(t, components.SizeField(in).Render(t.Context(), &buf))
	body := html.UnescapeString(buf.String())

	assert.Contains(t, body, `"fitNote":"tight"`)
	assert.Contains(t, body, `if (!system) { fit = ''; fitNote = '' }`)
	assert.Contains(t, body, `x-model="fitNote"`)
	assert.Contains(t, body, `this.system = ''; this.value = ''; this.fit = ''; this.fitNote = ''; this.extra = []`)
}
