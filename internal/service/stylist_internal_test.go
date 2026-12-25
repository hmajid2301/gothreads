package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUnitStylistWeatherSummary(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		forecast map[string]Weather
		want     string
	}{
		{name: "metric", forecast: map[string]Weather{"2026-12-24": {Code: 0, TempMin: 5, TempMax: 12, PrecipChance: 10}}, want: "2026-12-24: Clear 5–12°C (10% rain)\n"},
		{name: "imperial", forecast: map[string]Weather{"2026-12-24": {Code: 0, TempMin: 5, TempMax: 12, PrecipChance: 10, Units: UnitsImperial}}, want: "2026-12-24: Clear 41–54°F (10% rain)\n"},
		{
			name: "sorted by day",
			forecast: map[string]Weather{
				"2026-12-25": {Code: 61, TempMin: 3, TempMax: 7, PrecipChance: 80},
				"2026-12-24": {Code: 0, TempMin: 5, TempMax: 12},
			},
			want: "2026-12-24: Clear 5–12°C (0% rain)\n2026-12-25: Rain 3–7°C (80% rain)\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, weatherSummary(tt.forecast))
		})
	}
}

func TestUnitStylistTurnSweepsExpired(t *testing.T) {
	t.Parallel()

	now := time.Now()
	store := &fakeStylistStore{}
	svc := NewStylistService(StylistServiceInput{Store: store, Now: func() time.Time { return now }})

	first, err := svc.BeginTurn(t.Context(), BeginTurnInput{UserID: uuid.Must(uuid.NewV7()), Message: "first"})
	require.NoError(t, err)

	now = now.Add(stylistTurnTTL + time.Minute)

	second, err := svc.BeginTurn(t.Context(), BeginTurnInput{UserID: uuid.Must(uuid.NewV7()), Message: "second"})
	require.NoError(t, err)

	require.Len(t, svc.turns, 1, "expired turns must be evicted when a new turn begins")
	require.NotContains(t, svc.turns, first.ID)
	require.Contains(t, svc.turns, second.ID)
}

func TestUnitConversationTitle(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		message string
		want    string
	}{
		{name: "short message is kept", message: "What should I wear today?", want: "What should I wear today?"},
		{name: "whitespace is collapsed", message: "  dress\n me   up ", want: "dress me up"},
		{
			name:    "long message is cut on a word boundary",
			message: "What should I wear to a job interview at a design studio on Thursday afternoon?",
			want:    "What should I wear to a job interview at a design studio on…",
		},
		{
			name:    "trailing punctuation is dropped before the ellipsis",
			message: "Plan me a weekend of outfits for a wedding, brunch, a long walk, and a gallery opening",
			want:    "Plan me a weekend of outfits for a wedding, brunch, a long…",
		},
		{
			name:    "a single long word is cut hard",
			message: strings.Repeat("a", 70),
			want:    strings.Repeat("a", 60) + "…",
		},
		{
			name:    "multibyte runes are not split",
			message: strings.Repeat("é", 61),
			want:    strings.Repeat("é", 60) + "…",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, conversationTitle(tt.message))
		})
	}
}

type fakeStylistStore struct {
	StylistStore
}

func (fakeStylistStore) CreateConversation(context.Context, uuid.UUID, string) (StylistConversation, error) {
	return StylistConversation{ID: uuid.Must(uuid.NewV7())}, nil
}

func (fakeStylistStore) AddMessage(context.Context, AddStylistMessageInput) (StylistMessage, error) {
	return StylistMessage{ID: uuid.Must(uuid.NewV7())}, nil
}
