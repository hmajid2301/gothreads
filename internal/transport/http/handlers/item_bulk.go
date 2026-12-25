package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
)

const bulkItemsDone = `{"bulk-items-done":{"target":"body"}}`

type ItemBulkService interface {
	BulkUpdate(ctx context.Context, in service.BulkItemsInput) (service.BulkResult, error)
}

type InsightStateSetter interface {
	Set(ctx context.Context, in service.SetInsightStateInput) (service.InsightState, error)
}

type ItemBulkHandler struct {
	logger   *slog.Logger
	service  ItemBulkService
	insights InsightStateSetter
	validate *validator.Validate
}

type NewItemBulkHandlerInput struct {
	Logger   *slog.Logger
	Service  ItemBulkService
	Insights InsightStateSetter
	Validate *validator.Validate
}

func NewItemBulkHandler(input NewItemBulkHandlerInput) *ItemBulkHandler {
	return &ItemBulkHandler{logger: input.Logger, service: input.Service, insights: input.Insights, validate: input.Validate}
}

type stringList []string

func (l *stringList) UnmarshalJSON(data []byte) error {
	var one string
	if err := json.Unmarshal(data, &one); err == nil {
		*l = stringList{one}
		return nil
	}
	var many []string
	if err := json.Unmarshal(data, &many); err != nil {
		return err
	}
	*l = many
	return nil
}

type bulkItemsRequest struct {
	Action       string     `json:"action" validate:"required,oneof=favourite unfavourite archive unarchive washed in_wash delete add_seasons remove_seasons set_category set_formality set_pattern add_to_collection"`
	IDs          stringList `json:"ids" validate:"required,min=1,max=500"`
	Seasons      stringList `json:"seasons" validate:"required_if=Action add_seasons,required_if=Action remove_seasons"`
	Category     string     `json:"category" validate:"required_if=Action set_category"`
	Destination  string     `json:"destination" validate:"omitempty,oneof=sold donated gave_away recycled binned lost returned other"`
	Why          string     `json:"why" validate:"omitempty,oneof=worn_out doesnt_fit not_my_style upgraded damaged other"`
	Formality    string     `json:"formality" validate:"omitempty,oneof=casual smart_casual smart formal"`
	Pattern      string     `json:"pattern" validate:"omitempty,oneof=none stripes pinstripe check gingham houndstooth herringbone polka_dot floral camo leopard paisley knit other"`
	CollectionID string     `json:"collection_id" validate:"required_if=Action add_to_collection,omitempty,uuid"`
	Insight      string     `json:"insight" validate:"omitempty,max=200"`
}

func (h *ItemBulkHandler) Update(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)

	var req bulkItemsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Choose items to update")
		return
	}
	if err := h.validate.Struct(req); err != nil {
		var errs validator.ValidationErrors
		if errors.As(err, &errs) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, response.ValidationErrors(errs))
			return
		}
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Choose items to update")
		return
	}
	if req.Insight != "" {
		if _, err := service.InsightRule(req.Insight); err != nil || h.insights == nil {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Choose items to update")
			return
		}
	}
	ids := make([]uuid.UUID, 0, len(req.IDs))
	for _, raw := range req.IDs {
		id, err := uuid.FromString(raw)
		if err != nil {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Choose items to update")
			return
		}
		ids = append(ids, id)
	}

	action := service.BulkAction(req.Action)
	formality := ""
	if action == service.BulkSetFormality {
		formality = req.Formality
	}
	pattern := ""
	if action == service.BulkSetPattern {
		pattern = req.Pattern
	}
	var collectionID uuid.UUID
	if action == service.BulkAddToCollection {
		collectionID = uuid.FromStringOrNil(req.CollectionID)
	}
	res, err := h.service.BulkUpdate(ctx, service.BulkItemsInput{
		Action: action, IDs: ids, Seasons: req.Seasons, Category: req.Category, Destination: req.Destination, Why: req.Why, Formality: formality,
		Pattern: pattern, CollectionID: collectionID,
	})
	if err != nil {
		if errors.Is(err, service.ErrInvalidBulkEdit) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "Choose items to update")
			return
		}
		h.logger.ErrorContext(ctx, "failed to bulk update items", slog.Any("error", err), slog.String("action", req.Action), slog.Int("count", len(ids)))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to update items")
		return
	}

	h.clearInsight(ctx, req.Insight, action)
	w.Header().Set("HX-Trigger", bulkItemsDone)
	if action == service.BulkArchive && len(res.ArchivedIDs) > 0 {
		undo := make([]string, len(res.ArchivedIDs))
		for i, id := range res.ArchivedIDs {
			undo[i] = id.String()
		}
		response.SuccessWithToastAction(w, r, action.Done(res.Count), components.ToastAction{
			Label: "Undo", PostURL: "/items/bulk", Vals: map[string]any{"action": string(service.BulkUnarchive), "ids": undo},
		})
		return
	}
	if action == service.BulkSetFormality && formality == "" {
		response.SuccessWithToast(w, r, fmt.Sprintf("Cleared formality on %d %s", res.Count, itemNoun(res.Count)))
		return
	}
	if action == service.BulkSetPattern && pattern == "" {
		response.SuccessWithToast(w, r, fmt.Sprintf("Cleared pattern on %d %s", res.Count, itemNoun(res.Count)))
		return
	}
	response.SuccessWithToast(w, r, action.Done(res.Count))
}

func itemNoun(n int) string {
	if n == 1 {
		return "item"
	}
	return "items"
}

func (h *ItemBulkHandler) clearInsight(ctx context.Context, key string, action service.BulkAction) {
	if key == "" || action != service.BulkWashed {
		return
	}
	if _, err := h.insights.Set(ctx, service.SetInsightStateInput{Key: key, State: service.InsightCleared, Action: "marked_washed"}); err != nil {
		h.logger.ErrorContext(ctx, "failed to clear insight after bulk update", slog.Any("error", err), slog.String("insight", key))
	}
}
