package service_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
)

func TestUnitOutfitDay_Unconfirmed(t *testing.T) {
	t.Parallel()

	today := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name   string
		day    time.Time
		status service.OutfitDayStatus
		want   bool
	}{
		{name: "planned yesterday is not confirmed", day: today.AddDate(0, 0, -1), status: service.OutfitDayPlanned, want: true},
		{name: "planned today is still a plan", day: today, status: service.OutfitDayPlanned},
		{name: "planned tomorrow is still a plan", day: today.AddDate(0, 0, 1), status: service.OutfitDayPlanned},
		{name: "worn yesterday is confirmed", day: today.AddDate(0, 0, -1), status: service.OutfitDayWorn},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := service.OutfitDay{Day: tt.day, Status: tt.status}.Unconfirmed(today)

			assert.Equal(t, tt.want, got)
		})
	}
}
