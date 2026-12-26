package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/a-h/templ"
	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/clock"
	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/pages"
)

type FitService interface {
	SetLevel(ctx context.Context, itemID uuid.UUID, level service.FitLevel) (service.Item, error)
	ItemFitView(ctx context.Context, itemID uuid.UUID) (service.ItemFitView, error)
	LatestFitCheck(ctx context.Context, itemID uuid.UUID) (service.FitCheck, error)
	StartCheck(ctx context.Context, userID, itemID uuid.UUID) (service.FitCheck, error)
	GetCheck(ctx context.Context, itemID, checkID uuid.UUID) (service.FitCheck, error)
	SaveCheck(ctx context.Context, in service.SaveCheckInput) (service.Item, error)
	DiscardCheck(ctx context.Context, itemID, checkID uuid.UUID) error
	UploadFitPhoto(ctx context.Context, in service.UploadFitPhotoInput) (service.FitPhoto, error)
	DeleteFitPhoto(ctx context.Context, itemID uuid.UUID, pose service.FitPose) error
	ListRules(ctx context.Context, category string) ([]service.FitRule, error)
	AddRule(ctx context.Context, category string, r service.FitRule) ([]service.FitRule, error)
	UpdateRule(ctx context.Context, in service.UpdateRuleInput) ([]service.FitRule, error)
	DeleteRule(ctx context.Context, category string, id uuid.UUID) ([]service.FitRule, error)
	MoveRule(ctx context.Context, in service.MoveRuleInput) ([]service.FitRule, error)
	ListGuides(ctx context.Context, category string, itemID uuid.UUID) ([]service.FitGuide, error)
	AddLinkGuide(ctx context.Context, in service.AddLinkGuideInput) (service.FitGuide, error)
	AddPhotoGuide(ctx context.Context, in service.AddPhotoGuideInput) (service.FitGuide, error)
	DeleteGuide(ctx context.Context, id uuid.UUID) error
	StartRuleSuggestions(ctx context.Context, userID, guideID uuid.UUID) (uuid.UUID, error)
	RuleSuggestions(ctx context.Context, userID, jobID uuid.UUID) (string, []ai.FitRuleSuggestion, error)
}

type NewFitHandlerInput struct {
	Logger   *slog.Logger
	Service  FitService
	Items    ItemService
	Validate *validator.Validate
}

type FitHandler struct {
	logger   *slog.Logger
	service  FitService
	items    ItemService
	validate *validator.Validate
}

func NewFitHandler(in NewFitHandlerInput) *FitHandler {
	return &FitHandler{logger: in.Logger, service: in.Service, items: in.Items, validate: in.Validate}
}

type fitLevelValue int

func (l *fitLevelValue) UnmarshalJSON(data []byte) error {
	var n int
	if err := json.Unmarshal(data, &n); err == nil {
		*l = fitLevelValue(n)
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return fmt.Errorf("failed to read fit level: %w", err)
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return fmt.Errorf("failed to read fit level: %w", err)
	}
	*l = fitLevelValue(n)
	return nil
}

type setFitLevelRequest struct {
	Level fitLevelValue `json:"level" validate:"min=0,max=5"`
}

type saveFitCheckRequest struct {
	Level fitLevelValue `json:"level" validate:"min=1,max=5"`
}

func (h *FitHandler) SetLevel(w http.ResponseWriter, r *http.Request) {
	itemID, ok := parseFitUUID(w, r, "id")
	if !ok {
		return
	}
	var req setFitLevelRequest
	if !h.decode(w, r, &req) {
		return
	}
	if _, err := h.service.SetLevel(r.Context(), itemID, service.FitLevel(req.Level)); err != nil {
		h.writeError(w, r, err, "failed to set fit level")
		return
	}
	view, err := h.service.ItemFitView(r.Context(), itemID)
	if err != nil {
		h.writeError(w, r, err, "failed to load fit")
		return
	}
	row := pages.ItemFitRowInput{Item: view.Item, LastCheck: view.LastCheck, Today: clock.Today(r.Context())}
	templ.Handler(templ.Join(pages.ItemFitTab(view), pages.ItemFitRow(row, true), pages.ItemChips(view.Item, true))).ServeHTTP(w, r)
}

func (h *FitHandler) Partial(w http.ResponseWriter, r *http.Request) {
	itemID, ok := parseFitUUID(w, r, "id")
	if !ok {
		return
	}
	view, err := h.service.ItemFitView(r.Context(), itemID)
	if err != nil {
		h.writeError(w, r, err, "failed to load fit")
		return
	}
	templ.Handler(pages.ItemFitTab(view)).ServeHTTP(w, r)
}

func (h *FitHandler) StartCheck(w http.ResponseWriter, r *http.Request) {
	if aiActionOff(w, r) {
		return
	}
	itemID, ok := parseFitUUID(w, r, "id")
	if !ok {
		return
	}
	user := auth.MustGetFromContext(r.Context())
	check, err := h.service.StartCheck(r.Context(), user.UserID, itemID)
	switch {
	case errors.Is(err, service.ErrJobDispatchCommitUnknown) && check.ID != uuid.Nil:
		h.logger.WarnContext(r.Context(), "fit check start commit outcome unknown", slog.Any("error", err))
	case errors.Is(err, service.ErrItemNotFound), errors.Is(err, service.ErrFitPhotosRequired):
		h.writeError(w, r, err, "failed to start fit check")
		return
	case err != nil:
		h.logger.ErrorContext(r.Context(), "failed to start fit check", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Couldn't start the fit check. Try again.")
		return
	}
	w.Header().Set("HX-Redirect", fmt.Sprintf("/items/%s/fit/checks/%s", itemID, check.ID))
	w.WriteHeader(http.StatusNoContent)
}

func (h *FitHandler) ShowCheck(w http.ResponseWriter, r *http.Request) {
	itemID, ok := parseFitUUID(w, r, "id")
	if !ok {
		return
	}
	checkID, ok := parseFitUUID(w, r, "checkID")
	if !ok {
		return
	}
	check, err := h.service.GetCheck(r.Context(), itemID, checkID)
	if errors.Is(err, service.ErrFitCheckNotFound) && r.Header.Get("HX-Request") != "true" {
		w.WriteHeader(http.StatusNotFound)
		templ.Handler(pages.FitCheckMissing(itemID)).ServeHTTP(w, r)
		return
	}
	if err != nil {
		h.writeError(w, r, err, "failed to get fit check")
		return
	}
	view, err := h.service.ItemFitView(r.Context(), itemID)
	if err != nil {
		h.writeError(w, r, err, "failed to load fit")
		return
	}
	in := pages.FitCheckPageInput{Item: view.Item, Check: check, Photos: view.Photos, Previous: view.Item.Fit}
	if r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-Boosted") != "true" {
		panel := pages.FitCheckPanel(in)
		if check.Status == "failed" && r.URL.Query().Get("poll") == "1" {
			response.ErrorFragmentWithToast(w, r, response.ErrorFragment{Status: http.StatusOK, Message: "Couldn’t check the fit. Your fit wasn’t changed.", View: panel})
			return
		}
		templ.Handler(panel).ServeHTTP(w, r)
		return
	}
	templ.Handler(pages.FitCheckPage(in)).ServeHTTP(w, r)
}

func (h *FitHandler) SaveCheck(w http.ResponseWriter, r *http.Request) {
	itemID, ok := parseFitUUID(w, r, "id")
	if !ok {
		return
	}
	checkID, ok := parseFitUUID(w, r, "checkID")
	if !ok {
		return
	}
	var req saveFitCheckRequest
	if !h.decode(w, r, &req) {
		return
	}
	if _, err := h.service.SaveCheck(r.Context(), service.SaveCheckInput{ItemID: itemID, CheckID: checkID, Level: service.FitLevel(req.Level)}); err != nil {
		h.writeError(w, r, err, "failed to save fit check")
		return
	}
	w.Header().Set("HX-Redirect", pages.ItemAnchorURL(itemID, "fit"))
	w.WriteHeader(http.StatusNoContent)
}

func (h *FitHandler) DiscardCheck(w http.ResponseWriter, r *http.Request) {
	itemID, ok := parseFitUUID(w, r, "id")
	if !ok {
		return
	}
	checkID, ok := parseFitUUID(w, r, "checkID")
	if !ok {
		return
	}
	if err := h.service.DiscardCheck(r.Context(), itemID, checkID); err != nil {
		h.writeError(w, r, err, "failed to discard fit check")
		return
	}
	w.Header().Set("HX-Redirect", pages.ItemAnchorURL(itemID, "fit"))
	w.WriteHeader(http.StatusNoContent)
}

func (h *FitHandler) decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return false
	}
	if err := h.validate.Struct(dst); err != nil {
		var errs validator.ValidationErrors
		if errors.As(err, &errs) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, fitValidationMessage(errs))
			return false
		}
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Validation failed")
		return false
	}
	return true
}

func fitValidationMessage(errs validator.ValidationErrors) string {
	for _, e := range errs {
		if e.Field() == "level" {
			return "Pick a level for how it fits"
		}
	}
	return response.ValidationErrors(errs)
}

func (h *FitHandler) writeError(w http.ResponseWriter, r *http.Request, err error, msg string) {
	switch {
	case errors.Is(err, service.ErrItemNotFound):
		response.ErrorWithToast(w, r, http.StatusNotFound, "Item not found")
	case errors.Is(err, service.ErrFitCheckNotFound):
		response.ErrorWithToast(w, r, http.StatusNotFound, "Fit check not found")
	case errors.Is(err, service.ErrFitGuideNotFound):
		response.ErrorWithToast(w, r, http.StatusNotFound, "Guide not found")
	case errors.Is(err, service.ErrNotFound):
		response.ErrorWithToast(w, r, http.StatusNotFound, "Not found")
	case errors.Is(err, service.ErrFitSaveCommitUnknown):
		h.logger.WarnContext(r.Context(), msg, slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Couldn't confirm the save. Try again.")
	case errors.Is(err, service.ErrFitCheckState):
		response.ErrorWithToast(w, r, http.StatusConflict, "This check was already saved or discarded")
	case errors.Is(err, service.ErrFitPhotosRequired):
		response.ErrorWithToast(w, r, http.StatusUnprocessableEntity, "Add at least one fit photo first")
	case errors.Is(err, service.ErrFitGuideUnreadable):
		response.ErrorWithToast(w, r, http.StatusUnprocessableEntity, "Couldn't read that page")
	case errors.Is(err, service.ErrInvalidFitLevel):
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Pick a level for how it fits")
	case errors.Is(err, service.ErrInvalidFitRules):
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Rule names are 1 to 32 characters and rules 1 to 160")
	default:
		h.logger.ErrorContext(r.Context(), msg, slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Something went wrong")
	}
}

func parseFitUUID(w http.ResponseWriter, r *http.Request, name string) (uuid.UUID, bool) {
	id, err := uuid.FromString(r.PathValue(name))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid ID")
		return uuid.Nil, false
	}
	return id, true
}
