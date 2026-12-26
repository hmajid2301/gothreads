package handlers

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/clock"
	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

const (
	askPromptMin          = 2
	askPromptCalendarDays = 14
)

var askFallbackPrompts = []pages.AskPrompt{
	{Icon: "👔", Title: "What should I wear today?", Detail: "Picks from your wardrobe", Message: "What should I wear today?", Tone: pages.AskToneMint},
	{Icon: "🔎", Title: "What haven't I worn lately?", Detail: "Find pieces to bring back", Message: "What haven't I worn lately?", Tone: pages.AskToneButter},
}

func (h *StylistHandler) startPrompts(ctx context.Context) []pages.AskPrompt {
	loc := clock.Location(ctx)
	today := clock.TodayAt(h.now(), loc)

	var prompts []pages.AskPrompt
	if p, ok := h.weatherPrompt(ctx); ok {
		prompts = append(prompts, p)
	}
	if p, ok := h.calendarPrompt(ctx, today); ok {
		prompts = append(prompts, p)
	}
	summary := h.startSummary(ctx, today, loc)
	if idle := summary.Idle; idle != nil {
		prompts = append(prompts, pages.AskPrompt{
			Icon:    "👕",
			Title:   "Style something I haven't worn",
			Detail:  fmt.Sprintf("%s idle for %d+ days", pieces(idle.Count), service.NotWornDays),
			Message: fmt.Sprintf("Style something I haven't worn in %d days, like my %s.", service.NotWornDays, idle.Examples[0].Name),
			Tone:    pages.AskToneButter,
		})
	}
	if laundry := summary.Laundry; laundry != nil {
		verb := "need"
		if laundry.Count == 1 {
			verb = "needs"
		}
		prompts = append(prompts, pages.AskPrompt{
			Icon:    "🫧",
			Title:   "Dress me around the laundry",
			Detail:  fmt.Sprintf("%s %s a wash", pieces(laundry.Count), verb),
			Message: "Dress me around the laundry: skip anything that needs a wash.",
			Tone:    pages.AskTonePink,
		})
	}

	for _, fallback := range askFallbackPrompts {
		if len(prompts) >= askPromptMin {
			break
		}
		if !slices.ContainsFunc(prompts, func(p pages.AskPrompt) bool { return p.Message == fallback.Message }) {
			prompts = append(prompts, fallback)
		}
	}
	return prompts
}

func (h *StylistHandler) weatherPrompt(ctx context.Context) (pages.AskPrompt, bool) {
	if h.weather == nil {
		return pages.AskPrompt{}, false
	}
	report, err := h.weather.Today(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to get today's weather for ask", slog.Any("error", err))
		return pages.AskPrompt{}, false
	}
	if report.Weather == nil || report.Location == nil {
		return pages.AskPrompt{}, false
	}
	emoji, label := report.Weather.Condition()
	detail := fmt.Sprintf("%s, %s", label, report.Weather.Range())
	if report.Location.Name != "" {
		detail = fmt.Sprintf("%s in %s", detail, report.Location.Name)
	}
	return pages.AskPrompt{Icon: emoji, Title: "What should I wear today?", Detail: detail, Message: "What should I wear today?", Tone: pages.AskToneMint}, true
}

func (h *StylistHandler) calendarPrompt(ctx context.Context, today time.Time) (pages.AskPrompt, bool) {
	if h.calendar == nil {
		return pages.AskPrompt{}, false
	}
	days, err := h.calendar.ListRange(ctx, today, today.AddDate(0, 0, askPromptCalendarDays-1))
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list calendar for ask", slog.Any("error", err))
		return pages.AskPrompt{}, false
	}
	i := slices.IndexFunc(days, func(d service.OutfitDay) bool { return len(d.Occasions) > 0 })
	if i < 0 {
		return pages.AskPrompt{}, false
	}
	entry := days[i]
	names := make([]string, len(entry.Occasions))
	for j, o := range entry.Occasions {
		names[j] = o.Name
	}
	occasion := strings.Join(names, ", ")
	label, when := askDay(entry.Day, today)
	detail := "From your calendar"
	if entry.OutfitName != "" {
		detail = fmt.Sprintf("%s · %s", detail, entry.OutfitName)
	}
	return pages.AskPrompt{
		Icon:    "📅",
		Title:   fmt.Sprintf("%s: %s", label, occasion),
		Detail:  detail,
		Message: fmt.Sprintf("What should I wear to %s %s?", occasion, when),
		Tone:    pages.AskToneInfo,
	}, true
}

func (h *StylistHandler) startSummary(ctx context.Context, today time.Time, loc *time.Location) service.HomeSummary {
	items, err := h.items.ListItems(ctx)
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to list items for ask", slog.Any("error", err))
		return service.HomeSummary{}
	}
	var lastWorn map[uuid.UUID]time.Time
	lastWornOK := false
	if h.lastWorn != nil {
		lastWorn, err = h.lastWorn.ListLastWornDates(ctx)
		if err != nil {
			h.logger.ErrorContext(ctx, "failed to list last worn dates for ask", slog.Any("error", err))
		} else {
			lastWornOK = true
		}
	}
	summary := service.BuildHomeSummary(service.HomeSummaryInput{Items: items, LastWorn: lastWorn, Today: today, Location: loc})
	if !lastWornOK {
		summary.Idle = nil
	}
	return summary
}

func askDay(day, today time.Time) (label, when string) {
	switch days := int(day.Sub(today).Hours() / 24); {
	case days <= 0:
		return "Today", "today"
	case days == 1:
		return "Tomorrow", "tomorrow"
	case days < 7:
		return day.Weekday().String(), fmt.Sprintf("on %s", day.Weekday())
	default:
		return day.Format("Mon 2 Jan"), fmt.Sprintf("on %s", day.Format("Mon 2 Jan"))
	}
}

func pieces(n int) string {
	if n == 1 {
		return "1 piece"
	}
	return fmt.Sprintf("%d pieces", n)
}
