package service_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
)

func TestUnitLaundryAtLimit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		laundry service.Laundry
		want    bool
	}{
		{name: "under threshold", laundry: service.Laundry{WearsSinceWash: 1, Threshold: 2}, want: false},
		{name: "at threshold", laundry: service.Laundry{WearsSinceWash: 2, Threshold: 2}, want: true},
		{name: "over threshold", laundry: service.Laundry{WearsSinceWash: 3, Threshold: 2}, want: true},
		{name: "never-wash threshold", laundry: service.Laundry{WearsSinceWash: 9, Threshold: service.NeverWashThreshold}, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, tt.laundry.AtLimit())
		})
	}
}
