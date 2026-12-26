package components_test

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/transport/http/views/components"
)

func TestUnitInstallAppButton(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		variant components.InstallVariant
		want    []string
	}{
		{name: "sheet row", variant: components.InstallSheet, want: []string{"bg-primary text-ink", "Install go threads"}},
		{name: "settings card", variant: components.InstallSettings, want: []string{"rounded-card", "Install go threads", "Add it to your home screen"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, components.InstallAppButton(tt.variant).Render(t.Context(), &buf))
			html := buf.String()

			assert.Contains(t, html, `<button type="button" x-show="installPrompt" x-cloak @click="installPrompt.prompt(); installPrompt = null"`)
			assert.NotContains(t, html, " id=", "htmx settle would undo x-show on same-id elements")
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
		})
	}
}
