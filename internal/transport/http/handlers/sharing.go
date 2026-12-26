package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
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

type ShareService interface {
	CreateShareLink(ctx context.Context, input service.CreateShareLinkInput) (service.ShareLink, error)
	ListShareLinks(ctx context.Context) ([]service.ShareLink, error)
	RevokeShareLink(ctx context.Context, id uuid.UUID) error
}

type createShareLinkRequest struct {
	Expiry       string `json:"expiry" validate:"omitempty,oneof=7d 30d never"`
	OutfitID     string `json:"outfit_id" validate:"required_without=CollectionID,excluded_with=CollectionID,omitempty,uuid"`
	CollectionID string `json:"collection_id" validate:"required_without=OutfitID,excluded_with=OutfitID,omitempty,uuid"`
	Password     string `json:"password" validate:"omitempty,min=4,max=72"`
	ShowSizes    string `json:"show_sizes" validate:"omitempty,oneof=on true"`
}

const shareLinkCreated = "share-link-created"

type SharingHandler struct {
	logger   *slog.Logger
	shares   ShareService
	validate *validator.Validate
}

func NewSharingHandler(logger *slog.Logger, shares ShareService, validate *validator.Validate) *SharingHandler {
	return &SharingHandler{logger: logger, shares: shares, validate: validate}
}

func (h *SharingHandler) ShowSharing(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	links, err := h.shares.ListShareLinks(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list share links", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	templ.Handler(pages.Sharing(shareLinkRows(links, r))).ServeHTTP(w, r)
}

func (h *SharingHandler) CreateLink(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	var req createShareLinkRequest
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

	link, err := h.shares.CreateShareLink(ctx, service.CreateShareLinkInput{
		UserID:       user.UserID,
		Expiry:       service.ShareExpiry(req.Expiry),
		OutfitID:     uuid.FromStringOrNil(req.OutfitID),
		CollectionID: uuid.FromStringOrNil(req.CollectionID),
		Password:     req.Password,
		ShowSizes:    req.ShowSizes != "",
	})
	if errors.Is(err, service.ErrShareOutfitNotFound) {
		response.ErrorWithToast(w, r, http.StatusNotFound, "Outfit not found")
		return
	}
	if errors.Is(err, service.ErrCollectionNotFound) {
		response.ErrorWithToast(w, r, http.StatusNotFound, "Collection not found")
		return
	}
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to create share link", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to create link")
		return
	}

	url := shareURL(r, link.Token)
	trigger, err := json.Marshal(map[string]any{shareLinkCreated: map[string]string{"url": url}})
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to encode share link trigger", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to create link")
		return
	}
	w.Header().Set("HX-Trigger", string(trigger))
	templ.Handler(templ.Join(
		pages.NewShareLink(pages.ShareLinkView{Link: link, URL: url}),
		components.Toast("Share link created", components.ToastSuccess),
	)).ServeHTTP(w, r)
}

func (h *SharingHandler) RevokeLink(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid link")
		return
	}

	if err := h.shares.RevokeShareLink(ctx, id); err != nil {
		if errors.Is(err, service.ErrShareLinkNotFound) {
			response.ErrorWithToast(w, r, http.StatusNotFound, "Link not found")
			return
		}
		h.logger.ErrorContext(ctx, "failed to revoke share link", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to revoke link")
		return
	}

	response.SuccessWithToast(w, r, "Link revoked")
}

func shareLinkRows(links []service.ShareLink, r *http.Request) []pages.ShareLinkView {
	rows := make([]pages.ShareLinkView, len(links))
	for i, link := range links {
		rows[i] = pages.ShareLinkView{Link: link, URL: shareURL(r, link.Token)}
	}
	return rows
}

func shareURL(r *http.Request, token string) string {
	return fmt.Sprintf("%s/s/%s", requestBaseURL(r), token)
}

func requestBaseURL(r *http.Request) string {
	scheme := "https"
	if r.TLS == nil && (strings.HasPrefix(r.Host, "localhost:") || strings.HasPrefix(r.Host, "127.0.0.1:")) {
		scheme = "http"
	}
	return fmt.Sprintf("%s://%s", scheme, r.Host)
}
