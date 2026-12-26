package pages_test

import (
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitAIPhotoDisclosure(t *testing.T) {
	date := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, tt := range []struct {
		name string
		view templ.Component
		want string
	}{
		{"Style", pages.ItemDetailPage(pages.ItemDetailInput{Item: service.Item{Name: "White Tee"}}), "up to 5 wardrobe covers"},
		{"Buy", pages.BuyCheckPanel(pages.BuyCheckPanelInput{}), "up to 3 wardrobe covers"},
		{"Rating", pages.OutfitRatingPanel(pages.OutfitRatingPanelInput{}), "Up to 8 photos total"},
		{"Fit", pages.ItemFitTab(service.ItemFitView{Photos: []service.FitPhoto{{Pose: service.FitPoseFront}}}), "Up to 5 fit photos"},
		{"Fit photos", pages.FitPhotosPanel(pages.FitPhotosPageInput{Photos: []service.FitPhoto{{Pose: service.FitPoseFront}}}), "Up to 5 fit photos"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			html := render(t, tt.view)
			require.Contains(t, html, `<dialog x-ref="disclosure" aria-label="What threads sends"`)
			require.Contains(t, html, tt.want)
		})
	}

	trip := pages.TripFillArea(pages.TripView{Trip: service.Trip{Settings: service.TripSettings{Depart: date, Return: date}}})
	require.Contains(t, render(t, trip), "It does not send calendar photos.")
}
