package pages

import (
	"bytes"
	"regexp"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestUnitNoPlusNTile(t *testing.T) {
	t.Parallel()

	jacket := service.Item{ID: uuid.UUID{1}, Name: "Jacket", Category: "Outerwear", ImageURL: "/img/jacket.png"}
	tee := service.Item{ID: uuid.UUID{2}, Name: "Tee", Category: "Tops", ImageURL: "/img/tee.png"}
	jeans := service.Item{ID: uuid.UUID{3}, Name: "Jeans", Category: "Bottoms", ImageURL: "/img/jeans.png"}
	trainers := service.Item{ID: uuid.UUID{4}, Name: "Trainers", Category: "Shoes", ImageURL: "/img/trainers.png"}
	watch := service.Item{ID: uuid.UUID{5}, Name: "Watch", Category: "Accessories", ImageURL: "/img/watch.png"}
	belt := service.Item{ID: uuid.UUID{6}, Name: "Belt", Category: "Accessories", ImageURL: "/img/belt.png"}

	items := []service.Item{jacket, tee, jeans, trainers, watch, belt}
	outfit := service.Outfit{ID: uuid.UUID{7}, Name: "Weekend", Items: items}
	day := time.Date(2027, 6, 12, 0, 0, 0, 0, time.UTC)
	look := service.TripDay{Date: day, Title: "City walk", ItemIDs: []uuid.UUID{jacket.ID, tee.ID, jeans.ID, trainers.ID, watch.ID, belt.ID}}
	pieces := []service.TripPiece{{Item: jacket}, {Item: tee}, {Item: jeans}, {Item: trainers}, {Item: watch}, {Item: belt}}

	tests := []struct {
		name      string
		component templ.Component
		want      []string
		notWant   []string
	}{
		{
			name:      "item detail outfits using this",
			component: itemOutfits(jacket.ID, []service.Outfit{outfit}),
			want:      []string{`alt="Jacket"`, `alt="Tee"`, `alt="Jeans"`, `alt="Trainers"`},
			notWant:   []string{`alt="Watch"`, `alt="Belt"`},
		},
		{
			name:      "outfit draft card",
			component: draftOutfitCard(outfit),
			want:      []string{`alt="Jacket"`, `alt="Tee"`, `alt="Jeans"`, `alt="Trainers"`},
			notWant:   []string{`alt="Watch"`, `alt="Belt"`},
		},
		{
			name:      "share link collage",
			component: shareCollage(items),
			want:      []string{`alt="Jacket"`, `alt="Tee"`, `alt="Jeans"`, `alt="Trainers"`},
			notWant:   []string{`alt="Watch"`, `alt="Belt"`},
		},
		{
			name:      "trip day look",
			component: tripDay(TripView{Trip: service.Trip{ID: uuid.UUID{8}, Pieces: pieces}}, look, nil),
			want:      []string{`alt="Jacket"`, `alt="Tee"`, `alt="Jeans"`, `alt="Trainers"`},
			notWant:   []string{`alt="Watch"`, `alt="Belt"`},
		},
		{
			name:      "trip day picker",
			component: TripDayPicker(TripPicker{Date: day, Options: []TripPickerOption{{Outfit: outfit}}}),
			want:      []string{`alt="Jacket"`, `alt="Tee"`, `alt="Jeans"`, `alt="Trainers"`},
			notWant:   []string{`alt="Watch"`, `alt="Belt"`},
		},
		{
			name:      "trip builder rail",
			component: builderTripRail(BuilderTrip{TripID: uuid.UUID{9}, Days: []service.TripDay{look}}, items),
			want:      []string{`alt="Jacket"`, `alt="Tee"`},
			notWant:   []string{`alt="Trainers"`, `alt="Watch"`, `alt="Belt"`},
		},
	}

	plusTile := regexp.MustCompile(`\+\d`)

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := renderPlusN(t, tt.component)

			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, html, s)
			}
			assert.False(t, plusTile.MatchString(html), "found a +N tile in %s", html)
		})
	}
}

func renderPlusN(t *testing.T, c templ.Component) string {
	t.Helper()

	var buf bytes.Buffer
	require.NoError(t, c.Render(t.Context(), &buf))
	return buf.String()
}
