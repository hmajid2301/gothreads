package components_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/components"
)

func TestUnitCareNote(t *testing.T) {
	t.Parallel()

	resoled := time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name string
		care service.CareItem
		want string
	}{
		{name: "never repaired", care: service.CareItem{Wears: 48}, want: "48 wears, never repaired"},
		{name: "one wear", care: service.CareItem{Wears: 1}, want: "1 wear, never repaired"},
		{name: "since a repair", care: service.CareItem{Wears: 14, LastRepairOn: &resoled}, want: "14 wears since a repair in Mar 2026"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, components.CareNote(tt.care))
		})
	}
}
