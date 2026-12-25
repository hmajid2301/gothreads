package components_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/transport/http/views/components"
)

func TestUnitInputFieldAI(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		value      string
		aiDetected bool
		want       []string
		missing    []string
	}{
		{
			name:       "AI filled value uses ink on the pastel",
			value:      "MR MARVIS",
			aiDetected: true,
			want:       []string{"bg-accent-light text-ink", `value="MR MARVIS"`},
			missing:    []string{"text-foreground"},
		},
		{
			name:       "AI field without a value stays on the card",
			aiDetected: true,
			want:       []string{"bg-card text-foreground"},
			missing:    []string{"bg-accent-light"},
		},
		{
			name:    "manual value stays on the card",
			value:   "Uniqlo",
			want:    []string{"bg-card text-foreground"},
			missing: []string{"bg-accent-light"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, components.InputFieldAI("brand", "Brand", tt.value, tt.aiDetected).Render(t.Context(), &buf))
			input := buf.String()[strings.Index(buf.String(), "<input"):]

			for _, s := range tt.want {
				assert.Contains(t, input, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, input, s)
			}
		})
	}
}
