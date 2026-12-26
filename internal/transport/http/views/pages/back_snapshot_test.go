package pages_test

import (
	"testing"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitBackSnapshotPagesHaveNoClassBindings(t *testing.T) {
	t.Parallel()

	item := service.Item{
		ID:       uuid.Must(uuid.NewV7()),
		Name:     "Rust Bomber Jacket",
		Category: "Tops",
		ImageURL: "/images/front.png",
		Photos:   []service.ItemPhoto{{ID: uuid.Must(uuid.NewV7()), ImageURL: "/images/back.png"}},
		Size:     service.ItemSize{Main: &service.Size{System: service.SizeLetter, Value: "M"}},
	}
	photos := []service.FitPhoto{{Pose: service.FitPoseFront, ImageURL: "/images/f.png"}, {Pose: service.FitPoseArmsUp, ImageURL: "/images/a.png"}}
	check := service.FitCheck{ID: uuid.Must(uuid.NewV7()), ItemID: item.ID, Status: "done", Level: service.FitWell}

	tests := []struct {
		name string
		page templ.Component
		want []string
	}{
		{
			name: "item detail gallery",
			page: pages.ItemDetailPage(pages.ItemDetailInput{Item: item, Today: "2026-12-20"}),
			want: []string{`aria-pressed="true" :aria-pressed="active === 0"`, "aria-pressed:border-primary"},
		},
		{
			name: "edit item gallery and size fit",
			page: pages.EditItem(pages.EditItemInput{Item: item}),
			want: []string{"aria-pressed:ring-primary", "has-checked:bg-primary"},
		},
		{
			name: "new item drop zone",
			page: pages.NewItem(pages.NewItemInput{}),
			want: []string{`:data-over="over"`, "data-over:bg-secondary"},
		},
		{
			name: "fit check poses and level",
			page: pages.FitCheckPage(pages.FitCheckPageInput{Item: item, Check: check, Photos: photos}),
			want: []string{`aria-pressed="true" :aria-pressed="pose === &#39;front&#39;"`, "aria-pressed:bg-foreground"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, tt.page)

			assert.NotContains(t, html, ":class", "htmx snapshots this page for Back, so Alpine toggles attributes, not classes")
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
		})
	}
}
