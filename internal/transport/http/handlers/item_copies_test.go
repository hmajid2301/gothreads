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

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitUpdateItem_Quantity(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	secondID := uuid.Must(uuid.NewV7())
	thirdID := uuid.Must(uuid.NewV7())
	item := service.Item{ID: itemID, Name: "Oxford", Category: "Tops", GroupID: &itemID}
	copies := []service.Item{item, {ID: secondID, GroupID: &itemID}, {ID: thirdID, GroupID: &itemID}}

	tests := []struct {
		name         string
		quantity     []string
		archive      []string
		setup        func(*mocks.MockItemService)
		wantStatus   int
		wantRedirect string
		wantBody     string
	}{
		{
			name:         "no quantity leaves copies alone",
			setup:        func(svc *mocks.MockItemService) { expectUpdate(svc, item) },
			wantStatus:   http.StatusOK,
			wantRedirect: fmt.Sprintf("/items/%s", itemID),
		},
		{
			name:     "unchanged quantity leaves copies alone",
			quantity: []string{"3"},
			setup: func(svc *mocks.MockItemService) {
				expectCopies(svc, item, copies)
				expectUpdate(svc, item)
			},
			wantStatus:   http.StatusOK,
			wantRedirect: fmt.Sprintf("/items/%s", itemID),
		},
		{
			name:     "raising adds copies",
			quantity: []string{"5"},
			setup: func(svc *mocks.MockItemService) {
				expectCopies(svc, item, copies)
				expectUpdate(svc, item)
				svc.EXPECT().SetCopyCount(mock.Anything, service.SetCopyCountInput{UserID: userID, ItemID: itemID, Count: 5, ArchiveIDs: []uuid.UUID{}}).
					Return(service.CopyCountResult{Added: []service.Item{{}, {}}}, nil)
			},
			wantStatus:   http.StatusOK,
			wantRedirect: fmt.Sprintf("/items/%s", itemID),
		},
		{
			name:     "lowering without picking a copy changes nothing",
			quantity: []string{"2"},
			setup:    func(svc *mocks.MockItemService) { expectCopies(svc, item, copies) },
			wantStatus: http.StatusBadRequest,
			wantBody:   "Pick which copies to archive",
		},
		{
			name:     "archiving the open copy moves to a remaining one",
			quantity: []string{"2"},
			archive:  []string{itemID.String()},
			setup: func(svc *mocks.MockItemService) {
				expectCopies(svc, item, copies)
				expectUpdate(svc, item)
				svc.EXPECT().SetCopyCount(mock.Anything, service.SetCopyCountInput{UserID: userID, ItemID: itemID, Count: 2, ArchiveIDs: []uuid.UUID{itemID}}).
					Return(service.CopyCountResult{Archived: []uuid.UUID{itemID}}, nil)
				svc.EXPECT().ActiveCopies(mock.Anything, item).Return(copies[1:], nil).Once()
			},
			wantStatus:   http.StatusOK,
			wantRedirect: fmt.Sprintf("/items/%s", secondID),
		},
		{
			name:       "quantity above twelve is refused",
			quantity:   []string{"13"},
			setup:      func(*mocks.MockItemService) {},
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "quantity zero is refused",
			quantity:   []string{"0"},
			setup:      func(*mocks.MockItemService) {},
			wantStatus: http.StatusBadRequest,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupBareItemHandler(t)
			tt.setup(svc)
			form := url.Values{"name": {"Oxford"}, "category": {"Tops"}}
			if tt.quantity != nil {
				form["quantity"] = tt.quantity
			}
			form["archive_ids"] = tt.archive
			req := authedRequest(t, http.MethodPut, fmt.Sprintf("/items/%s", itemID), strings.NewReader(form.Encode()), userID)
			req.SetPathValue("id", itemID.String())
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("HX-Request", "true")
			w := httptest.NewRecorder()

			handler.UpdateItem(w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			assert.Equal(t, tt.wantRedirect, w.Header().Get("HX-Redirect"))
			if tt.wantBody != "" {
				assert.Contains(t, w.Body.String(), tt.wantBody)
			}
		})
	}
}

func expectCopies(svc *mocks.MockItemService, item service.Item, copies []service.Item) {
	svc.EXPECT().GetItem(mock.Anything, item.ID).Return(item, nil).Once()
	svc.EXPECT().ActiveCopies(mock.Anything, item).Return(copies, nil).Once()
}

func expectUpdate(svc *mocks.MockItemService, item service.Item) {
	svc.EXPECT().UpdateItem(mock.Anything, item.ID, mock.Anything).Return(item, nil).Once()
}

func setupBareItemHandler(t *testing.T) (*handlers.ItemHandler, *mocks.MockItemService) {
	t.Helper()
	svc := mocks.NewMockItemService(t)
	return handlers.NewItemHandler(slog.New(slog.NewTextHandler(io.Discard, nil)), svc), svc
}
