package components_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/components"
)

func TestUnitAIPrivacyLine(t *testing.T) {
	for _, tt := range []struct {
		name         string
		action       service.AIAction
		want, absent []string
	}{
		{
			name:   "chat says what it sees and that photos stay home",
			action: service.AIStylistChat,
			want: []string{
				"threads sees your wardrobe, calendar, wishlist, this week&#39;s weather and your taste notes. Photos aren&#39;t sent.",
				"What threads sends",
				"Your calendar for the next 7 days.",
			},
		},
		{
			name:   "actions with photos say how many",
			action: service.AIStyleMatches,
			want:   []string{"Up to 6 photos go to your AI provider."},
		},
		{
			name:   "unknown actions render nothing",
			action: service.AIAction(0),
			absent: []string{"<p", "What threads sends"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var html strings.Builder

			require.NoError(t, components.AIPrivacyLine(tt.action).Render(t.Context(), &html))

			for _, want := range tt.want {
				require.Contains(t, html.String(), want)
			}
			for _, absent := range tt.absent {
				require.NotContains(t, html.String(), absent)
			}
		})
	}
}
