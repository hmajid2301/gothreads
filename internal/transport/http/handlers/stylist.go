package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/go-playground/validator/v10"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/clock"
	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/flash"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

type StylistService interface {
	BeginTurn(ctx context.Context, in service.BeginTurnInput) (service.StylistTurn, error)
	LatestConversation(ctx context.Context, userID uuid.UUID) (service.StylistConversation, error)
	Conversation(ctx context.Context, userID, id uuid.UUID) (service.StylistConversation, []service.StylistMessage, error)
	ListConversations(ctx context.Context, userID uuid.UUID, query string) ([]service.StylistConversation, error)
	RenameConversation(ctx context.Context, in service.RenameConversationInput) (service.StylistConversation, error)
	DeleteConversation(ctx context.Context, userID, id uuid.UUID) error
}

type StylistItems interface {
	ListItems(ctx context.Context) ([]service.Item, error)
	ListItemsByID(ctx context.Context, itemIDs []uuid.UUID) ([]service.Item, error)
}

type StylistOutfits interface {
	CreateOutfit(ctx context.Context, userID uuid.UUID, input service.CreateOutfitInput) (service.Outfit, error)
}

type StylistCalendar interface {
	ListRange(ctx context.Context, from, to time.Time) ([]service.OutfitDay, error)
	SetOutfitDay(ctx context.Context, day, today time.Time, outfitID uuid.UUID) (service.OutfitDay, error)
}

type StylistHandler struct {
	logger   *slog.Logger
	service  StylistService
	items    StylistItems
	outfits  StylistOutfits
	calendar StylistCalendar
	weather  WeatherReporter
	lastWorn LastWornLister
	taste    TasteRecorder
	validate *validator.Validate
	now      func() time.Time
}

type NewStylistHandlerInput struct {
	Logger   *slog.Logger
	Service  StylistService
	Items    StylistItems
	Outfits  StylistOutfits
	Calendar StylistCalendar
	Weather  WeatherReporter
	LastWorn LastWornLister
	Taste    TasteRecorder
	Validate *validator.Validate
}

func NewStylistHandler(input NewStylistHandlerInput) *StylistHandler {
	return &StylistHandler{
		logger:   input.Logger,
		service:  input.Service,
		items:    input.Items,
		outfits:  input.Outfits,
		calendar: input.Calendar,
		weather:  input.Weather,
		lastWorn: input.LastWorn,
		taste:    input.Taste,
		validate: input.Validate,
		now:      time.Now,
	}
}

func (h *StylistHandler) Show(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	latest, err := h.service.LatestConversation(ctx, user.UserID)
	if errors.Is(err, service.ErrConversationNotFound) {
		h.renderPage(w, r, uuid.Nil)
		return
	}
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to get latest stylist conversation", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	h.renderPage(w, r, latest.ID)
}

func (h *StylistHandler) New(w http.ResponseWriter, r *http.Request) {
	h.renderPage(w, r, uuid.Nil)
}

func (h *StylistHandler) ShowConversation(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.FromString(r.PathValue("id"))
	if err != nil || id == uuid.Nil {
		h.notFound(w, r)
		return
	}
	h.renderPage(w, r, id)
}

func (h *StylistHandler) renderPage(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	in := pages.AskPageInput{Now: h.now().In(clock.Location(ctx)), Prefill: r.URL.Query().Get("q")}
	if id != uuid.Nil {
		conversation, messages, err := h.service.Conversation(ctx, user.UserID, id)
		if errors.Is(err, service.ErrConversationNotFound) {
			h.notFound(w, r)
			return
		}
		if err != nil {
			h.logger.ErrorContext(ctx, "failed to get stylist conversation", slog.Any("error", err))
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		in.Active = conversation
		in.Messages = h.threadMessages(ctx, messages)
	} else {
		in.Prompts = h.startPrompts(ctx)
	}

	conversations, err := h.service.ListConversations(ctx, user.UserID, "")
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list stylist conversations", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	in.Conversations = conversations

	templ.Handler(pages.AskPage(in)).ServeHTTP(w, r)
}

func (h *StylistHandler) threadMessages(ctx context.Context, messages []service.StylistMessage) []pages.AskThreadMessage {
	var ids []uuid.UUID
	for _, m := range messages {
		for _, part := range m.Parts {
			if part.Kind == service.StylistPartOutfit {
				ids = append(ids, part.ItemIDs...)
			}
		}
	}

	found := map[uuid.UUID]service.Item{}
	if len(ids) > 0 {
		items, err := h.items.ListItemsByID(ctx, ids)
		if err != nil {
			h.logger.ErrorContext(ctx, "failed to list stylist outfit items", slog.Any("error", err))
		}
		for _, item := range items {
			found[item.ID] = item
		}
	}

	out := make([]pages.AskThreadMessage, 0, len(messages))
	for _, m := range messages {
		msg := pages.AskThreadMessage{FromUser: m.Role == service.StylistRoleUser}
		for _, part := range m.Parts {
			switch part.Kind {
			case service.StylistPartProse:
				if strings.TrimSpace(part.Text) != "" {
					msg.Parts = append(msg.Parts, pages.AskThreadPart{Text: part.Text})
				}
			case service.StylistPartOutfit:
				var items []service.Item
				for _, id := range part.ItemIDs {
					if item, ok := found[id]; ok {
						items = append(items, item)
					}
				}
				if len(items) > 0 {
					msg.Parts = append(msg.Parts, pages.AskThreadPart{Items: items})
				}
			}
		}
		if len(msg.Parts) > 0 {
			out = append(out, msg)
		}
	}
	return out
}

func (h *StylistHandler) Conversations(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(query) > 200 {
		query = query[:200]
	}
	conversations, err := h.service.ListConversations(ctx, user.UserID, query)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to search stylist conversations", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to search chats")
		return
	}
	templ.Handler(pages.AskConversationList(pages.AskConversationListInput{
		Conversations: conversations,
		ActiveID:      uuid.FromStringOrNil(r.URL.Query().Get("conversation_id")),
		Query:         query,
		Now:           h.now().UTC(),
	})).ServeHTTP(w, r)
}

type renameConversationRequest struct {
	Title  string `json:"title" validate:"required,max=80"`
	Active bool   `json:"active,string"`
}

func (h *StylistHandler) Rename(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	id, ok := pathID(w, r, "id", "Invalid chat")
	if !ok {
		return
	}

	var req renameConversationRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}
	req.Title = strings.Join(strings.Fields(req.Title), " ")
	if err := h.validate.Struct(req); err != nil {
		var invalid validator.ValidationErrors
		if errors.As(err, &invalid) {
			w.Header().Set("HX-Retarget", fmt.Sprintf("#%s", pages.AskRenameErrorsID(id)))
			w.Header().Set("HX-Reswap", "innerHTML")
			templ.Handler(components.FormErrors(invalid), templ.WithStatus(http.StatusBadRequest)).ServeHTTP(w, r)
			return
		}
		response.ErrorWithToast(w, r, http.StatusBadRequest, "Invalid request")
		return
	}

	conversation, err := h.service.RenameConversation(ctx, service.RenameConversationInput{UserID: user.UserID, ID: id, Title: req.Title})
	if errors.Is(err, service.ErrConversationNotFound) {
		response.ErrorWithToast(w, r, http.StatusNotFound, "Chat not found")
		return
	}
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to rename stylist conversation", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to rename chat")
		return
	}

	templ.Handler(templ.Join(
		pages.AskConversationRow(conversation, req.Active, h.now().UTC()),
		components.Toast("Chat renamed", components.ToastSuccess),
	)).ServeHTTP(w, r)
}

func (h *StylistHandler) Delete(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.MustGetFromContext(ctx)

	id, ok := pathID(w, r, "id", "Invalid chat")
	if !ok {
		return
	}

	err := h.service.DeleteConversation(ctx, user.UserID, id)
	if errors.Is(err, service.ErrConversationNotFound) {
		response.ErrorWithToast(w, r, http.StatusNotFound, "Chat not found")
		return
	}
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to delete stylist conversation", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to delete chat")
		return
	}

	if r.URL.Query().Get("active") == "true" {
		if err := flash.Set(w, r, flash.Message{Kind: flash.StylistChatDeleted}); err != nil {
			h.logger.ErrorContext(ctx, "failed to set flash", slog.Any("error", err))
		}
		w.Header().Set("HX-Redirect", "/ask")
		return
	}
	templ.Handler(components.Toast("Chat deleted", components.ToastSuccess)).ServeHTTP(w, r)
}

func (h *StylistHandler) notFound(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNotFound)
	templ.Handler(pages.NotFound()).ServeHTTP(w, r)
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
		Message        string `json:"message" validate:"required,max=2000"`
		View           string `json:"view" validate:"omitempty,oneof=chat start"`
		ConversationID string `json:"conversation_id" validate:"omitempty,uuid"`
	}{
		Message:        strings.TrimSpace(r.PostFormValue("message")),
		View:           r.PostFormValue("view"),
		ConversationID: strings.TrimSpace(r.PostFormValue("conversation_id")),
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

	chat := form.View == "chat" || form.View == "start"
	turn, err := h.service.BeginTurn(ctx, service.BeginTurnInput{
		UserID:         user.UserID,
		ConversationID: uuid.FromStringOrNil(form.ConversationID),
		Latest:         !chat,
		Message:        form.Message,
	})
	if errors.Is(err, service.ErrConversationNotFound) {
		response.ErrorWithToast(w, r, http.StatusNotFound, "Chat not found")
		return
	}
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to begin stylist turn", slog.Any("error", err))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to start")
		return
	}

	if form.View == "start" {
		h.startTurn(w, r, form.Message, turn)
		return
	}
	if chat {
		h.chatTurn(w, r, form.Message, turn)
		return
	}
	templ.Handler(pages.AskConnect(turn.ID)).ServeHTTP(w, r)
}

func (h *StylistHandler) startTurn(w http.ResponseWriter, r *http.Request, message string, turn service.StylistTurn) {
	ctx := r.Context()

	in := pages.AskPageInput{
		Now:     h.now().In(clock.Location(ctx)),
		Pending: &pages.AskPendingTurn{Message: message, TurnID: turn.ID},
		Active:  service.StylistConversation{ID: turn.ConversationID, Title: message},
	}
	conversations, err := h.service.ListConversations(ctx, turn.UserID, "")
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to refresh stylist conversations", slog.Any("error", err))
	}
	in.Conversations = conversations
	if i := slices.IndexFunc(conversations, func(c service.StylistConversation) bool { return c.ID == turn.ConversationID }); i >= 0 {
		in.Active = conversations[i]
	}

	if turn.NewConversation {
		w.Header().Set("HX-Push-Url", fmt.Sprintf("/ask/%s", turn.ConversationID))
	}
	templ.Handler(pages.AskRoot(in)).ServeHTTP(w, r)
}

func (h *StylistHandler) chatTurn(w http.ResponseWriter, r *http.Request, message string, turn service.StylistTurn) {
	ctx := r.Context()

	parts := []templ.Component{pages.AskChatTurn(message, turn.ID), pages.AskConversationField(turn.ConversationID, true)}
	conversations, err := h.service.ListConversations(ctx, turn.UserID, "")
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to refresh stylist conversations", slog.Any("error", err))
	} else {
		parts = append(parts, pages.AskConversationListOOB(pages.AskConversationListInput{
			Conversations: conversations, ActiveID: turn.ConversationID, Now: h.now().UTC(),
		}))
		if i := slices.IndexFunc(conversations, func(c service.StylistConversation) bool { return c.ID == turn.ConversationID }); i >= 0 && turn.NewConversation {
			parts = append(parts, pages.AskHeadingOOB(conversations[i]))
		}
	}

	if turn.NewConversation {
		w.Header().Set("HX-Push-Url", fmt.Sprintf("/ask/%s", turn.ConversationID))
	}
	templ.Handler(templ.Join(parts...)).ServeHTTP(w, r)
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

	today := clock.Today(ctx)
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
	recordTaste(ctx, h.taste, service.TasteSignal{
		Kind: service.TastePickSuggestion, OutfitID: outfit.ID, Weight: 1, Context: tasteContext(day, tasteSourceAsk),
	})

	label := "Worn today"
	if day.After(today) {
		label = fmt.Sprintf("Planned for %s", day.Format("Mon 2 Jan"))
	} else if day.Before(today) {
		label = fmt.Sprintf("Worn %s", day.Format("Mon 2 Jan"))
	}

	toast := components.Toast(label, components.ToastSuccess)
	if outfit.Reused {
		toast = components.ToastWithAction(fmt.Sprintf("Used your existing outfit %q", outfit.Name), components.ToastSuccess, components.ToastAction{
			Label: "Open outfit", Href: fmt.Sprintf("/outfits/%s", outfit.ID),
		})
	}
	templ.Handler(templ.Join(pages.AskWearDone(label), toast)).ServeHTTP(w, r)
}
