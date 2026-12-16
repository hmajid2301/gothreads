package handlers

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
)

func TestUnitItemSizeFromForm(t *testing.T) {
	t.Parallel()

	uk9 := &service.Size{System: service.SizeUK, Value: "9"}

	tests := []struct {
		name string
		form url.Values
		want service.ItemSize
	}{
		{name: "blank", form: url.Values{}, want: service.ItemSize{}},
		{name: "blank system drops value", form: url.Values{"size_system": {""}, "size_value": {"9"}}, want: service.ItemSize{}},
		{
			name: "main only",
			form: url.Values{"size_system": {"uk"}, "size_value": {"9"}},
			want: service.ItemSize{Main: uk9},
		},
		{
			name: "main with extras and fit",
			form: url.Values{
				"size_system":         {"uk"},
				"size_value":          {"9"},
				"size_extra_system[]": {"eu", "us"},
				"size_extra_value[]":  {"43", "10"},
				"size_fit":            {"small"},
				"size_fit_note":       {" tight "},
			},
			want: service.ItemSize{
				Main:    uk9,
				Extra:   []service.Size{{System: service.SizeEU, Value: "43"}, {System: service.SizeUS, Value: "10"}},
				Fit:     service.FitSmall,
				FitNote: "tight",
			},
		},
		{
			name: "blank extra row skipped",
			form: url.Values{
				"size_system":         {"uk"},
				"size_value":          {"9"},
				"size_extra_system[]": {"eu", "us"},
				"size_extra_value[]":  {"", "10"},
			},
			want: service.ItemSize{Main: uk9, Extra: []service.Size{{System: service.SizeUS, Value: "10"}}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tt.form.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			assert.NoError(t, r.ParseForm())

			assert.Equal(t, tt.want, itemSizeFromForm(r))
		})
	}
}

func TestUnitSizeErrorMessage(t *testing.T) {
	t.Parallel()

	_, err := service.NormalizeSize("Tops", service.Size{System: service.SizeUK, Value: "9"})

	tests := []struct {
		name   string
		err    error
		want   string
		wantOK bool
	}{
		{name: "system not allowed", err: err, want: "Size system UK isn't used for Tops", wantOK: true},
		{name: "system not allowed bare", err: service.ErrSizeSystemNotAllowed, want: "That size system isn't used for this category", wantOK: true},
		{name: "value invalid", err: service.ErrSizeValueInvalid, want: "That size isn't valid for the chosen system. Other sizes can be up to 20 characters", wantOK: true},
		{name: "other too long", err: fmt.Errorf("%w: %w", service.ErrSizeValueInvalid, service.ErrOtherSizeTooLong), want: "Size text must be 20 characters or fewer", wantOK: true},
		{name: "too many extras", err: service.ErrTooManyExtraSizes, want: "Add up to 3 extra sizes", wantOK: true},
		{name: "extra without main", err: service.ErrExtraSizeWithoutMain, want: "Pick a main size before adding extra sizes", wantOK: true},
		{name: "fit invalid", err: service.ErrFitInvalid, want: "Fit must be runs small, true to size or runs large", wantOK: true},
		{name: "fit note too long", err: service.ErrFitNoteTooLong, want: "Fit notes must be at most 100 characters", wantOK: true},
		{name: "other error", err: assert.AnError, wantOK: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, ok := sizeErrorMessage(tt.err)
			assert.Equal(t, tt.wantOK, ok)
			assert.Equal(t, tt.want, got)
		})
	}
}
