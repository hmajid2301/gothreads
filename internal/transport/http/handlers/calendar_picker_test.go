package handlers_test

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gothreads/internal/service"
	httptransport "gothreads/internal/transport/http"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitCalendarHandler_ShowDayOutfits(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	pyjamas := service.Collection{ID: uuid.Must(uuid.NewV7()), Name: "Pyjamas"}
	flannel := service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Flannel PJs", Tags: []string{"pyjamas"}}
	waffle := service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Waffle PJs", Tags: []string{"pyjamas"}}
	office := service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Office", Tags: []string{"work"}}
	gym := service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Gym"}
	memberships := map[uuid.UUID][]uuid.UUID{flannel.ID: {pyjamas.ID}, waffle.ID: {pyjamas.ID}}
	planned := service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: day, OutfitID: gym.ID, OutfitName: "Gym", Status: service.OutfitDayPlanned}

	tests := []struct {
		name       string
		query      string
		entries    []service.OutfitDay
		wantFilter func(f service.OutfitFilter) bool
		browse     service.OutfitBrowse
		browseErr  error
		listErr    error
		wantStatus int
		wantInBody []string
		notInBody  []string
	}{
		{
			name:  "reads every filter and keeps the chips on",
			query: fmt.Sprintf("?panel=1&view=week&q=+pj+&tag=Work&tag=smart&fav=1&notworn=1&collection=%s", pyjamas.ID),
			wantFilter: func(f service.OutfitFilter) bool {
				return f.Q == "pj" && fmt.Sprint(f.Tags) == "[work smart]" && f.Favourite && f.NotWornLately &&
					f.Collection != nil && *f.Collection == pyjamas.ID && f.SearchTags && f.AllTags && f.Sort == service.SortLongestWorn
			},
			browse: service.OutfitBrowse{
				Outfits: []service.Outfit{flannel, waffle, office, gym, {ID: uuid.Must(uuid.NewV7()), Name: "Sofa"}},
				Counts:  service.OutfitFacetCounts{Favourites: 3, NotWornLately: 5, Tags: []service.TagCount{{Tag: "pyjamas", N: 2}, {Tag: "work", N: 1}}},
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{
				`name="fav" value="1" checked`, `name="notworn" value="1" checked`, `name="tag" value="work" checked`, `name="tag" value="smart" checked`,
				fmt.Sprintf(`name="collection" value="%s" checked`, pyjamas.ID), "Pyjamas", "5 outfits", "Clear filters", "data-pick-one",
				"Flannel PJs: the least recently worn of these 5", `hx-post="/calendar/entries?panel=1&amp;view=week"`,
				`data-name="Flannel PJs"`, `data-tag-hint`, `value="pyjamas"`, "#pyjamas",
			},
			notInBody: []string{"data-collection="},
		},
		{
			name:       "an unknown collection is dropped",
			query:      fmt.Sprintf("?collection=%s", uuid.Must(uuid.NewV7())),
			wantFilter: func(f service.OutfitFilter) bool { return f.Collection == nil && !f.Active() },
			browse:     service.OutfitBrowse{Outfits: []service.Outfit{office}},
			wantStatus: http.StatusOK,
			wantInBody: []string{`data-name="Office"`, "1 outfit"},
			notInBody:  []string{"Clear filters", "data-pick-one"},
		},
		{
			name:       "collections fold up and the day's outfits aren't offered",
			entries:    []service.OutfitDay{planned},
			wantFilter: func(f service.OutfitFilter) bool { return !f.Active() },
			browse: service.OutfitBrowse{
				Outfits: []service.Outfit{flannel, gym, office, waffle}, Memberships: memberships,
				Counts: service.OutfitFacetCounts{Collection: map[uuid.UUID]int{pyjamas.ID: 2}},
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{`data-collection="Pyjamas"`, "2 outfits ›", fmt.Sprintf(`name="collection" value="%s" class="sr-only"`, pyjamas.ID), `data-name="Office"`},
			notInBody:  []string{`data-name="Flannel PJs"`, `data-name="Gym"`, "Clear filters"},
		},
		{
			name:       "a failed collection list still lists outfits",
			wantFilter: func(service.OutfitFilter) bool { return true },
			listErr:    errors.New("boom"),
			browse:     service.OutfitBrowse{Outfits: []service.Outfit{flannel, waffle}, Memberships: memberships},
			wantStatus: http.StatusOK,
			wantInBody: []string{`data-name="Flannel PJs"`, `data-name="Waffle PJs"`},
		},
		{
			name:       "nothing matching says so",
			query:      "?q=linen",
			wantFilter: func(f service.OutfitFilter) bool { return f.Q == "linen" },
			wantStatus: http.StatusOK,
			wantInBody: []string{"No outfits match.", "0 outfits", "Clear filters"},
		},
		{
			name:       "a failed browse is a toast",
			wantFilter: func(service.OutfitFilter) bool { return true },
			browseErr:  errors.New("boom"),
			wantStatus: http.StatusInternalServerError,
			wantInBody: []string{"Failed to load outfits"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, cal, outfits, collections := setupCalendarPickerTest(t)
			cal.EXPECT().GetEntries(mock.Anything, day).Return(tt.entries, nil)
			listed := []service.Collection{pyjamas}
			if tt.listErr != nil {
				listed = nil
			}
			collections.EXPECT().List(mock.Anything, "").Return(listed, tt.listErr)
			outfits.EXPECT().BrowseOutfits(mock.Anything, mock.MatchedBy(tt.wantFilter)).Return(tt.browse, tt.browseErr)

			req := authedRequest(t, http.MethodGet, fmt.Sprintf("/calendar/days/2026-12-30/outfits%s", tt.query), nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("date", "2026-12-30")
			w := httptest.NewRecorder()

			handler.ShowDayOutfits(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.notInBody {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func setupCalendarPickerTest(t *testing.T) (*handlers.CalendarHandler, *mocks.MockCalendarService, *mocks.MockOutfitService, *mocks.MockCollectionLister) {
	t.Helper()

	cal := mocks.NewMockCalendarService(t)
	outfits := mocks.NewMockOutfitService(t)
	collections := mocks.NewMockCollectionLister(t)
	handler := handlers.NewCalendarHandler(handlers.NewCalendarHandlerInput{
		Logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		Calendar:    cal,
		Outfits:     outfits,
		Collections: collections,
		Validate:    httptransport.NewRequestValidator(),
	})
	return handler, cal, outfits, collections
}
