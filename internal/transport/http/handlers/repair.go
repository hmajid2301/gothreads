package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/flash"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

type RepairService interface {
	Today(ctx context.Context) time.Time
	LogRepair(ctx context.Context, in service.LogRepairInput) (service.Repair, error)
	UpdateRepair(ctx context.Context, in service.UpdateRepairInput) (service.Repair, error)
	CompleteRepair(ctx context.Context, in service.CompleteRepairInput) (service.Repair, error)
	ReopenRepair(ctx context.Context, id uuid.UUID) (service.Repair, error)
	DeleteRepair(ctx context.Context, id uuid.UUID) error
	GetRepair(ctx context.Context, id uuid.UUID) (service.Repair, error)
	ListItemRepairs(ctx context.Context, itemID uuid.UUID) ([]service.Repair, error)
	ListRepairs(ctx context.Context, filter service.RepairFilter) ([]service.Repair, error)
	CalendarConflicts(ctx context.Context, repairs []service.Repair) (map[uuid.UUID][]service.RepairConflict, error)
	RepairConflicts(ctx context.Context, in service.RepairConflictsInput) ([]service.RepairConflict, error)
	AddRepairPhoto(ctx context.Context, in service.AddRepairPhotoInput) (service.Repair, error)
	DeleteRepairPhoto(ctx context.Context, in service.DeleteRepairPhotoInput) (service.Repair, error)
	RepairShops(ctx context.Context) ([]service.RepairShop, error)
	MightNeedCare(ctx context.Context, items []service.Item) ([]service.CareItem, error)
	YearSpend(ctx context.Context, year int) (service.RepairYearSpend, error)
}

type RepairItems interface {
	GetItem(ctx context.Context, itemID uuid.UUID) (service.Item, error)
	ListItems(ctx context.Context) ([]service.Item, error)
}

type RepairHandler struct {
	logger   *slog.Logger
	repairs  RepairService
	items    RepairItems
	insights InsightStateSetter
	validate *validator.Validate
}

type NewRepairHandlerInput struct {
	Logger   *slog.Logger
	Repairs  RepairService
	Items    RepairItems
	Insights InsightStateSetter
	Validate *validator.Validate
}

func NewRepairHandler(in NewRepairHandlerInput) *RepairHandler {
	return &RepairHandler{logger: in.Logger, repairs: in.Repairs, items: in.Items, insights: in.Insights, validate: in.Validate}
}

type repairRequest struct {
	From        string `json:"from" validate:"omitempty,oneof=item insights repairs"`
	Mode        string `json:"mode" validate:"required,oneof=away done"`
	Kind        string `json:"kind" validate:"required,oneof=alteration repair shoe_repair cleaning care other"`
	Description string `json:"description" validate:"required,max=200"`
	Cost        string `json:"cost" validate:"omitempty,max=12"`
	Currency    string `json:"currency" validate:"required_with=Cost,omitempty,iso4217"`
	DoneBy      string `json:"done_by" validate:"max=100"`
	DroppedOn   string `json:"dropped_on" validate:"omitempty,datetime=2006-01-02"`
	DueOn       string `json:"due_on" validate:"omitempty,datetime=2006-01-02"`
	DoneOn      string `json:"done_on" validate:"omitempty,datetime=2006-01-02"`
	Insight     string `json:"insight" validate:"omitempty,max=200"`
}

type createRepairRequest struct {
	ItemID string `json:"item_id" validate:"required,uuid"`
	repairRequest
}

type updateRepairRequest struct {
	From        string `json:"from" validate:"omitempty,oneof=item repairs"`
	Kind        string `json:"kind" validate:"required,oneof=alteration repair shoe_repair cleaning care other"`
	Description string `json:"description" validate:"required,max=200"`
	Cost        string `json:"cost" validate:"omitempty,max=12"`
	Currency    string `json:"currency" validate:"required_with=Cost,omitempty,iso4217"`
	DoneBy      string `json:"done_by" validate:"max=100"`
	DroppedOn   string `json:"dropped_on" validate:"omitempty,datetime=2006-01-02"`
	DueOn       string `json:"due_on" validate:"omitempty,datetime=2006-01-02"`
	DoneOn      string `json:"done_on" validate:"omitempty,datetime=2006-01-02"`
}

type completeRepairRequest struct {
	From     string `json:"from" validate:"omitempty,oneof=item home repairs"`
	DoneOn   string `json:"done_on" validate:"omitempty,datetime=2006-01-02"`
	Cost     string `json:"cost" validate:"omitempty,max=12"`
	Currency string `json:"currency" validate:"required_with=Cost,omitempty,iso4217"`
	DoneBy   string `json:"done_by" validate:"max=100"`
}

type repairPhotoRequest struct {
	Stage string `validate:"required,oneof=before after"`
}

func (h *RepairHandler) Panel(w http.ResponseWriter, r *http.Request) {
	itemID, ok := pathID(w, r, "id", "Invalid item ID")
	if !ok {
		return
	}
	h.renderPanel(w, r, itemID, "")
}

func (h *RepairHandler) NewForm(w http.ResponseWriter, r *http.Request) {
	itemID, ok := pathID(w, r, "id", "Invalid item ID")
	if !ok {
		return
	}
	mode := r.URL.Query().Get("mode")
	if mode != service.RepairModeDone {
		mode = service.RepairModeAway
	}
	insight := r.URL.Query().Get("insight")
	if !h.validInsight(w, r, insight) {
		return
	}
	item, ok := h.item(w, r, itemID)
	if !ok {
		return
	}
	templ.Handler(components.RepairForm(components.RepairFormInput{
		Item: item, Mode: mode, Today: h.repairs.Today(r.Context()), Insight: insight, Shops: h.shops(r.Context()),
	})).ServeHTTP(w, r)
}

func (h *RepairHandler) Conflicts(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	raw := r.PathValue("id")
	if raw == "" {
		raw = r.URL.Query().Get("item_id")
	}
	itemID, err := uuid.FromString(raw)
	if err != nil || itemID == uuid.Nil {
		return
	}
	in := service.RepairConflictsInput{ItemID: itemID}
	if d, err := time.Parse(time.DateOnly, r.URL.Query().Get("dropped_on")); err == nil {
		in.From = &d
	}
	if d, err := time.Parse(time.DateOnly, r.URL.Query().Get("due_on")); err == nil {
		in.Until = &d
	}
	conflicts, err := h.repairs.RepairConflicts(ctx, in)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list repair conflicts", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to check planned days")
		return
	}
	templ.Handler(components.RepairConflicts(conflicts)).ServeHTTP(w, r)
}

func (h *RepairHandler) Create(w http.ResponseWriter, r *http.Request) {
	itemID, ok := pathID(w, r, "id", "Invalid item ID")
	if !ok {
		return
	}
	var req repairRequest
	if !h.decode(w, r, &req) {
		return
	}
	h.logRepair(w, r, itemID, req)
}

func (h *RepairHandler) CreateRepair(w http.ResponseWriter, r *http.Request) {
	var req createRepairRequest
	if !h.decode(w, r, &req) {
		return
	}
	h.logRepair(w, r, uuid.FromStringOrNil(req.ItemID), req.repairRequest)
}

func (h *RepairHandler) logRepair(w http.ResponseWriter, r *http.Request, itemID uuid.UUID, req repairRequest) {
	ctx := r.Context()
	if !h.validInsight(w, r, req.Insight) {
		return
	}
	cost, dates, ok := h.parseFields(w, r, req.Cost, req.Currency, req.DroppedOn, req.DueOn, req.DoneOn)
	if !ok {
		return
	}
	_, err := h.repairs.LogRepair(ctx, service.LogRepairInput{
		ItemID: itemID, Mode: req.Mode, Kind: req.Kind, Description: req.Description, Cost: cost, DoneBy: req.DoneBy,
		DroppedOn: dates[0], DueOn: dates[1], DoneOn: dates[2],
	})
	if !h.serviceError(w, r, err, "failed to log repair") {
		return
	}
	if req.Insight != "" {
		h.clearInsight(w, r, req.Insight)
		return
	}
	if req.From == components.RepairFromRepairs {
		h.reloadWithFlash(w, r, flash.Message{Kind: flash.RepairLogged})
		return
	}
	h.renderPanel(w, r, itemID, "Repair logged")
}

func (h *RepairHandler) validInsight(w http.ResponseWriter, r *http.Request, key string) bool {
	if key == "" {
		return true
	}
	if _, err := service.InsightRule(key); err != nil || h.insights == nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Unknown insight")
		return false
	}
	return true
}

// The inbox has no repairs panel to swap, so it reloads with a flash toast.
func (h *RepairHandler) clearInsight(w http.ResponseWriter, r *http.Request, key string) {
	ctx := r.Context()
	if _, err := h.insights.Set(ctx, service.SetInsightStateInput{Key: key, State: service.InsightCleared, Action: "logged_repair"}); err != nil {
		h.logger.ErrorContext(ctx, "failed to clear insight after logging a repair", slog.Any("error", err), slog.String("insight", key))
	}
	h.reloadWithFlash(w, r, flash.Message{Kind: flash.RepairLogged})
}

func (h *RepairHandler) EditForm(w http.ResponseWriter, r *http.Request) {
	repair, ok := h.repair(w, r)
	if !ok {
		return
	}
	item, ok := h.item(w, r, repair.ItemID)
	if !ok {
		return
	}
	mode := service.RepairModeAway
	if !repair.Open() {
		mode = service.RepairModeDone
	}
	templ.Handler(components.RepairForm(components.RepairFormInput{
		Item: item, Repair: &repair, Mode: mode, Today: h.repairs.Today(r.Context()), From: repairsPageFrom(r.URL.Query().Get("from")), Shops: h.shops(r.Context()),
	})).ServeHTTP(w, r)
}

func (h *RepairHandler) Update(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, ok := pathID(w, r, "id", "Invalid repair ID")
	if !ok {
		return
	}
	var req updateRepairRequest
	if !h.decode(w, r, &req) {
		return
	}
	cost, dates, ok := h.parseFields(w, r, req.Cost, req.Currency, req.DroppedOn, req.DueOn, req.DoneOn)
	if !ok {
		return
	}
	repair, err := h.repairs.UpdateRepair(ctx, service.UpdateRepairInput{
		ID: id, Kind: req.Kind, Description: req.Description, Cost: cost, DoneBy: req.DoneBy,
		DroppedOn: dates[0], DueOn: dates[1], DoneOn: dates[2],
	})
	if !h.serviceError(w, r, err, "failed to update repair") {
		return
	}
	if req.From == components.RepairFromRepairs {
		h.reloadWithFlash(w, r, flash.Message{Kind: flash.RepairUpdated})
		return
	}
	h.renderPanel(w, r, repair.ItemID, "Repair updated")
}

func (h *RepairHandler) CollectForm(w http.ResponseWriter, r *http.Request) {
	repair, ok := h.repair(w, r)
	if !ok {
		return
	}
	currency := components.Currencies[0]
	if repair.Cost != nil {
		currency = repair.Cost.Currency
	} else if item, err := h.items.GetItem(r.Context(), repair.ItemID); err == nil {
		currency = components.RepairCurrency(item, nil)
	}
	from := r.URL.Query().Get("from")
	if from != components.RepairFromHome && from != components.RepairFromRepairs {
		from = components.RepairFromItem
	}
	templ.Handler(components.RepairCollectForm(components.RepairCollectInput{Repair: repair, Currency: currency, Today: h.repairs.Today(r.Context()), From: from})).ServeHTTP(w, r)
}

func (h *RepairHandler) Complete(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, ok := pathID(w, r, "id", "Invalid repair ID")
	if !ok {
		return
	}
	var req completeRepairRequest
	if !h.decode(w, r, &req) {
		return
	}
	cost, dates, ok := h.parseFields(w, r, req.Cost, req.Currency, req.DoneOn)
	if !ok {
		return
	}
	doneBy := strings.TrimSpace(req.DoneBy)
	repair, err := h.repairs.CompleteRepair(ctx, service.CompleteRepairInput{ID: id, DoneOn: dates[0], Cost: cost, DoneBy: &doneBy})
	if !h.serviceError(w, r, err, "failed to complete repair") {
		return
	}
	if req.From == components.RepairFromHome || req.From == components.RepairFromRepairs {
		h.reloadWithFlash(w, r, flash.Message{Kind: flash.RepairCollected, IDs: []uuid.UUID{repair.ID}})
		return
	}
	h.renderPanel(w, r, repair.ItemID, "Collected")
}

func (h *RepairHandler) Reopen(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id", "Invalid repair ID")
	if !ok {
		return
	}
	repair, err := h.repairs.ReopenRepair(r.Context(), id)
	if !h.serviceError(w, r, err, "failed to reopen repair") {
		return
	}
	h.renderPanel(w, r, repair.ItemID, "Repair reopened")
}

func (h *RepairHandler) Delete(w http.ResponseWriter, r *http.Request) {
	repair, ok := h.repair(w, r)
	if !ok {
		return
	}
	if !h.serviceError(w, r, h.repairs.DeleteRepair(r.Context(), repair.ID), "failed to delete repair") {
		return
	}
	if r.URL.Query().Get("from") == components.RepairFromRepairs {
		h.reloadWithFlash(w, r, flash.Message{Kind: flash.RepairDeleted})
		return
	}
	h.renderPanel(w, r, repair.ItemID, "Repair deleted")
}

func (h *RepairHandler) AddPhoto(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, ok := pathID(w, r, "id", "Invalid repair ID")
	if !ok {
		return
	}
	data, ok := readImageUpload(h.logger, w, r)
	if !ok {
		return
	}
	req := repairPhotoRequest{Stage: r.FormValue("stage")}
	if err := h.validate.Struct(req); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Choose before or after")
		return
	}
	repair, err := h.repairs.AddRepairPhoto(ctx, service.AddRepairPhotoInput{UserID: auth.MustGetFromContext(ctx).UserID, RepairID: id, Stage: req.Stage, ImageData: data})
	if !h.serviceError(w, r, err, "failed to add repair photo") {
		return
	}
	h.renderPanel(w, r, repair.ItemID, "Photo added")
}

func (h *RepairHandler) DeletePhoto(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id", "Invalid repair ID")
	if !ok {
		return
	}
	photoID, ok := pathID(w, r, "photoID", "Invalid photo ID")
	if !ok {
		return
	}
	repair, err := h.repairs.DeleteRepairPhoto(r.Context(), service.DeleteRepairPhotoInput{RepairID: id, PhotoID: photoID})
	if !h.serviceError(w, r, err, "failed to delete repair photo") {
		return
	}
	h.renderPanel(w, r, repair.ItemID, "Photo removed")
}

var legacyRepairStatus = map[string]string{
	"open": service.RepairShowAway,
	"done": service.RepairShowDone,
	"all":  service.RepairShowAll,
}

func (h *RepairHandler) List(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	query := r.URL.Query()
	if status := query.Get("status"); status != "" && query.Get("show") == "" {
		show, ok := legacyRepairStatus[status]
		if !ok {
			show = service.RepairShowAway
		}
		http.Redirect(w, r, fmt.Sprintf("/repairs?show=%s", show), http.StatusMovedPermanently)
		return
	}
	repairs, err := h.repairs.ListRepairs(ctx, service.RepairFilter{IncludeArchived: true, WithoutPhotos: true})
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list repairs", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	today := h.repairs.Today(ctx)
	ledger := service.BuildRepairLedger(service.RepairLedgerInput{Repairs: repairs, Show: query.Get("show"), Today: today})
	var conflicts map[uuid.UUID][]service.RepairConflict
	if ledger.Show != service.RepairShowDone {
		conflicts, err = h.repairs.CalendarConflicts(ctx, ledger.Open())
		if err != nil {
			h.logger.ErrorContext(ctx, "failed to list repair calendar conflicts", slog.Any("error", err))
		}
	}
	spend, err := h.repairs.YearSpend(ctx, today.Year())
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to sum repair spend", slog.Any("error", err))
	}
	items, err := h.items.ListItems(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list items", slog.Any("error", err))
	}
	templ.Handler(pages.RepairsPage(pages.RepairsPageInput{
		Ledger: ledger, Conflicts: conflicts, Today: today, Spend: spend, Care: h.care(ctx, items),
	})).ServeHTTP(w, r)
}

func (h *RepairHandler) NewRepairForm(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var picked uuid.UUID
	if raw := r.URL.Query().Get("item"); raw != "" {
		id, err := uuid.FromString(raw)
		if err != nil || id == uuid.Nil {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Choose an item")
			return
		}
		picked = id
	}
	items, open, ok := h.pickerData(w, r)
	if !ok {
		return
	}
	if len(items) == 0 {
		templ.Handler(components.RepairNoItems()).ServeHTTP(w, r)
		return
	}
	var item service.Item
	if picked != uuid.Nil {
		i := slices.IndexFunc(items, func(it service.Item) bool { return it.ID == picked && !it.Archived })
		if i < 0 {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Item not found")
			return
		}
		item = items[i]
	}
	in := components.RepairFormInput{
		Item: item, Mode: service.RepairModeAway, Today: h.repairs.Today(ctx), From: components.RepairFromRepairs, Shops: h.shops(ctx),
		Picker: service.RepairPickerOptions(service.RepairPickerInput{Items: items, Open: open, Care: h.care(ctx, items), Limit: service.MaxRepairPickerOptions}),
	}
	templ.Handler(components.RepairForm(in)).ServeHTTP(w, r)
}

func (h *RepairHandler) ItemOptions(w http.ResponseWriter, r *http.Request) {
	items, open, ok := h.pickerData(w, r)
	if !ok {
		return
	}
	query := r.URL.Query().Get("q")
	in := service.RepairPickerInput{Items: items, Open: open, Query: query, Limit: service.MaxRepairPickerOptions}
	if strings.TrimSpace(query) == "" {
		in.Care = h.care(r.Context(), items)
	}
	options := service.RepairPickerOptions(in)
	templ.Handler(components.RepairItemOptions(options, query)).ServeHTTP(w, r)
}

func (h *RepairHandler) pickerData(w http.ResponseWriter, r *http.Request) ([]service.Item, []service.Repair, bool) {
	ctx := r.Context()
	items, err := h.items.ListItems(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list items", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to load items")
		return nil, nil, false
	}
	if len(items) == 0 {
		return nil, nil, true
	}
	openOnly := true
	open, err := h.repairs.ListRepairs(ctx, service.RepairFilter{Open: &openOnly, WithoutPhotos: true})
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list open repairs", slog.Any("error", err))
	}
	return items, open, true
}

func (h *RepairHandler) care(ctx context.Context, items []service.Item) []service.CareItem {
	if len(items) == 0 {
		return nil
	}
	care, err := h.repairs.MightNeedCare(ctx, items)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to rank items that might need care", slog.Any("error", err))
	}
	return care
}

func (h *RepairHandler) shops(ctx context.Context) []service.RepairShop {
	shops, err := h.repairs.RepairShops(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list repair shops", slog.Any("error", err))
	}
	return shops
}

func (h *RepairHandler) reloadWithFlash(w http.ResponseWriter, r *http.Request, msg flash.Message) {
	if err := flash.Set(w, r, msg); err != nil {
		h.logger.ErrorContext(r.Context(), "failed to set flash", slog.Any("error", err))
	}
	w.Header().Set("HX-Refresh", "true")
}

func repairsPageFrom(from string) string {
	if from == components.RepairFromRepairs {
		return from
	}
	return ""
}

func (h *RepairHandler) renderPanel(w http.ResponseWriter, r *http.Request, itemID uuid.UUID, toast string) {
	ctx := r.Context()
	item, ok := h.item(w, r, itemID)
	if !ok {
		return
	}
	repairs, err := h.repairs.ListItemRepairs(ctx, itemID)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list item repairs", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to load repairs")
		return
	}
	today := h.repairs.Today(r.Context())
	parts := []templ.Component{pages.RepairsPanel(pages.RepairsPanelInput{Item: item, Repairs: repairs, Today: today})}
	if toast != "" {
		parts = append(parts,
			pages.ItemStatus(item, today, true),
			pages.ItemStateBanner(pages.ItemStateInput{Item: item, OpenRepair: pages.OpenRepair(repairs), Today: today}, true),
			pages.ItemCostOOB(item, item.WearCount),
			components.Toast(toast, components.ToastSuccess),
		)
	}
	templ.Handler(templ.Join(parts...)).ServeHTTP(w, r)
}

func (h *RepairHandler) item(w http.ResponseWriter, r *http.Request, id uuid.UUID) (service.Item, bool) {
	item, err := h.items.GetItem(r.Context(), id)
	if errors.Is(err, service.ErrItemNotFound) {
		response.ErrorWithToast(w, r, http.StatusNotFound, "Item not found")
		return service.Item{}, false
	}
	if err != nil {
		h.logger.ErrorContext(r.Context(), "failed to get item", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to load item")
		return service.Item{}, false
	}
	return item, true
}

func (h *RepairHandler) repair(w http.ResponseWriter, r *http.Request) (service.Repair, bool) {
	id, ok := pathID(w, r, "id", "Invalid repair ID")
	if !ok {
		return service.Repair{}, false
	}
	repair, err := h.repairs.GetRepair(r.Context(), id)
	if !h.serviceError(w, r, err, "failed to get repair") {
		return service.Repair{}, false
	}
	return repair, true
}

func (h *RepairHandler) decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(dst); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid repair request")
		return false
	}
	if err := h.validate.Struct(dst); err != nil {
		var invalid validator.ValidationErrors
		if !errors.As(err, &invalid) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid repair request")
			return false
		}
		w.Header().Set("HX-Retarget", fmt.Sprintf("#%s", components.RepairFormErrorsID))
		w.Header().Set("HX-Reswap", "innerHTML")
		templ.Handler(components.FormErrors(invalid), templ.WithStatus(http.StatusBadRequest)).ServeHTTP(w, r)
		return false
	}
	return true
}

func (h *RepairHandler) parseFields(w http.ResponseWriter, r *http.Request, cost, currency string, dates ...string) (*service.Money, []*time.Time, bool) {
	money, err := service.ParseMoney(strings.TrimSpace(cost), currency)
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Cost must be a positive amount like 25.00")
		return nil, nil, false
	}
	out := make([]*time.Time, len(dates))
	for i, raw := range dates {
		if raw == "" {
			continue
		}
		d, _ := time.Parse(time.DateOnly, raw)
		out[i] = &d
	}
	return money, out, true
}

func (h *RepairHandler) serviceError(w http.ResponseWriter, r *http.Request, err error, logMsg string) bool {
	switch {
	case err == nil:
		return true
	case errors.Is(err, service.ErrItemNotFound):
		response.ErrorWithToast(w, r, http.StatusNotFound, "Item not found")
	case errors.Is(err, service.ErrRepairNotFound):
		response.ErrorWithToast(w, r, http.StatusNotFound, "Repair not found")
	case errors.Is(err, service.ErrRepairDateInFuture):
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Dates can't be in the future")
	case errors.Is(err, service.ErrRepairDateOrder):
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Due and done dates can't be before the drop-off date")
	case errors.Is(err, service.ErrRepairStateChange):
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Use Mark collected or Reopen to change whether it's away")
	case errors.Is(err, service.ErrRepairAlreadyDone):
		response.ErrorWithToast(w, r, http.StatusBadRequest, "This repair is already collected")
	case errors.Is(err, service.ErrRepairAlreadyOpen):
		response.ErrorWithToast(w, r, http.StatusBadRequest, "This repair is already open")
	case errors.Is(err, service.ErrRepairPhotoLimit):
		response.ErrorWithToast(w, r, http.StatusBadRequest, fmt.Sprintf("A repair can have up to %d photos", service.MaxRepairPhotos))
	case errors.Is(err, service.ErrInvalidRepair):
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Check the repair details")
	default:
		h.logger.ErrorContext(r.Context(), logMsg, slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Something went wrong saving the repair")
	}
	return false
}

func pathID(w http.ResponseWriter, r *http.Request, name, message string) (uuid.UUID, bool) {
	id, err := uuid.FromString(r.PathValue(name))
	if err != nil || id == uuid.Nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, message)
		return uuid.Nil, false
	}
	return id, true
}
