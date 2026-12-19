package handlers

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

type fitItemRef struct {
	ItemID string `json:"item_id" validate:"omitempty,uuid"`
}

type fitRuleRequest struct {
	fitItemRef
	Name string `json:"name" validate:"required,max=32"`
	Rule string `json:"rule" validate:"required,max=160"`
}

type acceptFitRuleRequest struct {
	fitRuleRequest
	GuideID string `json:"guide_id" validate:"omitempty,uuid"`
}

type moveFitRuleRequest struct {
	fitItemRef
	Delta int `json:"delta" validate:"oneof=-1 1"`
}

type fitGuideRefRequest struct {
	fitItemRef
	Category string `json:"category" validate:"required"`
}

type addLinkGuideRequest struct {
	fitItemRef
	Category string `json:"category" validate:"required"`
	URL      string `json:"url" validate:"required,http_url,max=2000"`
}

func (h *FitHandler) ShowPhotos(w http.ResponseWriter, r *http.Request) {
	itemID, ok := parseFitUUID(w, r, "id")
	if !ok {
		return
	}
	h.renderPhotos(w, r, itemID, true)
}

func (h *FitHandler) UploadPhoto(w http.ResponseWriter, r *http.Request) {
	itemID, ok := parseFitUUID(w, r, "id")
	if !ok {
		return
	}
	pose, ok := parseFitPose(w, r)
	if !ok {
		return
	}
	data, ok := readImageUpload(h.logger, w, r)
	if !ok {
		return
	}
	user := auth.MustGetFromContext(r.Context())
	if _, err := h.service.UploadFitPhoto(r.Context(), service.UploadFitPhotoInput{UserID: user.UserID, ItemID: itemID, Pose: pose, ImageData: data}); err != nil {
		h.writeError(w, r, err, "failed to upload fit photo")
		return
	}
	h.renderPhotos(w, r, itemID, false)
}

func (h *FitHandler) DeletePhoto(w http.ResponseWriter, r *http.Request) {
	itemID, ok := parseFitUUID(w, r, "id")
	if !ok {
		return
	}
	pose, ok := parseFitPose(w, r)
	if !ok {
		return
	}
	if err := h.service.DeleteFitPhoto(r.Context(), itemID, pose); err != nil {
		h.writeError(w, r, err, "failed to delete fit photo")
		return
	}
	h.renderPhotos(w, r, itemID, false)
}

func (h *FitHandler) renderPhotos(w http.ResponseWriter, r *http.Request, itemID uuid.UUID, fullPage bool) {
	view, err := h.service.ItemFitView(r.Context(), itemID)
	if err != nil {
		h.writeError(w, r, err, "failed to load fit photos")
		return
	}
	in := pages.FitPhotosPageInput{Item: view.Item, Photos: view.Photos}
	if fullPage {
		templ.Handler(pages.FitPhotosPage(in)).ServeHTTP(w, r)
		return
	}
	templ.Handler(pages.FitPhotosPanel(in)).ServeHTTP(w, r)
}

func (h *FitHandler) ShowRules(w http.ResponseWriter, r *http.Request) {
	category, ok := parseFitCategory(w, r, r.PathValue("category"))
	if !ok {
		return
	}
	h.renderRules(w, r, category, r.URL.Query().Get("item"), true)
}

func (h *FitHandler) AddRule(w http.ResponseWriter, r *http.Request) {
	category, ok := parseFitCategory(w, r, r.PathValue("category"))
	if !ok {
		return
	}
	var req fitRuleRequest
	if !h.decode(w, r, &req) {
		return
	}
	if _, err := h.service.AddRule(r.Context(), category, service.FitRule{Name: req.Name, Rule: req.Rule}); err != nil {
		h.writeError(w, r, err, "failed to add fit rule")
		return
	}
	h.renderRules(w, r, category, req.ItemID, false)
}

func (h *FitHandler) AcceptRule(w http.ResponseWriter, r *http.Request) {
	category, ok := parseFitCategory(w, r, r.PathValue("category"))
	if !ok {
		return
	}
	var req acceptFitRuleRequest
	if !h.decode(w, r, &req) {
		return
	}
	guideID, _ := uuid.FromString(req.GuideID)
	if _, err := h.service.AddRule(r.Context(), category, service.FitRule{Name: req.Name, Rule: req.Rule, GuideID: guideID}); err != nil {
		h.writeError(w, r, err, "failed to add fit rule")
		return
	}
	h.renderRules(w, r, category, req.ItemID, false)
}

func (h *FitHandler) UpdateRule(w http.ResponseWriter, r *http.Request) {
	category, ok := parseFitCategory(w, r, r.PathValue("category"))
	if !ok {
		return
	}
	ruleID, ok := parseFitUUID(w, r, "ruleID")
	if !ok {
		return
	}
	var req fitRuleRequest
	if !h.decode(w, r, &req) {
		return
	}
	if _, err := h.service.UpdateRule(r.Context(), service.UpdateRuleInput{Category: category, ID: ruleID, Name: req.Name, Rule: req.Rule}); err != nil {
		if errors.Is(err, service.ErrFitRuleNotFound) {
			h.renderStaleRules(w, r, category, req.ItemID)
			return
		}
		h.writeError(w, r, err, "failed to update fit rule")
		return
	}
	h.renderRules(w, r, category, req.ItemID, false)
}

func (h *FitHandler) MoveRule(w http.ResponseWriter, r *http.Request) {
	category, ok := parseFitCategory(w, r, r.PathValue("category"))
	if !ok {
		return
	}
	ruleID, ok := parseFitUUID(w, r, "ruleID")
	if !ok {
		return
	}
	var req moveFitRuleRequest
	if !h.decode(w, r, &req) {
		return
	}
	if _, err := h.service.MoveRule(r.Context(), service.MoveRuleInput{Category: category, ID: ruleID, Delta: req.Delta}); err != nil {
		if errors.Is(err, service.ErrFitRuleNotFound) {
			h.renderStaleRules(w, r, category, req.ItemID)
			return
		}
		h.writeError(w, r, err, "failed to move fit rule")
		return
	}
	h.renderRules(w, r, category, req.ItemID, false)
}

func (h *FitHandler) DeleteRule(w http.ResponseWriter, r *http.Request) {
	category, ok := parseFitCategory(w, r, r.PathValue("category"))
	if !ok {
		return
	}
	ruleID, ok := parseFitUUID(w, r, "ruleID")
	if !ok {
		return
	}
	var req fitItemRef
	if r.ContentLength != 0 && !h.decode(w, r, &req) {
		return
	}
	if _, err := h.service.DeleteRule(r.Context(), category, ruleID); err != nil {
		if errors.Is(err, service.ErrFitRuleNotFound) {
			h.renderStaleRules(w, r, category, req.ItemID)
			return
		}
		h.writeError(w, r, err, "failed to delete fit rule")
		return
	}
	h.renderRules(w, r, category, req.ItemID, false)
}

func (h *FitHandler) AddLinkGuide(w http.ResponseWriter, r *http.Request) {
	var req addLinkGuideRequest
	if !h.decode(w, r, &req) {
		return
	}
	category, ok := validFitCategory(req.Category)
	if !ok {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Pick a category")
		return
	}
	itemID, _ := uuid.FromString(req.ItemID)
	if _, err := h.service.AddLinkGuide(r.Context(), service.AddLinkGuideInput{Category: category, ItemID: itemID, URL: req.URL}); err != nil {
		h.writeError(w, r, err, "failed to add fit guide")
		return
	}
	h.renderRules(w, r, category, req.ItemID, false)
}

func (h *FitHandler) AddPhotoGuide(w http.ResponseWriter, r *http.Request) {
	data, ok := readImageUpload(h.logger, w, r)
	if !ok {
		return
	}
	category, ok := validFitCategory(r.FormValue("category"))
	if !ok {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Pick a category")
		return
	}
	itemRaw := r.FormValue("item_id")
	itemID, _ := uuid.FromString(itemRaw)
	user := auth.MustGetFromContext(r.Context())
	if _, err := h.service.AddPhotoGuide(r.Context(), service.AddPhotoGuideInput{
		UserID: user.UserID, Category: category, ItemID: itemID, Title: r.FormValue("title"), ImageData: data,
	}); err != nil {
		h.writeError(w, r, err, "failed to add fit guide photo")
		return
	}
	h.renderRules(w, r, category, itemRaw, false)
}

func (h *FitHandler) DeleteGuide(w http.ResponseWriter, r *http.Request) {
	guideID, ok := parseFitUUID(w, r, "guideID")
	if !ok {
		return
	}
	var req fitGuideRefRequest
	if !h.decode(w, r, &req) {
		return
	}
	category, ok := validFitCategory(req.Category)
	if !ok {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Pick a category")
		return
	}
	if err := h.service.DeleteGuide(r.Context(), guideID); err != nil {
		h.writeError(w, r, err, "failed to delete fit guide")
		return
	}
	h.renderRules(w, r, category, req.ItemID, false)
}

func (h *FitHandler) SuggestRules(w http.ResponseWriter, r *http.Request) {
	guideID, ok := parseFitUUID(w, r, "guideID")
	if !ok {
		return
	}
	var req fitGuideRefRequest
	if !h.decode(w, r, &req) {
		return
	}
	category, ok := validFitCategory(req.Category)
	if !ok {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Pick a category")
		return
	}
	user := auth.MustGetFromContext(r.Context())
	jobID, err := h.service.StartRuleSuggestions(r.Context(), user.UserID, guideID)
	if err != nil {
		h.writeError(w, r, err, "failed to suggest fit rules")
		return
	}
	itemID, _ := uuid.FromString(req.ItemID)
	templ.Handler(pages.FitRuleSuggestions(pages.FitRuleSuggestionsInput{
		Category: category, GuideID: guideID, JobID: jobID, ItemID: itemID, Status: service.JobStatusQueued,
	})).ServeHTTP(w, r)
}

func (h *FitHandler) RuleSuggestions(w http.ResponseWriter, r *http.Request) {
	guideID, ok := parseFitUUID(w, r, "guideID")
	if !ok {
		return
	}
	jobID, ok := parseFitUUID(w, r, "jobID")
	if !ok {
		return
	}
	category, ok := parseFitCategory(w, r, r.URL.Query().Get("category"))
	if !ok {
		return
	}
	user := auth.MustGetFromContext(r.Context())
	status, suggestions, err := h.service.RuleSuggestions(r.Context(), user.UserID, jobID)
	if err != nil {
		h.writeError(w, r, err, "failed to load fit rule suggestions")
		return
	}
	itemID, _ := uuid.FromString(r.URL.Query().Get("item_id"))
	templ.Handler(pages.FitRuleSuggestions(pages.FitRuleSuggestionsInput{
		Category: category, GuideID: guideID, JobID: jobID, ItemID: itemID, Status: status, Suggestions: suggestions,
	})).ServeHTTP(w, r)
}

func (h *FitHandler) renderRules(w http.ResponseWriter, r *http.Request, category, itemRaw string, fullPage bool) {
	in, ok := h.rulesInput(w, r, category, itemRaw)
	if !ok {
		return
	}
	if fullPage {
		templ.Handler(pages.FitRulesPage(in)).ServeHTTP(w, r)
		return
	}
	templ.Handler(pages.FitRulesPanel(in)).ServeHTTP(w, r)
}

func (h *FitHandler) renderStaleRules(w http.ResponseWriter, r *http.Request, category, itemRaw string) {
	in, ok := h.rulesInput(w, r, category, itemRaw)
	if !ok {
		return
	}
	panel := templ.Join(pages.FitRulesPanel(in), components.Toast("That rule changed in another tab", components.ToastWarning))
	templ.Handler(panel, templ.WithStatus(http.StatusConflict)).ServeHTTP(w, r)
}

func (h *FitHandler) rulesInput(w http.ResponseWriter, r *http.Request, category, itemRaw string) (pages.FitRulesPageInput, bool) {
	ctx := r.Context()
	in := pages.FitRulesPageInput{Category: category}
	itemID := uuid.Nil
	if id, err := uuid.FromString(itemRaw); err == nil && h.items != nil {
		item, err := h.items.GetItem(ctx, id)
		if err != nil {
			h.writeError(w, r, err, "failed to get item")
			return in, false
		}
		in.Item = &item
		itemID = id
	}
	var err error
	if in.Rules, err = h.service.ListRules(ctx, category); err != nil {
		h.writeError(w, r, err, "failed to list fit rules")
		return in, false
	}
	if in.Guides, err = h.service.ListGuides(ctx, category, itemID); err != nil {
		h.writeError(w, r, err, "failed to list fit guides")
		return in, false
	}
	return in, true
}

func parseFitPose(w http.ResponseWriter, r *http.Request) (service.FitPose, bool) {
	pose, ok := service.ParseFitPose(r.PathValue("pose"))
	if !ok {
		response.ErrorWithToast(w, r, http.StatusNotFound, "Unknown pose")
	}
	return pose, ok
}

func parseFitCategory(w http.ResponseWriter, r *http.Request, raw string) (string, bool) {
	category, ok := validFitCategory(raw)
	if !ok {
		response.ErrorWithToast(w, r, http.StatusNotFound, fmt.Sprintf("Unknown category %q", raw))
	}
	return category, ok
}

func validFitCategory(raw string) (string, bool) {
	i := slices.IndexFunc(service.ItemCategories, func(c string) bool { return strings.EqualFold(c, raw) })
	if i < 0 {
		return "", false
	}
	return service.ItemCategories[i], true
}
