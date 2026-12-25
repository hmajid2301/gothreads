package middleware

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gothreads/internal/clock"
	servicemocks "gothreads/internal/service/mocks"
)

func TestUnitTimezoneMiddleware(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		locationTZ string
		lookupErr  error
		cookie     string
		want       string
	}{
		{name: "location timezone wins", locationTZ: "Pacific/Auckland", cookie: "America/Los_Angeles", want: "Pacific/Auckland"},
		{name: "cookie without location timezone", cookie: "America/Los_Angeles", want: "America/Los_Angeles"},
		{name: "cookie when the lookup fails", lookupErr: assert.AnError, cookie: "Europe/Berlin", want: "Europe/Berlin"},
		{name: "invalid cookie is UTC", cookie: "Not/AZone", want: "UTC"},
		{name: "nothing is UTC", want: "UTC"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			settings := servicemocks.NewMockSettingsStore(t)
			settings.EXPECT().LocationTimezone(mock.Anything).Return(tt.locationTZ, tt.lookupErr).Once()
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tt.cookie != "" {
				req.AddCookie(&http.Cookie{Name: clock.CookieName, Value: tt.cookie})
			}
			var got string

			mw := NewTimezoneMiddleware(slog.New(slog.NewTextHandler(io.Discard, nil)), settings)
			mw.Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				got = clock.Location(r.Context()).String()
				_ = clock.Location(r.Context())
			})).ServeHTTP(httptest.NewRecorder(), req)

			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitTimezoneMiddleware_SkipsLookupWhenUnused(t *testing.T) {
	t.Parallel()

	settings := servicemocks.NewMockSettingsStore(t)

	mw := NewTimezoneMiddleware(slog.New(slog.NewTextHandler(io.Discard, nil)), settings)
	mw.Middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).
		ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
}
