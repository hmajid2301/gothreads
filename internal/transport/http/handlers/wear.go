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

	"gothreads/internal/service"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

type WearService interface {
	LogWear(ctx context.Context, input service.CreateWearEventInput) (service.WearEvent, error)
	MarkWashed(ctx context.Context, itemID uuid.UUID) (service.Laundry, error)
}

type logWearRequest struct {
	// WornOn is the user's local date, so wears near midnight land on the right day.
	WornOn string `json:"worn_on" validate:"required,datetime=2006-01-02"`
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

	wornOn, _ := time.Parse(time.DateOnly, req.WornOn) // format already validated
	// One day of slack lets users in timezones ahead of the server log "today".
	if wornOn.After(time.Now().AddDate(0, 0, 1)) {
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
	templ.Handler(templ.Join(
		pages.WearCount(event.WearCount, event.Price, true),
		pages.LaundryStatus(itemID.String(), event.Laundry, true),
		components.Toast(fmt.Sprintf("Logged wear #%d", event.WearCount), components.ToastSuccess),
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
		pages.LaundryStatus(itemID.String(), laundry, true),
		components.Toast("Marked as washed", components.ToastSuccess),
	)).ServeHTTP(w, r)
}
