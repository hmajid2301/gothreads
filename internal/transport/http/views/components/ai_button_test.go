package components_test

import (
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/require"

	"gothreads/internal/config"
	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/components"
)

func TestUnitAIButton(t *testing.T) {
	for _, tt := range []struct {
		name         string
		state        components.AIState
		want, absent []string
	}{
		{"idle", components.AIIdle, []string{"Find style matches", `hx-post="/start"`, "What threads sends", "up to 5 wardrobe covers", "bg-accent text-2xs text-ink"}, []string{"aria-busy", "Undo"}},
		{"pending", components.AIPending, []string{"Finding matches…", `aria-busy="true"`, "bg-ai-stripes", "Cancel", `hx-get="/cancel"`}, []string{`hx-post="/start"`}},
		{"done", components.AIDone, []string{"Find style matches", "Undo", "8000"}, []string{"aria-busy"}},
		{"error", components.AIError, []string{"Try again", `hx-post="/start"`}, []string{"Undo", "aria-busy"}},
		{"off", components.AIOff, []string{"Set up AI in Settings", `href="/settings#ai"`, "disabled"}, []string{`hx-post="/start"`, "Undo"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			in := components.AIButtonInput{Label: "Find style matches", PendingLabel: "Finding matches…", Action: service.AIStyleMatches,
				State: tt.state, Attrs: templ.Attributes{"hx-post": "/start"}, Cancel: templ.Attributes{"hx-get": "/cancel"}, Undo: templ.Raw(`<button type="button">Undo</button>`)}
			var html strings.Builder
			require.NoError(t, components.AIButton(in).Render(t.Context(), &html))

			for _, want := range tt.want {
				require.Contains(t, html.String(), want)
			}
			for _, absent := range tt.absent {
				require.NotContains(t, html.String(), absent)
			}
		})
	}
}

func TestUnitAIButtonWithoutProvider(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		action       service.AIAction
		want, absent []string
	}{
		{name: "provider actions turn off", action: service.AIStyleMatches, want: []string{"Set up AI in Settings", " disabled>"}, absent: []string{`hx-post="/start"`}},
		{name: "local actions keep working", action: service.AICalendarFill, want: []string{`hx-post="/start"`, "What threads sends"}, absent: []string{"Set up AI in Settings", " disabled>"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			in := components.AIButtonInput{Label: "Go", Action: tt.action, Attrs: templ.Attributes{"hx-post": "/start"}}
			var html strings.Builder

			require.NoError(t, components.AIButton(in).Render(config.WithoutAI(t.Context()), &html))

			for _, want := range tt.want {
				require.Contains(t, html.String(), want)
			}
			for _, absent := range tt.absent {
				require.NotContains(t, html.String(), absent)
			}
		})
	}
}
