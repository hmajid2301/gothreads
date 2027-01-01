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

	"gothreads/internal/clock"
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

func TestUnitCalendarHandler_PlanAheadPicker(t *testing.T) {
	t.Parallel()

	day := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	outfit := func(name string) service.Outfit { return service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: name} }
	office, gym, sofa, linen := outfit("Office"), outfit("Gym"), outfit("Sofa"), outfit("Linen")
	all := service.OutfitBrowse{Outfits: []service.Outfit{office, gym, sofa, linen}}

	tests := []struct {
		name       string
		query      string
		hxTarget   string
		now        time.Time
		wantFilter func(f service.OutfitFilter) bool
		want       []string
		missing    []string
	}{
		{
			name:       "opening the modal confirms the date and starts on the suggestion",
			query:      fmt.Sprintf("?plan_ahead=1&try=%s", gym.ID),
			hxTarget:   "calendar-plan-picker",
			wantFilter: func(f service.OutfitFilter) bool { return !f.Active() },
			want: []string{
				"Pick an outfit for Wednesday 30 December", "data-plan-ahead-suggestion", fmt.Sprintf("picked: [&#34;%s&#34;]", gym.ID),
				`id="plan-picker-filters"`, `id="plan-picker-q"`, `id="plan-picker-results"`, `id="plan-picker-errors"`,
				`hx-get="/calendar/days/2026-12-30/outfits?plan_ahead=1"`, `hx-post="/calendar/entries?plan_ahead=1"`, "data-plan-submit",
			},
			missing: []string{`id="day-picker-`, "picker-filters&#39;", "data-day-pane", "day-pane-errors", "closest [data-day-pane]"},
		},
		{
			name:       "a suggestion that isn't offered opens on the plain picker",
			query:      fmt.Sprintf("?plan_ahead=1&try=%s", uuid.Must(uuid.NewV7())),
			hxTarget:   "calendar-plan-picker",
			wantFilter: func(f service.OutfitFilter) bool { return !f.Active() },
			want:       []string{"Pick an outfit for Wednesday 30 December", "picked: []"},
			missing:    []string{"data-plan-ahead-suggestion"},
		},
		{
			name:       "filters keep the mode and the target date",
			query:      "?plan_ahead=1&q=o&fav=1",
			hxTarget:   "plan-picker-results",
			wantFilter: func(f service.OutfitFilter) bool { return f.Q == "o" && f.Favourite },
			want: []string{
				`form="plan-picker-filters"`, `hx-get="/calendar/days/2026-12-30/outfits?plan_ahead=1"`, `hx-target="#plan-picker-results"`,
				"data-pick-one", `hx-post="/calendar/entries?plan_ahead=1"`, "data-plan-submit",
			},
			missing: []string{"day-picker-", "closest [data-day-pane]", "Pick an outfit for"},
		},
		{
			name:       "the editor picker keeps its own ids",
			query:      "?panel=1&view=week&q=o&fav=1",
			hxTarget:   "calendar-plan-picker",
			wantFilter: func(f service.OutfitFilter) bool { return f.Q == "o" },
			want:       []string{`form="day-picker-filters"`, `hx-target="#day-picker-results"`, `hx-post="/calendar/entries?panel=1&amp;view=week"`},
			missing:    []string{"plan-picker", "plan_ahead", "data-plan-submit", "Pick an outfit for"},
		},
		{
			name:       "planning today submits as worn",
			query:      "?plan_ahead=1&today=2026-12-30",
			hxTarget:   "calendar-plan-picker",
			now:        day.Add(9 * time.Hour),
			wantFilter: func(f service.OutfitFilter) bool { return !f.Active() },
			want:       []string{">Wore it</button>", "&#34;Wore it&#34; + "},
			missing:    []string{">Plan</button>"},
		},
		{
			name:       "planning tomorrow submits as a plan",
			query:      "?plan_ahead=1&today=2026-12-29",
			hxTarget:   "calendar-plan-picker",
			now:        day.AddDate(0, 0, -1).Add(9 * time.Hour),
			wantFilter: func(f service.OutfitFilter) bool { return !f.Active() },
			want:       []string{">Plan</button>", "&#34;Plan&#34; + "},
			missing:    []string{">Wore it</button>"},
		},
		{
			name:       "the browser's today wins over the server clock",
			query:      "?plan_ahead=1&today=2026-12-30",
			hxTarget:   "calendar-plan-picker",
			now:        day.AddDate(0, 0, -1).Add(23 * time.Hour),
			wantFilter: func(f service.OutfitFilter) bool { return !f.Active() },
			want:       []string{">Wore it</button>"},
			missing:    []string{">Plan</button>"},
		},
		{
			name:       "without the browser's today the server clock decides",
			query:      "?plan_ahead=1",
			hxTarget:   "calendar-plan-picker",
			now:        day.Add(9 * time.Hour),
			wantFilter: func(f service.OutfitFilter) bool { return !f.Active() },
			want:       []string{">Wore it</button>"},
			missing:    []string{">Plan</button>"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, cal, outfits, collections := setupCalendarPickerTest(t)
			cal.EXPECT().GetEntries(mock.Anything, day).Return(nil, nil)
			collections.EXPECT().List(mock.Anything, "").Return(nil, nil)
			outfits.EXPECT().BrowseOutfits(mock.Anything, mock.MatchedBy(tt.wantFilter)).Return(all, nil)

			req := authedRequest(t, http.MethodGet, fmt.Sprintf("/calendar/days/2026-12-30/outfits%s", tt.query), nil, uuid.Must(uuid.NewV7()))
			now := tt.now
			if now.IsZero() {
				now = day.AddDate(0, 0, -1).Add(9 * time.Hour)
			}
			req = req.WithContext(clock.WithNow(req.Context(), now))
			req.SetPathValue("date", "2026-12-30")
			req.Header.Set("HX-Target", tt.hxTarget)
			w := httptest.NewRecorder()

			handler.ShowDayOutfits(w, req)

			assert.Equal(t, http.StatusOK, w.Code)
			for _, s := range tt.want {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.missing {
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
