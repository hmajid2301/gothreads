package service_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
)

func TestUnitFitLevel(t *testing.T) {
	t.Parallel()

	tests := []struct {
		level service.FitLevel
		valid bool
		label string
		badge string
	}{
		{level: 0, valid: false, label: "", badge: "bg-surface"},
		{level: 1, valid: true, label: "Doesn't fit", badge: "bg-accent"},
		{level: 2, valid: true, label: "Fits badly", badge: "bg-accent"},
		{level: 3, valid: true, label: "Wearable", badge: "bg-highlight"},
		{level: 4, valid: true, label: "Fits well", badge: "bg-secondary"},
		{level: 5, valid: true, label: "Fits perfectly", badge: "bg-secondary"},
		{level: 6, valid: false, label: "", badge: "bg-surface"},
	}

	for _, tt := range tests {
		t.Run(tt.label, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.valid, tt.level.Valid())
			assert.Equal(t, tt.label, tt.level.Label())
			assert.Equal(t, tt.badge, tt.level.Badge())
		})
	}
	assert.Equal(t, []service.FitLevel{1, 2, 3, 4, 5}, service.FitLevels)
}

func TestUnitParseFitPose(t *testing.T) {
	t.Parallel()

	tests := []struct {
		in    string
		ok    bool
		label string
	}{
		{in: "front", ok: true, label: "Front"},
		{in: "arms_up", ok: true, label: "Arms up"},
		{in: "sitting", ok: true, label: "Sitting"},
		{in: "Arms up", ok: false},
		{in: "", ok: false},
	}

	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			t.Parallel()
			pose, ok := service.ParseFitPose(tt.in)
			assert.Equal(t, tt.ok, ok)
			if tt.ok {
				assert.Equal(t, tt.label, pose.Label())
			}
		})
	}
	assert.Equal(t, []service.FitPose{"front", "back", "side", "arms_up", "sitting"}, service.FitPoses)
}
