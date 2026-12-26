package handlers_test

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitShowWardrobe_AtRepair(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	y, m, d := time.Now().UTC().Date()
	past := time.Date(y, m, d, 0, 0, 0, 0, time.UTC).AddDate(0, 0, -2)
	blazer := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Blazer", Category: "Outerwear", AtRepair: true, RepairDueOn: &past, RepairNextDueOn: &past}

	tests := []struct {
		name     string
		url      string
		atRepair int
		want     []string
		missing  []string
	}{
		{name: "repair=1 filters to items at repair", url: "/wardrobe?repair=1", atRepair: 1, want: []string{"Blazer", `data-status-badge="overdue"`, `href="/wardrobe"`}},
		{name: "chip shows when something is at repair", url: "/wardrobe", atRepair: 1, want: []string{`type="checkbox" name="repair" value="1"`}},
		{name: "chip hides when nothing is at repair", url: "/wardrobe", missing: []string{`name="repair"`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			handler, itemSvc, _ := setupWardrobeTest(t)
			if strings.Contains(tt.url, "repair=1") {
				itemSvc.EXPECT().SearchItems(mock.Anything, service.ItemFilter{AtRepair: true, Sort: service.ItemSortCategory}).Return([]service.Item{blazer}, nil)
			} else {
				itemSvc.EXPECT().ListItems(mock.Anything).Return([]service.Item{}, nil)
			}
			itemSvc.EXPECT().FacetCounts(mock.Anything).Return(service.FacetCounts{AtRepair: tt.atRepair}, nil)
			itemSvc.EXPECT().ListItemFilterValues(mock.Anything).Return(service.ItemFilterValues{}, nil)

			w := httptest.NewRecorder()
			handler.ShowWardrobe(w, authedRequest(t, http.MethodGet, tt.url, nil, userID))

			require.Equal(t, http.StatusOK, w.Code)
			for _, s := range tt.want {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitHomeRepairs(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	y, m, d := time.Now().UTC().Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	past, later := today.AddDate(0, 0, -2), today.AddDate(0, 0, 4)
	overdue := service.Repair{ID: uuid.Must(uuid.NewV7()), ItemName: "Blazer", DoneBy: "Tailor Joe", DueOn: &past}
	away := service.Repair{ID: uuid.Must(uuid.NewV7()), ItemName: "Boots", DueOn: &later}

	tests := []struct {
		name    string
		repairs []service.Repair
		want    []string
		missing []string
	}{
		{name: "overdue first with the rest counted", repairs: []service.Repair{away, overdue}, want: []string{"Collect the Blazer from Tailor Joe", "2 days late", "1 more at repair", fmt.Sprintf("/repairs/%s/collect?from=home", overdue.ID)}},
		{name: "one away", repairs: []service.Repair{away}, want: []string{"Collect the Boots", "Due back"}, missing: []string{"more at repair", "days late"}},
		{name: "nothing open", missing: []string{`id="needs-you"`, "Collect the"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, hm := setupHomeHandler(t)
			lister := mocks.NewMockHomeRepairLister(t)
			open := true
			lister.EXPECT().ListRepairs(mock.Anything, service.RepairFilter{Open: &open}).Return(tt.repairs, nil)
			handler := handlers.NewWardrobeHandler(handlers.NewWardrobeHandlerInput{
				Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Service: hm.items, Outfits: hm.outfits,
				Calendar: hm.calendar, LastWorn: hm.lastWorn, Weather: hm.weather, Repairs: lister,
			})
			hm.items.EXPECT().ListItems(mock.Anything).Return([]service.Item{}, nil)
			hm.outfits.EXPECT().HasOutfits(mock.Anything).Return(false, nil)
			hm.calendar.EXPECT().ListRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil)

			w := httptest.NewRecorder()
			handler.ShowHome(w, authedRequest(t, http.MethodGet, "/", nil, userID))

			require.Equal(t, http.StatusOK, w.Code)
			for _, s := range tt.want {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}
