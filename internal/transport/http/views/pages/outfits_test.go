package pages_test

import (
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitOutfitCard(t *testing.T) {
	t.Parallel()

	tee := service.Item{Name: "Tee", Category: "Tops", ImageURL: "/img/tee.jpg"}
	jeans := service.Item{Name: "Jeans", Category: "Bottoms", ImageURL: "/img/jeans.jpg"}
	beanie := service.Item{Name: "Beanie", Category: "Accessories"}
	scarf := service.Item{Name: "Scarf", Category: "Accessories"}

	tests := []struct {
		name    string
		outfit  service.Outfit
		want    []string
		notWant []string
	}{
		{
			name:    "cover photo replaces the tiles",
			outfit:  service.Outfit{Name: "Walk", Cover: "/cover.jpg", Items: []service.Item{tee}},
			want:    []string{`src="/cover.jpg"`},
			notWant: []string{`src="/img/tee.jpg"`},
		},
		{
			name:   "no cover shows 2x2 tiles",
			outfit: service.Outfit{Name: "Walk", Items: []service.Item{tee, jeans}},
			want:   []string{`src="/img/tee.jpg"`, `src="/img/jeans.jpg"`, "grid-cols-2"},
		},
		{
			name:    "duplicate categories collapse into a count",
			outfit:  service.Outfit{Name: "Walk", Items: []service.Item{tee, beanie, scarf}},
			want:    []string{"2× Accessories"},
			notWant: []string{"> Accessories <", ">Accessories<"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			tt.outfit.ID = uuid.Must(uuid.NewV7())
			html := render(t, pages.Outfits([]service.Outfit{tt.outfit}, ""))
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.notWant {
				assert.NotContains(t, html, s)
			}
		})
	}
}

func TestUnitOutfitDetailHeader(t *testing.T) {
	t.Parallel()

	outfit := service.Outfit{
		ID:        uuid.Must(uuid.NewV7()),
		Name:      "Cold Morning Walk",
		CreatedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		Items: []service.Item{
			{Name: "Tee", Category: "Tops", ImageURL: "/img/tee.jpg"},
			{Name: "Beanie", Category: "Accessories"},
			{Name: "Scarf", Category: "Accessories"},
		},
	}

	html := render(t, pages.OutfitDetail(outfit))
	_, body, ok := strings.Cut(html, "<main")
	require.True(t, ok)
	assert.Equal(t, 1, strings.Count(body, "Cold Morning Walk"))
	assert.Contains(t, body, "2× Accessories")
	assert.Contains(t, body, "grid-cols-2")
}
