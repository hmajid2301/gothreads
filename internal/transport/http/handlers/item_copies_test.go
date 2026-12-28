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
			name:       "lowering without picking a copy changes nothing",
			quantity:   []string{"2"},
			setup:      func(svc *mocks.MockItemService) { expectCopies(svc, item, copies) },
			wantStatus: http.StatusBadRequest,
			wantBody:   "Pick which copies to archive",
		},
		{
			name:     "a refused count change still keeps the saved fields and says so",
			quantity: []string{"5"},
			setup: func(svc *mocks.MockItemService) {
				expectCopies(svc, item, copies)
				expectUpdate(svc, item)
				svc.EXPECT().SetCopyCount(mock.Anything, service.SetCopyCountInput{UserID: userID, ItemID: itemID, Count: 5, ArchiveIDs: []uuid.UUID{}}).
					Return(service.CopyCountResult{}, service.ErrTooManyCopies)
			},
			wantStatus: http.StatusOK,
			wantBody:   "Saved your changes, but couldn&#39;t change how many you own. You can own at most 12 of the same item",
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

func TestUnitItemHandler_CopyEndpoints(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	otherID := uuid.Must(uuid.NewV7())
	item := service.Item{ID: itemID, Name: "Navy socks", Category: "Accessories", GroupID: &itemID}
	other := service.Item{ID: otherID, Name: "Navy socks", Category: "Accessories", GroupID: &itemID}

	tests := []struct {
		name         string
		serve        func(*handlers.ItemHandler, http.ResponseWriter, *http.Request)
		body         string
		setup        func(*mocks.MockItemService)
		wantStatus   int
		wantBody     []string
		wantRedirect string
	}{
		{
			name:  "plus adds one copy and shows the new count",
			serve: (*handlers.ItemHandler).AddCopy,
			setup: func(svc *mocks.MockItemService) {
				svc.EXPECT().AddItemCopies(mock.Anything, service.AddItemCopiesInput{UserID: userID, ItemID: itemID, Count: 1}).Return([]service.Item{other}, nil)
				svc.EXPECT().GetItem(mock.Anything, itemID).Return(item, nil)
				svc.EXPECT().ActiveCopies(mock.Anything, item).Return([]service.Item{item, other}, nil)
			},
			wantStatus: http.StatusOK,
			wantBody:   []string{`id="item-copies"`, `hx-swap-oob="true"`, "×2", "Now ×2"},
		},
		{
			name:  "plus at the cap explains the limit",
			serve: (*handlers.ItemHandler).AddCopy,
			setup: func(svc *mocks.MockItemService) {
				svc.EXPECT().AddItemCopies(mock.Anything, mock.Anything).Return(nil, service.ErrTooManyCopies)
			},
			wantStatus: http.StatusBadRequest,
			wantBody:   []string{"at most 12"},
		},
		{
			name:  "archiving another copy redraws the row",
			serve: (*handlers.ItemHandler).ArchiveCopy,
			body:  `{"archive_ids":"` + otherID.String() + `"}`,
			setup: func(svc *mocks.MockItemService) {
				svc.EXPECT().GetItem(mock.Anything, itemID).Return(item, nil)
				svc.EXPECT().ArchiveCopies(mock.Anything, item, []uuid.UUID{otherID}).Return(nil)
				svc.EXPECT().ActiveCopies(mock.Anything, item).Return([]service.Item{item}, nil)
			},
			wantStatus: http.StatusOK,
			wantBody:   []string{`id="item-copies"`, "×1", "Archived · now ×1"},
		},
		{
			name:  "archiving the open copy moves to the one left",
			serve: (*handlers.ItemHandler).ArchiveCopy,
			body:  `{"archive_ids":["` + itemID.String() + `"]}`,
			setup: func(svc *mocks.MockItemService) {
				svc.EXPECT().GetItem(mock.Anything, itemID).Return(item, nil)
				svc.EXPECT().ArchiveCopies(mock.Anything, item, []uuid.UUID{itemID}).Return(nil)
				svc.EXPECT().ActiveCopies(mock.Anything, item).Return([]service.Item{other}, nil)
			},
			wantStatus:   http.StatusOK,
			wantRedirect: fmt.Sprintf("/items/%s", otherID),
		},
		{
			name:       "a copy id that is not a uuid is refused",
			serve:      (*handlers.ItemHandler).ArchiveCopy,
			body:       `{"archive_ids":"nope"}`,
			setup:      func(*mocks.MockItemService) {},
			wantStatus: http.StatusBadRequest,
		},
		{
			name:  "a copy from another group is refused",
			serve: (*handlers.ItemHandler).ArchiveCopy,
			body:  `{"archive_ids":"` + otherID.String() + `"}`,
			setup: func(svc *mocks.MockItemService) {
				svc.EXPECT().GetItem(mock.Anything, itemID).Return(item, nil)
				svc.EXPECT().ArchiveCopies(mock.Anything, item, []uuid.UUID{otherID}).Return(service.ErrCopySelection)
			},
			wantStatus: http.StatusBadRequest,
			wantBody:   []string{"Pick which copies to archive"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			handler, svc := setupBareItemHandler(t)
			tt.setup(svc)
			req := authedRequest(t, http.MethodPost, fmt.Sprintf("/items/%s/copies", itemID), strings.NewReader(tt.body), userID)
			req.SetPathValue("id", itemID.String())
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("HX-Request", "true")
			w := httptest.NewRecorder()

			tt.serve(handler, w, req)

			assert.Equal(t, tt.wantStatus, w.Code)
			for _, want := range tt.wantBody {
				assert.Contains(t, w.Body.String(), want)
			}
			assert.Equal(t, tt.wantRedirect, w.Header().Get("HX-Redirect"))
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
