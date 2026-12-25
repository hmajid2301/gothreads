package components_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/components"
)

func TestUnitFitComponents(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		component templ.Component
		want      []string
		notWant   []string
		count     map[string]int
	}{
		{
			name:      "bar shows the word and filled segments",
			component: components.FitBar(service.FitBadly),
			want:      []string{"Fits badly", `aria-label="Fit on you: Fits badly"`},
			count:     map[string]int{"bg-foreground": 2, "bg-border-soft": 3},
		},
		{
			name:      "bar for unset level",
			component: components.FitBar(service.FitNone),
			want:      []string{"Not checked yet"},
			count:     map[string]int{"bg-foreground": 0, "bg-border-soft": 5},
		},
		{
			name:      "badge uses pastel with ink text",
			component: components.FitBadge(service.FitWell),
			want:      []string{"bg-secondary text-ink ring-ink", "Fits well"},
		},
		{
			name:      "unset badge stays readable in dark mode",
			component: components.FitBadge(service.FitNone),
			want:      []string{"bg-surface text-foreground ring-border"},
			notWant:   []string{"text-ink", "ring-ink"},
		},
		{
			name:      "picker posts each level and marks the current one",
			component: components.FitLevelPicker(components.FitLevelPickerInput{URL: "/items/1/fit", Current: service.FitWearable}),
			want:      []string{`hx-put="/items/1/fit"`, `hx-vals="{&#34;level&#34;:3}"`, `aria-pressed="true"`, "Doesn&#39;t fit", "Fits perfectly"},
			count:     map[string]int{"<button": 5, `aria-pressed="true"`: 1},
		},
		{
			name:      "picker in form mode sets a hidden input",
			component: components.FitLevelPicker(components.FitLevelPickerInput{Name: "level", Current: service.FitBadly}),
			want:      []string{`name="level"`, `x-model.number="level"`, `x-data="{ level: 2 }"`},
			notWant:   []string{"hx-put"},
		},
		{
			name:      "finding row shows direction and photo",
			component: components.FitFindingRow(service.FitFinding{Rule: "Room to layer", Status: "issue", Direction: "tight", Note: "Pulls across the back", Pose: service.FitPoseArmsUp}, 2),
			want:      []string{"Room to layer", "too tight", "Pulls across the back", "Arms up", "bg-accent", ">2<"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, tt.component.Render(t.Context(), &buf))
			html := buf.String()
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, html, s)
			}
			for s, n := range tt.count {
				assert.Equal(t, n, strings.Count(html, s), s)
			}
			assert.NotContains(t, html, "★")
		})
	}
}
