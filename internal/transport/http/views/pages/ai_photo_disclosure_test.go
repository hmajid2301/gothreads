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
		{"Style", pages.ItemDetailPage(pages.ItemDetailInput{Item: service.Item{Name: "White Tee"}}), "up to five wardrobe covers"},
		{"Buy", pages.BuyCheckPanel(pages.BuyCheckPanelInput{}), "up to three wardrobe covers; sizing uses size data"},
		{"Trip", pages.TripFillArea(pages.TripView{Trip: service.Trip{Settings: service.TripSettings{Depart: date, Return: date}}}), "It does not send calendar photos."},
	} {
		t.Run(tt.name, func(t *testing.T) { require.Contains(t, render(t, tt.view), tt.want) })
	}
}
