package handlers_test

import (
	"bytes"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	httptransport "gothreads/internal/transport/http"
	"gothreads/internal/transport/http/handlers"
	"gothreads/internal/transport/http/handlers/mocks"
)

func TestUnitRepairHandler(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	repairID := uuid.Must(uuid.NewV7())
	today := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	due := today.AddDate(0, 0, 5)
	item := service.Item{
		ID: itemID, Name: "Blazer", WearCount: 10, Price: &service.Money{Minor: 9000, Currency: "GBP"},
		RepairCosts: []service.RepairCost{{Total: service.Money{Minor: 2500, Currency: "GBP"}, Repairs: 1}},
	}
	costOOB := []string{`<span id="wear-per-wear" hx-swap-oob="true"> £11.50 a wear`, `<div id="item-net-cost" hx-swap-oob="true"`, "Price £90 + repairs £25 = ", "net £115</b> · £11.50/wear"}
	atRepair := item
	atRepair.AtRepair, atRepair.RepairDueOn, atRepair.RepairNextDueOn = true, &due, &due
	open := service.Repair{ID: repairID, ItemID: itemID, Kind: "alteration", Description: "Hem", DroppedOn: &today, DueOn: &due}
	done := service.Repair{ID: repairID, ItemID: itemID, Kind: "care", Description: "Polish", DoneOn: &today, DoneBy: "Me"}

	panel := func(m repairMocks, it service.Item, repairs ...service.Repair) {
		m.items.EXPECT().GetItem(mock.Anything, itemID).Return(it, nil)
		m.repairs.EXPECT().ListItemRepairs(mock.Anything, itemID).Return(repairs, nil)
	}

	tests := []struct {
		name       string
		method     string
		path       string
		body       string
		multipart  map[string]string
		values     map[string]string
		call       func(h *handlers.RepairHandler) http.HandlerFunc
		setup      func(m repairMocks)
		wantStatus int
		wantIn     []string
		wantNot    []string
		wantHeader map[string]string
		wantCookie string
	}{
		{
			name: "panel lists repairs open first", method: http.MethodGet, path: "/items/x/repairs",
			values: map[string]string{"id": itemID.String()},
			call:   func(h *handlers.RepairHandler) http.HandlerFunc { return h.Panel },
			setup:  func(m repairMocks) { panel(m, atRepair, done, open) },
			wantIn: []string{`id="item-repairs"`, "It's away now", "Already done", "Tailoring / alteration", "Dropped 12 Dec · due 17 Dec", "Mark collected", "Done 12 Dec", "Reopen"},
		},
		{
			name: "new away form defaults dropped to today and loads affected days", method: http.MethodGet, path: "/items/x/repairs/new?mode=away",
			values:  map[string]string{"id": itemID.String()},
			call:    func(h *handlers.RepairHandler) http.HandlerFunc { return h.NewForm },
			setup:   func(m repairMocks) { m.items.EXPECT().GetItem(mock.Anything, itemID).Return(item, nil) },
			wantIn:  []string{`name="dropped_on" value="2026-12-12"`, `name="due_on"`, "/repairs/conflicts", `name="mode" value="away"`, `<option value="GBP" selected`},
			wantNot: []string{`name="done_on"`},
		},
		{
			name: "new done form asks for done on", method: http.MethodGet, path: "/items/x/repairs/new?mode=done",
			values:  map[string]string{"id": itemID.String()},
			call:    func(h *handlers.RepairHandler) http.HandlerFunc { return h.NewForm },
			setup:   func(m repairMocks) { m.items.EXPECT().GetItem(mock.Anything, itemID).Return(item, nil) },
			wantIn:  []string{`name="done_on" value="2026-12-12"`, `name="mode" value="done"`},
			wantNot: []string{"/repairs/conflicts", `name="due_on"`},
		},
		{
			name: "new form from an insight carries the key and reports errors in place", method: http.MethodGet, path: "/items/x/repairs/new?mode=away&insight=repair_due%3Aabc%3Adef",
			values: map[string]string{"id": itemID.String()},
			call:   func(h *handlers.RepairHandler) http.HandlerFunc { return h.NewForm },
			setup:  func(m repairMocks) { m.items.EXPECT().GetItem(mock.Anything, itemID).Return(item, nil) },
			wantIn: []string{`name="insight" value="repair_due:abc:def"`, `name="from" value="insights"`, `hx-target="#repair-form-errors"`},
		},
		{
			name: "new form rejects an unknown insight", method: http.MethodGet, path: "/items/x/repairs/new?mode=away&insight=weather%3Atoday",
			values:     map[string]string{"id": itemID.String()},
			call:       func(h *handlers.RepairHandler) http.HandlerFunc { return h.NewForm },
			wantStatus: http.StatusBadRequest,
			wantIn:     []string{"Unknown insight"},
		},
		{
			name: "create from an insight clears it and reloads the inbox", method: http.MethodPost, path: "/items/x/repairs",
			body:   `{"mode":"away","kind":"shoe_repair","description":"Resole","insight":"repair_due:abc:def"}`,
			values: map[string]string{"id": itemID.String()},
			call:   func(h *handlers.RepairHandler) http.HandlerFunc { return h.Create },
			setup: func(m repairMocks) {
				m.repairs.EXPECT().LogRepair(mock.Anything, service.LogRepairInput{ItemID: itemID, Mode: "away", Kind: "shoe_repair", Description: "Resole"}).Return(open, nil)
				m.insights.EXPECT().Set(mock.Anything, service.SetInsightStateInput{Key: "repair_due:abc:def", State: service.InsightCleared, Action: "logged_repair"}).
					Return(service.InsightState{}, nil)
			},
			wantHeader: map[string]string{"HX-Refresh": "true"},
			wantCookie: "gothreads_flash",
		},
		{
			name: "create from an unknown insight logs nothing", method: http.MethodPost, path: "/items/x/repairs",
			body:       `{"mode":"away","kind":"shoe_repair","description":"Resole","insight":"weather:today"}`,
			values:     map[string]string{"id": itemID.String()},
			call:       func(h *handlers.RepairHandler) http.HandlerFunc { return h.Create },
			wantStatus: http.StatusBadRequest,
			wantIn:     []string{"Unknown insight"},
		},
		{
			name: "create away", method: http.MethodPost, path: "/items/x/repairs",
			body:   `{"mode":"away","kind":"alteration","description":"Hem","cost":"25","currency":"GBP","done_by":"","dropped_on":"2026-12-12","due_on":"2026-12-17"}`,
			values: map[string]string{"id": itemID.String()},
			call:   func(h *handlers.RepairHandler) http.HandlerFunc { return h.Create },
			setup: func(m repairMocks) {
				m.repairs.EXPECT().LogRepair(mock.Anything, service.LogRepairInput{
					ItemID: itemID, Mode: "away", Kind: "alteration", Description: "Hem", Cost: &service.Money{Minor: 2500, Currency: "GBP"},
					DroppedOn: &today, DueOn: &due,
				}).Return(open, nil)
				panel(m, atRepair, open)
			},
			wantIn: append(slices.Clone(costOOB), `id="item-repairs"`, `id="item-status" hx-swap-oob="true"`, "At repair", "Repair logged",
				`<section id="item-state-banner" hx-swap-oob="true"`, "At the repairer since 12 Dec", fmt.Sprintf(`hx-get="/repairs/%s/collect?from=item"`, repairID)),
		},
		{
			name: "create done", method: http.MethodPost, path: "/items/x/repairs",
			body:   `{"mode":"done","kind":"care","description":"Polish","done_by":"Me"}`,
			values: map[string]string{"id": itemID.String()},
			call:   func(h *handlers.RepairHandler) http.HandlerFunc { return h.Create },
			setup: func(m repairMocks) {
				m.repairs.EXPECT().LogRepair(mock.Anything, service.LogRepairInput{ItemID: itemID, Mode: "done", Kind: "care", Description: "Polish", DoneBy: "Me"}).Return(done, nil)
				panel(m, item, done)
			},
			wantIn:  append(slices.Clone(costOOB), "Repair logged", "Done 12 Dec"),
			wantNot: []string{"data-at-repair"},
		},
		{
			name: "create from the repairs page reloads with a flash", method: http.MethodPost, path: "/items/x/repairs",
			body:   `{"from":"repairs","mode":"away","kind":"shoe_repair","description":"Resole"}`,
			values: map[string]string{"id": itemID.String()},
			call:   func(h *handlers.RepairHandler) http.HandlerFunc { return h.Create },
			setup: func(m repairMocks) {
				m.repairs.EXPECT().LogRepair(mock.Anything, service.LogRepairInput{ItemID: itemID, Mode: "away", Kind: "shoe_repair", Description: "Resole"}).Return(open, nil)
			},
			wantHeader: map[string]string{"HX-Refresh": "true"},
			wantCookie: "gothreads_flash",
		},
		{
			name: "pick an item to log a repair for", method: http.MethodGet, path: "/repairs/new",
			call: func(h *handlers.RepairHandler) http.HandlerFunc { return h.NewRepairForm },
			setup: func(m repairMocks) {
				m.items.EXPECT().ListItems(mock.Anything).Return([]service.Item{item, {ID: uuid.Must(uuid.NewV7()), Name: "Suit", AtRepair: true}}, nil)
			},
			wantIn: []string{"Which item?", `hx-get="/repairs/new"`, fmt.Sprintf(`<option value="%s">Blazer</option>`, itemID), "Suit · already away"},
		},
		{
			name: "pick an item with an empty wardrobe links to add one", method: http.MethodGet, path: "/repairs/new",
			call:    func(h *handlers.RepairHandler) http.HandlerFunc { return h.NewRepairForm },
			setup:   func(m repairMocks) { m.items.EXPECT().ListItems(mock.Anything).Return(nil, nil) },
			wantIn:  []string{"data-repair-item-picker-empty", `href="/items/new"`, "Add an item"},
			wantNot: []string{"Which item?", "<select"},
		},
		{
			name: "pick an item with an invalid id", method: http.MethodGet, path: "/repairs/new?item=nope",
			call:       func(h *handlers.RepairHandler) http.HandlerFunc { return h.NewRepairForm },
			wantStatus: http.StatusBadRequest,
			wantIn:     []string{"Choose an item"},
		},
		{
			name: "picked item opens the away form for the repairs page", method: http.MethodGet, path: "/repairs/new?item=" + itemID.String(),
			call:   func(h *handlers.RepairHandler) http.HandlerFunc { return h.NewRepairForm },
			setup:  func(m repairMocks) { m.items.EXPECT().GetItem(mock.Anything, itemID).Return(item, nil) },
			wantIn: []string{fmt.Sprintf(`hx-post="/items/%s/repairs"`, itemID), `name="from" value="repairs"`, `name="mode" value="away"`, `hx-target="#repair-form-errors"`, "Blazer"},
		},
		{
			name: "create validation errors render form errors", method: http.MethodPost, path: "/items/x/repairs",
			body:       `{"mode":"away","kind":"magic","description":""}`,
			values:     map[string]string{"id": itemID.String()},
			call:       func(h *handlers.RepairHandler) http.HandlerFunc { return h.Create },
			wantStatus: http.StatusBadRequest,
			wantIn:     []string{"kind", "description"},
			wantHeader: map[string]string{"HX-Retarget": "#repair-form-errors"},
		},
		{
			name: "create with a bad cost", method: http.MethodPost, path: "/items/x/repairs",
			body:       `{"mode":"away","kind":"repair","description":"Zip","cost":"ten","currency":"GBP"}`,
			values:     map[string]string{"id": itemID.String()},
			call:       func(h *handlers.RepairHandler) http.HandlerFunc { return h.Create },
			wantStatus: http.StatusBadRequest,
			wantIn:     []string{"Cost must be a positive amount"},
		},
		{
			name: "create in the future shows a toast", method: http.MethodPost, path: "/items/x/repairs",
			body:   `{"mode":"away","kind":"repair","description":"Zip","dropped_on":"2027-02-01"}`,
			values: map[string]string{"id": itemID.String()},
			call:   func(h *handlers.RepairHandler) http.HandlerFunc { return h.Create },
			setup: func(m repairMocks) {
				m.repairs.EXPECT().LogRepair(mock.Anything, mock.Anything).Return(service.Repair{}, service.ErrRepairDateInFuture)
			},
			wantStatus: http.StatusBadRequest,
			wantIn:     []string{"be in the future"},
		},
		{
			name: "create on a missing item", method: http.MethodPost, path: "/items/x/repairs",
			body:   `{"mode":"away","kind":"repair","description":"Zip"}`,
			values: map[string]string{"id": itemID.String()},
			call:   func(h *handlers.RepairHandler) http.HandlerFunc { return h.Create },
			setup: func(m repairMocks) {
				m.repairs.EXPECT().LogRepair(mock.Anything, mock.Anything).Return(service.Repair{}, service.ErrItemNotFound)
			},
			wantStatus: http.StatusNotFound,
		},
		{
			name: "edit form for a done repair", method: http.MethodGet, path: "/repairs/x/edit",
			values: map[string]string{"id": repairID.String()},
			call:   func(h *handlers.RepairHandler) http.HandlerFunc { return h.EditForm },
			setup: func(m repairMocks) {
				m.repairs.EXPECT().GetRepair(mock.Anything, repairID).Return(done, nil)
				m.items.EXPECT().GetItem(mock.Anything, itemID).Return(item, nil)
			},
			wantIn:  []string{"Edit repair", `hx-put="/repairs/`, `value="Polish"`, `name="done_on" value="2026-12-12"`},
			wantNot: []string{`name="mode"`},
		},
		{
			name: "update refuses a state change", method: http.MethodPut, path: "/repairs/x",
			body:   `{"kind":"alteration","description":"Hem","done_on":"2026-12-12"}`,
			values: map[string]string{"id": repairID.String()},
			call:   func(h *handlers.RepairHandler) http.HandlerFunc { return h.Update },
			setup: func(m repairMocks) {
				m.repairs.EXPECT().UpdateRepair(mock.Anything, mock.Anything).Return(service.Repair{}, service.ErrRepairStateChange)
			},
			wantStatus: http.StatusBadRequest,
			wantIn:     []string{"Mark collected or Reopen"},
		},
		{
			name: "update", method: http.MethodPut, path: "/repairs/x",
			body:   `{"kind":"alteration","description":"Hem 3cm","dropped_on":"2026-12-12","due_on":"2026-12-17"}`,
			values: map[string]string{"id": repairID.String()},
			call:   func(h *handlers.RepairHandler) http.HandlerFunc { return h.Update },
			setup: func(m repairMocks) {
				m.repairs.EXPECT().UpdateRepair(mock.Anything, service.UpdateRepairInput{ID: repairID, Kind: "alteration", Description: "Hem 3cm", DroppedOn: &today, DueOn: &due}).Return(open, nil)
				panel(m, atRepair, open)
			},
			wantIn: append(slices.Clone(costOOB), "Repair updated"),
		},
		{
			name: "edit form from the repairs page", method: http.MethodGet, path: "/repairs/x/edit?from=repairs",
			values: map[string]string{"id": repairID.String()},
			call:   func(h *handlers.RepairHandler) http.HandlerFunc { return h.EditForm },
			setup: func(m repairMocks) {
				m.repairs.EXPECT().GetRepair(mock.Anything, repairID).Return(open, nil)
				m.items.EXPECT().GetItem(mock.Anything, itemID).Return(item, nil)
			},
			wantIn: []string{`name="from" value="repairs"`, `hx-target="#repair-form-errors"`},
		},
		{
			name: "update from the repairs page reloads with a flash", method: http.MethodPut, path: "/repairs/x",
			body:   `{"from":"repairs","kind":"alteration","description":"Hem 3cm","dropped_on":"2026-12-12","due_on":"2026-12-17"}`,
			values: map[string]string{"id": repairID.String()},
			call:   func(h *handlers.RepairHandler) http.HandlerFunc { return h.Update },
			setup: func(m repairMocks) {
				m.repairs.EXPECT().UpdateRepair(mock.Anything, service.UpdateRepairInput{ID: repairID, Kind: "alteration", Description: "Hem 3cm", DroppedOn: &today, DueOn: &due}).Return(open, nil)
			},
			wantHeader: map[string]string{"HX-Refresh": "true"},
			wantCookie: "gothreads_flash",
		},
		{
			name: "collect form prefills cost and who", method: http.MethodGet, path: "/repairs/x/collect?from=home",
			values: map[string]string{"id": repairID.String()},
			call:   func(h *handlers.RepairHandler) http.HandlerFunc { return h.CollectForm },
			setup: func(m repairMocks) {
				withCost := open
				withCost.Cost, withCost.DoneBy = &service.Money{Minor: 2000, Currency: "EUR"}, "Tailor Joe"
				m.repairs.EXPECT().GetRepair(mock.Anything, repairID).Return(withCost, nil)
			},
			wantIn: []string{`name="done_on" value="2026-12-12"`, `value="20.00"`, `<option value="EUR" selected`, `value="Tailor Joe"`, `name="from" value="home"`, `hx-target="#repair-form-errors"`},
		},
		{
			name: "complete from the item page re-renders the panel", method: http.MethodPost, path: "/repairs/x/complete",
			body:   `{"from":"item","done_on":"2026-12-12","cost":"25","currency":"GBP","done_by":"Tailor Joe"}`,
			values: map[string]string{"id": repairID.String()},
			call:   func(h *handlers.RepairHandler) http.HandlerFunc { return h.Complete },
			setup: func(m repairMocks) {
				by := "Tailor Joe"
				m.repairs.EXPECT().CompleteRepair(mock.Anything, service.CompleteRepairInput{ID: repairID, DoneOn: &today, Cost: &service.Money{Minor: 2500, Currency: "GBP"}, DoneBy: &by}).Return(done, nil)
				panel(m, item, done)
			},
			wantIn:  append(slices.Clone(costOOB), "Collected", `id="item-status" hx-swap-oob="true"`, `<div id="item-state-banner" hx-swap-oob="true" hidden></div>`),
			wantNot: []string{"data-at-repair", "Mark collected"},
		},
		{
			name: "complete from home refreshes", method: http.MethodPost, path: "/repairs/x/complete",
			body:   `{"from":"home","done_on":"2026-12-12","done_by":""}`,
			values: map[string]string{"id": repairID.String()},
			call:   func(h *handlers.RepairHandler) http.HandlerFunc { return h.Complete },
			setup: func(m repairMocks) {
				m.repairs.EXPECT().CompleteRepair(mock.Anything, mock.Anything).Return(done, nil)
			},
			wantHeader: map[string]string{"HX-Refresh": "true"},
		},
		{
			name: "complete an already done repair", method: http.MethodPost, path: "/repairs/x/complete",
			body:   `{"from":"item"}`,
			values: map[string]string{"id": repairID.String()},
			call:   func(h *handlers.RepairHandler) http.HandlerFunc { return h.Complete },
			setup: func(m repairMocks) {
				m.repairs.EXPECT().CompleteRepair(mock.Anything, mock.Anything).Return(service.Repair{}, service.ErrRepairAlreadyDone)
			},
			wantStatus: http.StatusBadRequest,
			wantIn:     []string{"already collected"},
		},
		{
			name: "reopen", method: http.MethodPost, path: "/repairs/x/reopen",
			values: map[string]string{"id": repairID.String()},
			call:   func(h *handlers.RepairHandler) http.HandlerFunc { return h.Reopen },
			setup: func(m repairMocks) {
				m.repairs.EXPECT().ReopenRepair(mock.Anything, repairID).Return(open, nil)
				panel(m, atRepair, open)
			},
			wantIn: append(slices.Clone(costOOB), "Repair reopened", "At repair"),
		},
		{
			name: "delete", method: http.MethodDelete, path: "/repairs/x",
			values: map[string]string{"id": repairID.String()},
			call:   func(h *handlers.RepairHandler) http.HandlerFunc { return h.Delete },
			setup: func(m repairMocks) {
				m.repairs.EXPECT().GetRepair(mock.Anything, repairID).Return(open, nil)
				m.repairs.EXPECT().DeleteRepair(mock.Anything, repairID).Return(nil)
				panel(m, item)
			},
			wantIn: append(slices.Clone(costOOB), "Repair deleted", "No repairs, alterations or care logged yet."),
		},
		{
			name: "delete from the repairs page reloads with a flash", method: http.MethodDelete, path: "/repairs/x?from=repairs",
			values: map[string]string{"id": repairID.String()},
			call:   func(h *handlers.RepairHandler) http.HandlerFunc { return h.Delete },
			setup: func(m repairMocks) {
				m.repairs.EXPECT().GetRepair(mock.Anything, repairID).Return(open, nil)
				m.repairs.EXPECT().DeleteRepair(mock.Anything, repairID).Return(nil)
			},
			wantHeader: map[string]string{"HX-Refresh": "true"},
			wantCookie: "gothreads_flash",
		},
		{
			name: "delete a missing repair", method: http.MethodDelete, path: "/repairs/x",
			values: map[string]string{"id": repairID.String()},
			call:   func(h *handlers.RepairHandler) http.HandlerFunc { return h.Delete },
			setup: func(m repairMocks) {
				m.repairs.EXPECT().GetRepair(mock.Anything, repairID).Return(service.Repair{}, service.ErrRepairNotFound)
			},
			wantStatus: http.StatusNotFound,
		},
		{
			name: "photo upload with an invalid stage", method: http.MethodPost, path: "/repairs/x/photos",
			multipart:  map[string]string{"stage": "during"},
			values:     map[string]string{"id": repairID.String()},
			call:       func(h *handlers.RepairHandler) http.HandlerFunc { return h.AddPhoto },
			wantStatus: http.StatusBadRequest,
			wantIn:     []string{"Choose before or after"},
		},
		{
			name: "photo upload", method: http.MethodPost, path: "/repairs/x/photos",
			multipart: map[string]string{"stage": "before"},
			values:    map[string]string{"id": repairID.String()},
			call:      func(h *handlers.RepairHandler) http.HandlerFunc { return h.AddPhoto },
			setup: func(m repairMocks) {
				withPhoto := open
				withPhoto.Photos = []service.RepairPhoto{{ID: uuid.Must(uuid.NewV7()), Stage: "before", ImageURL: "/images/before.png"}}
				m.repairs.EXPECT().AddRepairPhoto(mock.Anything, mock.MatchedBy(func(in service.AddRepairPhotoInput) bool {
					return in.UserID == userID && in.RepairID == repairID && in.Stage == "before" && len(in.ImageData) > 0
				})).Return(withPhoto, nil)
				panel(m, atRepair, withPhoto)
			},
			wantIn: []string{"Photo added", `src="/images/before.png"`, "Before"},
		},
		{
			name: "photo limit", method: http.MethodPost, path: "/repairs/x/photos",
			multipart: map[string]string{"stage": "after"},
			values:    map[string]string{"id": repairID.String()},
			call:      func(h *handlers.RepairHandler) http.HandlerFunc { return h.AddPhoto },
			setup: func(m repairMocks) {
				m.repairs.EXPECT().AddRepairPhoto(mock.Anything, mock.Anything).Return(service.Repair{}, service.ErrRepairPhotoLimit)
			},
			wantStatus: http.StatusBadRequest,
			wantIn:     []string{"up to 4 photos"},
		},
		{
			name: "conflicts fragment is empty without planned days", method: http.MethodGet, path: "/items/x/repairs/conflicts?dropped_on=2026-12-12&due_on=2026-12-17",
			values: map[string]string{"id": itemID.String()},
			call:   func(h *handlers.RepairHandler) http.HandlerFunc { return h.Conflicts },
			setup: func(m repairMocks) {
				m.repairs.EXPECT().RepairConflicts(mock.Anything, service.RepairConflictsInput{ItemID: itemID, From: &today, Until: &due}).Return(nil, nil)
			},
			wantNot: []string{"Affected days"},
		},
		{
			name: "conflicts fragment lists calendar and trip days", method: http.MethodGet, path: "/items/x/repairs/conflicts?dropped_on=2026-12-12",
			values: map[string]string{"id": itemID.String()},
			call:   func(h *handlers.RepairHandler) http.HandlerFunc { return h.Conflicts },
			setup: func(m repairMocks) {
				m.repairs.EXPECT().RepairConflicts(mock.Anything, service.RepairConflictsInput{ItemID: itemID, From: &today}).Return([]service.RepairConflict{
					{Date: &due, Kind: service.RepairConflictCalendar, Label: "Thu 17 Dec · Office", URL: "/calendar?view=week&date=2026-12-17"},
					{Kind: service.RepairConflictTripBag, Label: "Packed for Lisbon (4–9 Jan)", URL: "/trips/abc"},
				}, nil)
			},
			wantIn: []string{"Affected days", "Nothing is removed.", "Thu 17 Dec · Office", "Packed for Lisbon (4–9 Jan)", `href="/trips/abc"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := repairMocks{repairs: mocks.NewMockRepairService(t), items: mocks.NewMockRepairItems(t), insights: mocks.NewMockInsightStateSetter(t)}
			m.repairs.EXPECT().Today(mock.Anything).Return(today).Maybe()
			if tt.setup != nil {
				tt.setup(m)
			}
			h := handlers.NewRepairHandler(handlers.NewRepairHandlerInput{
				Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Repairs: m.repairs, Items: m.items, Insights: m.insights, Validate: httptransport.NewRequestValidator(),
			})

			req := repairRequest(t, repairRequestInput{method: tt.method, path: tt.path, body: tt.body, multipart: tt.multipart, userID: userID})
			for k, v := range tt.values {
				req.SetPathValue(k, v)
			}
			w := httptest.NewRecorder()
			tt.call(h)(w, req)

			wantStatus := tt.wantStatus
			if wantStatus == 0 {
				wantStatus = http.StatusOK
			}
			assert.Equal(t, wantStatus, w.Code, w.Body.String())
			for _, s := range tt.wantIn {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.wantNot {
				assert.NotContains(t, w.Body.String(), s)
			}
			for k, v := range tt.wantHeader {
				assert.Equal(t, v, w.Header().Get(k))
			}
			if tt.wantCookie != "" {
				assert.Contains(t, w.Header().Get("Set-Cookie"), tt.wantCookie)
			}
		})
	}
}

func TestUnitRepairHandler_List(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	late, later := today.AddDate(0, 0, -2), today.AddDate(0, 0, 6)
	overdue := service.Repair{ID: uuid.Must(uuid.NewV7()), ItemID: uuid.Must(uuid.NewV7()), ItemName: "Navy Check Suit", Kind: "alteration", Description: "Take in the waist", DroppedOn: &late, DueOn: &late}
	away := service.Repair{ID: uuid.Must(uuid.NewV7()), ItemID: uuid.Must(uuid.NewV7()), ItemName: "Brown Work Boots", Kind: "shoe_repair", Description: "Resole", DroppedOn: &today, DueOn: &later}
	done := service.Repair{ID: uuid.Must(uuid.NewV7()), ItemName: "Old boots", ItemArchived: true, Kind: "shoe_repair", Description: "Heel tips", DoneOn: &today}
	planned := today.AddDate(0, 0, 3)
	conflicts := map[uuid.UUID][]service.RepairConflict{away.ID: {{Date: &planned, Kind: service.RepairConflictCalendar, Label: "Tue 15 Dec · Office", URL: "/calendar?view=week&date=2026-12-15"}}}

	tests := []struct {
		name      string
		query     string
		repairs   []service.Repair
		conflicts bool
		wantIn    []string
		wantNot   []string
	}{
		{
			name: "defaults to away with overdue split out", repairs: []service.Repair{away, overdue, done}, conflicts: true,
			wantIn: []string{"2 away · 1 overdue", `Away <span class="tabular-nums opacity-70">2</span>`, "Overdue", "At the shop", "Navy Check Suit", "2 days late", "back in 6 days", "Planned for Tue 15 Dec on your calendar", "Collected"},
			wantNot: []string{"Old boots"},
		},
		{
			name: "done lists collected jobs and skips conflicts", query: "?show=done", repairs: []service.Repair{away, done},
			wantIn:  []string{"Old boots", "Archived", "opacity-60"},
			wantNot: []string{"Brown Work Boots"},
		},
		{
			name: "empty away links to done repairs", repairs: []service.Repair{done}, conflicts: true,
			wantIn: []string{"Nothing away", "Everything&#39;s home", "See 1 done", `href="/repairs?show=done"`},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			repairs := mocks.NewMockRepairService(t)
			repairs.EXPECT().Today(mock.Anything).Return(today)
			repairs.EXPECT().ListRepairs(mock.Anything, service.RepairFilter{IncludeArchived: true, WithoutPhotos: true}).Return(tt.repairs, nil)
			if tt.conflicts {
				repairs.EXPECT().CalendarConflicts(mock.Anything, mock.Anything).Return(conflicts, nil)
			}
			h := handlers.NewRepairHandler(handlers.NewRepairHandlerInput{
				Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Repairs: repairs, Items: mocks.NewMockRepairItems(t), Validate: httptransport.NewRequestValidator(),
			})

			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/repairs"+tt.query, nil)
			w := httptest.NewRecorder()
			h.List(w, req)

			assert.Equal(t, http.StatusOK, w.Code)
			for _, s := range tt.wantIn {
				assert.Contains(t, w.Body.String(), s)
			}
			for _, s := range tt.wantNot {
				assert.NotContains(t, w.Body.String(), s)
			}
		})
	}
}

func TestUnitRepairHandler_ListLegacyStatus(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		query string
		want  string
	}{
		{name: "open becomes away", query: "?status=open", want: "/repairs?show=away"},
		{name: "done stays done", query: "?status=done", want: "/repairs?show=done"},
		{name: "all stays all", query: "?status=all", want: "/repairs?show=all"},
		{name: "unknown falls back to away", query: "?status=bogus", want: "/repairs?show=away"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			h := handlers.NewRepairHandler(handlers.NewRepairHandlerInput{
				Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Repairs: mocks.NewMockRepairService(t), Items: mocks.NewMockRepairItems(t), Validate: httptransport.NewRequestValidator(),
			})
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, fmt.Sprintf("/repairs%s", tt.query), nil)
			w := httptest.NewRecorder()

			h.List(w, req)

			assert.Equal(t, http.StatusMovedPermanently, w.Code)
			assert.Equal(t, tt.want, w.Header().Get("Location"))
		})
	}
}

type repairMocks struct {
	repairs  *mocks.MockRepairService
	items    *mocks.MockRepairItems
	insights *mocks.MockInsightStateSetter
}

type repairRequestInput struct {
	method, path, body string
	multipart          map[string]string
	userID             uuid.UUID
}

func repairRequest(t *testing.T, in repairRequestInput) *http.Request {
	t.Helper()
	if in.multipart == nil {
		req := authedRequest(t, in.method, in.path, strings.NewReader(in.body), in.userID)
		req.Header.Set("Content-Type", "application/json")
		return req
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for k, v := range in.multipart {
		require.NoError(t, writer.WriteField(k, v))
	}
	part, err := writer.CreateFormFile("image", "photo.png")
	require.NoError(t, err)
	_, err = part.Write(testLargePNGBytes)
	require.NoError(t, err)
	require.NoError(t, writer.Close())
	req := authedRequest(t, in.method, in.path, &body, in.userID)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return req
}
