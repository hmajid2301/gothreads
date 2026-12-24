package service

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/require"
)

func TestUnitStylistTurnSweepsExpired(t *testing.T) {
	t.Parallel()

	now := time.Now()
	svc := NewStylistService(StylistServiceInput{Now: func() time.Time { return now }})

	first, err := svc.BeginTurn(t.Context(), uuid.Must(uuid.NewV7()), "first")
	require.NoError(t, err)

	now = now.Add(stylistTurnTTL + time.Minute)

	second, err := svc.BeginTurn(t.Context(), uuid.Must(uuid.NewV7()), "second")
	require.NoError(t, err)

	require.Len(t, svc.turns, 1, "expired turns must be evicted when a new turn begins")
	require.NotContains(t, svc.turns, first)
	require.Contains(t, svc.turns, second)
}
