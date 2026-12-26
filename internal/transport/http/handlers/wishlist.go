package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"strings"

	"github.com/a-h/templ"
	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/config"
	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

type BuyChecker interface {
	Enqueue(ctx context.Context, userID, wantID uuid.UUID) error
	States(ctx context.Context, wants []service.Want) (map[uuid.UUID]service.BuyCheckState, error)
}

type WantOutfitCounter interface {
	WantNewOutfits(ctx context.Context, want service.Want) (service.WantOutfits, bool, error)
}

type WishlistHandler struct {
	logger   *slog.Logger
	store    service.WishlistStore
	wishlist *service.WishlistService
	buyCheck BuyChecker
	items    service.ItemLister
	outfits  WantOutfitCounter
	validate *validator.Validate
}

type NewWishlistHandlerInput struct {
	Logger   *slog.Logger
	Store    service.WishlistStore
	Wishlist *service.WishlistService
	BuyCheck BuyChecker
	Items    service.ItemLister
	Outfits  WantOutfitCounter
	Validate *validator.Validate
}

func NewWishlistHandler(input NewWishlistHandlerInput) *WishlistHandler {
	return &WishlistHandler{
		logger: input.Logger, store: input.Store, wishlist: input.Wishlist,
		buyCheck: input.BuyCheck, items: input.Items, outfits: input.Outfits, validate: input.Validate,
	}
}

type wantDraft struct {
	Kind  string `json:"kind" validate:"omitempty,oneof=style product"`
	Name  string `json:"name" validate:"required,max=120"`
	Notes string `json:"notes" validate:"max=2000"`
	URL   string `json:"url" validate:"omitempty,max=2048,http_url"`
	URLs  string `json:"urls"`

	Brand      string `json:"brand" validate:"max=100"`
	Category   string `json:"category" validate:"omitempty,oneof=Tops Bottoms Shoes Outerwear Accessories Dresses"`
	SizeSystem string `json:"size_system" validate:"omitempty,max=20"`
	SizeValue  string `json:"size_value" validate:"max=20"`
	Swatch     string `json:"swatch" validate:"omitempty,swatch"`
	Formality  string `json:"formality" validate:"omitempty,oneof=casual smart_casual smart formal"`
}

var errWantSizeIncomplete = errors.New("size value without system")

func (d wantDraft) size() (*service.Size, error) {
	if d.SizeSystem == "" {
		if strings.TrimSpace(d.SizeValue) != "" {
			return nil, errWantSizeIncomplete
		}
		return nil, nil
	}
	return &service.Size{System: service.SizeSystem(d.SizeSystem), Value: d.SizeValue}, nil
}

type wantLinkDraft struct {
	URL  string `json:"url" validate:"required,max=2048,http_url"`
	URLs string `json:"urls"`
}

func (h *WishlistHandler) Show(w http.ResponseWriter, r *http.Request) {
	view := pages.WishlistView{}
	if id, err := uuid.FromString(r.URL.Query().Get("collection_id")); err == nil {
		view.GapsCollectionID = &id
	}
	h.render(w, r, view)
}

func (h *WishlistHandler) New(w http.ResponseWriter, r *http.Request) {
	templ.Handler(pages.WishlistNew()).ServeHTTP(w, r)
}

func (h *WishlistHandler) Detail(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		h.finish(w, r, service.ErrNotFound)
		return
	}
	h.renderCard(w, r, id, "")
}

func (h *WishlistHandler) Create(w http.ResponseWriter, r *http.Request) {
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaType == "multipart/form-data" {
		if !parseWishlistMultipart(w, r) {
			return
		}
		defer func() { _ = r.MultipartForm.RemoveAll() }()
	}
	draft, ok := h.readWant(w, r)
	if !ok {
		return
	}
	kind := service.WantKind(draft.Kind)
	if kind != service.WantStyle && kind != service.WantProduct {
		wishlistFormError(w, r, http.StatusBadRequest, "Choose a style or a saved product.")
		return
	}
	urls, ok := h.candidateURLs(w, r, wantLinkDraft{URLs: draft.URLs})
	if !ok {
		return
	}
	if len(urls) > 0 && draft.URL != "" {
		wishlistFormError(w, r, http.StatusBadRequest, "Paste all shop links in the same field.")
		return
	}
	if kind == service.WantProduct && draft.URL == "" {
		if len(urls) != 1 {
			wishlistFormError(w, r, http.StatusBadRequest, "Add one shop link for the saved product.")
			return
		}
		draft.URL, urls = urls[0], nil
	}
	size, err := draft.size()
	if err != nil {
		wishlistFormError(w, r, http.StatusBadRequest, "Pick a size system for that size.")
		return
	}
	var photo *service.WantLinkImage
	if r.MultipartForm != nil {
		photo, ok = readWishlistPhoto(w, r)
		if !ok {
			return
		}
	}
	want, err := h.wishlist.CreateWant(r.Context(), service.CreateWantInput{
		Kind: kind, Name: draft.Name, Notes: draft.Notes, URL: draft.URL, CandidateURLs: urls,
		Brand: draft.Brand, Category: draft.Category, Size: size, Photo: photo,
		Swatch: draft.Swatch, Formality: draft.Formality,
	})
	if err != nil {
		h.finish(w, r, err)
		return
	}
	wishlistRedirect(w, r, wishlistDetailPath(want.ID))
}

func (h *WishlistHandler) EditForm(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		h.finish(w, r, service.ErrNotFound)
		return
	}
	want, err := h.store.GetWant(r.Context(), id)
	if err != nil {
		h.finish(w, r, err)
		return
	}
	if r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-Boosted") != "true" {
		templ.Handler(pages.WishlistEditForm(want)).ServeHTTP(w, r)
		return
	}
	templ.Handler(pages.WishlistEditPage(want)).ServeHTTP(w, r)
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
	size, err := draft.size()
	if err != nil {
		wishlistFormError(w, r, http.StatusBadRequest, "Pick a size system for that size.")
		return
	}
	err = h.wishlist.UpdateWant(r.Context(), service.UpdateWantInput{
		ID: id, Name: draft.Name, Notes: draft.Notes, URL: draft.URL,
		Brand: draft.Brand, Category: draft.Category, Size: size,
		Swatch: draft.Swatch, Formality: draft.Formality,
	})
	h.updated(w, r, id, err)
}

func (h *WishlistHandler) Remove(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		h.finish(w, r, service.ErrNotFound)
		return
	}
	if err := h.store.DeleteWant(r.Context(), id); err != nil {
		h.finish(w, r, err)
		return
	}
	wishlistRedirect(w, r, "/wishlist")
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
	urls, ok := h.candidateURLs(w, r, draft)
	if !ok {
		return
	}
	if len(urls) == 0 {
		wishlistFormError(w, r, http.StatusBadRequest, "Add at least one candidate link.")
		return
	}
	h.updated(w, r, id, h.wishlist.AddLinks(r.Context(), service.AddWantLinksInput{WantID: id, URLs: urls}))
}

func (h *WishlistHandler) RemoveLink(w http.ResponseWriter, r *http.Request) {
	key, err := wantLinkKey(r)
	if err != nil {
		h.finish(w, r, err)
		return
	}
	h.updated(w, r, key.WantID, h.store.RemoveWantLink(r.Context(), key))
}

func (h *WishlistHandler) LinkImage(w http.ResponseWriter, r *http.Request) {
	key, err := wantLinkKey(r)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	img, err := h.store.GetWantLinkImage(r.Context(), key)
	h.writeWishlistImage(w, r, img, err)
}

func (h *WishlistHandler) writeWishlistImage(w http.ResponseWriter, r *http.Request, img service.WantLinkImage, err error) {
	if errors.Is(err, service.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		h.logger.ErrorContext(r.Context(), "failed to load wishlist image", slog.Any("error", err))
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Type", img.ContentType)
	_, _ = w.Write(img.Data)
}

func (h *WishlistHandler) RefreshLink(w http.ResponseWriter, r *http.Request) {
	key, err := wantLinkKey(r)
	if err != nil {
		h.finish(w, r, err)
		return
	}
	err = h.wishlist.RefreshLink(r.Context(), key)
	if errors.Is(err, service.ErrWantPreviewUnavailable) {
		const notice = "That listing didn’t provide a preview. The saved link is unchanged."
		h.renderCard(w, r, key.WantID, notice)
		return
	}
	h.updated(w, r, key.WantID, err)
}

func (h *WishlistHandler) CheckPrice(w http.ResponseWriter, r *http.Request) {
	key, err := wantLinkKey(r)
	if err != nil {
		h.finish(w, r, err)
		return
	}
	err = h.wishlist.CheckPrice(r.Context(), key)
	if errors.Is(err, service.ErrWantPriceUnavailable) {
		const notice = "Couldn’t read a price from that shop. Any previous price is unchanged."
		h.renderCard(w, r, key.WantID, notice)
		return
	}
	h.updated(w, r, key.WantID, err)
}

type wantBrandDraft struct {
	Brand string `json:"brand" validate:"max=100"`
}

func (h *WishlistHandler) EditBrand(w http.ResponseWriter, r *http.Request) {
	key, err := wantLinkKey(r)
	if err != nil {
		h.finish(w, r, err)
		return
	}
	var draft wantBrandDraft
	if !decodeWishlistForm(w, r, &draft) {
		return
	}
	draft.Brand = strings.TrimSpace(draft.Brand)
	if h.valid(w, r, draft, "") {
		h.updated(w, r, key.WantID, h.store.SetWantLinkBrand(r.Context(), service.SetWantLinkBrandInput{Key: key, Brand: draft.Brand}))
	}
}

func (h *WishlistHandler) readWant(w http.ResponseWriter, r *http.Request) (wantDraft, bool) {
	var draft wantDraft
	if !decodeWishlistForm(w, r, &draft) {
		return draft, false
	}
	draft.Name = strings.TrimSpace(draft.Name)
	draft.Notes = strings.TrimSpace(draft.Notes)
	draft.URL = strings.TrimSpace(draft.URL)
	draft.Brand = strings.TrimSpace(draft.Brand)
	draft.SizeSystem = strings.TrimSpace(draft.SizeSystem)
	return draft, h.valid(w, r, draft, draft.URL)
}

func (h *WishlistHandler) candidateURLs(w http.ResponseWriter, r *http.Request, draft wantLinkDraft) ([]string, bool) {
	lines := strings.Split(draft.URLs, "\n")
	if strings.TrimSpace(draft.URL) != "" {
		lines = append([]string{draft.URL}, lines...)
	}
	var urls []string
	seen := make(map[string]bool)
	count := 0
	for _, line := range lines {
		rawURL := strings.TrimSpace(line)
		if rawURL == "" {
			continue
		}
		count++
		if count > 8 {
			wishlistFormError(w, r, http.StatusBadRequest, "Paste at most eight candidate links at a time.")
			return nil, false
		}
		if !h.valid(w, r, wantLinkDraft{URL: rawURL}, rawURL) {
			return nil, false
		}
		if !seen[rawURL] {
			urls = append(urls, rawURL)
			seen[rawURL] = true
		}
	}
	return urls, true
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
			*draft = wantDraft{
				Kind: r.PostForm.Get("kind"), Name: r.PostForm.Get("name"), Notes: r.PostForm.Get("notes"),
				URL: r.PostForm.Get("url"), URLs: r.PostForm.Get("urls"),
				Brand: r.PostForm.Get("brand"), Category: r.PostForm.Get("category"),
				SizeSystem: r.PostForm.Get("size_system"), SizeValue: r.PostForm.Get("size_value"),
				Swatch: r.PostForm.Get("swatch"), Formality: r.PostForm.Get("formality"),
			}
		case *wantLinkDraft:
			*draft = wantLinkDraft{URL: r.PostForm.Get("url"), URLs: r.PostForm.Get("urls")}
		case *wantBrandDraft:
			draft.Brand = r.PostForm.Get("brand")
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
	case errors.Is(err, service.ErrWantSizeNeedsCategory):
		wishlistFormError(w, r, http.StatusBadRequest, "Pick a category before choosing a size.")
	case isWantSizeError(err):
		message, _ := sizeErrorMessage(err)
		wishlistFormError(w, r, http.StatusBadRequest, message)
	case errors.Is(err, service.ErrInvalidWantStyle):
		wishlistFormError(w, r, http.StatusBadRequest, "Pick a listed colour and formality.")
	case errors.Is(err, service.ErrInvalidWant):
		wishlistFormError(w, r, http.StatusBadRequest, "Add a shop link for the saved product.")
	case err != nil:
		h.logger.ErrorContext(r.Context(), "wishlist request failed", slog.Any("error", err))
		wishlistFormError(w, r, http.StatusInternalServerError, "Couldn’t update your Wishlist. Try again.")
	default:
		http.Redirect(w, r, "/wishlist", http.StatusSeeOther)
	}
}

func (h *WishlistHandler) updated(w http.ResponseWriter, r *http.Request, id uuid.UUID, err error) {
	if err != nil {
		h.finish(w, r, err)
		return
	}
	if r.Header.Get("HX-Request") != "true" {
		wishlistRedirect(w, r, wishlistDetailPath(id))
		return
	}
	h.renderCard(w, r, id, "")
}

func isWantSizeError(err error) bool {
	_, ok := sizeErrorMessage(err)
	return ok
}

func (h *WishlistHandler) renderCard(w http.ResponseWriter, r *http.Request, id uuid.UUID, notice string) {
	want, err := h.store.GetWant(r.Context(), id)
	if err != nil {
		h.finish(w, r, err)
		return
	}
	checks, items := h.checks(r.Context(), []service.Want{want})
	h.renderCardWith(w, r, pages.WishlistCardInput{Want: want, Notice: notice, Check: checks[want.ID], Items: items, Outfits: h.wantOutfits(r.Context(), want)})
}

func (h *WishlistHandler) wantOutfits(ctx context.Context, want service.Want) *service.WantOutfits {
	if h.outfits == nil {
		return nil
	}
	outfits, ok, err := h.outfits.WantNewOutfits(ctx, want)
	if err != nil {
		h.logger.WarnContext(ctx, "failed to count new outfits for want", slog.Any("error", err))
		return nil
	}
	if !ok {
		return nil
	}
	return &outfits
}

func (h *WishlistHandler) renderCardWith(w http.ResponseWriter, r *http.Request, in pages.WishlistCardInput) {
	mine, err := h.wishlist.MySizes(r.Context())
	if err != nil {
		h.logger.WarnContext(r.Context(), "failed to load usual sizes", slog.Any("error", err))
		mine = nil
	}
	in.Mine = mine
	if r.Header.Get("HX-Request") != "true" || r.Method == http.MethodGet && r.PathValue("id") != "" && r.URL.Path == wishlistDetailPath(in.Want.ID) {
		templ.Handler(pages.WishlistDetail(in)).ServeHTTP(w, r)
		return
	}
	templ.Handler(pages.WishlistCard(in)).ServeHTTP(w, r)
}

func (h *WishlistHandler) checks(ctx context.Context, wants []service.Want) (map[uuid.UUID]service.BuyCheckState, map[uuid.UUID]service.Item) {
	states, err := h.buyCheck.States(ctx, wants)
	if err != nil {
		h.logger.WarnContext(ctx, "failed to load buy checks", slog.Any("error", err))
		return nil, nil
	}
	needItems := false
	for _, state := range states {
		if state.Latest != nil && len(state.Latest.PairsWith)+len(state.Latest.SimilarTo) > 0 {
			needItems = true
			break
		}
	}
	if !needItems {
		return states, nil
	}
	list, err := h.items.ListItems(ctx)
	if err != nil {
		h.logger.WarnContext(ctx, "failed to load items for buy checks", slog.Any("error", err))
		return states, nil
	}
	items := make(map[uuid.UUID]service.Item, len(list))
	for _, item := range list {
		items[item.ID] = item
	}
	return states, items
}

func (h *WishlistHandler) BuyCheck(w http.ResponseWriter, r *http.Request) {
	if aiActionOff(w, r) {
		return
	}
	id, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		h.finish(w, r, service.ErrNotFound)
		return
	}
	err = h.buyCheck.Enqueue(r.Context(), auth.MustGetFromContext(r.Context()).UserID, id)
	if errors.Is(err, service.ErrWantNoLink) {
		wishlistFormError(w, r, http.StatusBadRequest, "Add a shop link before checking this.")
		return
	}
	h.updated(w, r, id, err)
}

func (h *WishlistHandler) BuyCheckStatus(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.FromString(r.PathValue("id"))
	if err != nil {
		h.finish(w, r, service.ErrNotFound)
		return
	}
	want, err := h.wishlist.GetWant(r.Context(), id)
	if err != nil {
		h.finish(w, r, err)
		return
	}
	checks, items := h.checks(r.Context(), []service.Want{want})
	state := checks[want.ID]
	if state.Running {
		templ.Handler(pages.BuyCheckPanel(pages.BuyCheckPanelInput{Want: want, State: state, Items: items})).ServeHTTP(w, r)
		return
	}
	mine, err := h.wishlist.MySizes(r.Context())
	if err != nil {
		h.logger.WarnContext(r.Context(), "failed to load usual sizes", slog.Any("error", err))
	}
	view := pages.BuyCheckDone(pages.WishlistCardInput{Want: want, Check: state, Items: items, Mine: mine, Outfits: h.wantOutfits(r.Context(), want)})
	if state.Failed != "" && r.Method == http.MethodGet && r.Header.Get("HX-Request") == "true" {
		response.ErrorFragmentWithToast(w, r, response.ErrorFragment{Status: http.StatusOK, Message: state.Failed, View: view})
		return
	}
	templ.Handler(view).ServeHTTP(w, r)
}

func (h *WishlistHandler) CheckLink(w http.ResponseWriter, r *http.Request) {
	var draft wantLinkDraft
	if !decodeWishlistForm(w, r, &draft) {
		return
	}
	draft.URL = strings.TrimSpace(draft.URL)
	if !h.valid(w, r, draft, draft.URL) {
		return
	}
	want, err := h.wishlist.CreateWant(r.Context(), service.CreateWantInput{
		Kind: service.WantProduct, Name: service.WantHostName(draft.URL), URL: draft.URL,
	})
	if err != nil {
		h.finish(w, r, err)
		return
	}
	if !config.AIOff(r.Context()) {
		if err := h.buyCheck.Enqueue(r.Context(), auth.MustGetFromContext(r.Context()).UserID, want.ID); err != nil {
			h.logger.ErrorContext(r.Context(), "failed to start buy check", slog.Any("error", err))
		}
	}
	wishlistRedirect(w, r, wishlistDetailPath(want.ID))
}

func (h *WishlistHandler) render(w http.ResponseWriter, r *http.Request, view pages.WishlistView) {
	wants, err := h.store.ListWants(r.Context())
	if err != nil {
		h.finish(w, r, err)
		return
	}
	view.Wants = wants
	templ.Handler(pages.Wishlist(view)).ServeHTTP(w, r)
}

func wishlistDetailPath(id uuid.UUID) string {
	return fmt.Sprintf("/wishlist/%s", id)
}

func wishlistRedirect(w http.ResponseWriter, r *http.Request, path string) {
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Redirect", path)
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, path, http.StatusSeeOther)
}

func wishlistFormError(w http.ResponseWriter, r *http.Request, status int, message string) {
	if r.Header.Get("HX-Request") != "true" {
		templ.Handler(pages.WishlistRequestError(message), templ.WithStatus(status)).ServeHTTP(w, r)
		return
	}
	w.Header().Set("HX-Retarget", "#wishlist-errors")
	w.Header().Set("HX-Reswap", "innerHTML")
	templ.Handler(components.FormError(message), templ.WithStatus(status)).ServeHTTP(w, r)
}
