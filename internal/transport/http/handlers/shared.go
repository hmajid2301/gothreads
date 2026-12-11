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

type SharedItemReader interface {
	ListItems(ctx context.Context) ([]service.Item, error)
	GetItem(ctx context.Context, itemID uuid.UUID) (service.Item, error)
}

type SharedOutfitReader interface {
	ListOutfits(ctx context.Context) ([]service.Outfit, error)
	GetOutfit(ctx context.Context, outfitID uuid.UUID) (service.Outfit, error)
}

type SharedHandler struct {
	logger   *slog.Logger
	resolver ShareResolver
	items    SharedItemReader
	outfits  SharedOutfitReader
	limiter  *attemptLimiter
}

type NewSharedHandlerInput struct {
	Logger   *slog.Logger
	Resolver ShareResolver
	Items    SharedItemReader
	Outfits  SharedOutfitReader
}

func NewSharedHandler(input NewSharedHandlerInput) *SharedHandler {
	return &SharedHandler{
		logger:   input.Logger,
		resolver: input.Resolver,
		items:    input.Items,
		outfits:  input.Outfits,
		limiter:  newAttemptLimiter(shareUnlockAttempts, time.Minute),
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

		if owner.OutfitID != nil && !outfitScopedPathAllowed(r, *owner.OutfitID) {
			if r.Method == http.MethodGet && r.URL.Path == fmt.Sprintf("/s/%s", token) {
				http.Redirect(w, r, fmt.Sprintf("/s/%s/outfits/%s", token, owner.OutfitID), http.StatusFound)
				return
			}
			h.notFound(w, r)
			return
		}

		ctx = identity.SetShareInContext(ctx, identity.Share{Token: token, OwnerName: owner.Name, OutfitID: owner.OutfitID})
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
	render := func(status int, errMsg string) {
		w.WriteHeader(status)
		templ.Handler(pages.ShareUnlock(pages.ShareUnlockView{OwnerName: owner.Name, Action: action, Next: next, Error: errMsg})).ServeHTTP(w, r)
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

func outfitScopedPathAllowed(r *http.Request, outfitID uuid.UUID) bool {
	if r.Method != http.MethodGet {
		return false
	}
	if id := r.PathValue("id"); id != "" && strings.Contains(r.URL.Path, "/outfits/") {
		return id == outfitID.String()
	}
	return false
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

func (h *SharedHandler) ShowOutfits(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	outfits, err := h.outfits.ListOutfits(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list shared outfits", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	templ.Handler(pages.SharedOutfits(shareView(ctx), outfits)).ServeHTTP(w, r)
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
	templ.Handler(pages.SharedOutfitDetail(shareView(ctx), outfit)).ServeHTTP(w, r)
}

func (h *SharedHandler) notFound(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNotFound)
	templ.Handler(pages.ShareNotFound()).ServeHTTP(w, r)
}

func shareView(ctx context.Context) layouts.ShareView {
	share, _ := identity.GetShareFromContext(ctx)
	return layouts.ShareView{Token: share.Token, OwnerName: share.OwnerName, OutfitID: share.OutfitID}
}
