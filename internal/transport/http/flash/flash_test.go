package flash_test

import (
	"encoding/base64"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/transport/http/flash"
)

func TestUnitFlash(t *testing.T) {
	t.Parallel()

	id := uuid.Must(uuid.NewV7())

	t.Run("round trip", func(t *testing.T) {
		t.Parallel()

		for _, kind := range []flash.Kind{flash.ItemArchived, flash.ItemRestored, flash.ItemUnarchived, flash.ItemArchiveSaved} {
			want := flash.Message{Kind: kind, IDs: []uuid.UUID{id}}

			value, err := flash.Encode(want)
			require.NoError(t, err)
			got, err := flash.Decode(value)
			require.NoError(t, err)

			assert.Equal(t, want, got)
		}
	})

	t.Run("formality saved round trip", func(t *testing.T) {
		t.Parallel()

		for _, n := range []int{0, 12, 400} {
			want := flash.Message{Kind: flash.FormalitySaved, N: n}

			value, err := flash.Encode(want)
			require.NoError(t, err)
			got, err := flash.Decode(value)
			require.NoError(t, err)

			assert.Equal(t, want, got)
		}
	})

	t.Run("photos shared round trip", func(t *testing.T) {
		t.Parallel()

		want := flash.Message{Kind: flash.PhotosShared, N: 4}

		value, err := flash.Encode(want)
		require.NoError(t, err)
		got, err := flash.Decode(value)
		require.NoError(t, err)

		assert.Equal(t, want, got)
	})

	t.Run("worn days updated round trip", func(t *testing.T) {
		t.Parallel()

		pieces := make([]uuid.UUID, 50)
		for i := range pieces {
			pieces[i] = uuid.Must(uuid.NewV7())
		}
		for _, want := range []flash.Message{
			{Kind: flash.OutfitWornDaysUpdated, IDs: append([]uuid.UUID{id}, pieces[0]), N: 1, On: "2026-12-29"},
			{Kind: flash.OutfitWornDaysUpdated, IDs: append([]uuid.UUID{id}, pieces...), N: 3},
		} {
			value, err := flash.Encode(want)
			require.NoError(t, err)
			assert.Less(t, len(value), 4000, "fits in a cookie")
			got, err := flash.Decode(value)
			require.NoError(t, err)

			assert.Equal(t, want, got)
		}
	})

	t.Run("rejects", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name  string
			value string
		}{
			{name: "unknown kind", value: rawValue(`{"kind":"item_deleted","ids":["` + id.String() + `"]}`)},
			{name: "bad base64", value: "!!not-base64!!"},
			{name: "bad json", value: rawValue(`{"kind":`)},
			{name: "bad uuid", value: rawValue(`{"kind":"item_archived","ids":["nope"]}`)},
			{name: "nil uuid", value: rawValue(`{"kind":"item_archived","ids":["` + uuid.Nil.String() + `"]}`)},
			{name: "no ids", value: rawValue(`{"kind":"item_archived","ids":[]}`)},
			{name: "formality saved with ids", value: rawValue(`{"kind":"formality_saved","ids":["` + id.String() + `"],"n":1}`)},
			{name: "formality saved n too large", value: rawValue(`{"kind":"formality_saved","ids":[],"n":401}`)},
			{name: "formality saved n negative", value: rawValue(`{"kind":"formality_saved","ids":[],"n":-1}`)},
			{name: "too many ids", value: rawValue(`{"kind":"item_restored","ids":["` + id.String() + `","` + id.String() + `"]}`)},
			{name: "archive saved without ids", value: rawValue(`{"kind":"item_archive_saved","ids":[]}`)},
			{name: "archive saved with two ids", value: rawValue(`{"kind":"item_archive_saved","ids":["` + id.String() + `","` + id.String() + `"]}`)},
			{name: "worn days updated without previous pieces", value: rawValue(`{"kind":"outfit_worn_days_updated","ids":["` + id.String() + `"],"n":1}`)},
			{name: "worn days updated with a bad date", value: rawValue(`{"kind":"outfit_worn_days_updated","ids":["` + id.String() + `","` + id.String() + `"],"n":1,"on":"Tue 29"}`)},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()

				_, err := flash.Decode(tt.value)

				require.ErrorIs(t, err, flash.ErrInvalid)
			})
		}
	})

	t.Run("set refuses invalid messages", func(t *testing.T) {
		t.Parallel()

		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/items/x/archive", nil)

		err := flash.Set(w, r, flash.Message{Kind: flash.ItemArchived})

		require.ErrorIs(t, err, flash.ErrInvalid)
		assert.Empty(t, w.Result().Cookies())
	})

	t.Run("set writes the cookie", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name       string
			https      bool
			wantSecure bool
		}{
			{name: "plain http"},
			{name: "behind https proxy", https: true, wantSecure: true},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()

				w := httptest.NewRecorder()
				r := httptest.NewRequest(http.MethodPost, "/items/x/archive", nil)
				if tt.https {
					r.Header.Set("X-Forwarded-Proto", "https")
				}

				require.NoError(t, flash.Set(w, r, flash.Message{Kind: flash.ItemArchived, IDs: []uuid.UUID{id}}))

				cookies := w.Result().Cookies()
				require.Len(t, cookies, 1)
				c := cookies[0]
				assert.Equal(t, flash.CookieName, c.Name)
				assert.Equal(t, "/", c.Path)
				assert.Equal(t, 60, c.MaxAge)
				assert.True(t, c.HttpOnly)
				assert.Equal(t, http.SameSiteLaxMode, c.SameSite)
				assert.Equal(t, tt.wantSecure, c.Secure)
				got, err := flash.Decode(c.Value)
				require.NoError(t, err)
				assert.Equal(t, flash.ItemArchived, got.Kind)
			})
		}
	})

	t.Run("middleware", func(t *testing.T) {
		t.Parallel()

		valid, err := flash.Encode(flash.Message{Kind: flash.ItemRestored, IDs: []uuid.UUID{id}})
		require.NoError(t, err)

		tests := []struct {
			name        string
			method      string
			headers     map[string]string
			cookie      string
			wantFlash   bool
			wantExpired bool
		}{
			{name: "full page get", method: http.MethodGet, cookie: valid, wantFlash: true, wantExpired: true},
			{name: "navigation through the service worker", method: http.MethodGet, headers: map[string]string{"Sec-Fetch-Dest": "empty", "Accept": "text/html"}, cookie: valid, wantFlash: true, wantExpired: true},
			{name: "boosted get", method: http.MethodGet, headers: map[string]string{"HX-Request": "true", "HX-Boosted": "true"}, cookie: valid, wantFlash: true, wantExpired: true},
			{name: "htmx partial", method: http.MethodGet, headers: map[string]string{"HX-Request": "true"}, cookie: valid},
			{name: "event stream", method: http.MethodGet, headers: map[string]string{"Accept": "text/event-stream"}, cookie: valid},
			{name: "post", method: http.MethodPost, cookie: valid},
			{name: "no cookie", method: http.MethodGet},
			{name: "forged cookie is dropped", method: http.MethodGet, cookie: rawValue(`{"kind":"evil","ids":[]}`), wantExpired: true},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()

				var (
					got    flash.Message
					gotOK  bool
					called bool
				)
				next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					called = true
					got, gotOK = flash.FromContext(r.Context())
				})
				r := httptest.NewRequest(tt.method, "/wardrobe", nil)
				for k, v := range tt.headers {
					r.Header.Set(k, v)
				}
				if tt.cookie != "" {
					r.AddCookie(&http.Cookie{Name: flash.CookieName, Value: tt.cookie})
				}
				w := httptest.NewRecorder()

				flash.Middleware(slog.New(slog.NewTextHandler(io.Discard, nil)))(next).ServeHTTP(w, r)

				require.True(t, called)
				assert.Equal(t, tt.wantFlash, gotOK)
				if tt.wantFlash {
					assert.Equal(t, flash.Message{Kind: flash.ItemRestored, IDs: []uuid.UUID{id}}, got)
					assert.Equal(t, "1", w.Header().Get(flash.Header))
				} else {
					assert.Empty(t, w.Header().Get(flash.Header))
				}
				cookies := w.Result().Cookies()
				if tt.wantExpired {
					require.Len(t, cookies, 1)
					assert.Equal(t, flash.CookieName, cookies[0].Name)
					assert.Negative(t, cookies[0].MaxAge)
				} else {
					assert.Empty(t, cookies)
				}
			})
		}
	})
}

func rawValue(s string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(s))
}
