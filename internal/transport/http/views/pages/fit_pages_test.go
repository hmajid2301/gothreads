package pages_test

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/transport/http/views/layouts"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitFitPages(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	guideID := uuid.Must(uuid.NewV7())
	item := service.Item{ID: itemID, Name: "Rust Bomber Jacket", Category: "Outerwear"}
	three := []service.FitPhoto{
		{Pose: service.FitPoseFront, ImageURL: "/images/f.png"},
		{Pose: service.FitPoseBack, ImageURL: "/images/b.png"},
		{Pose: service.FitPoseArmsUp, ImageURL: "/images/a.png"},
	}
	defaults := service.DefaultFitRules["Outerwear"]
	saved := []service.FitRule{{ID: uuid.Must(uuid.NewV7()), Name: "Collar", Rule: "Sits flat", GuideID: guideID}, {ID: uuid.Must(uuid.NewV7()), Name: "Hem", Rule: "At the belt"}}
	guides := []service.FitGuide{{ID: guideID, Kind: "link", Title: "Bomber fit", URL: "https://example.com/fit"}, {ID: uuid.Must(uuid.NewV7()), Kind: "photo", Title: "Reference", ImageURL: "/images/r.png", ItemID: itemID}}

	tests := []struct {
		name    string
		page    templ.Component
		want    []string
		missing []string
		count   map[string]int
	}{
		{
			name: "pose slots with three photos",
			page: pages.FitPhotosPage(pages.FitPhotosPageInput{Item: item, Photos: three}),
			want: []string{
				"3 of 5 poses", "Check fit with 3 photos", fmt.Sprintf(`hx-post="/items/%s/fit/checks"`, itemID),
				fmt.Sprintf(`hx-post="/items/%s/fit/photos/side"`, itemID), fmt.Sprintf(`hx-delete="/items/%s/fit/photos/front"`, itemID),
				`capture="environment"`, "Arms up", "shows if the hem rides up", "Retake", `hx-ext="ignore:json-enc"`,
			},
			count: map[string]int{`capture="environment"`: 5, "Remove": 3},
		},
		{
			name:    "pose slots empty",
			page:    pages.FitPhotosPage(pages.FitPhotosPageInput{Item: item}),
			want:    []string{"0 of 5 poses", "Add at least one photo to check the fit"},
			missing: []string{"Check fit with", "Remove"},
		},
		{
			name: "built-in rules for an item",
			page: pages.FitRulesPage(pages.FitRulesPageInput{Category: "Outerwear", Item: &item, Rules: defaults}),
			want: []string{
				"What the check looks for · Outerwear", "built-in", "Seam sits on the shoulder bone",
				`hx-post="/fit/rules/Outerwear"`, "Only for Rust Bomber Jacket", fmt.Sprintf(`value="%s"`, itemID),
				fmt.Sprintf(`href="/items/%s#fit"`, itemID),
			},
			count: map[string]int{"built-in": 5, `aria-label="Move up"`: 4, `aria-label="Move down"`: 4},
		},
		{
			name: "saved rules and guides",
			page: pages.FitRulesPage(pages.FitRulesPageInput{Category: "Outerwear", Rules: saved, Guides: guides}),
			want: []string{
				"Collar", "from Bomber fit", fmt.Sprintf(`hx-put="/fit/rules/Outerwear/%s"`, saved[0].ID),
				fmt.Sprintf(`hx-delete="/fit/rules/Outerwear/%s"`, saved[1].ID), "Bomber fit", "Reference",
				fmt.Sprintf(`hx-post="/fit/guides/%s/suggest" hx-vals="{&#34;category&#34;:&#34;Outerwear&#34;}"`, guideID), "Only for this item",
			},
			missing: []string{"built-in", "Only for Rust Bomber Jacket"},
		},
		{
			name: "suggestions pending poll",
			page: pages.FitRuleSuggestions(pages.FitRuleSuggestionsInput{Category: "Outerwear", GuideID: guideID, JobID: guideID, Status: service.JobStatusProcessing}),
			want: []string{`hx-trigger="every 2s"`, "Reading the guide…"},
		},
		{
			name: "suggestions ready",
			page: pages.FitRuleSuggestions(pages.FitRuleSuggestionsInput{Category: "Outerwear", GuideID: guideID, Status: service.JobStatusCompleted, Suggestions: []ai.FitRuleSuggestion{{Name: "Length", Rule: "Below the hip"}}}),
			want: []string{"Length", "Below the hip", `hx-post="/fit/rules/Outerwear/accept"`, "Add", "Dismiss"},
			missing: []string{"every 2s"},
		},
		{
			name: "suggestions failed",
			page: pages.FitRuleSuggestions(pages.FitRuleSuggestionsInput{Category: "Outerwear", GuideID: guideID, Status: service.JobStatusFailed}),
			want: []string{"Couldn't suggest rules"},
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
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
			for s, n := range tt.count {
				assert.Equal(t, n, strings.Count(html, s), s)
			}
		})
	}
}

func TestUnitOutfitDetailFit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		items   []service.Item
		want    []string
		missing []string
	}{
		{
			name:  "lowest main piece",
			items: []service.Item{{Category: "Tops", Fit: service.ItemFit{Level: service.FitBadly}}, {Category: "Accessories", Fit: service.ItemFit{Level: service.FitDoesntFit}}},
			want:  []string{"Fit on you", "Fits badly"},
		},
		{
			name:    "only an accessory rated",
			items:   []service.Item{{Category: "Accessories", Fit: service.ItemFit{Level: service.FitDoesntFit}}},
			missing: []string{"Fit on you", "Doesn&#39;t fit"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, pages.OutfitDetail(pages.OutfitDetailInput{Outfit: service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Weekend", Items: tt.items}, Today: time.Now()}).Render(t.Context(), &buf))
			for _, s := range tt.want {
				assert.Contains(t, buf.String(), s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, buf.String(), s)
			}
		})
	}
}

func TestUnitSharedPagesHideFit(t *testing.T) {
	t.Parallel()

	outfit := service.Outfit{Name: "Weekend", Items: []service.Item{{
		ID: uuid.Must(uuid.NewV7()), Name: "Coat", Category: "Outerwear",
		Fit: service.ItemFit{Level: service.FitBadly, SetBy: service.FitSetByAI, CheckID: uuid.Must(uuid.NewV7())},
	}}}
	var buf bytes.Buffer
	require.NoError(t, pages.SharedOutfitDetail(layouts.ShareView{Token: "tok", OwnerName: "Sam"}, outfit).Render(t.Context(), &buf))
	for _, s := range []string{"/fit/", "Fits badly", "Fit on you"} {
		assert.NotContains(t, buf.String(), s)
	}
}
