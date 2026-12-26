package pages_test

import (
	"bytes"
	"html"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/pages"
)

func TestUnitTastePage(t *testing.T) {
	t.Parallel()

	generated := time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)
	edited := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)

	tests := []struct {
		name    string
		page    service.TastePage
		want    []string
		wantNot []string
	}{
		{
			name: "empty profile explains it fills in overnight",
			page: service.TastePage{},
			want: []string{
				"Your taste", "Refresh now", `hx-post="/taste/refresh"`,
				"threads fills this in overnight",
				`id="taste-summary" name="summary"`, `hx-put="/taste/summary"`, `maxlength="1500"`,
				`hx-delete="/taste"`, "hx-confirm=", "Forget everything",
			},
			wantNot: []string{"threads noticed something new", `hx-trigger="every 2s"`},
		},
		{
			name: "generated profile shows summary and built-from line",
			page: service.TastePage{Profile: service.TasteProfile{
				Summary: "- You lean towards navy\n- You rarely pick loafers", SignalCount: 42, GeneratedAt: &generated,
			}},
			want: []string{"- You lean towards navy\n- You rarely pick loafers</textarea>", "Built from 42 signals · refreshed 20 Dec"},
		},
		{
			name: "single signal is singular",
			page: service.TastePage{Profile: service.TasteProfile{SignalCount: 1, GeneratedAt: &generated}},
			want: []string{"Built from 1 signal · refreshed"},
		},
		{
			name: "hand-written profile without a run",
			page: service.TastePage{Profile: service.TasteProfile{Summary: "- Navy", EditedAt: &edited}},
			want: []string{"Written by you"},
		},
		{
			name: "pending summary offers accept and dismiss",
			page: service.TastePage{Profile: service.TasteProfile{
				Summary: "- Mine", PendingSummary: "- You favour olive\n- Loafers are out", EditedAt: &edited, GeneratedAt: &generated, SignalCount: 3,
			}},
			want: []string{
				"threads noticed something new", "<li>You favour olive</li>", "<li>Loafers are out</li>",
				`hx-post="/taste/pending/accept"`, `hx-post="/taste/pending/dismiss"`, "Accept", "Dismiss",
				"Edited by you · refreshed 20 Dec",
			},
			wantNot: []string{"Built from"},
		},
		{
			name: "running refresh polls",
			page: service.TastePage{Refresh: service.TasteRefreshState{Running: true, StartedAt: generated}},
			want: []string{`hx-get="/taste/refresh"`, `hx-trigger="every 2s"`, "Refreshing…"},
		},
		{
			name: "failed refresh shows the error",
			page: service.TastePage{Refresh: service.TasteRefreshState{Failed: "AI couldn't refresh your taste right now."}},
			want: []string{`role="alert"`, "AI couldn't refresh your taste right now."},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, pages.Taste(tt.page).Render(t.Context(), &buf))
			body := html.UnescapeString(buf.String())

			for _, s := range tt.want {
				assert.Truef(t, strings.Contains(body, s), "missing %q", s)
			}
			for _, s := range tt.wantNot {
				assert.Falsef(t, strings.Contains(body, s), "unexpected %q", s)
			}
		})
	}
}

func TestUnitTasteRefreshed(t *testing.T) {
	t.Parallel()

	generated := time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)
	edited := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)

	tests := []struct {
		name    string
		profile service.TasteProfile
		want    []string
		wantNot []string
	}{
		{
			name:    "threads' own notes swap the textarea in",
			profile: service.TasteProfile{Summary: "- You lean navy", SignalCount: 4, GeneratedAt: &generated},
			want: []string{
				`id="taste-pending" hx-swap-oob="true"`, `id="taste-built-from" hx-swap-oob="true"`, "Built from 4 signals",
				`id="taste-summary" hx-swap-oob="true"`, "- You lean navy</textarea>",
			},
			wantNot: []string{`id="taste-profile"`},
		},
		{
			name:    "edited notes leave the textarea alone and show the pending card",
			profile: service.TasteProfile{Summary: "- Mine", PendingSummary: "- You skip suits", EditedAt: &edited, GeneratedAt: &generated},
			want:    []string{`id="taste-pending" hx-swap-oob="true"`, "threads noticed something new", "<li>You skip suits</li>", "Edited by you"},
			wantNot: []string{`id="taste-summary"`, "- Mine", `id="taste-profile"`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, pages.TasteRefreshed(service.TastePage{Profile: tt.profile}).Render(t.Context(), &buf))
			body := html.UnescapeString(buf.String())

			for _, s := range tt.want {
				assert.Truef(t, strings.Contains(body, s), "missing %q", s)
			}
			for _, s := range tt.wantNot {
				assert.Falsef(t, strings.Contains(body, s), "unexpected %q", s)
			}
		})
	}
}

func TestUnitTasteRefreshOOB(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		oob  bool
	}{
		{name: "out of band after Forget", oob: true},
		{name: "in place while polling", oob: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer
			require.NoError(t, pages.TasteRefresh(service.TasteRefreshState{}, tt.oob).Render(t.Context(), &buf))

			assert.Equal(t, tt.oob, strings.Contains(buf.String(), `id="taste-refresh" hx-swap-oob="true"`))
		})
	}
}
