package pages_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/a-h/templ"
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
			name: "settings offers appearance and log out",
			page: pages.Settings(service.Settings{}),
			want: []string{`aria-labelledby="appearance-heading"`, `value="light"`, `value="dark"`, `value="auto"`, `aria-labelledby="account-heading"`, `href="/logout"`, "Log out"},
			count: map[string]int{`x-model="theme"`: 3},
		},
		{
			name: "layout keeps one theme state that follows the system in auto",
			page: layouts.Base("T", "home"),
			want: []string{"localStorage.getItem('theme') || 'auto'", "matchMedia('(prefers-color-scheme: dark)')", `x-effect="localStorage.setItem('theme', theme)"`},
		},
		{
			name: "shared layout keeps auto instead of overwriting it",
			page: layouts.Shared("T", layouts.ShareView{Token: "tok"}, "wardrobe"),
			want: []string{"localStorage.getItem('theme') || 'auto'", `x-effect="localStorage.setItem('theme', theme)"`},
		},
		{
			name: "bare layout keeps auto instead of overwriting it",
			page: layouts.Bare("T"),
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
				`name="laundry_threshold" value="5"`,
				`name="laundry_threshold_tops" value="3"`,
				`name="laundry_threshold_shoes" value="" placeholder="Default (5)"`,
				"Blank means it inherits the default.",
			},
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
