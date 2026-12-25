package handlers

import (
	"log/slog"
	"net/http"

	"github.com/a-h/templ"

	"gothreads/internal/clock"
	"gothreads/internal/transport/http/views/pages"
)

func (h *CalendarHandler) ShowPastPlans(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	plans, err := h.calendar.PastPlans(ctx, clock.Today(ctx))
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list past plans", slog.Any("error", err))
		plans = nil
	}
	templ.Handler(pages.PastPlansCard(plans)).ServeHTTP(w, r)
}
