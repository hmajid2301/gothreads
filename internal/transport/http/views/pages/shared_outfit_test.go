package pages_test

import (
	"bytes"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/layouts"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitSharedOutfitDetailSizes(t *testing.T) {
	t.Parallel()

	outfit := service.Outfit{
		Name: "Weekend",
		Items: []service.Item{
			{
				ID: uuid.Must(uuid.NewV7()), Name: "Coat", Category: "Outerwear",
				Size: service.ItemSize{
					Main:    &service.Size{System: service.SizeUKTailored, Value: "38R"},
					Extra:   []service.Size{{System: service.SizeEUTailored, Value: "48R"}},
					Fit:     service.FitSmall,
					FitNote: "Tight in the shoulders",
				},
			},
			{ID: uuid.Must(uuid.NewV7()), Name: "Scarf", Category: "Accessories"},
		},
	}

	tests := []struct {
		name          string
		view          layouts.ShareView
		want          []string
		wantNotInBody []string
	}{
		{name: "hidden by default", view: layouts.ShareView{Token: "tok"}, wantNotInBody: []string{"UK tailored", "38R", "Runs small", "Tight in the shoulders"}},
		{name: "shown when on", view: layouts.ShareView{Token: "tok", ShowSizes: true}, want: []string{"UK 38R / EU 48R", "Runs small"}, wantNotInBody: []string{"Tight in the shoulders"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, pages.SharedOutfitDetail(tt.view, outfit).Render(t.Context(), &buf))
			for _, s := range tt.want {
				assert.Contains(t, buf.String(), s)
			}
			for _, s := range tt.wantNotInBody {
				assert.NotContains(t, buf.String(), s)
			}
		})
	}
}

func TestUnitOutfitDetailHidesSizes(t *testing.T) {
	t.Parallel()

	outfit := service.Outfit{
		Name: "Weekend",
		Items: []service.Item{{
			ID: uuid.Must(uuid.NewV7()), Name: "Coat", Category: "Outerwear",
			Size: service.ItemSize{Main: &service.Size{System: service.SizeUKTailored, Value: "38R"}},
		}},
	}

	var buf bytes.Buffer
	require.NoError(t, pages.OutfitDetail(outfit, time.Time{}).Render(t.Context(), &buf))
	assert.Contains(t, buf.String(), "Coat")
	assert.NotContains(t, buf.String(), "UK 38R")
}
