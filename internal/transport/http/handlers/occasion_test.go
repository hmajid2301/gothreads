package handlers_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gothreads/internal/service"
	httptransport "gothreads/internal/transport/http"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitOccasionHandler(t *testing.T) {
	t.Parallel()

	work := service.Occasion{ID: uuid.Must(uuid.NewV7()), Name: "Work"}
	old := service.Occasion{ID: uuid.Must(uuid.NewV7()), Name: "Old job", Archived: true}

	tests := []struct {
		name       string
		method     string
		id         string
		body       string
		setupMock  func(*mocks.MockOccasionService)
		wantStatus int
		wantInBody []string
	}{
		{
			name:   "list renders active and archived",
			method: http.MethodGet,
			setupMock: func(svc *mocks.MockOccasionService) {
				svc.EXPECT().List(mock.Anything).Return([]service.Occasion{old, work}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{`id="occasion-settings"`, "Work", "Old job", "Restore"},
		},
		{
			name:   "add creates and re-renders",
			method: http.MethodPost,
			body:   `{"name":"Friday prayer"}`,
			setupMock: func(svc *mocks.MockOccasionService) {
				svc.EXPECT().Ensure(mock.Anything, "Friday prayer").Return(service.Occasion{Name: "Friday prayer"}, nil)
				svc.EXPECT().List(mock.Anything).Return([]service.Occasion{work}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{`id="occasion-settings"`, "Saved Friday prayer"},
		},
		{name: "add empty name", method: http.MethodPost, body: `{"name":""}`, wantStatus: http.StatusBadRequest, wantInBody: []string{"name"}},
		{name: "add too long", method: http.MethodPost, body: `{"name":"` + strings.Repeat("a", 33) + `"}`, wantStatus: http.StatusBadRequest, wantInBody: []string{"name"}},
		{
			name:   "add blank after trim",
			method: http.MethodPost,
			body:   `{"name":"   "}`,
			setupMock: func(svc *mocks.MockOccasionService) {
				svc.EXPECT().Ensure(mock.Anything, "   ").Return(service.Occasion{}, service.ErrInvalidOccasionName)
			},
			wantStatus: http.StatusBadRequest,
			wantInBody: []string{"Occasion names are 1 to 32 characters"},
		},
		{
			name:   "rename",
			method: http.MethodPut,
			id:     work.ID.String(),
			body:   `{"name":"Office"}`,
			setupMock: func(svc *mocks.MockOccasionService) {
				svc.EXPECT().Rename(mock.Anything, work.ID, "Office").Return(service.Occasion{ID: work.ID, Name: "Office"}, nil)
				svc.EXPECT().List(mock.Anything).Return([]service.Occasion{{ID: work.ID, Name: "Office"}}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Office", "Renamed to Office"},
		},
		{
			name:   "rename to existing",
			method: http.MethodPut,
			id:     work.ID.String(),
			body:   `{"name":"Date"}`,
			setupMock: func(svc *mocks.MockOccasionService) {
				svc.EXPECT().Rename(mock.Anything, work.ID, "Date").Return(service.Occasion{}, service.ErrOccasionExists)
			},
			wantStatus: http.StatusBadRequest,
			wantInBody: []string{"Occasion already exists"},
		},
		{
			name:   "rename missing",
			method: http.MethodPut,
			id:     work.ID.String(),
			body:   `{"name":"Office"}`,
			setupMock: func(svc *mocks.MockOccasionService) {
				svc.EXPECT().Rename(mock.Anything, work.ID, "Office").Return(service.Occasion{}, service.ErrOccasionNotFound)
			},
			wantStatus: http.StatusNotFound,
			wantInBody: []string{"Occasion not found"},
		},
		{name: "rename bad id", method: http.MethodPut, id: "nope", body: `{"name":"Office"}`, wantStatus: http.StatusBadRequest, wantInBody: []string{"Invalid occasion"}},
		{
			name:   "archive",
			method: http.MethodDelete,
			id:     work.ID.String(),
			setupMock: func(svc *mocks.MockOccasionService) {
				svc.EXPECT().Archive(mock.Anything, work.ID).Return(service.Occasion{ID: work.ID, Name: "Work", Archived: true}, nil)
				svc.EXPECT().List(mock.Anything).Return([]service.Occasion{{ID: work.ID, Name: "Work", Archived: true}}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"Archived Work", "Restore"},
		},
		{
			name:   "list error",
			method: http.MethodGet,
			setupMock: func(svc *mocks.MockOccasionService) {
				svc.EXPECT().List(mock.Anything).Return(nil, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantInBody: []string{"Failed to load occasions"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc := mocks.NewMockOccasionService(t)
			if tt.setupMock != nil {
				tt.setupMock(svc)
			}
			handler := handlers.NewOccasionHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), svc, httptransport.NewRequestValidator())

			var body io.Reader
			if tt.body != "" {
				body = strings.NewReader(tt.body)
			}
			req := authedRequest(t, tt.method, "/settings/occasions", body, uuid.Must(uuid.NewV7()))
			req.SetPathValue("id", tt.id)
			w := httptest.NewRecorder()

			switch tt.method {
			case http.MethodGet:
				handler.List(w, req)
			case http.MethodPost:
				handler.Add(w, req)
			case http.MethodPut:
				handler.Rename(w, req)
			case http.MethodDelete:
				handler.Archive(w, req)
			}

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
		})
	}
}
