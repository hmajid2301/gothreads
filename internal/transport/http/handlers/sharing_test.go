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

	"gothreads/internal/service"
	httptransport "gothreads/internal/transport/http"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitSharingHandler_ShowSharing(t *testing.T) {
	t.Parallel()

	expires := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	linkID := uuid.Must(uuid.NewV7())

	tests := []struct {
		name          string
		setupMock     func(*mocks.MockShareService)
		wantStatus    int
		wantInBody    []string
		wantNotInBody []string
	}{
		{
			name: "lists links with their urls and copy buttons",
			setupMock: func(s *mocks.MockShareService) {
				s.EXPECT().ListShareLinks(mock.Anything).Return([]service.ShareLink{
					{ID: linkID, Token: "tok456", Label: "For Sam", OutfitName: "Weekend", ExpiresAt: &expires, Collage: []service.Item{{Name: "Linen Shirt", ImageURL: "/images/shirt.png"}}},
					{ID: uuid.Must(uuid.NewV7()), Token: "tok789", OutfitName: "Office"},
				}, nil)
			},
			wantStatus:    http.StatusOK,
			wantInBody:    []string{"For Sam", "Office", `alt="Linen Shirt"`, "Never expires", "/sharing/links/" + linkID.String(), "Share an outfit or a collection from its page.", "https://example.com/s/tok456", "https://example.com/s/tok789", "Copy link", "navigator.clipboard.writeText"},
			wantNotInBody: []string{"No share links yet", "Untitled link", `hx-post="/sharing/links"`},
		},
		{
			name: "empty state",
			setupMock: func(s *mocks.MockShareService) {
				s.EXPECT().ListShareLinks(mock.Anything).Return(nil, nil)
			},
			wantStatus: http.StatusOK,
			wantInBody: []string{"No share links yet"},
		},
		{
			name: "service error",
			setupMock: func(s *mocks.MockShareService) {
				s.EXPECT().ListShareLinks(mock.Anything).Return(nil, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, shares := setupSharingTest(t)
			tt.setupMock(shares)

			w := httptest.NewRecorder()
			handler.ShowSharing(w, authedRequest(t, http.MethodGet, "/sharing", nil, uuid.Must(uuid.NewV7())))

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.wantNotInBody {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitSharingHandler_CreateLink(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	outfitID, collectionID := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	withOutfit := func(body string) string {
		return strings.Replace(body, "{", fmt.Sprintf(`{"outfit_id":%q,`, outfitID), 1)
	}

	tests := []struct {
		name        string
		body        string
		setupMock   func(*mocks.MockShareService)
		wantStatus  int
		wantInBody  []string
		wantTrigger string
	}{
		{
			name: "creates link and shows its url with a copy button",
			body: withOutfit(`{"expiry":"30d"}`),
			setupMock: func(s *mocks.MockShareService) {
				s.EXPECT().CreateShareLink(mock.Anything, service.CreateShareLinkInput{UserID: userID, Expiry: service.ShareExpiry30Days, OutfitID: outfitID}).
					Return(service.ShareLink{ID: uuid.Must(uuid.NewV7()), Token: "tok123", OutfitName: "Weekend"}, nil)
			},
			wantStatus:  http.StatusOK,
			wantInBody:  []string{"Weekend", "http://localhost:9090/s/tok123", "navigator.clipboard.writeText", "Share link created", `<ul id="share-links" hx-swap-oob="afterbegin"><li`},
			wantTrigger: `{"share-link-created":{"url":"http://localhost:9090/s/tok123"}}`,
		},
		{
			name: "show sizes checkbox",
			body: fmt.Sprintf(`{"outfit_id":%q,"show_sizes":"on"}`, outfitID),
			setupMock: func(s *mocks.MockShareService) {
				s.EXPECT().CreateShareLink(mock.Anything, service.CreateShareLinkInput{UserID: userID, OutfitID: outfitID, ShowSizes: true}).
					Return(service.ShareLink{ID: uuid.Must(uuid.NewV7()), Token: "tok", ShowSizes: true}, nil)
			},
			wantStatus:  http.StatusOK,
			wantInBody:  []string{"Sizes shown"},
			wantTrigger: `{"share-link-created":{"url":"http://localhost:9090/s/tok"}}`,
		},
		{
			name: "no expiry picked passes empty so service defaults to 7 days",
			body: fmt.Sprintf(`{"outfit_id":%q}`, outfitID),
			setupMock: func(s *mocks.MockShareService) {
				s.EXPECT().CreateShareLink(mock.Anything, service.CreateShareLinkInput{UserID: userID, OutfitID: outfitID}).
					Return(service.ShareLink{ID: uuid.Must(uuid.NewV7()), Token: "tok"}, nil)
			},
			wantStatus:  http.StatusOK,
			wantTrigger: `{"share-link-created":{"url":"http://localhost:9090/s/tok"}}`,
		},
		{
			name: "service error",
			body: withOutfit(`{"expiry":"7d"}`),
			setupMock: func(s *mocks.MockShareService) {
				s.EXPECT().CreateShareLink(mock.Anything, mock.Anything).Return(service.ShareLink{}, assert.AnError)
			},
			wantStatus: http.StatusInternalServerError,
			wantInBody: []string{"Failed to create link"},
		},
		{
			name: "draft or missing outfit",
			body: fmt.Sprintf(`{"outfit_id":%q}`, outfitID),
			setupMock: func(s *mocks.MockShareService) {
				s.EXPECT().CreateShareLink(mock.Anything, mock.Anything).Return(service.ShareLink{}, service.ErrShareOutfitNotFound)
			},
			wantStatus: http.StatusNotFound,
			wantInBody: []string{"Outfit not found"},
		},
		{
			name: "collection link",
			body: fmt.Sprintf(`{"collection_id":%q}`, collectionID),
			setupMock: func(s *mocks.MockShareService) {
				s.EXPECT().CreateShareLink(mock.Anything, service.CreateShareLinkInput{UserID: userID, CollectionID: collectionID}).
					Return(service.ShareLink{ID: uuid.Must(uuid.NewV7()), Token: "col", CollectionID: &collectionID, CollectionName: "Capsule"}, nil)
			},
			wantStatus:  http.StatusOK,
			wantInBody:  []string{"Capsule", "Collection"},
			wantTrigger: `{"share-link-created":{"url":"http://localhost:9090/s/col"}}`,
		},
		{
			name: "missing collection",
			body: fmt.Sprintf(`{"collection_id":%q}`, collectionID),
			setupMock: func(s *mocks.MockShareService) {
				s.EXPECT().CreateShareLink(mock.Anything, mock.Anything).Return(service.ShareLink{}, service.ErrCollectionNotFound)
			},
			wantStatus: http.StatusNotFound,
			wantInBody: []string{"Collection not found"},
		},
		{name: "outfit or collection is required", body: `{"expiry":"7d"}`, wantStatus: http.StatusBadRequest, wantInBody: []string{"is required"}},
		{name: "not both", body: fmt.Sprintf(`{"outfit_id":%q,"collection_id":%q}`, outfitID, collectionID), wantStatus: http.StatusBadRequest},
		{name: "outfit must be a uuid", body: `{"outfit_id":"nope"}`, wantStatus: http.StatusBadRequest},
		{name: "invalid json", body: `{`, wantStatus: http.StatusBadRequest, wantInBody: []string{"Invalid request"}},
		{name: "unknown expiry", body: withOutfit(`{"expiry":"1y"}`), wantStatus: http.StatusBadRequest, wantInBody: []string{"must be one of"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, shares := setupSharingTest(t)
			if tt.setupMock != nil {
				tt.setupMock(shares)
			}

			req := authedRequest(t, http.MethodPost, "http://localhost:9090/sharing/links", strings.NewReader(tt.body), userID)
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			handler.CreateLink(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Equal(t, tt.wantTrigger, w.Header().Get("HX-Trigger"))
			for _, s := range tt.wantInBody {
				assert.Contains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitSharingHandler_RevokeLink(t *testing.T) {
	t.Parallel()

	id := uuid.Must(uuid.NewV7())

	tests := []struct {
		name       string
		pathID     string
		serviceErr error
		callSvc    bool
		wantStatus int
		wantInBody string
	}{
		{name: "revokes", pathID: id.String(), callSvc: true, wantStatus: http.StatusOK, wantInBody: "Link revoked"},
		{name: "not found", pathID: id.String(), callSvc: true, serviceErr: service.ErrShareLinkNotFound, wantStatus: http.StatusNotFound, wantInBody: "Link not found"},
		{name: "service error", pathID: id.String(), callSvc: true, serviceErr: assert.AnError, wantStatus: http.StatusInternalServerError, wantInBody: "Failed to revoke link"},
		{name: "invalid id", pathID: "nope", wantStatus: http.StatusBadRequest, wantInBody: "Invalid link"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, shares := setupSharingTest(t)
			if tt.callSvc {
				shares.EXPECT().RevokeShareLink(mock.Anything, id).Return(tt.serviceErr)
			}

			req := authedRequest(t, http.MethodDelete, "/sharing/links/"+tt.pathID, nil, uuid.Must(uuid.NewV7()))
			req.SetPathValue("id", tt.pathID)
			w := httptest.NewRecorder()
			handler.RevokeLink(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Contains(t, w.Body.String(), tt.wantInBody)
		})
	}
}

func setupSharingTest(t *testing.T) (*handlers.SharingHandler, *mocks.MockShareService) {
	t.Helper()

	shares := mocks.NewMockShareService(t)
	return handlers.NewSharingHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), shares, httptransport.NewRequestValidator()), shares
}
