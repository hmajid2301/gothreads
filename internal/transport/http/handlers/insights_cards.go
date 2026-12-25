package handlers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/a-h/templ"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/response"
	"gothreads/internal/transport/http/views/components"
	"gothreads/internal/transport/http/views/pages"
)

type InsightsInbox interface {
	Inbox(ctx context.Context) (service.InboxView, error)
	Card(ctx context.Context, key string) (service.Insight, error)
}

type InsightStates interface {
	Set(ctx context.Context, in service.SetInsightStateInput) (service.InsightState, error)
	Undo(ctx context.Context, key string) error
}

var insightStateActions = map[string]string{
	"clear":   service.InsightCleared,
	"snooze":  service.InsightSnoozed,
	"dismiss": service.InsightDismissed,
}

var insightLinkActions = map[string]bool{"styled": true, "planned": true}

func (h *InsightsHandler) Inbox(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	view, err := h.inbox.Inbox(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to load insight inbox", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	templ.Handler(pages.InsightsInbox(view)).ServeHTTP(w, r)
}

func (h *InsightsHandler) Card(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	key := r.PathValue("key")
	card, err := h.inbox.Card(ctx, key)
	switch {
	case errors.Is(err, service.ErrInvalidInsightKey):
		response.ErrorWithToast(w, r, http.StatusBadRequest, "That insight doesn't exist")
		return
	case errors.Is(err, service.ErrInsightNotFound):
		w.WriteHeader(http.StatusNotFound)
		templ.Handler(pages.InsightCardGone()).ServeHTTP(w, r)
		return
	case err != nil:
		h.logger.ErrorContext(ctx, "failed to load insight card", slog.Any("error", err), slog.String("insight", key))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to load this insight")
		return
	}
	templ.Handler(pages.InsightCardDetail(card)).ServeHTTP(w, r)
}

func (h *InsightsHandler) SetState(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	key := r.PathValue("key")
	state, ok := insightStateActions[r.PathValue("action")]
	if !ok {
		http.NotFound(w, r)
		return
	}
	in := service.SetInsightStateInput{Key: key, State: state}
	next := r.URL.Query().Get("next")
	if next != "" {
		safe, ok := safeNext(next)
		action := r.URL.Query().Get("action")
		if !ok || state != service.InsightCleared || (action != "" && !insightLinkActions[action]) {
			response.ErrorWithToast(w, r, http.StatusBadRequest, "That link can't be followed")
			return
		}
		next, in.Action = safe, action
	}

	saved, err := h.states.Set(ctx, in)
	if errors.Is(err, service.ErrInvalidInsightKey) {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "That insight doesn't exist")
		return
	}
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to set insight state", slog.Any("error", err), slog.String("insight", key))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to update this insight")
		return
	}
	if next != "" {
		w.Header().Set("HX-Redirect", next)
		return
	}

	toast := components.ToastWithAction(insightStateToast(saved, state), components.ToastSuccess, components.ToastAction{
		Label: "Undo", DeleteURL: fmt.Sprintf("/insights/cards/%s/state", url.PathEscape(key)),
	})
	view, err := h.inbox.Inbox(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to reload insight inbox", slog.Any("error", err))
		templ.Handler(toast).ServeHTTP(w, r)
		return
	}
	templ.Handler(templ.Join(pages.InsightsInboxOOB(view), toast)).ServeHTTP(w, r)
}

func (h *InsightsHandler) ClearState(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	key := r.PathValue("key")
	err := h.states.Undo(ctx, key)
	if errors.Is(err, service.ErrInvalidInsightKey) {
		response.ErrorWithToast(w, r, http.StatusBadRequest, "That insight doesn't exist")
		return
	}
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to undo insight state", slog.Any("error", err), slog.String("insight", key))
		response.ErrorWithToast(w, r, http.StatusInternalServerError, "Failed to undo")
		return
	}
	w.Header().Set("HX-Refresh", "true")
}

func insightStateToast(saved service.InsightState, state string) string {
	switch {
	case state == service.InsightSnoozed && saved.SnoozeUntil != nil:
		return fmt.Sprintf("Snoozed until %s", saved.SnoozeUntil.Format("Mon 2 Jan"))
	case state == service.InsightDismissed:
		return "Won't show this one again"
	default:
		return "Marked done"
	}
}

func safeNext(raw string) (string, bool) {
	u, _, ok := parseLocalPath(raw)
	if !ok || strings.HasPrefix(raw, "//") || strings.HasPrefix(u.Path, "//") {
		return "", false
	}
	return raw, true
}
