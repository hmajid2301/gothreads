package handlers

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/a-h/templ"

	"gothreads/internal/clock"
	"gothreads/internal/service"
	"gothreads/internal/transport/http/auth"
	"gothreads/internal/transport/http/views/layouts"
)

type NavItems interface {
	ListItems(ctx context.Context) ([]service.Item, error)
}

type NavWants interface {
	ListWants(ctx context.Context) ([]service.Want, error)
}

type NavShares interface {
	ListShareLinks(ctx context.Context) ([]service.ShareLink, error)
}

type NavInsights interface {
	Inbox(ctx context.Context) (service.InboxView, error)
}

type NavHandler struct {
	logger   *slog.Logger
	items    NavItems
	repairs  HomeRepairLister
	trips    CalendarTrips
	wants    NavWants
	insights NavInsights
	shares   NavShares
}

type NewNavHandlerInput struct {
	Logger   *slog.Logger
	Items    NavItems
	Repairs  HomeRepairLister
	Trips    CalendarTrips
	Wants    NavWants
	Insights NavInsights
	Shares   NavShares
}

func NewNavHandler(in NewNavHandlerInput) *NavHandler {
	return &NavHandler{
		logger: in.Logger, items: in.Items, repairs: in.Repairs, trips: in.Trips,
		wants: in.Wants, insights: in.Insights, shares: in.Shares,
	}
}

const navTripHorizon = 365

func (h *NavHandler) More(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	today := clock.Today(ctx)
	owner := auth.MustGetFromContext(ctx).UserID

	loaders := []func() (layouts.MoreHint, error){
		func() (layouts.MoreHint, error) {
			items, err := h.items.ListItems(ctx)
			due := 0
			if l := service.SummarizeLaundry(service.SummarizeLaundryInput{Items: items, Today: today}); l != nil {
				due = l.Count
			}
			return layouts.LaundryHint(due), err
		},
		func() (layouts.MoreHint, error) {
			open := true
			repairs, err := h.repairs.ListRepairs(ctx, service.RepairFilter{Open: &open})
			var counts layouts.RepairCounts
			if r := service.SummarizeRepairs(repairs, today); r != nil {
				counts = layouts.RepairCounts{Away: len(r.Open), Overdue: r.Overdue}
			}
			return layouts.RepairsHint(counts), err
		},
		func() (layouts.MoreHint, error) {
			spans, err := h.trips.Spans(ctx, owner, today, today.AddDate(0, 0, navTripHorizon))
			return layouts.TripsHint(nextTrip(spans, today), today), err
		},
		func() (layouts.MoreHint, error) {
			wants, err := h.wants.ListWants(ctx)
			return layouts.WishlistHint(len(wants)), err
		},
		func() (layouts.MoreHint, error) {
			inbox, err := h.insights.Inbox(ctx)
			return layouts.InsightsHint(len(inbox.Cards)), err
		},
		func() (layouts.MoreHint, error) {
			links, err := h.shares.ListShareLinks(ctx)
			return layouts.SharingHint(activeShareLinks(links, time.Now())), err
		},
	}

	results := make([]*layouts.MoreHint, len(loaders))
	var wg sync.WaitGroup
	for i, load := range loaders {
		wg.Go(func() {
			hint, err := load()
			if err != nil {
				// The row keeps its static blurb rather than failing the whole menu.
				h.logger.ErrorContext(ctx, "failed to load a More menu count", slog.String("page", hint.Page), slog.Any("error", err))
				return
			}
			results[i] = &hint
		})
	}
	wg.Wait()

	hints := make([]layouts.MoreHint, 0, len(results))
	for _, hint := range results {
		if hint != nil {
			hints = append(hints, *hint)
		}
	}
	templ.Handler(layouts.MoreHints(hints)).ServeHTTP(w, r)
}

func nextTrip(spans []service.TripSpan, today time.Time) *layouts.NextTrip {
	var next *layouts.NextTrip
	for _, span := range spans {
		if span.Return.Before(today) {
			continue
		}
		if next == nil || span.Depart.Before(next.Depart) {
			next = &layouts.NextTrip{Destination: span.Destination, Depart: span.Depart, Return: span.Return}
		}
	}
	return next
}

func activeShareLinks(links []service.ShareLink, now time.Time) int {
	active := 0
	for _, link := range links {
		if link.ExpiresAt == nil || link.ExpiresAt.After(now) {
			active++
		}
	}
	return active
}
