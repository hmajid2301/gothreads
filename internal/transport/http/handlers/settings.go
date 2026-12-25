package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"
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

const exportWriteTimeout = 10 * time.Minute

type SettingsService interface {
	GetSettings(ctx context.Context) (service.Settings, error)
	SetLocation(ctx context.Context, userID uuid.UUID, query string) (service.Location, error)
	ClearLocation(ctx context.Context, userID uuid.UUID) error
	SetLaundryThresholds(ctx context.Context, thresholds service.LaundryThresholds) error
	SetBuilderHideAccessories(ctx context.Context, userID uuid.UUID, hide bool) error
	SetMinFit(ctx context.Context, userID uuid.UUID, level service.FitLevel) error
	SetHomeSentenceOpen(ctx context.Context, userID uuid.UUID, open bool) error
}

type AccountExporter interface {
	Export(ctx context.Context) (service.Export, error)
}

type ExportImages interface {
	GetImage(ctx context.Context, key string) ([]byte, string, error)
}

type AccountDeleter interface {
	Delete(ctx context.Context, confirm string) (uuid.UUID, error)
}

type SessionEnder interface {
	EndSession(w http.ResponseWriter, r *http.Request) string
}

type ShareLinkLister interface {
	ListShareLinks(ctx context.Context) ([]service.ShareLink, error)
}

type OccasionLister interface {
	List(ctx context.Context) ([]service.Occasion, error)
}

type ColourPairLister interface {
	List(ctx context.Context) ([]service.ColourOverride, error)
}

type ImportBackupLister interface {
	Backups(ctx context.Context) ([]service.Import, error)
}

type VisualProgressReader interface {
	Progress(ctx context.Context) (indexed, total int, err error)
}

type deleteAccountRequest struct {
	Confirm string `json:"confirm" validate:"required,max=320"`
}

type setLocationRequest struct {
	Location string `json:"location" validate:"required,max=100"`
}

type setLaundryThresholdsRequest struct {
	Threshold  string            `json:"laundry_threshold" validate:"required,number"`
	ByCategory map[string]string `json:"by_category" validate:"dive,omitempty,number"`
}

type SettingsHandler struct {
	logger    *slog.Logger
	settings  SettingsService
	exporter  AccountExporter
	images    ExportImages
	deleter   AccountDeleter
	sessions  SessionEnder
	shares    ShareLinkLister
	occasions OccasionLister
	colours   ColourPairLister
	visual    VisualProgressReader
	imports   ImportBackupLister
	validate  *validator.Validate
}

type NewSettingsHandlerInput struct {
	Logger    *slog.Logger
	Settings  SettingsService
	Exporter  AccountExporter
	Images    ExportImages
	Deleter   AccountDeleter
	Sessions  SessionEnder
	Shares    ShareLinkLister
	Occasions OccasionLister
	Colours   ColourPairLister
	Imports   ImportBackupLister
}

func (h *SettingsHandler) WithVisual(progress VisualProgressReader) *SettingsHandler {
	h.visual = progress
	return h
}

func NewSettingsHandler(input NewSettingsHandlerInput) *SettingsHandler {
	return &SettingsHandler{
		logger:    input.Logger,
		settings:  input.Settings,
		exporter:  input.Exporter,
		images:    input.Images,
		deleter:   input.Deleter,
		sessions:  input.Sessions,
		shares:    input.Shares,
		occasions: input.Occasions,
		colours:   input.Colours,
		imports:   input.Imports,
		validate:  validator.New(),
	}
}

func (h *SettingsHandler) DeleteAccount(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var req deleteAccountRequest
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

	userID, err := h.deleter.Delete(ctx, req.Confirm)
	if err != nil {
		if errors.Is(err, service.ErrConfirmMismatch) {
			response.ErrorWithToast(w, r, http.StatusUnprocessableEntity, "That doesn't match. Your account was not deleted.")
			return
		}
		h.logger.ErrorContext(ctx, "failed to delete account", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Couldn't delete your account. Try again later.")
		return
	}

	h.logger.InfoContext(ctx, "account deleted", slog.String("user_id", userID.String()))
	w.Header().Set("HX-Redirect", h.sessions.EndSession(w, r))
	w.WriteHeader(http.StatusNoContent)
}

func (h *SettingsHandler) Export(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	export, err := h.exporter.Export(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to export account data", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Now().Add(exportWriteTimeout))

	// Build the zip before sending headers so a failure can still return a 500 instead of a truncated download.
	tmp, err := os.CreateTemp("", "gothreads-export-*.zip")
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to create account export file", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
	}()

	if err := service.WriteExportZip(ctx, tmp, service.WriteExportZipInput{Export: export, Images: h.images, Logger: h.logger}); err != nil {
		h.logger.ErrorContext(ctx, "failed to write account export zip", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="gothreads-export-%s.zip"`, export.ExportedAt.Format(time.DateOnly)))
	http.ServeContent(w, r, "", time.Time{}, tmp)
}

func (h *SettingsHandler) ShowSettings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	settings, err := h.settings.GetSettings(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to get settings", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	links, err := h.shares.ListShareLinks(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list share links", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	occasions, err := h.occasions.List(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list occasions", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	colourPairs, err := h.colours.List(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list colour overrides", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	view := pages.SettingsView{
		Settings:       settings,
		ShareLinkCount: countActiveShareLinks(links, time.Now()),
		OccasionCount:  countActiveOccasions(occasions),
		ColourPairs:    len(colourPairs),
	}
	if h.imports != nil {
		backups, err := h.imports.Backups(ctx)
		if err != nil {
			h.logger.ErrorContext(ctx, "failed to list import backups", slog.Any("error", err))
		}
		view.Backups = backups
	}
	if h.visual != nil {
		indexed, total, err := h.visual.Progress(ctx)
		if err != nil {
			h.logger.ErrorContext(ctx, "failed to count visual search progress", slog.Any("error", err))
		} else {
			view.VisualSearch = &pages.VisualSearchProgress{Indexed: indexed, Total: total}
		}
	}
	templ.Handler(pages.Settings(view)).ServeHTTP(w, r)
}

func countActiveShareLinks(links []service.ShareLink, now time.Time) int {
	var n int
	for _, link := range links {
		if !link.Expired(now) {
			n++
		}
	}
	return n
}

func countActiveOccasions(occasions []service.Occasion) int {
	var n int
	for _, occasion := range occasions {
		if !occasion.Archived {
			n++
		}
	}
	return n
}

func (h *SettingsHandler) SetLocation(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	var req setLocationRequest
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

	loc, err := h.settings.SetLocation(ctx, user.UserID, req.Location)
	if err != nil {
		if errors.Is(err, service.ErrLocationNotFound) {
			response.ErrorWithToast(w, r, http.StatusUnprocessableEntity, "We couldn't find that place. Try a nearby city.")
			return
		}
		h.logger.ErrorContext(ctx, "failed to set location", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusBadGateway, "Couldn't look up that place right now. Try again later.")
		return
	}

	templ.Handler(templ.Join(
		pages.WeatherLocation(&loc),
		pages.WeatherValue(&loc, true),
		components.Toast("Location saved", components.ToastSuccess),
	)).ServeHTTP(w, r)
}

func (h *SettingsHandler) ClearLocation(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	if err := h.settings.ClearLocation(ctx, user.UserID); err != nil {
		h.logger.ErrorContext(ctx, "failed to clear location", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to clear location")
		return
	}

	templ.Handler(templ.Join(
		pages.WeatherLocation(nil),
		pages.WeatherValue(nil, true),
		components.Toast("Location cleared", components.ToastSuccess),
	)).ServeHTTP(w, r)
}

func (h *SettingsHandler) SetLaundryThresholds(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	var fields map[string]string
	if err := json.NewDecoder(r.Body).Decode(&fields); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}
	req := setLaundryThresholdsRequest{Threshold: fields["laundry_threshold"], ByCategory: map[string]string{}}
	for _, category := range service.ItemCategories {
		req.ByCategory[category] = strings.TrimSpace(fields[categoryThresholdField(category)])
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

	thresholds, problem := parseLaundryThresholds(req)
	if problem != "" {
		response.ErrorWithToast(w, r, http.StatusBadRequest, problem)
		return
	}

	if err := h.settings.SetLaundryThresholds(ctx, thresholds); err != nil {
		h.logger.ErrorContext(ctx, "failed to set laundry thresholds", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to save laundry thresholds")
		return
	}

	templ.Handler(templ.Join(
		pages.LaundryThresholdForm(thresholds),
		pages.LaundryValue(thresholds.Default, true),
		components.Toast("Laundry thresholds saved", components.ToastSuccess),
	)).ServeHTTP(w, r)
}

func categoryThresholdField(category string) string {
	return fmt.Sprintf("laundry_threshold_%s", strings.ToLower(category))
}

func parseLaundryThresholds(req setLaundryThresholdsRequest) (service.LaundryThresholds, string) {
	def, ok := parseThreshold(req.Threshold, service.MinLaundryThreshold)
	if !ok {
		return service.LaundryThresholds{}, fmt.Sprintf("Wears per wash must be between %d and %d", service.MinLaundryThreshold, service.MaxLaundryThreshold)
	}
	thresholds := service.LaundryThresholds{Default: def, ByCategory: map[string]int{}}
	for _, category := range service.ItemCategories {
		raw := req.ByCategory[category]
		if raw == "" {
			continue
		}
		n, ok := parseThreshold(raw, service.NeverWashThreshold)
		if !ok {
			return service.LaundryThresholds{}, fmt.Sprintf("%s must be between %d (never wash) and %d wears", category, service.NeverWashThreshold, service.MaxLaundryThreshold)
		}
		thresholds.ByCategory[category] = n
	}
	return thresholds, ""
}

func parseThreshold(raw string, minimum int) (int, bool) {
	n, err := strconv.Atoi(raw)
	return n, err == nil && n >= minimum && n <= service.MaxLaundryThreshold
}

type setBuilderPrefsRequest struct {
	HideAccessories string `json:"hide_accessories" validate:"required,oneof=true false"`
}

func (h *SettingsHandler) SetBuilderPrefs(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	var req setBuilderPrefsRequest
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

	if err := h.settings.SetBuilderHideAccessories(ctx, user.UserID, req.HideAccessories == "true"); err != nil {
		h.logger.ErrorContext(ctx, "failed to set builder preference", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to save preference")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type setHomeSentenceRequest struct {
	Open string `json:"open" validate:"required,oneof=true false"`
}

func (h *SettingsHandler) SetHomeSentence(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	var req setHomeSentenceRequest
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

	open := req.Open == "true"
	if err := h.settings.SetHomeSentenceOpen(ctx, user.UserID, open); err != nil {
		h.logger.ErrorContext(ctx, "failed to set home sentence state", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to save preference")
		return
	}
	templ.Handler(pages.HomeSentenceToggleValue(!open)).ServeHTTP(w, r)
}

type setMinFitRequest struct {
	MinFit string `json:"min_fit" validate:"required,oneof=0 2 3 4 5"`
}

func (h *SettingsHandler) SetMinFit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	var req setMinFitRequest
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
	n, err := strconv.Atoi(req.MinFit)
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid minimum fit")
		return
	}
	level := service.FitLevel(n)
	if err := h.settings.SetMinFit(ctx, user.UserID, level); err != nil {
		h.logger.ErrorContext(ctx, "failed to set minimum fit", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to save preference")
		return
	}
	templ.Handler(templ.Join(
		pages.MinFitValue(level, true),
		components.Toast("Saved", components.ToastSuccess),
	)).ServeHTTP(w, r)
}
