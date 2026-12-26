package pages

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestUnitReceiptShareURL(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	tomorrow := now.AddDate(0, 0, 1)
	yesterday := now.AddDate(0, 0, -1)
	row := func(url string, created time.Time, expires *time.Time) ShareLinkView {
		return ShareLinkView{Link: service.ShareLink{CreatedAt: created, ExpiresAt: expires}, URL: url}
	}

	tests := []struct {
		name string
		rows []ShareLinkView
		want string
	}{
		{name: "no links"},
		{name: "never expiring link", rows: []ShareLinkView{row("/s/a", yesterday, nil)}, want: "/s/a"},
		{name: "newest active link wins", rows: []ShareLinkView{row("/s/old", yesterday, nil), row("/s/new", now, &tomorrow)}, want: "/s/new"},
		{name: "skips a newer expired link", rows: []ShareLinkView{row("/s/gone", now, &yesterday), row("/s/old", yesterday, nil)}, want: "/s/old"},
		{name: "every link expired", rows: []ShareLinkView{row("/s/gone", now, &now)}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, receiptShareURL(tt.rows, now))
		})
	}
}

func TestUnitNewReceiptQR(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		url    string
		wantOK bool
		size   int
	}{
		{name: "no url", url: ""},
		{name: "share url fits a version 4 code with quiet zone", url: "https://threads.example/s/0123456789abcdef0123", wantOK: true, size: 33 + 2*qrQuiet},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, ok := newReceiptQR(tt.url)

			require.Equal(t, tt.wantOK, ok)
			assert.Equal(t, tt.size, got.Size)
			if ok {
				assert.Regexp(t, `^(M\d+ \d+h\d+v1h-\d+z)+$`, got.Path)
			}
		})
	}
}
