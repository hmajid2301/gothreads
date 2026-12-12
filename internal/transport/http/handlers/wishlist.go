package handlers

import (
	"encoding/json"
	"errors"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"strings"

	"github.com/a-h/templ"
	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

type WishlistHandler struct {
	logger   *slog.Logger
	store    service.WishlistStore
	prices   *service.WishlistService
	validate *validator.Validate
}

type NewWishlistHandlerInput struct {
	Logger   *slog.Logger
	Store    service.WishlistStore
	Prices   *service.WishlistService
	Validate *validator.Validate
}

func NewWishlistHandler(input NewWishlistHandlerInput) *WishlistHandler {
	return &WishlistHandler{logger: input.Logger, store: input.Store, prices: input.Prices, validate: input.Validate}
}

type wantDraft struct {
	Kind  string `json:"kind" validate:"omitempty,oneof=style product"`
	Name  string `json:"name" validate:"required,max=120"`
	Notes string `json:"notes" validate:"max=2000"`
	URL   string `json:"url" validate:"omitempty,max=2048,http_url"`
}

type wantLinkDraft struct {
	URL string `json:"url" validate:"required,max=2048,http_url"`
}

func (h *WishlistHandler) Show(w http.ResponseWriter, r *http.Request) {
	h.render(w, r, pages.WishlistView{}, false)
}

func (h *WishlistHandler) Create(w http.ResponseWriter, r *http.Request) {
	draft, ok := h.readWant(w, r)
	if !ok {
		return
	}
	kind := service.WantKind(draft.Kind)
	if kind != service.WantStyle && kind != service.WantProduct {
		wishlistFormError(w, r, http.StatusBadRequest, "Choose a style or a saved product.")
		return
	}
	if kind == service.WantProduct && draft.URL == "" {
		wishlistFormError(w, r, http.StatusBadRequest, "Add a shop link for the saved product.")
		return
	}
	_, err := h.store.CreateWant(r.Context(), service.CreateWantInput{Kind: kind, Name: draft.Name, Notes: draft.Notes, URL: draft.URL})
	h.finish(w, r, err)
}

func (h *WishlistHandler) Edit(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		h.finish(w, r, service.ErrNotFound)
		return
	}
	draft, ok := h.readWant(w, r)
	if !ok {
		return
	}
	h.finish(w, r, h.store.UpdateWant(r.Context(), service.UpdateWantInput{ID: id, Name: draft.Name, Notes: draft.Notes, URL: draft.URL}))
}

func (h *WishlistHandler) Remove(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		h.finish(w, r, service.ErrNotFound)
		return
	}
	h.finish(w, r, h.store.DeleteWant(r.Context(), id))
}

func (h *WishlistHandler) AddLink(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		h.finish(w, r, service.ErrNotFound)
		return
	}
	var draft wantLinkDraft
	if !decodeWishlistForm(w, r, &draft) {
		return
	}
	draft.URL = strings.TrimSpace(draft.URL)
	if !h.valid(w, r, draft, draft.URL) {
		return
	}
	h.finish(w, r, h.store.AddWantLink(r.Context(), service.AddWantLinkInput{WantID: id, URL: draft.URL}))
}

func (h *WishlistHandler) RemoveLink(w http.ResponseWriter, r *http.Request) {
	key, err := wantLinkKey(r)
	if err != nil {
		h.finish(w, r, err)
		return
	}
	h.finish(w, r, h.store.RemoveWantLink(r.Context(), key))
}

func (h *WishlistHandler) CheckPrice(w http.ResponseWriter, r *http.Request) {
	key, err := wantLinkKey(r)
	if err != nil {
		h.finish(w, r, err)
		return
	}
	err = h.prices.CheckPrice(r.Context(), key)
	if errors.Is(err, service.ErrWantPriceUnavailable) {
		h.render(w, r, pages.WishlistView{Notice: "Couldn’t read a price from that shop. Any previous price is unchanged."}, r.Header.Get("HX-Request") == "true")
		return
	}
	h.finish(w, r, err)
}

func (h *WishlistHandler) readWant(w http.ResponseWriter, r *http.Request) (wantDraft, bool) {
	var draft wantDraft
	if !decodeWishlistForm(w, r, &draft) {
		return draft, false
	}
	draft.Name = strings.TrimSpace(draft.Name)
	draft.Notes = strings.TrimSpace(draft.Notes)
	draft.URL = strings.TrimSpace(draft.URL)
	return draft, h.valid(w, r, draft, draft.URL)
}

func (h *WishlistHandler) valid(w http.ResponseWriter, r *http.Request, input any, link string) bool {
	if err := h.validate.Struct(input); err != nil {
		var errs validator.ValidationErrors
		if errors.As(err, &errs) {
			wishlistFormError(w, r, http.StatusBadRequest, response.ValidationErrors(errs))
			return false
		}
		h.finish(w, r, err)
		return false
	}
	if link != "" {
		u, err := url.Parse(link)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
			wishlistFormError(w, r, http.StatusBadRequest, "Add a valid HTTP or HTTPS shop link without credentials.")
			return false
		}
	}
	return true
}

func decodeWishlistForm(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaType == "application/json" {
		if err := json.NewDecoder(r.Body).Decode(dst); err == nil {
			return true
		}
	} else if err := r.ParseForm(); err == nil {
		switch draft := dst.(type) {
		case *wantDraft:
			*draft = wantDraft{Kind: r.PostForm.Get("kind"), Name: r.PostForm.Get("name"), Notes: r.PostForm.Get("notes"), URL: r.PostForm.Get("url")}
		case *wantLinkDraft:
			draft.URL = r.PostForm.Get("url")
		}
		return true
	}
	wishlistFormError(w, r, http.StatusBadRequest, "Couldn’t read the form.")
	return false
}

func wantLinkKey(r *http.Request) (service.WantLinkKey, error) {
	wantID, wantErr := uuid.FromString(r.PathValue("id"))
	linkID, linkErr := uuid.FromString(r.PathValue("linkID"))
	if wantErr != nil || linkErr != nil {
		return service.WantLinkKey{}, service.ErrNotFound
	}
	return service.WantLinkKey{WantID: wantID, LinkID: linkID}, nil
}

func (h *WishlistHandler) finish(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, service.ErrNotFound):
		wishlistFormError(w, r, http.StatusNotFound, "That Wishlist entry or link no longer exists.")
	case errors.Is(err, service.ErrInvalidWant):
		wishlistFormError(w, r, http.StatusBadRequest, "Add a shop link for the saved product.")
	case err != nil:
		h.logger.ErrorContext(r.Context(), "wishlist request failed", slog.Any("error", err))
		wishlistFormError(w, r, http.StatusInternalServerError, "Couldn’t update your Wishlist. Try again.")
	case r.Header.Get("HX-Request") == "true":
		h.render(w, r, pages.WishlistView{}, true)
	default:
		http.Redirect(w, r, "/wishlist", http.StatusSeeOther)
	}
}

func (h *WishlistHandler) render(w http.ResponseWriter, r *http.Request, view pages.WishlistView, fragment bool) {
	wants, err := h.store.ListWants(r.Context())
	if err != nil {
		h.finish(w, r, err)
		return
	}
	for _, want := range wants {
		if want.Kind == service.WantStyle {
			view.Styles = append(view.Styles, want)
		} else {
			view.Products = append(view.Products, want)
		}
	}
	if fragment {
		templ.Handler(pages.WishlistContent(view)).ServeHTTP(w, r)
		return
	}
	templ.Handler(pages.Wishlist(view)).ServeHTTP(w, r)
}

func wishlistFormError(w http.ResponseWriter, r *http.Request, status int, message string) {
	w.Header().Set("HX-Retarget", "#wishlist-errors")
	w.Header().Set("HX-Reswap", "innerHTML")
	templ.Handler(components.FormError(message), templ.WithStatus(status)).ServeHTTP(w, r)
}
