package pages_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitItemStateBanner(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	repairID := uuid.Must(uuid.NewV7())
	today := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	dropped := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	left := time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)
	archived := service.Item{
		ID: itemID, Archived: true, ArchivedNote: "Sold on Vinted",
		Archive: service.ArchiveDetails{Destination: "sold", Why: "doesnt_fit", LeftOn: &left},
	}

	tests := []struct {
		name    string
		in      pages.ItemStateInput
		oob     bool
		want    []string
		missing []string
	}{
		{
			name: "archived offers unarchive",
			in:   pages.ItemStateInput{Item: archived, Today: today},
			want: []string{
				`id="item-state-banner"`, "bg-surface", ">Archived<", "data-archive-badge", "Left 3 Nov", "Doesn&#39;t fit", "Sold on Vinted",
				fmt.Sprintf(`hx-post="/items/%s/unarchive"`, itemID), ">Unarchive<", "bg-primary text-ink shadow-btn",
			},
			missing: []string{"bg-info", "Mark collected"},
		},
		{
			name: "at repair names the repairer and offers collect",
			in: pages.ItemStateInput{
				Item:       service.Item{ID: itemID, AtRepair: true},
				OpenRepair: &service.Repair{ID: repairID, DoneBy: "Tailor Joe", DroppedOn: &dropped},
				Today:      today,
			},
			want: []string{
				"bg-info text-ink", ">At repair<", "At Tailor Joe since 2 Dec",
				fmt.Sprintf(`hx-get="/repairs/%s/collect?from=item"`, repairID), "open-repair-modal", ">Mark collected<",
			},
			missing: []string{"Unarchive", "bg-surface"},
		},
		{
			name: "at repair without details",
			in:   pages.ItemStateInput{Item: service.Item{ID: itemID, AtRepair: true}, OpenRepair: &service.Repair{ID: repairID}, Today: today},
			want: []string{">At the repairer<"},
		},
		{
			name:    "draft asks to finish the details",
			in:      pages.ItemStateInput{Item: service.Item{ID: itemID, IsDraft: true}, Today: today},
			oob:     true,
			want:    []string{`hx-swap-oob="true"`, "bg-highlight text-ink", ">Draft<", fmt.Sprintf(`href="/items/%s/edit"`, itemID), ">Finish the details<"},
			missing: []string{"text-muted-foreground", "bg-surface"},
		},
		{
			name:    "no state leaves a hidden slot",
			in:      pages.ItemStateInput{Item: service.Item{ID: itemID}, Today: today},
			oob:     true,
			want:    []string{`<div id="item-state-banner" hx-swap-oob="true" hidden></div>`},
			missing: []string{"Eyebrow", "Unarchive", "Draft"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			html := render(t, pages.ItemStateBanner(tt.in, tt.oob))
			for _, s := range tt.want {
				assert.Contains(t, html, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, html, s)
			}
		})
	}
}
