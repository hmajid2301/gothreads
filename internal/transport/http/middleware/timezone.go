package middleware

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"gothreads/internal/clock"
)

type TimezoneLookup interface {
	LocationTimezone(ctx context.Context) (string, error)
}

type TimezoneMiddleware struct {
	logger *slog.Logger
	lookup TimezoneLookup
}

func NewTimezoneMiddleware(logger *slog.Logger, lookup TimezoneLookup) *TimezoneMiddleware {
	return &TimezoneMiddleware{logger: logger, lookup: lookup}
}

func (m *TimezoneMiddleware) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		ctx = clock.WithResolver(ctx, func() *time.Location {
			locationTZ, err := m.lookup.LocationTimezone(ctx)
			if err != nil {
				m.logger.WarnContext(ctx, "failed to get location timezone", slog.Any("error", err))
			}
			var cookieTZ string
			if c, err := r.Cookie(clock.CookieName); err == nil {
				cookieTZ = c.Value
			}
			return clock.Resolve(locationTZ, cookieTZ)
		})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
