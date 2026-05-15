package handlers_test

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/store/db"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

type errorReader struct{}

func (errorReader) Read(p []byte) (n int, err error) { return 0, io.ErrUnexpectedEOF }
func (errorReader) Close() error                     { return nil }

func setupOutfitMockTest(t *testing.T) (*handlers.OutfitHandler, *mocks.MockOutfitService) {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := mocks.NewMockOutfitService(t)
	handler := handlers.NewOutfitHandler(logger, svc)
	return handler, svc
}

func TestShowOutfits(t *testing.T) {
	t.Parallel()

	t.Run("renders outfits page", func(t *testing.T) {
		t.Parallel()

		handler, svc := setupOutfitMockTest(t)

		svc.On("ListOutfits", mock.Anything).Return([]service.Outfit{
			{ID: uuid.Must(uuid.NewV7()), Name: "Casual", Items: []db.Item{}},
		}, nil)

		req := authedRequest(http.MethodGet, "/outfits", nil, uuid.Must(uuid.NewV7()))
		w := httptest.NewRecorder()

		handler.ShowOutfits(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		assert.Contains(t, w.Body.String(), "Casual")
	})

	t.Run("returns 500 on service error", func(t *testing.T) {
		t.Parallel()

		handler, svc := setupOutfitMockTest(t)

		svc.On("ListOutfits", mock.Anything).Return([]service.Outfit(nil), assert.AnError)

		req := authedRequest(http.MethodGet, "/outfits", nil, uuid.Must(uuid.NewV7()))
		w := httptest.NewRecorder()

		handler.ShowOutfits(w, req)

		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

func TestShowOutfitBuilder(t *testing.T) {
	t.Parallel()

	t.Run("renders builder page", func(t *testing.T) {
		t.Parallel()

		handler, svc := setupOutfitMockTest(t)

		svc.On("ListItemsForBuilder", mock.Anything).Return([]db.Item{
			{ID: uuid.Must(uuid.NewV7()), Name: "Shirt", Category: "Tops"},
		}, nil)

		req := authedRequest(http.MethodGet, "/outfits/new", nil, uuid.Must(uuid.NewV7()))
		w := httptest.NewRecorder()

		handler.ShowOutfitBuilder(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
		assert.Contains(t, w.Body.String(), "Shirt")
	})

	t.Run("returns 500 on service error", func(t *testing.T) {
		t.Parallel()

		handler, svc := setupOutfitMockTest(t)

		svc.On("ListItemsForBuilder", mock.Anything).Return([]db.Item(nil), assert.AnError)

		req := authedRequest(http.MethodGet, "/outfits/new", nil, uuid.Must(uuid.NewV7()))
		w := httptest.NewRecorder()

		handler.ShowOutfitBuilder(w, req)

		assert.Equal(t, http.StatusInternalServerError, w.Code)
	})
}

func TestCreateOutfit(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	outfitID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		body       string
		setupMock  func(*mocks.MockOutfitService)
		wantStatus int
		wantToast  bool
	}{
		{
			name: "success",
			body: fmt.Sprintf(`{"name":"Weekend","item_ids":["%s"]}`, itemID.String()),
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.On("CreateOutfit", mock.Anything, userID, mock.MatchedBy(func(input service.CreateOutfitInput) bool {
					return input.Name == "Weekend"
				})).Return(service.Outfit{
					ID:        outfitID,
					Name:      "Weekend",
					Items:     []db.Item{{ID: itemID}},
					CreatedAt: time.Now(),
				}, nil)
			},
			wantStatus: http.StatusOK,
		},
		{
			name:       "invalid json",
			body:       `{invalid`,
			setupMock:  func(svc *mocks.MockOutfitService) {},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name:       "validation error empty name",
			body:       `{"name":"","item_ids":["` + itemID.String() + `"]}`,
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.On("CreateOutfit", mock.Anything, userID, mock.MatchedBy(func(input service.CreateOutfitInput) bool {
					return input.Name == ""
				})).Return(service.Outfit{}, service.ErrInvalidOutfit)
			},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name:       "validation error no items",
			body:       `{"name":"Test","item_ids":[]}`,
			setupMock:  func(svc *mocks.MockOutfitService) {},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name: "invalid item id",
			body: `{"name":"Test","item_ids":["not-a-uuid"]}`,
			setupMock: func(svc *mocks.MockOutfitService) {
			},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name: "service invalid outfit error",
			body: fmt.Sprintf(`{"name":"Weekend","item_ids":["%s"]}`, itemID.String()),
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.On("CreateOutfit", mock.Anything, userID, mock.Anything).Return(service.Outfit{}, service.ErrInvalidOutfit)
			},
			wantStatus: http.StatusBadRequest,
			wantToast:  true,
		},
		{
			name: "service internal error",
			body: fmt.Sprintf(`{"name":"Weekend","item_ids":["%s"]}`, itemID.String()),
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.On("CreateOutfit", mock.Anything, userID, mock.Anything).Return(service.Outfit{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantToast:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupOutfitMockTest(t)
			tt.setupMock(svc)

			req := authedRequest(http.MethodPost, "/outfits", strings.NewReader(tt.body), userID)
			req.Header.Set("Content-Type", "application/json")
			req.SetPathValue("id", "")
			w := httptest.NewRecorder()

			handler.CreateOutfit(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			if tt.wantToast {
				assert.Contains(t, w.Body.String(), "toast-container")
			}
		})
	}
}

func TestGetOutfit(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		pathID     string
		setupMock  func(*mocks.MockOutfitService)
		wantStatus int
		wantInBody string
	}{
		{
			name:   "success",
			pathID: outfitID.String(),
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.On("GetOutfit", mock.Anything, outfitID).Return(service.Outfit{
					ID:        outfitID,
					Name:      "Date Night",
					Items:     []db.Item{},
					CreatedAt: time.Now(),
				}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: "Date Night",
		},
		{
			name:       "invalid uuid",
			pathID:     "not-a-uuid",
			setupMock:  func(svc *mocks.MockOutfitService) {},
			wantStatus: http.StatusBadRequest,
		},
		{
			name:   "not found",
			pathID: outfitID.String(),
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.On("GetOutfit", mock.Anything, outfitID).Return(service.Outfit{}, service.ErrOutfitNotFound)
			},
			wantStatus: http.StatusNotFound,
		},
		{
			name:   "internal error",
			pathID: outfitID.String(),
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.On("GetOutfit", mock.Anything, outfitID).Return(service.Outfit{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupOutfitMockTest(t)
			tt.setupMock(svc)

			req := authedRequest(http.MethodGet, "/outfits/"+tt.pathID, nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("id", tt.pathID)
			w := httptest.NewRecorder()

			handler.GetOutfit(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			if tt.wantInBody != "" {
				assert.Contains(t, w.Body.String(), tt.wantInBody)
			}
		})
	}
}

func TestDeleteOutfit(t *testing.T) {
	t.Parallel()

	outfitID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		pathID     string
		setupMock  func(*mocks.MockOutfitService)
		wantStatus int
	}{
		{
			name:   "success",
			pathID: outfitID.String(),
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.On("DeleteOutfit", mock.Anything, outfitID).Return(nil)
			},
			wantStatus: http.StatusOK,
		},
		{
			name:       "invalid uuid",
			pathID:     "not-a-uuid",
			setupMock:  func(svc *mocks.MockOutfitService) {},
			wantStatus: http.StatusBadRequest,
		},
		{
			name:   "not found",
			pathID: outfitID.String(),
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.On("DeleteOutfit", mock.Anything, outfitID).Return(service.ErrOutfitNotFound)
			},
			wantStatus: http.StatusNotFound,
		},
		{
			name:   "internal error",
			pathID: outfitID.String(),
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.On("DeleteOutfit", mock.Anything, outfitID).Return(assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupOutfitMockTest(t)
			tt.setupMock(svc)

			req := authedRequest(http.MethodDelete, "/outfits/"+tt.pathID, nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("id", tt.pathID)
			w := httptest.NewRecorder()

			handler.DeleteOutfit(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
		})
	}
}

func TestSuggestOutfit(t *testing.T) {
	t.Parallel()

	item1ID := uuid.Must(uuid.NewV7())
	item2ID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		occasion   string
		setupMock  func(*mocks.MockOutfitService)
		wantStatus int
		wantInBody string
		dontWant   string
	}{
		{
			name:     "success with items",
			occasion: "Date Night",
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.On("SuggestOutfit", mock.Anything, "Date Night").Return(ai.OutfitSuggestion{
					Name:        "Smooth Operator",
					Description: "A sleek date night look",
					Items: []ai.SuggestedItem{
						{ID: item1ID.String(), Name: "Blue Shirt", Category: "Tops", Reason: "Classic look"},
						{ID: item2ID.String(), Name: "Dark Jeans", Category: "Bottoms", Reason: "Versatile base"},
					},
					Reasoning: "Great combo",
				}, nil)
				svc.On("ListItemsForBuilder", mock.Anything).Return([]db.Item{
					{ID: item1ID, Name: "Blue Shirt", Category: "Tops"},
					{ID: item2ID, Name: "Dark Jeans", Category: "Bottoms"},
				}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: "Blue Shirt",
			dontWant:   "",
		},
		{
			name:     "success shows AI name and description in OOB inputs",
			occasion: "Casual",
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.On("SuggestOutfit", mock.Anything, "Casual").Return(ai.OutfitSuggestion{
					Name:        "Weekend Vibes",
					Description: "Relaxed and comfortable",
					Items: []ai.SuggestedItem{
						{ID: item1ID.String(), Name: "Tee", Category: "Tops", Reason: "Easy"},
					},
				}, nil)
				svc.On("ListItemsForBuilder", mock.Anything).Return([]db.Item{
					{ID: item1ID, Name: "Tee", Category: "Tops"},
				}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: "Weekend Vibes",
			dontWant:   "",
		},
		{
			name:     "success shows reason per item",
			occasion: "Formal",
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.On("SuggestOutfit", mock.Anything, "Formal").Return(ai.OutfitSuggestion{
					Name: "Power Move",
					Items: []ai.SuggestedItem{
						{ID: item1ID.String(), Name: "Blazer", Category: "Outerwear", Reason: "Anchors the look"},
					},
				}, nil)
				svc.On("ListItemsForBuilder", mock.Anything).Return([]db.Item{
					{ID: item1ID, Name: "Blazer", Category: "Outerwear"},
				}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: "Anchors the look",
			dontWant:   "",
		},
		{
			name:     "success empty items shows message",
			occasion: "Formal",
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.On("SuggestOutfit", mock.Anything, "Formal").Return(ai.OutfitSuggestion{
					Items: []ai.SuggestedItem{},
				}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: "No suggestions found",
		},
		{
			name:     "service error shows error partial",
			occasion: "Casual",
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.On("SuggestOutfit", mock.Anything, "Casual").Return(ai.OutfitSuggestion{}, assert.AnError)
			},
			wantStatus: http.StatusOK,
			wantInBody: "AI suggestion unavailable",
		},
		{
			name:     "defaults to casual when empty occasion",
			occasion: "",
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.On("SuggestOutfit", mock.Anything, "Casual").Return(ai.OutfitSuggestion{
					Items: []ai.SuggestedItem{
						{ID: item1ID.String(), Name: "Tee", Category: "Tops", Reason: "Easy"},
					},
				}, nil)
				svc.On("ListItemsForBuilder", mock.Anything).Return([]db.Item{
					{ID: item1ID, Name: "Tee", Category: "Tops"},
				}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: "Tee",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupOutfitMockTest(t)
			tt.setupMock(svc)

			form := url.Values{}
			if tt.occasion != "" {
				form.Set("occasion", tt.occasion)
			}

			req := authedRequest(http.MethodPost, "/outfits/suggest", strings.NewReader(form.Encode()), uuid.Must(uuid.NewV7()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			w := httptest.NewRecorder()

			handler.SuggestOutfit(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			if tt.wantInBody != "" {
				assert.Contains(t, w.Body.String(), tt.wantInBody)
			}
			if tt.dontWant != "" {
				assert.NotContains(t, w.Body.String(), tt.dontWant)
			}
		})
	}
}

func TestSuggestOutfit_ParseFormError(t *testing.T) {
	t.Parallel()

	handler, _ := setupOutfitMockTest(t)

	req := authedRequest(http.MethodPost, "/outfits/suggest", errorReader{}, uuid.Must(uuid.NewV7()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()

	handler.SuggestOutfit(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "toast-container")
}

func TestSuggestOutfitHTMXJSONResponse(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	handler, svc := setupOutfitMockTest(t)

	svc.On("SuggestOutfit", mock.Anything, "Casual").Return(ai.OutfitSuggestion{
		Name:        "Weekend Vibes",
		Description: "Relaxed and comfortable",
		Items: []ai.SuggestedItem{{
			ID:       itemID.String(),
			Name:     "Tee",
			Category: "Tops",
			Reason:   "Easy",
		}},
	}, nil)
	svc.On("ListItemsForBuilder", mock.Anything).Return([]db.Item{{
		ID:       itemID,
		Name:     "Tee",
		Category: "Tops",
	}}, nil)

	form := url.Values{}
	form.Set("occasion", "Casual")
	req := authedRequest(http.MethodPost, "/outfits/suggest", strings.NewReader(form.Encode()), uuid.Must(uuid.NewV7()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	w := httptest.NewRecorder()

	handler.SuggestOutfit(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Header().Get("Content-Type"), "application/json")
	assert.Contains(t, w.Body.String(), "Weekend Vibes")
	assert.Contains(t, w.Body.String(), "Relaxed and comfortable")
	assert.Contains(t, w.Body.String(), "Easy")
}

func TestRateOutfit(t *testing.T) {
	t.Parallel()

	item1ID := uuid.Must(uuid.NewV7())
	item2ID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		itemIDs    []string
		setupMock  func(*mocks.MockOutfitService)
		wantStatus int
		wantInBody string
	}{
		{
			name:    "success",
			itemIDs: []string{item1ID.String(), item2ID.String()},
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.On("RateOutfit", mock.Anything, mock.MatchedBy(func(ids []uuid.UUID) bool {
					return len(ids) == 2 && ids[0] == item1ID && ids[1] == item2ID
				})).Return(ai.OutfitRating{
					Score:        8,
					Feedback:     "Strong outfit",
					Strengths:    []string{"Good colors"},
					Improvements: []string{"Add texture"},
				}, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: "Strong outfit",
		},
		{
			name:       "no items selected",
			itemIDs:    []string{},
			setupMock:  func(svc *mocks.MockOutfitService) {},
			wantStatus: http.StatusOK,
			wantInBody: "Select at least one item",
		},
		{
			name:       "invalid uuid",
			itemIDs:    []string{"not-a-uuid"},
			setupMock:  func(svc *mocks.MockOutfitService) {},
			wantStatus: http.StatusOK,
			wantInBody: "Invalid item selection",
		},
		{
			name:    "service error",
			itemIDs: []string{item1ID.String()},
			setupMock: func(svc *mocks.MockOutfitService) {
				svc.On("RateOutfit", mock.Anything, mock.Anything).Return(ai.OutfitRating{}, assert.AnError)
			},
			wantStatus: http.StatusOK,
			wantInBody: "AI rating unavailable",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupOutfitMockTest(t)
			tt.setupMock(svc)

			form := url.Values{}
			for _, id := range tt.itemIDs {
				form.Add("item_ids", id)
			}

			req := authedRequest(http.MethodPost, "/outfits/rate", strings.NewReader(form.Encode()), uuid.Must(uuid.NewV7()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			w := httptest.NewRecorder()

			handler.RateOutfit(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Contains(t, w.Body.String(), tt.wantInBody)
		})
	}
}

func TestRateOutfitJSON(t *testing.T) {
	t.Parallel()

	itemID := uuid.Must(uuid.NewV7())
	handler, svc := setupOutfitMockTest(t)

	svc.On("RateOutfit", mock.Anything, mock.MatchedBy(func(ids []uuid.UUID) bool {
		return len(ids) == 1 && ids[0] == itemID
	})).Return(ai.OutfitRating{
		Score:    8,
		Feedback: "Strong outfit",
	}, nil)

	body := fmt.Sprintf(`{"item_ids":["%s"]}`, itemID.String())
	req := authedRequest(http.MethodPost, "/outfits/rate", strings.NewReader(body), uuid.Must(uuid.NewV7()))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()

	handler.RateOutfit(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "Strong outfit")
}

func TestRateOutfit_ParseFormError(t *testing.T) {
	t.Parallel()

	handler, _ := setupOutfitMockTest(t)

	req := authedRequest(http.MethodPost, "/outfits/rate", errorReader{}, uuid.Must(uuid.NewV7()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()

	handler.RateOutfit(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "toast-container")
}
