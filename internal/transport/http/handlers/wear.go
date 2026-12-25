package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/a-h/templ"
	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/clock"
	"gothreads/internal/service"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

type WearService interface {
	LogWear(ctx context.Context, input service.CreateWearEventInput) (service.WearEvent, error)
	MarkWashed(ctx context.Context, itemID uuid.UUID) (service.Laundry, error)
	ListItemWear(ctx context.Context, itemID uuid.UUID) ([]service.WearEvent, error)
	DeleteWear(ctx context.Context, input service.DeleteWearEventInput) (service.WearTotals, error)
}

const wearChanged = "wear-changed"

type logWearRequest struct {
	WornOn string `json:"worn_on" validate:"omitempty,datetime=2006-01-02"`
}

type WearHandler struct {
	logger   *slog.Logger
	service  WearService
	validate *validator.Validate
}

func NewWearHandler(logger *slog.Logger, service WearService) *WearHandler {
	return &WearHandler{logger: logger, service: service, validate: validator.New()}
}

func (h *WearHandler) LogWear(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	itemID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid item ID")
		return
	}

	var req logWearRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}
	if err := h.validate.Struct(req); err != nil {
		var errs validator.ValidationErrors
		if errors.As(err, &errs) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, response.ValidationErrors(errs))
			return
		}
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Validation failed")
		return
	}

	today := clock.Today(ctx)
	wornOn := today
	if req.WornOn != "" {
		wornOn, _ = time.Parse(time.DateOnly, req.WornOn)
	}
	if wornOn.After(today) {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Date can't be in the future")
		return
	}

	event, err := h.service.LogWear(ctx, service.CreateWearEventInput{
		ItemID: itemID,
		WornOn: wornOn,
		Source: service.WearSourceManual,
	})
	if err != nil {
		if errors.Is(err, service.ErrItemNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Item not found")
			return
		}
		h.logger.ErrorContext(ctx, "failed to log wear", slog.Any("error", err), slog.String("item_id", itemID.String()))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to log wear")
		return
	}

	w.Header().Set("Content-Type", "text/html")
	w.Header().Set("HX-Trigger", wearChanged)
	toast := components.Toast(fmt.Sprintf("Logged wear #%d", event.WearCount), components.ToastSuccess)
	templ.Handler(templ.Join(
		pages.WearCount(event.WearCount, event.Price, true),
		itemCostOOB(event.Item, event.Net, event.WearCount),
		pages.LaundryStatus(event.Laundry, true),
		toast,
	)).ServeHTTP(w, r)
}

func (h *WearHandler) MarkWashed(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	itemID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid item ID")
		return
	}

	laundry, err := h.service.MarkWashed(ctx, itemID)
	if err != nil {
		if errors.Is(err, service.ErrItemNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Item not found")
			return
		}
		h.logger.ErrorContext(ctx, "failed to mark item washed", slog.Any("error", err), slog.String("item_id", itemID.String()))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to mark item washed")
		return
	}

	w.Header().Set("Content-Type", "text/html")
	templ.Handler(templ.Join(
		pages.LaundryStatus(laundry, true),
		components.Toast("Marked as washed", components.ToastSuccess),
	)).ServeHTTP(w, r)
}

func (h *WearHandler) ListItemWear(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	itemID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid item ID")
		return
	}

	events, err := h.service.ListItemWear(ctx, itemID)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list item wear", slog.Any("error", err), slog.String("item_id", itemID.String()))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to load wear history")
		return
	}

	w.Header().Set("Content-Type", "text/html")
	templ.Handler(pages.WearHistory(pages.WearHistoryInput{ItemID: itemID, Events: events, Today: clock.Today(r.Context())})).ServeHTTP(w, r)
}

func (h *WearHandler) DeleteWear(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	itemID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid item ID")
		return
	}
	wearID, err := uuid.FromString(r.PathValue("wearID"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid wear ID")
		return
	}

	totals, err := h.service.DeleteWear(ctx, service.DeleteWearEventInput{ItemID: itemID, WearID: wearID})
	if err != nil {
		if errors.Is(err, service.ErrWearNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Wear not found")
			return
		}
		h.logger.ErrorContext(ctx, "failed to delete wear", slog.Any("error", err), slog.String("item_id", itemID.String()), slog.String("wear_id", wearID.String()))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to remove wear")
		return
	}

	w.Header().Set("Content-Type", "text/html")
	w.Header().Set("HX-Trigger", wearChanged)
	templ.Handler(templ.Join(
		pages.WearCount(totals.WearCount, totals.Price, true),
		itemCostOOB(totals.Item, totals.Net, totals.WearCount),
		pages.LaundryStatus(totals.Laundry, true),
		components.Toast("Wear removed", components.ToastSuccess),
	)).ServeHTTP(w, r)
}

func itemCostOOB(item *service.Item, net *service.NetCost, wears int) templ.Component {
	if item != nil {
		return pages.ItemCostOOB(*item, wears)
	}
	return pages.WearPerWear(wears, net, true)
}
