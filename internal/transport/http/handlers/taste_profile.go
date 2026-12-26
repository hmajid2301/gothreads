package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/a-h/templ"
	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

type TasteProfiles interface {
	Page(ctx context.Context, userID uuid.UUID) (service.TastePage, error)
	EnqueueRefresh(ctx context.Context, userID uuid.UUID) error
	SaveSummary(ctx context.Context, summary string) (service.TasteProfile, error)
	AcceptPending(ctx context.Context) error
	DismissPending(ctx context.Context) error
	Forget(ctx context.Context) error
}

type TasteHandler struct {
	logger   *slog.Logger
	taste    TasteProfiles
	validate *validator.Validate
}

type NewTasteHandlerInput struct {
	Logger   *slog.Logger
	Taste    TasteProfiles
	Validate *validator.Validate
}

func NewTasteHandler(in NewTasteHandlerInput) *TasteHandler {
	return &TasteHandler{logger: in.Logger, taste: in.Taste, validate: in.Validate}
}

type saveTasteSummaryRequest struct {
	Summary string `json:"summary" validate:"max=1500"`
}

func (h *TasteHandler) Show(w http.ResponseWriter, r *http.Request) {
	page, err := h.taste.Page(r.Context(), auth.MustGetFromContext(r.Context()).UserID)
	if err != nil {
		h.logger.ErrorContext(r.Context(), "failed to get taste page", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	templ.Handler(pages.Taste(page)).ServeHTTP(w, r)
}

func (h *TasteHandler) RefreshStatus(w http.ResponseWriter, r *http.Request) {
	h.render(w, r, func(page service.TastePage) templ.Component {
		if page.Refresh.Running {
			return pages.TasteRefresh(page.Refresh, false)
		}
		parts := []templ.Component{pages.TasteRefresh(page.Refresh, false), pages.TasteRefreshed(page)}
		if page.Refresh.Failed == "" {
			parts = append(parts, components.Toast("Taste notes refreshed", components.ToastSuccess))
		}
		return templ.Join(parts...)
	})
}

func (h *TasteHandler) Refresh(w http.ResponseWriter, r *http.Request) {
	if aiActionOff(w, r) {
		return
	}
	ctx := r.Context()
	err := h.taste.EnqueueRefresh(ctx, auth.MustGetFromContext(ctx).UserID)
	if errors.Is(err, service.ErrTasteNotEnoughSignals) {
		response.ErrorWithToast(w, r, http.StatusUnprocessableEntity, "Not enough to go on yet. Swap, skip or rate a few more outfits first.")
		return
	}
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to start taste refresh", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Couldn’t start the refresh. Try again.")
		return
	}
	h.render(w, r, func(page service.TastePage) templ.Component { return pages.TasteRefresh(page.Refresh, false) })
}

func (h *TasteHandler) SaveSummary(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req saveTasteSummaryRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<14)).Decode(&req); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}
	if err := h.validate.Struct(req); err != nil {
		var errs validator.ValidationErrors
		if errors.As(err, &errs) {
			w.Header().Set("HX-Retarget", fmt.Sprintf("#%s", pages.TasteSummaryStatusID))
			w.Header().Set("HX-Reswap", "innerHTML")
			templ.Handler(components.FormErrors(errs), templ.WithStatus(http.StatusBadRequest)).ServeHTTP(w, r)
			return
		}
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Validation failed")
		return
	}
	if _, err := h.taste.SaveSummary(ctx, req.Summary); err != nil {
		h.logger.ErrorContext(ctx, "failed to save taste summary", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to save your taste notes")
		return
	}
	templ.Handler(pages.TasteSummarySaved()).ServeHTTP(w, r)
}

func (h *TasteHandler) AcceptPending(w http.ResponseWriter, r *http.Request) {
	h.change(w, r, tasteChange{run: h.taste.AcceptPending, toast: "Taste notes updated", failure: "Couldn’t accept the new notes"})
}

func (h *TasteHandler) DismissPending(w http.ResponseWriter, r *http.Request) {
	h.change(w, r, tasteChange{run: h.taste.DismissPending, toast: "Kept your notes", failure: "Couldn’t dismiss the new notes"})
}

func (h *TasteHandler) Forget(w http.ResponseWriter, r *http.Request) {
	h.change(w, r, tasteChange{run: h.taste.Forget, toast: "Taste forgotten", failure: "Couldn’t forget your taste. Try again.", resetRefresh: true})
}

type tasteChange struct {
	run          func(context.Context) error
	toast        string
	failure      string
	resetRefresh bool
}

func (h *TasteHandler) change(w http.ResponseWriter, r *http.Request, c tasteChange) {
	if err := c.run(r.Context()); err != nil {
		h.logger.ErrorContext(r.Context(), "failed to change taste profile", slog.String("action", c.toast), slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, c.failure)
		return
	}
	h.render(w, r, func(page service.TastePage) templ.Component {
		parts := []templ.Component{pages.TasteProfile(page), components.Toast(c.toast, components.ToastSuccess)}
		if c.resetRefresh {
			parts = append(parts, pages.TasteRefresh(page.Refresh, true))
		}
		return templ.Join(parts...)
	})
}

func (h *TasteHandler) render(w http.ResponseWriter, r *http.Request, fragment func(service.TastePage) templ.Component) {
	page, err := h.taste.Page(r.Context(), auth.MustGetFromContext(r.Context()).UserID)
	if err != nil {
		h.logger.ErrorContext(r.Context(), "failed to get taste page", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to load your taste")
		return
	}
	templ.Handler(fragment(page)).ServeHTTP(w, r)
}
