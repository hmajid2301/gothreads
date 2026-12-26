package pages_test

import (
	"bytes"
	"fmt"
	"html"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitSizesPage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		page       service.SizesPage
		want       []string
		wantNot    []string
		wantStates map[string]string
	}{
		{
			name: "sizes come before measurements and units sit in the header",
			page: sizesFixture(service.UnitsImperial),
			want: []string{
				`hx-put="/sizes/units"`, `hx-vals="{"units":"imperial"}"`,
				`aria-current="page" hx-put="/sizes/units" hx-swap="outerHTML" hx-sync="this:replace" hx-target="#sizes-measurements" hx-vals="{"units":"imperial"}"`,
				"What you usually take", "Body measurements", "🔒 never sent to AI",
			},
			wantNot: []string{"Save measurements", "Add size", "Pick a system"},
		},
		{
			name: "saved, prefilled and suggested chips",
			page: sizesFixture(service.UnitsMetric),
			wantStates: map[string]string{
				"size-tops-m": "on", "size-tops-l": "off",
				"size-shirts-40": "suggest", "size-shoes-9": "prefill",
				"size-jackets-40r": "off", "size-jackets-cut-40r": "off",
			},
			want: []string{
				`id="size-tops-m" name="value" value="M" checked`,
				"14 of 18 tops in your wardrobe are M",
				"Suggested from your 2 shirts · tap to confirm",
				"4 of 4 pairs of shoes in your wardrobe are UK 9 · tap to keep",
				"UK 9 ≈ EU 43 ≈ US 10",
				`id="size-row-shirts" data-size-row`,
				`hx-post="/sizes/mine" hx-trigger="change" hx-target="#size-row-shirts" hx-swap="outerHTML" hx-sync="closest [data-size-row]:replace"`,
				`<input type="hidden" name="category" value="Tops"> <input type="hidden" name="system" value="chest">`,
			},
		},
		{
			name: "brand exceptions and other saved sizes",
			page: sizesFixture(service.UnitsMetric),
			want: []string{
				"Uniqlo: L", `aria-label="Remove Uniqlo: L"`, fmt.Sprintf(`hx-delete="/sizes/mine/%s?row=tops" hx-target="#size-row-tops" hx-sync="closest [data-size-row]:replace"`, sizesFixtureID),
				"＋ brand exception", "Other saved sizes", "Accessories · One size",
			},
		},
		{
			name: "waist and leg steppers post the next size",
			page: sizesFixture(service.UnitsMetric),
			want: []string{
				`id="size-bottoms-waist-down" hx-post="/sizes/mine" hx-vals="{"category":"Bottoms","system":"waist_leg","value":"31/32"}"`,
				`id="size-bottoms-leg-up" hx-post="/sizes/mine" hx-vals="{"category":"Bottoms","system":"waist_leg","value":"32/33"}"`,
				`aria-label="Leg up, 32/33"`, "Keep 32/32",
			},
		},
		{
			name: "measurements autosave per field in groups",
			page: sizesFixture(service.UnitsImperial),
			want: []string{
				`hx-put="/sizes/measurements" hx-trigger="change, input delay:600ms" hx-vals="{"kind":"height","units":"imperial"}" hx-target="#measurement-height-status"`,
				`<div data-measure-field>`, `hx-sync="closest [data-measure-field]:replace"`,
				`id="measurement-height" name="value" value="70"`, "updated 4 Mar 2026",
				"Upper body", "Lower body", "Feet", "Height & weight",
				`id="measure-progress-body" class="text-muted-foreground ml-auto text-xs font-medium">1 of 2`,
				`id="measure-progress-upper" class="text-muted-foreground ml-auto text-xs font-medium">0 of 4`,
				"Saves as you type.",
			},
		},
		{
			name: "more sizes select offers sizes outside the chip window",
			page: sizesFixture(service.UnitsMetric),
			want: []string{
				`<label for="size-shoes-more" class="sr-only">More shoes sizes</label>`,
				`hx-post="/sizes/mine" hx-trigger="change" hx-target="#size-row-shoes"`,
				`<option value="" selected disabled>More sizes</option>`,
				`<option value="12">12</option>`, `<option value="6.5">6½</option>`,
				`id="size-jackets-more"`, `<option value="34R">34</option>`, `<option value="50R">50</option>`,
			},
			wantNot: []string{`<option value="9">`, `<option value="40R">40</option>`, `id="size-tops-more"`, `id="size-bottoms-more"`},
		},
		{
			name:    "metric shows centimetres",
			page:    sizesFixture(service.UnitsMetric),
			want:    []string{`value="177.8"`},
			wantNot: []string{`value="70"`},
		},
		{
			name:    "empty page has rows with defaults and no other sizes",
			page:    service.SizesPage{Units: service.UnitsMetric, Rows: emptyRows()},
			want:    []string{"Tops", "Jeans & trousers", "Keep 32/32", `id="size-tops-m"`},
			wantNot: []string{"Other saved sizes", "tap to confirm", "≈ EU"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, pages.Sizes(tt.page).Render(t.Context(), &buf))
			body := html.UnescapeString(buf.String())

			for _, s := range tt.want {
				assert.Truef(t, strings.Contains(body, s), "missing %q", s)
			}
			for _, s := range tt.wantNot {
				assert.Falsef(t, strings.Contains(body, s), "unexpected %q", s)
			}
			for id, state := range tt.wantStates {
				assert.Equalf(t, state, chipState(body, id), "chip %s", id)
			}
			assert.Less(t, strings.Index(body, "What you usually take"), strings.Index(body, "Body measurements"))
		})
	}
}

func TestUnitSizesMineSavedMarker(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		saved service.SizeRowQuery
		want  string
	}{
		{name: "marks the saved row", saved: service.SizeRowQuery{Category: "Tops", System: service.SizeChest}, want: `id="size-row-shirts-saved"`},
		{name: "no marker without a save", saved: service.SizeRowQuery{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, pages.SizesMine(sizesFixture(service.UnitsMetric), tt.saved).Render(t.Context(), &buf))

			assert.Equal(t, tt.want != "", strings.Contains(buf.String(), "Saved ✓"))
			if tt.want != "" {
				assert.Contains(t, buf.String(), tt.want)
				assert.Equal(t, 1, strings.Count(buf.String(), "Saved ✓"))
			}
		})
	}
}

func TestUnitMeasurementSaved(t *testing.T) {
	t.Parallel()

	page := service.SizesPage{Measurements: []service.Measurement{{Kind: service.MeasureFootLength, Value: 270}}}

	var buf bytes.Buffer
	require.NoError(t, pages.MeasurementSaved(page, service.MeasureFootWidth).Render(t.Context(), &buf))

	assert.Contains(t, buf.String(), "Saved ✓")
	assert.Contains(t, buf.String(), `id="measure-progress-feet" hx-swap-oob="true"`)
	assert.Contains(t, buf.String(), "1 of 2")
}

const sizesFixtureID = "0190a2b4-0000-7000-8000-000000000001"

func sizesFixture(units service.Units) service.SizesPage {
	m := service.Size{System: service.SizeLetter, Value: "M"}
	l := service.Size{System: service.SizeLetter, Value: "L"}
	rows := emptyRows()
	rows[0].Saved = &m
	rows[0].Suggestion = &service.SizeSuggestion{Size: m, Count: 14, Total: 18, Confident: true}
	rows[0].Exceptions = []service.MySize{{ID: uuid.FromStringOrNil(sizesFixtureID), Category: "Tops", Brand: "Uniqlo", Size: l}}
	rows[1].Suggestion = &service.SizeSuggestion{Size: service.Size{System: service.SizeChest, Value: "40"}, Count: 2, Total: 2}
	rows[3].Suggestion = &service.SizeSuggestion{Size: service.Size{System: service.SizeUK, Value: "9"}, Count: 4, Total: 4, Confident: true}
	return service.SizesPage{
		Units:        units,
		Measurements: []service.Measurement{{Kind: service.MeasureHeight, Value: 1778, UpdatedAt: time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)}},
		Rows:         rows,
		Other:        []service.MySize{{ID: uuid.Must(uuid.NewV7()), Category: "Accessories", Size: service.Size{System: service.SizeOneSize, Value: "One size"}}},
	}
}

func emptyRows() []service.SizeRow {
	rows, _ := service.SizeRows(nil, nil)
	return rows
}

func chipState(body, id string) string {
	m := regexp.MustCompile(fmt.Sprintf(`<label data-state="([a-z]+)"[^>]*><input type="radio" id="%s"`, regexp.QuoteMeta(id))).FindStringSubmatch(body)
	if m == nil {
		return ""
	}
	return m[1]
}
