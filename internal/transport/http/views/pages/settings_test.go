package pages_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/layouts"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitThemeAndLogoutReachable(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		page  templ.Component
		want  []string
		count map[string]int
	}{
		{
			name:  "settings offers appearance and log out",
			page:  pages.Settings(pages.SettingsView{Settings: service.Settings{}}),
			want:  []string{`aria-label="Theme"`, `value="light"`, `value="dark"`, `value="auto"`, `href="/logout"`, "Log out", "Delete account", "Weather location", "Share links", `x-show="installPrompt"`, "Install go threads"},
			count: map[string]int{`x-model="theme"`: 3},
		},
		{
			name: "layout keeps one theme state that follows the system in auto",
			page: layouts.Base("T", "home"),
			want: []string{"localStorage.getItem('theme') || 'auto'", "matchMedia('(prefers-color-scheme: dark)')", `x-effect="localStorage.setItem('theme', theme)"`},
		},
		{
			name: "shared layout keeps auto instead of overwriting it",
			page: layouts.Shared("T", layouts.ShareView{Token: "tok"}, layouts.OG{}),
			want: []string{"localStorage.getItem('theme') || 'auto'", `x-effect="localStorage.setItem('theme', theme)"`},
		},
		{
			name: "bare layout keeps auto instead of overwriting it",
			page: layouts.Bare("T", layouts.OG{}),
			want: []string{"localStorage.getItem('theme') || 'auto'", `x-effect="localStorage.setItem('theme', theme)"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, tt.page.Render(t.Context(), &buf))
			html := buf.String()
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for s, n := range tt.count {
				assert.Equal(t, n, strings.Count(html, s), s)
			}
		})
	}
}

func TestUnitOccasionSettings(t *testing.T) {
	t.Parallel()

	work := service.Occasion{ID: uuid.Must(uuid.NewV7()), Name: "Work"}
	old := service.Occasion{ID: uuid.Must(uuid.NewV7()), Name: `Old "job"`, Archived: true}

	tests := []struct {
		name      string
		occasions []service.Occasion
		wantIn    []string
		notWantIn []string
	}{
		{
			name:      "empty",
			wantIn:    []string{"No occasions yet", `hx-post="/settings/occasions"`},
			notWantIn: []string{"Archived", "Restore"},
		},
		{
			name:      "active rows rename and archive",
			occasions: []service.Occasion{work},
			wantIn:    []string{`hx-put="/settings/occasions/` + work.ID.String() + `"`, `hx-delete="/settings/occasions/` + work.ID.String() + `"`, `value="Work"`},
			notWantIn: []string{"Restore", "No occasions yet"},
		},
		{
			name:      "archived rows restore with json-safe vals",
			occasions: []service.Occasion{work, old},
			wantIn:    []string{"Archived", "Restore", `hx-vals="{&#34;name&#34;:&#34;Old \&#34;job\&#34;&#34;}"`},
			notWantIn: []string{`hx-put="/settings/occasions/` + old.ID.String()},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, pages.OccasionSettings(tt.occasions).Render(t.Context(), &buf))
			html := buf.String()
			for _, s := range tt.wantIn {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.notWantIn {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitLaundryThresholdForm(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   service.LaundryThresholds
		want []string
	}{
		{
			name: "blank categories show the default they inherit",
			in:   service.LaundryThresholds{Default: 5, ByCategory: map[string]int{"Tops": 3}},
			want: []string{
				`name="laundry_threshold" x-model.number="wears"`,
				`&#34;wears&#34;:5`,
				`name="laundry_threshold_tops" value="3"`,
				`name="laundry_threshold_bottoms" value="" placeholder="Default (5)"`,
				"Blank means it inherits the default.",
			},
		},
		{
			name: "shoes and accessories default to never wash",
			in:   service.LaundryThresholds{Default: 5},
			want: []string{
				`name="laundry_threshold_shoes" value="" placeholder="Default (never)"`,
				`name="laundry_threshold_accessories" value="" placeholder="Default (never)"`,
				"Shoes, accessories and leather or suede pieces default to never washed.",
			},
		},
		{
			name: "an explicit shoes threshold is kept",
			in:   service.LaundryThresholds{Default: 5, ByCategory: map[string]int{"Shoes": 10}},
			want: []string{`name="laundry_threshold_shoes" value="10"`},
		},
		{
			name: "placeholder follows a changed default",
			in:   service.LaundryThresholds{Default: 8},
			want: []string{`name="laundry_threshold_bottoms" value="" placeholder="Default (8)"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.LaundryThresholdForm(tt.in))
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
		})
	}
}

func TestUnitSettingsMinFit(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	require.NoError(t, pages.Settings(pages.SettingsView{Settings: service.Settings{MinFit: service.FitWell}}).Render(t.Context(), &buf))
	html := buf.String()
	for _, s := range []string{
		`id="suggestions"`, `href="#suggestions"`, "Only suggest outfits that fit at least", `hx-put="/settings/min-fit"`,
		"Any fit", "Fits badly", "Wearable", "Fits well", "Fits perfectly", `value="4" checked`,
	} {
		assert.Contains(t, html, s)
	}
	assert.NotContains(t, html, "Doesn&#39;t fit")
	assert.Equal(t, 1, strings.Count(html, `name="min_fit" value="4" checked`)+strings.Count(html, `name="min_fit" value="3" checked`), "one choice checked")
	assert.NotContains(t, html, `value="3" checked`)
}

func TestUnitSettingsTasteToggle(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name    string
		enabled bool
	}{
		{name: "on", enabled: true},
		{name: "off"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, pages.Settings(pages.SettingsView{Settings: service.Settings{TasteEnabled: tt.enabled}}).Render(t.Context(), &buf))
			html := buf.String()

			for _, s := range []string{`hx-put="/settings/taste"`, "Use my taste in suggestions", `role="switch"`, `name="taste_enabled"`, `href="/taste"`} {
				assert.Contains(t, html, s)
			}
			assert.Equal(t, tt.enabled, strings.Contains(html, `name="taste_enabled" value="true" checked`))
		})
	}
}
