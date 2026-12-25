package handlers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

type StylistService interface {
	BeginTurn(ctx context.Context, in service.BeginTurnInput) (service.StylistTurn, error)
}

type StylistOutfits interface {
	CreateOutfit(ctx context.Context, userID uuid.UUID, input service.CreateOutfitInput) (service.Outfit, error)
}

type StylistCalendar interface {
	SetOutfitDay(ctx context.Context, day, today time.Time, outfitID uuid.UUID) (service.OutfitDay, error)
}

type StylistHandler struct {
	logger   *slog.Logger
	service  StylistService
	outfits  StylistOutfits
	calendar StylistCalendar
	validate *validator.Validate
}

type NewStylistHandlerInput struct {
	Logger   *slog.Logger
	Service  StylistService
	Outfits  StylistOutfits
	Calendar StylistCalendar
	Validate *validator.Validate
}

func NewStylistHandler(input NewStylistHandlerInput) *StylistHandler {
	return &StylistHandler{
		logger:   input.Logger,
		service:  input.Service,
		outfits:  input.Outfits,
		calendar: input.Calendar,
		validate: input.Validate,
	}
}

func (h *StylistHandler) Show(w http.ResponseWriter, r *http.Request) {
	templ.Handler(pages.AskPage(todayUTC())).ServeHTTP(w, r)
}

func (h *StylistHandler) Ask(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	if err := r.ParseForm(); err != nil {
		h.logger.ErrorContext(ctx, "failed to parse ask form", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}

	form := struct {
		Message string `json:"message" validate:"required,max=2000"`
		View    string `json:"view" validate:"omitempty,oneof=chat"`
	}{
		Message: strings.TrimSpace(r.PostFormValue("message")),
		View:    r.PostFormValue("view"),
	}

	if err := h.validate.Struct(form); err != nil {
		var invalid validator.ValidationErrors
		if errors.As(err, &invalid) {
			w.Header().Set("HX-Retarget", "#ask-errors")
			w.Header().Set("HX-Reswap", "innerHTML")
			templ.Handler(components.FormErrors(invalid), templ.WithStatus(http.StatusBadRequest)).ServeHTTP(w, r)
			return
		}
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}

	turn, err := h.service.BeginTurn(ctx, service.BeginTurnInput{UserID: user.UserID, Latest: true, Message: form.Message})
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to begin stylist turn", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to start")
		return
	}

	if form.View == "chat" {
		templ.Handler(pages.AskChatTurn(form.Message, turn.ID)).ServeHTTP(w, r)
		return
	}
	templ.Handler(pages.AskConnect(turn.ID)).ServeHTTP(w, r)
}

type wearOutfitRequest struct {
	ItemIDs []string `validate:"required,min=1,dive,uuid"`
	Date    string   `validate:"omitempty,datetime=2006-01-02"`
}

func (h *StylistHandler) Wear(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	if err := r.ParseForm(); err != nil {
		h.logger.ErrorContext(ctx, "failed to parse wear form", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}

	req := wearOutfitRequest{
		ItemIDs: r.Form["item_ids"],
		Date:    strings.TrimSpace(r.PostFormValue("date")),
	}
	if err := h.validate.Struct(req); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}

	ids := make([]uuid.UUID, 0, len(req.ItemIDs))
	for _, raw := range req.ItemIDs {
		ids = append(ids, uuid.FromStringOrNil(raw))
	}

	today := todayUTC()
	day := today
	if req.Date != "" {
		day, _ = time.Parse(time.DateOnly, req.Date)
	}

	outfit, err := h.outfits.CreateOutfit(ctx, user.UserID, service.CreateOutfitInput{
		Name:    fmt.Sprintf("%s look", day.Format("Mon 2 Jan")),
		ItemIDs: ids,
	})
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to create stylist outfit", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Couldn't save that outfit")
		return
	}

	if _, err := h.calendar.SetOutfitDay(ctx, day, today, outfit.ID); err != nil {
		h.logger.ErrorContext(ctx, "failed to set stylist outfit day", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Couldn't add it to your calendar")
		return
	}

	label := "Worn today"
	if day.After(today) {
		label = fmt.Sprintf("Planned for %s", day.Format("Mon 2 Jan"))
	} else if day.Before(today) {
		label = fmt.Sprintf("Worn %s", day.Format("Mon 2 Jan"))
	}

	templ.Handler(templ.Join(
		pages.AskWearDone(label),
		components.Toast(label, components.ToastSuccess),
	)).ServeHTTP(w, r)
}
