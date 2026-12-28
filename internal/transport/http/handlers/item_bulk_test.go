package handlers_test

import (
	"encoding/json"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	httptransport "gothreads/internal/transport/http"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitItemBulkHandler(t *testing.T) {
	t.Parallel()

	a := uuid.Must(uuid.NewV7())
	b := uuid.Must(uuid.NewV7())

	tests := []struct {
		name        string
		body        string
		setup       func(*mocks.MockItemBulkService)
		wantStatus  int
		wantToast   string
		wantTrigger bool
		wantUndo    []string
	}{
		{
			name: "single id string from json-enc",
			body: `{"action":"archive","ids":"` + a.String() + `"}`,
			setup: func(m *mocks.MockItemBulkService) {
				m.EXPECT().BulkUpdate(mock.Anything, service.BulkItemsInput{Action: service.BulkArchive, IDs: []uuid.UUID{a}}).Return(service.BulkResult{Count: 1}, nil)
			},
			wantStatus: http.StatusOK, wantToast: "Archived 1 item", wantTrigger: true,
		},
		{
			name: "archive offers undo for the ids it archived",
			body: `{"action":"archive","ids":["` + a.String() + `","` + b.String() + `"]}`,
			setup: func(m *mocks.MockItemBulkService) {
				m.EXPECT().BulkUpdate(mock.Anything, service.BulkItemsInput{Action: service.BulkArchive, IDs: []uuid.UUID{a, b}}).
					Return(service.BulkResult{Count: 1, ArchivedIDs: []uuid.UUID{b}}, nil)
			},
			wantStatus: http.StatusOK, wantToast: "Archived 1 item", wantTrigger: true, wantUndo: []string{b.String()},
		},
		{
			name: "archive passes destination and why",
			body: `{"action":"archive","ids":"` + a.String() + `","destination":"donated","why":"doesnt_fit"}`,
			setup: func(m *mocks.MockItemBulkService) {
				m.EXPECT().BulkUpdate(mock.Anything, service.BulkItemsInput{Action: service.BulkArchive, IDs: []uuid.UUID{a}, Destination: "donated", Why: "doesnt_fit"}).
					Return(service.BulkResult{Count: 1, ArchivedIDs: []uuid.UUID{a}}, nil)
			},
			wantStatus: http.StatusOK, wantToast: "Archived 1 item", wantTrigger: true, wantUndo: []string{a.String()},
		},
		{
			name: "destination on another action is rejected",
			body: `{"action":"favourite","ids":"` + a.String() + `","destination":"sold"}`,
			setup: func(m *mocks.MockItemBulkService) {
				m.EXPECT().BulkUpdate(mock.Anything, service.BulkItemsInput{Action: service.BulkFavourite, IDs: []uuid.UUID{a}, Destination: "sold"}).
					Return(service.BulkResult{}, service.ErrInvalidBulkEdit)
			},
			wantStatus: http.StatusBadRequest, wantToast: "Choose items to update",
		},
		{
			name: "group as copies merges and renames",
			body: `{"action":"group_copies","ids":["` + a.String() + `","` + b.String() + `"],"copy_name":"White oxford"}`,
			setup: func(m *mocks.MockItemBulkService) {
				m.EXPECT().GroupItemsAsCopies(mock.Anything, service.GroupCopiesInput{ItemIDs: []uuid.UUID{a, b}, Name: "White oxford"}).
					Return([]service.Item{{ID: a}, {ID: b}}, nil)
			},
			wantStatus: http.StatusOK, wantToast: "Grouped as copies · ×2", wantTrigger: true,
		},
		{
			name: "group as copies refuses mixed categories with a form error",
			body: `{"action":"group_copies","ids":["` + a.String() + `","` + b.String() + `"]}`,
			setup: func(m *mocks.MockItemBulkService) {
				m.EXPECT().GroupItemsAsCopies(mock.Anything, service.GroupCopiesInput{ItemIDs: []uuid.UUID{a, b}}).Return(nil, service.ErrMixedCategories)
			},
			wantStatus: http.StatusBadRequest, wantToast: "Pick items from one category",
		},
		{
			name:       "group as copies name is capped",
			body:       `{"action":"group_copies","ids":["` + a.String() + `","` + b.String() + `"],"copy_name":"` + strings.Repeat("x", 256) + `"}`,
			setup:      func(*mocks.MockItemBulkService) {},
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "unknown destination",
			body:       `{"action":"archive","ids":"` + a.String() + `","destination":"eaten"}`,
			setup:      func(*mocks.MockItemBulkService) {},
			wantStatus: http.StatusBadRequest, wantToast: "must be one of",
		},
		{
			name:       "unknown why",
			body:       `{"action":"archive","ids":"` + a.String() + `","why":"bored"}`,
			setup:      func(*mocks.MockItemBulkService) {},
			wantStatus: http.StatusBadRequest, wantToast: "must be one of",
		},
		{
			name: "archive of already archived items has no undo",
			body: `{"action":"archive","ids":"` + a.String() + `"}`,
			setup: func(m *mocks.MockItemBulkService) {
				m.EXPECT().BulkUpdate(mock.Anything, service.BulkItemsInput{Action: service.BulkArchive, IDs: []uuid.UUID{a}}).Return(service.BulkResult{}, nil)
			},
			wantStatus: http.StatusOK, wantToast: "Archived 0 items", wantTrigger: true,
		},
		{
			name: "unarchive is a plain toast",
			body: `{"action":"unarchive","ids":["` + a.String() + `","` + b.String() + `"]}`,
			setup: func(m *mocks.MockItemBulkService) {
				m.EXPECT().BulkUpdate(mock.Anything, service.BulkItemsInput{Action: service.BulkUnarchive, IDs: []uuid.UUID{a, b}}).Return(service.BulkResult{Count: 2}, nil)
			},
			wantStatus: http.StatusOK, wantToast: "Restored 2 items", wantTrigger: true,
		},
		{
			name: "set formality",
			body: `{"action":"set_formality","ids":["` + a.String() + `","` + b.String() + `"],"formality":"casual","category":"Tops"}`,
			setup: func(m *mocks.MockItemBulkService) {
				m.EXPECT().BulkUpdate(mock.Anything, service.BulkItemsInput{Action: service.BulkSetFormality, IDs: []uuid.UUID{a, b}, Category: "Tops", Formality: "casual"}).Return(service.BulkResult{Count: 2}, nil)
			},
			wantStatus: http.StatusOK, wantToast: "Set formality on 2 items", wantTrigger: true,
		},
		{
			name: "add to collection",
			body: `{"action":"add_to_collection","ids":["` + a.String() + `","` + b.String() + `"],"collection_id":"` + b.String() + `"}`,
			setup: func(m *mocks.MockItemBulkService) {
				m.EXPECT().BulkUpdate(mock.Anything, service.BulkItemsInput{Action: service.BulkAddToCollection, IDs: []uuid.UUID{a, b}, CollectionID: b}).Return(service.BulkResult{Count: 1}, nil)
			},
			wantStatus: http.StatusOK, wantToast: "Added 1 item to collection", wantTrigger: true,
		},
		{
			name:       "add to collection needs a collection",
			body:       `{"action":"add_to_collection","ids":"` + a.String() + `"}`,
			setup:      func(*mocks.MockItemBulkService) {},
			wantStatus: http.StatusBadRequest, wantToast: "collection_id is required",
		},
		{
			name: "collection is ignored on other actions",
			body: `{"action":"favourite","ids":"` + a.String() + `","collection_id":"` + b.String() + `"}`,
			setup: func(m *mocks.MockItemBulkService) {
				m.EXPECT().BulkUpdate(mock.Anything, service.BulkItemsInput{Action: service.BulkFavourite, IDs: []uuid.UUID{a}}).Return(service.BulkResult{Count: 1}, nil)
			},
			wantStatus: http.StatusOK, wantToast: "Favourited 1 item", wantTrigger: true,
		},
		{
			name: "clear formality",
			body: `{"action":"set_formality","ids":"` + a.String() + `","formality":""}`,
			setup: func(m *mocks.MockItemBulkService) {
				m.EXPECT().BulkUpdate(mock.Anything, service.BulkItemsInput{Action: service.BulkSetFormality, IDs: []uuid.UUID{a}}).Return(service.BulkResult{Count: 1}, nil)
			},
			wantStatus: http.StatusOK, wantToast: "Cleared formality on 1 item", wantTrigger: true,
		},
		{
			name: "formality is ignored on other actions",
			body: `{"action":"favourite","ids":"` + a.String() + `","formality":"smart"}`,
			setup: func(m *mocks.MockItemBulkService) {
				m.EXPECT().BulkUpdate(mock.Anything, service.BulkItemsInput{Action: service.BulkFavourite, IDs: []uuid.UUID{a}}).Return(service.BulkResult{Count: 1}, nil)
			},
			wantStatus: http.StatusOK, wantToast: "Favourited 1 item", wantTrigger: true,
		},
		{
			name:       "bad formality value",
			body:       `{"action":"set_formality","ids":"` + a.String() + `","formality":"gym"}`,
			wantStatus: http.StatusBadRequest, wantToast: "must be one of",
		},
		{
			name: "set pattern",
			body: `{"action":"set_pattern","ids":["` + a.String() + `","` + b.String() + `"],"pattern":"stripes"}`,
			setup: func(m *mocks.MockItemBulkService) {
				m.EXPECT().BulkUpdate(mock.Anything, service.BulkItemsInput{Action: service.BulkSetPattern, IDs: []uuid.UUID{a, b}, Pattern: "stripes"}).Return(service.BulkResult{Count: 2}, nil)
			},
			wantStatus: http.StatusOK, wantToast: "Set pattern on 2 items", wantTrigger: true,
		},
		{
			name: "clear pattern",
			body: `{"action":"set_pattern","ids":"` + a.String() + `","pattern":""}`,
			setup: func(m *mocks.MockItemBulkService) {
				m.EXPECT().BulkUpdate(mock.Anything, service.BulkItemsInput{Action: service.BulkSetPattern, IDs: []uuid.UUID{a}}).Return(service.BulkResult{Count: 1}, nil)
			},
			wantStatus: http.StatusOK, wantToast: "Cleared pattern on 1 item", wantTrigger: true,
		},
		{
			name:       "bad pattern value",
			body:       `{"action":"set_pattern","ids":"` + a.String() + `","pattern":"spotted"}`,
			wantStatus: http.StatusBadRequest, wantToast: "must be one of",
		},
		{
			name: "pattern is ignored on other actions",
			body: `{"action":"favourite","ids":"` + a.String() + `","pattern":"stripes"}`,
			setup: func(m *mocks.MockItemBulkService) {
				m.EXPECT().BulkUpdate(mock.Anything, service.BulkItemsInput{Action: service.BulkFavourite, IDs: []uuid.UUID{a}}).Return(service.BulkResult{Count: 1}, nil)
			},
			wantStatus: http.StatusOK, wantToast: "Favourited 1 item", wantTrigger: true,
		},
		{
			name: "seasons as array",
			body: `{"action":"add_seasons","ids":["` + a.String() + `","` + b.String() + `"],"seasons":["winter","spring"]}`,
			setup: func(m *mocks.MockItemBulkService) {
				m.EXPECT().BulkUpdate(mock.Anything, service.BulkItemsInput{Action: service.BulkAddSeasons, IDs: []uuid.UUID{a, b}, Seasons: []string{"winter", "spring"}}).Return(service.BulkResult{Count: 2}, nil)
			},
			wantStatus: http.StatusOK, wantToast: "Added seasons to 2 items", wantTrigger: true,
		},
		{
			name: "single season string",
			body: `{"action":"remove_seasons","ids":"` + a.String() + `","seasons":"summer"}`,
			setup: func(m *mocks.MockItemBulkService) {
				m.EXPECT().BulkUpdate(mock.Anything, service.BulkItemsInput{Action: service.BulkRemoveSeasons, IDs: []uuid.UUID{a}, Seasons: []string{"summer"}}).Return(service.BulkResult{Count: 1}, nil)
			},
			wantStatus: http.StatusOK, wantToast: "Removed seasons from 1 item", wantTrigger: true,
		},
		{
			name: "put in wash",
			body: `{"action":"in_wash","ids":"` + a.String() + `"}`,
			setup: func(m *mocks.MockItemBulkService) {
				m.EXPECT().BulkUpdate(mock.Anything, service.BulkItemsInput{Action: service.BulkInWash, IDs: []uuid.UUID{a}}).Return(service.BulkResult{Count: 1}, nil)
			},
			wantStatus: http.StatusOK, wantToast: "Put in the wash: 1 item", wantTrigger: true,
		},
		{name: "no ids", body: `{"action":"archive"}`, wantStatus: http.StatusBadRequest, wantToast: "ids is required"},
		{name: "bad uuid", body: `{"action":"archive","ids":["nope"]}`, wantStatus: http.StatusBadRequest, wantToast: "Choose items to update"},
		{name: "unknown action", body: `{"action":"paint","ids":"` + a.String() + `"}`, wantStatus: http.StatusBadRequest, wantToast: "action"},
		{name: "category missing", body: `{"action":"set_category","ids":"` + a.String() + `"}`, wantStatus: http.StatusBadRequest, wantToast: "category"},
		{name: "malformed json", body: `{`, wantStatus: http.StatusBadRequest, wantToast: "Choose items to update"},
		{
			name: "service rejects input",
			body: `{"action":"add_seasons","ids":"` + a.String() + `","seasons":"bogus"}`,
			setup: func(m *mocks.MockItemBulkService) {
				m.EXPECT().BulkUpdate(mock.Anything, mock.Anything).Return(service.BulkResult{}, service.ErrInvalidBulkEdit)
			},
			wantStatus: http.StatusBadRequest, wantToast: "Choose items to update",
		},
		{
			name: "service failure",
			body: `{"action":"delete","ids":"` + a.String() + `"}`,
			setup: func(m *mocks.MockItemBulkService) {
				m.EXPECT().BulkUpdate(mock.Anything, mock.Anything).Return(service.BulkResult{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError, wantToast: "Failed to update items",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := mocks.NewMockItemBulkService(t)
			if tt.setup != nil {
				tt.setup(svc)
			}
			h := handlers.NewItemBulkHandler(handlers.NewItemBulkHandlerInput{
				Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Service: svc, Validate: httptransport.NewRequestValidator(),
			})
			req := httptest.NewRequest(http.MethodPost, "/items/bulk", strings.NewReader(tt.body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("HX-Request", "true")
			w := httptest.NewRecorder()

			h.Update(w, req)

			require.Equal(t, tt.wantStatus, w.Code)
			assert.Contains(t, w.Body.String(), tt.wantToast)
			assert.Equal(t, tt.wantTrigger, w.Header().Get("HX-Trigger") == `{"bulk-items-done":{"target":"body"}}`)
			assertBulkUndo(t, w.Body.String(), tt.wantUndo)
		})
	}
}

func TestUnitItemBulkHandler_ClearsInsight(t *testing.T) {
	t.Parallel()

	a := uuid.Must(uuid.NewV7())
	washed := service.BulkItemsInput{Action: service.BulkWashed, IDs: []uuid.UUID{a}}

	tests := []struct {
		name       string
		body       string
		bulk       bool
		bulkErr    error
		insight    bool
		insightErr error
		wantStatus int
		wantToast  string
	}{
		{
			name: "a bulk wash clears the insight", body: `{"action":"washed","ids":["` + a.String() + `"],"insight":"stuck_wash:2026-12-20"}`,
			bulk: true, insight: true, wantStatus: http.StatusOK, wantToast: "Marked washed",
		},
		{
			name: "a failed clear still reports the wash", body: `{"action":"washed","ids":["` + a.String() + `"],"insight":"stuck_wash:2026-12-20"}`,
			bulk: true, insight: true, insightErr: assert.AnError, wantStatus: http.StatusOK, wantToast: "Marked washed",
		},
		{
			name: "no insight, no clear", body: `{"action":"washed","ids":["` + a.String() + `"]}`,
			bulk: true, wantStatus: http.StatusOK, wantToast: "Marked washed",
		},
		{
			name: "a failed wash clears nothing", body: `{"action":"washed","ids":["` + a.String() + `"],"insight":"stuck_wash:2026-12-20"}`,
			bulk: true, bulkErr: assert.AnError, wantStatus: http.StatusInternalServerError, wantToast: "Failed to update items",
		},
		{
			name: "an unknown rule is rejected before the wash", body: `{"action":"washed","ids":["` + a.String() + `"],"insight":"weather:today"}`,
			wantStatus: http.StatusBadRequest, wantToast: "Choose items to update",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := mocks.NewMockItemBulkService(t)
			states := mocks.NewMockInsightStateSetter(t)
			if tt.bulk {
				svc.EXPECT().BulkUpdate(mock.Anything, washed).Return(service.BulkResult{Count: 1}, tt.bulkErr)
			}
			if tt.insight {
				states.EXPECT().Set(mock.Anything, service.SetInsightStateInput{Key: "stuck_wash:2026-12-20", State: service.InsightCleared, Action: "marked_washed"}).
					Return(service.InsightState{}, tt.insightErr)
			}
			h := handlers.NewItemBulkHandler(handlers.NewItemBulkHandlerInput{
				Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Service: svc, Insights: states, Validate: httptransport.NewRequestValidator(),
			})
			req := httptest.NewRequest(http.MethodPost, "/items/bulk", strings.NewReader(tt.body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()

			h.Update(w, req)

			require.Equal(t, tt.wantStatus, w.Code)
			assert.Contains(t, w.Body.String(), tt.wantToast)
		})
	}
}

func TestUnitItemBulkHandler_CopiesPanel(t *testing.T) {
	t.Parallel()

	a := uuid.Must(uuid.NewV7())
	b := uuid.Must(uuid.NewV7())

	tests := []struct {
		name     string
		query    string
		items    []service.Item
		copies   []service.Item
		want     []string
		wantNot  string
		lookedUp bool
	}{
		{
			name:     "prefills the first name without its count",
			query:    "?ids=" + a.String() + "&ids=" + b.String(),
			items:    []service.Item{{ID: a, Name: "Navy socks (1 of 4)", Category: "Accessories"}, {ID: b, Name: "Navy socks (2 of 4)", Category: "Accessories"}},
			want:     []string{`value="Navy socks"`, "2 accessories → one card ×2", "bg-primary text-ink"},
			lookedUp: true,
		},
		{
			name:     "counts copies already grouped with the selection",
			query:    "?ids=" + a.String() + "&ids=" + b.String(),
			items:    []service.Item{{ID: a, Name: "White oxford", Category: "Tops", GroupID: &a}, {ID: b, Name: "White oxford", Category: "Tops"}},
			copies:   []service.Item{{ID: a}, {ID: uuid.Must(uuid.NewV7())}, {ID: uuid.Must(uuid.NewV7())}},
			want:     []string{"2 tops +2 already grouped → ×4"},
			lookedUp: true,
		},
		{
			name:     "mixed categories show a form error",
			query:    "?ids=" + a.String() + "&ids=" + b.String(),
			items:    []service.Item{{ID: a, Name: "Navy socks", Category: "Accessories"}, {ID: b, Name: "Navy tee", Category: "Tops"}},
			want:     []string{"Pick items from one category"},
			wantNot:  `name="copy_name"`,
			lookedUp: true,
		},
		{
			name:    "one item is not enough",
			query:   "?ids=" + a.String(),
			want:    []string{"Pick two or more items"},
			wantNot: `name="copy_name"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := mocks.NewMockItemBulkService(t)
			if tt.lookedUp {
				svc.EXPECT().ListItemsByID(mock.Anything, []uuid.UUID{a, b}).Return(tt.items, nil)
			}
			if tt.copies != nil {
				svc.EXPECT().ActiveCopies(mock.Anything, tt.items[0]).Return(tt.copies, nil)
			}
			h := handlers.NewItemBulkHandler(handlers.NewItemBulkHandlerInput{
				Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Service: svc, Validate: httptransport.NewRequestValidator(),
			})
			req := httptest.NewRequest(http.MethodGet, "/items/bulk/copies"+tt.query, nil)
			w := httptest.NewRecorder()

			h.CopiesPanel(w, req)

			require.Equal(t, http.StatusOK, w.Code)
			for _, want := range tt.want {
				assert.Contains(t, w.Body.String(), want)
			}
			if tt.wantNot != "" {
				assert.NotContains(t, w.Body.String(), tt.wantNot)
			}
		})
	}
}

func assertBulkUndo(t *testing.T, body string, wantIDs []string) {
	t.Helper()

	m := regexp.MustCompile(`hx-vals="([^"]*)"`).FindStringSubmatch(body)
	if wantIDs == nil {
		assert.Nil(t, m, "no undo action")
		assert.NotContains(t, body, ">Undo<")
		return
	}
	require.NotNil(t, m, "undo action carries hx-vals")
	assert.Contains(t, body, `hx-post="/items/bulk"`)
	assert.Contains(t, body, ">Undo</button>")
	var vals struct {
		Action string   `json:"action"`
		IDs    []string `json:"ids"`
	}
	require.NoError(t, json.Unmarshal([]byte(html.UnescapeString(m[1])), &vals))
	assert.Equal(t, "unarchive", vals.Action)
	assert.Equal(t, wantIDs, vals.IDs)
}
