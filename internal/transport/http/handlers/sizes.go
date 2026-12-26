package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/a-h/templ"
	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

type SizesService interface {
	Page(ctx context.Context) (service.SizesPage, error)
	SetMeasurements(ctx context.Context, in service.SetMeasurementsInput) error
	SaveMySize(ctx context.Context, userID uuid.UUID, in service.MySize) (service.MySize, error)
	DeleteMySize(ctx context.Context, id uuid.UUID) error
}

type UnitsSetter interface {
	SetUnits(ctx context.Context, userID uuid.UUID, u service.Units) error
}

type SizesHandler struct {
	logger   *slog.Logger
	sizes    SizesService
	units    UnitsSetter
	validate *validator.Validate
}

type NewSizesHandlerInput struct {
	Logger   *slog.Logger
	Sizes    SizesService
	Units    UnitsSetter
	Validate *validator.Validate
}

func NewSizesHandler(in NewSizesHandlerInput) *SizesHandler {
	return &SizesHandler{logger: in.Logger, sizes: in.Sizes, units: in.Units, validate: in.Validate}
}

type setUnitsRequest struct {
	Units string `json:"units" validate:"oneof=metric imperial"`
}

type setMeasurementRequest struct {
	Kind  string `json:"kind" validate:"oneof=height chest waist hips inside_leg neck shoulder sleeve foot_length foot_width weight"`
	Value string `json:"value" validate:"max=10"`
	Units string `json:"units" validate:"omitempty,oneof=metric imperial"`
}

type saveMySizeRequest struct {
	Step     string `json:"step" validate:"omitempty,oneof=1 2 3 4 5"`
	Category string `json:"category" validate:"oneof=Tops Bottoms Shoes Outerwear Accessories Dresses"`
	System   string `json:"system" validate:"required,max=20"`
	Value    string `json:"value" validate:"required,max=20"`
	Brand    string `json:"brand" validate:"max=100"`
}

func (h *SizesHandler) Show(w http.ResponseWriter, r *http.Request) {
	page, err := h.sizes.Page(r.Context())
	if err != nil {
		h.logger.ErrorContext(r.Context(), "failed to get sizes page", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	if step, ok := setupStep(r.URL.Query().Get("step"), page); ok {
		templ.Handler(pages.SizesSetup(page, step)).ServeHTTP(w, r)
		return
	}
	templ.Handler(pages.Sizes(page)).ServeHTTP(w, r)
}

func setupStep(param string, page service.SizesPage) (int, bool) {
	if param == "done" {
		return 0, false
	}
	if step, err := strconv.Atoi(param); err == nil && step >= 1 && step <= pages.SizesSetupSteps {
		return step, true
	}
	return 1, len(page.MySizes) == 0
}

func (h *SizesHandler) SetUnits(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	var req setUnitsRequest
	if !h.decode(w, r, &req) {
		return
	}
	if err := h.units.SetUnits(ctx, user.UserID, service.Units(req.Units)); err != nil {
		h.logger.ErrorContext(ctx, "failed to set units", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to save units")
		return
	}
	h.renderPage(w, r, func(page service.SizesPage) templ.Component {
		return templ.Join(
			pages.SizesMeasurements(page),
			pages.SizesUnits(page.Units, true),
			components.Toast("Units updated", components.ToastSuccess),
		)
	})
}

func (h *SizesHandler) SetMeasurements(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	var req setMeasurementRequest
	if !h.decode(w, r, &req) {
		return
	}
	kind := service.MeasurementKind(req.Kind)
	err := h.sizes.SetMeasurements(ctx, service.SetMeasurementsInput{
		UserID: user.UserID,
		Units:  service.Units(req.Units),
		Values: map[service.MeasurementKind]string{kind: req.Value},
	})
	if err != nil {
		var measurementErr service.MeasurementError
		if errors.As(err, &measurementErr) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, fmt.Sprintf("Check %s: enter a number above 0", strings.ToLower(measurementErr.Kind.Label())))
			return
		}
		h.logger.ErrorContext(ctx, "failed to save measurements", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to save measurements")
		return
	}
	h.renderPage(w, r, func(page service.SizesPage) templ.Component {
		return pages.MeasurementSaved(page, kind)
	})
}

func (h *SizesHandler) SaveMySize(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	var req saveMySizeRequest
	if !h.decode(w, r, &req) {
		return
	}
	_, err := h.sizes.SaveMySize(ctx, user.UserID, service.MySize{
		Category: req.Category,
		Brand:    strings.TrimSpace(req.Brand),
		Size:     service.Size{System: service.SizeSystem(req.System), Value: req.Value},
	})
	if err != nil {
		if msg, ok := sizeErrorMessage(err); ok {
			response.ErrorWithToast(w, r, http.StatusBadRequest, msg)
			return
		}
		h.logger.ErrorContext(ctx, "failed to save my size", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to save size")
		return
	}
	if step, err := strconv.Atoi(req.Step); err == nil {
		h.renderPage(w, r, func(page service.SizesPage) templ.Component {
			w.Header().Set("HX-Push-Url", fmt.Sprintf("/sizes?step=%d", step+1))
			return pages.SizesSetupStep(page, step+1)
		})
		return
	}
	saved := service.SizeRowQuery{Category: req.Category, System: service.SizeSystem(req.System)}
	h.renderPage(w, r, func(page service.SizesPage) templ.Component {
		for _, row := range page.Rows {
			if row.Category == saved.Category && row.System == saved.System {
				return pages.SizesRow(row, true)
			}
		}
		retargetSizesMine(w)
		return pages.SizesMine(page, saved)
	})
}

func (h *SizesHandler) DeleteMySize(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	id, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid size id")
		return
	}
	if err := h.sizes.DeleteMySize(ctx, id); err != nil {
		if errors.Is(err, service.ErrNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Size not found")
			return
		}
		h.logger.ErrorContext(ctx, "failed to delete my size", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to delete size")
		return
	}
	rowKey := r.URL.Query().Get("row")
	h.renderPage(w, r, func(page service.SizesPage) templ.Component {
		toast := components.Toast("Size removed", components.ToastSuccess)
		for _, row := range page.Rows {
			if row.Key == rowKey {
				return templ.Join(pages.SizesRow(row, false), toast)
			}
		}
		retargetSizesMine(w)
		return templ.Join(pages.SizesMine(page, service.SizeRowQuery{}), toast)
	})
}

func retargetSizesMine(w http.ResponseWriter) {
	w.Header().Set("HX-Retarget", "#sizes-mine")
	w.Header().Set("HX-Reswap", "outerHTML")
}

func (h *SizesHandler) decode(w http.ResponseWriter, r *http.Request, req any) bool {
	if err := json.NewDecoder(r.Body).Decode(req); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return false
	}
	if err := h.validate.Struct(req); err != nil {
		var errs validator.ValidationErrors
		if errors.As(err, &errs) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, response.ValidationErrors(errs))
			return false
		}
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Validation failed")
		return false
	}
	return true
}

func (h *SizesHandler) renderPage(w http.ResponseWriter, r *http.Request, fragment func(service.SizesPage) templ.Component) {
	page, err := h.sizes.Page(r.Context())
	if err != nil {
		h.logger.ErrorContext(r.Context(), "failed to get sizes page", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to load sizes")
		return
	}
	templ.Handler(fragment(page)).ServeHTTP(w, r)
}
