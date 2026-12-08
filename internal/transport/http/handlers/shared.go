package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/layouts"
	"gothreads/internal/transport/http/views/pages"
)

type ShareResolver interface {
	ResolveShare(ctx context.Context) (service.ShareOwner, error)
}

type SharedItemReader interface {
	ListItems(ctx context.Context) ([]service.Item, error)
	GetItem(ctx context.Context, itemID uuid.UUID) (service.Item, error)
}

// SharedHandler serves the public, read-only /s/{token}/... pages. Requests
// carry the share token, never a user, so the database lets them read only
// the link owner's shared rows and write nothing.
type SharedHandler struct {
	logger   *slog.Logger
	resolver ShareResolver
	items    SharedItemReader
}

func NewSharedHandler(logger *slog.Logger, resolver ShareResolver, items SharedItemReader) *SharedHandler {
	return &SharedHandler{logger: logger, resolver: resolver, items: items}
}

// Middleware resolves the {token} path value to a live share link and puts
// it in the request context; unknown, expired and revoked links get a 404.
func (h *SharedHandler) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := identity.SetShareInContext(r.Context(), identity.Share{Token: r.PathValue("token")})

		owner, err := h.resolver.ResolveShare(ctx)
		if err != nil {
			if !errors.Is(err, service.ErrShareLinkNotFound) {
				h.logger.ErrorContext(ctx, "failed to resolve share link", slog.Any("error", err))
				http.Error(w, "Internal Server Error", http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNotFound)
			templ.Handler(pages.ShareNotFound()).ServeHTTP(w, r)
			return
		}

		ctx = identity.SetShareInContext(ctx, identity.Share{Token: r.PathValue("token"), OwnerName: owner.Name})
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (h *SharedHandler) ShowWardrobe(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	items, err := h.items.ListItems(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list shared items", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	templ.Handler(pages.SharedWardrobe(shareView(ctx), items)).ServeHTTP(w, r)
}

func (h *SharedHandler) ShowItem(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	itemID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		h.notFound(w, r)
		return
	}

	item, err := h.items.GetItem(ctx, itemID)
	if err != nil {
		if errors.Is(err, service.ErrItemNotFound) {
			h.notFound(w, r)
			return
		}
		h.logger.ErrorContext(ctx, "failed to get shared item", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	templ.Handler(pages.SharedItemDetail(shareView(ctx), item)).ServeHTTP(w, r)
}

func (h *SharedHandler) notFound(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNotFound)
	templ.Handler(pages.ShareNotFound()).ServeHTTP(w, r)
}

func shareView(ctx context.Context) layouts.ShareView {
	share, _ := identity.GetShareFromContext(ctx)
	return layouts.ShareView{Token: share.Token, OwnerName: share.OwnerName}
}
