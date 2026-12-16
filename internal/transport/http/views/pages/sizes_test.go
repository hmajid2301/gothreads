package pages_test

import (
	"bytes"
	"html"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitSizesPage(t *testing.T) {
	t.Parallel()

	uk9 := service.Size{System: service.SizeUK, Value: "9"}
	updated := time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)
	full := func(units service.Units) service.SizesPage {
		return service.SizesPage{
			Units:        units,
			Measurements: []service.Measurement{{Kind: service.MeasureHeight, Value: 1778, UpdatedAt: updated}},
			MySizes:      []service.MySize{{Category: "Shoes", Brand: "Nike", Size: uk9}},
			Hints:        []service.SizeHint{{Category: "Shoes", Brand: "Nike", Size: uk9, Count: 2, Text: "You own 2 Nike pairs of shoes in UK 9"}},
		}
	}

	tests := []struct {
		name    string
		page    service.SizesPage
		want    []string
		wantNot []string
	}{
		{
			name: "imperial page with hint and saved size",
			page: full(service.UnitsImperial),
			want: []string{
				"Measurements", "Units", "My sizes",
				"You own 2 Nike pairs of shoes in UK 9", "Use UK 9", `hx-post="/sizes/mine"`,
				"Nike · Shoes · UK 9", `"height":"70"`, "updated 4 Mar 2026", `hx-put="/sizes/units"`,
				`x-data="{ dirty: false }"`, `:disabled="dirty"`, `has-disabled:opacity-50`,
				`@measurements-dirty="dirty = $event.detail"`, `$dispatch('measurements-dirty'`,
				"Save your measurements before switching units", `x-show="dirty"`,
			},
		},
		{
			name:    "metric page shows centimetres",
			page:    full(service.UnitsMetric),
			want:    []string{`"height":"177.8"`},
			wantNot: []string{`"height":"70"`},
		},
		{
			name:    "empty page has no hint section",
			page:    service.SizesPage{Units: service.UnitsMetric},
			want:    []string{"Measurements", "Units", "My sizes", "No sizes saved yet."},
			wantNot: []string{"Suggestions from your wardrobe", "Use UK 9"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, pages.Sizes(tt.page).Render(t.Context(), &buf))
			body := html.UnescapeString(buf.String())

			for _, s := range tt.want {
				assert.Contains(t, body, s)
			}
			for _, s := range tt.wantNot {
				assert.NotContains(t, body, s)
			}
			for _, tag := range regexp.MustCompile(`<[^>]*x-show=[^>]*>`).FindAllString(body, -1) {
				assert.Contains(t, tag, "x-cloak")
			}
		})
	}
}

func TestUnitSizesPageHintButton(t *testing.T) {
	t.Parallel()

	page := service.SizesPage{
		Units: service.UnitsMetric,
		Hints: []service.SizeHint{{
			Category: "Shoes", Brand: "Nike", Count: 2,
			Size: service.Size{System: service.SizeUK, Value: "9"},
			Text: "You own 2 Nike pairs of shoes in UK 9",
		}},
	}

	var buf bytes.Buffer
	require.NoError(t, pages.Sizes(page).Render(t.Context(), &buf))

	m := regexp.MustCompile(`\shx-vals="([^"]*)"`).FindStringSubmatch(buf.String())
	require.Len(t, m, 2)
	assert.JSONEq(t, `{"category":"Shoes","system":"uk","value":"9","brand":"Nike"}`, strings.TrimSpace(html.UnescapeString(m[1])))
}

func TestUnitSizesPageMeasurementsOnlySendChanged(t *testing.T) {
	t.Parallel()

	page := service.SizesPage{
		Units:        service.UnitsImperial,
		Measurements: []service.Measurement{{Kind: service.MeasureHeight, Value: 1778, UpdatedAt: time.Now()}},
	}

	var buf bytes.Buffer
	require.NoError(t, pages.Sizes(page).Render(t.Context(), &buf))
	body := html.UnescapeString(buf.String())

	assert.Contains(t, body, `"initial":{`)
	assert.Contains(t, body, `"values":{`)
	assert.Contains(t, body, `filter(([k, v]) => v !== initial[k])`)
}
