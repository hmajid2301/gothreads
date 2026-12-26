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
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/layouts"
	"gothreads/internal/transport/http/views/pages"
)

type ShareResolver interface {
	ResolveShare(ctx context.Context) (service.ShareOwner, error)
}

type SharedOutfitReader interface {
	GetOutfit(ctx context.Context, outfitID uuid.UUID) (service.Outfit, error)
}

type SharedCollectionReader interface {
	Summary(ctx context.Context, id uuid.UUID) (service.Collection, error)
}

type SharedHandler struct {
	logger      *slog.Logger
	resolver    ShareResolver
	outfits     SharedOutfitReader
	collections SharedCollectionReader
	items       CollectionItemSearcher
	limiter     *attemptLimiter
	baseURL     string
}

type NewSharedHandlerInput struct {
	Logger        *slog.Logger
	Resolver      ShareResolver
	Outfits       SharedOutfitReader
	Collections   SharedCollectionReader
	Items         CollectionItemSearcher
	PublicBaseURL string
}

func NewSharedHandler(input NewSharedHandlerInput) *SharedHandler {
	return &SharedHandler{
		logger:      input.Logger,
		resolver:    input.Resolver,
		outfits:     input.Outfits,
		collections: input.Collections,
		items:       input.Items,
		limiter:     newAttemptLimiter(shareUnlockAttempts, time.Minute),
		baseURL:     input.PublicBaseURL,
	}
}

func (h *SharedHandler) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := r.PathValue("token")
		ctx := identity.SetShareInContext(r.Context(), identity.Share{Token: token})

		owner, err := h.resolver.ResolveShare(ctx)
		if err != nil {
			if !errors.Is(err, service.ErrShareLinkNotFound) {
				h.logger.ErrorContext(ctx, "failed to resolve share link", slog.Any("error", err))
				http.Error(w, "Internal Server Error", http.StatusInternalServerError)
				return
			}
			h.notFound(w, r)
			return
		}

		w.Header().Set("Referrer-Policy", "no-referrer")

		if owner.PasswordProtected() && !hasUnlockCookie(r, owner, token) {
			h.serveUnlock(w, r.WithContext(ctx), owner, token)
			return
		}

		if r.URL.Path == fmt.Sprintf("/s/%s/unlock", token) {
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}

		home := shareHome(token, owner)
		if home == "" {
			h.notFound(w, r)
			return
		}
		if !scopedPathAllowed(r, owner) {
			if r.Method == http.MethodGet && r.URL.Path == fmt.Sprintf("/s/%s", token) {
				http.Redirect(w, r, home, http.StatusFound)
				return
			}
			h.notFound(w, r)
			return
		}

		ctx = identity.SetShareInContext(ctx, identity.Share{
			Token: token, OwnerName: owner.Name, OutfitID: owner.OutfitID, CollectionID: owner.CollectionID, ShowSizes: owner.ShowSizes,
		})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (h *SharedHandler) serveUnlock(w http.ResponseWriter, r *http.Request, owner service.ShareOwner, token string) {
	w.Header().Set("Cache-Control", "no-store")
	action := fmt.Sprintf("/s/%s/unlock", token)
	next := r.URL.Path
	if r.Method == http.MethodPost {
		next = r.PostFormValue("next")
	}
	if !strings.HasPrefix(next, fmt.Sprintf("/s/%s", token)) || strings.HasSuffix(next, "/unlock") {
		next = fmt.Sprintf("/s/%s", token)
	}
	var og layouts.OG
	if owner.OutfitID != nil {
		og = layouts.OG{Title: "A shared outfit on go threads", URL: fmt.Sprintf("%s/s/%s", h.publicBaseURL(r), token)}
	}
	render := func(status int, errMsg string) {
		w.WriteHeader(status)
		templ.Handler(pages.ShareUnlock(pages.ShareUnlockView{OwnerName: owner.Name, Action: action, Next: next, Error: errMsg, OG: og})).ServeHTTP(w, r)
	}

	if r.Method != http.MethodPost || r.URL.Path != action {
		render(http.StatusUnauthorized, "")
		return
	}
	if !h.limiter.Allow(token) {
		render(http.StatusTooManyRequests, "Too many attempts. Wait a minute and try again.")
		return
	}
	if !owner.CheckPassword(r.PostFormValue("password")) {
		render(http.StatusUnauthorized, "That password isn't right.")
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     shareUnlockCookie,
		Value:    owner.UnlockProof(token),
		Path:     fmt.Sprintf("/s/%s", token),
		HttpOnly: true,
		Secure:   r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int((30 * 24 * time.Hour).Seconds()),
	})
	http.Redirect(w, r, next, http.StatusSeeOther)
}

func (h *SharedHandler) Unlocked(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, fmt.Sprintf("/s/%s", r.PathValue("token")), http.StatusSeeOther)
}

const shareUnlockCookie = "share_unlock"

func hasUnlockCookie(r *http.Request, owner service.ShareOwner, token string) bool {
	c, err := r.Cookie(shareUnlockCookie)
	return err == nil && owner.ValidUnlockProof(token, c.Value)
}

func shareHome(token string, owner service.ShareOwner) string {
	switch {
	case owner.OutfitID != nil:
		return fmt.Sprintf("/s/%s/outfits/%s", token, owner.OutfitID)
	case owner.CollectionID != nil:
		return fmt.Sprintf("/s/%s/collections/%s", token, owner.CollectionID)
	}
	return ""
}

func scopedPathAllowed(r *http.Request, owner service.ShareOwner) bool {
	id := r.PathValue("id")
	if r.Method != http.MethodGet || id == "" {
		return false
	}
	switch {
	case owner.OutfitID != nil && strings.Contains(r.URL.Path, "/outfits/"):
		return id == owner.OutfitID.String()
	case owner.CollectionID != nil && strings.Contains(r.URL.Path, "/collections/"):
		return id == owner.CollectionID.String()
	}
	return false
}

func (h *SharedHandler) ShowOutfit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	outfitID, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		h.notFound(w, r)
		return
	}

	outfit, err := h.outfits.GetOutfit(ctx, outfitID)
	if err != nil {
		if errors.Is(err, service.ErrOutfitNotFound) {
			h.notFound(w, r)
			return
		}
		h.logger.ErrorContext(ctx, "failed to get shared outfit", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	templ.Handler(pages.SharedOutfitDetail(h.shareView(r), outfit)).ServeHTTP(w, r)
}

func (h *SharedHandler) ShowCollection(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		h.notFound(w, r)
		return
	}
	collection, err := h.collections.Summary(ctx, id)
	if errors.Is(err, service.ErrCollectionNotFound) {
		h.notFound(w, r)
		return
	}
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to get shared collection", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	items, err := h.items.SearchItems(ctx, service.ItemFilter{Collection: &id})
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list shared collection items", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	templ.Handler(pages.SharedCollectionDetail(h.shareView(r), collection, service.GroupBySlot(items))).ServeHTTP(w, r)
}

func (h *SharedHandler) NotFound(w http.ResponseWriter, r *http.Request) {
	h.notFound(w, r)
}

func (h *SharedHandler) notFound(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNotFound)
	templ.Handler(pages.ShareNotFound()).ServeHTTP(w, r)
}

func (h *SharedHandler) shareView(r *http.Request) layouts.ShareView {
	share, _ := identity.GetShareFromContext(r.Context())
	base := h.publicBaseURL(r)
	return layouts.ShareView{
		Token: share.Token, OwnerName: share.OwnerName, OutfitID: share.OutfitID, CollectionID: share.CollectionID, ShowSizes: share.ShowSizes,
		URL: fmt.Sprintf("%s/s/%s", base, share.Token), BaseURL: base,
	}
}

func (h *SharedHandler) publicBaseURL(r *http.Request) string {
	if h.baseURL != "" {
		return h.baseURL
	}
	return requestBaseURL(r)
}
