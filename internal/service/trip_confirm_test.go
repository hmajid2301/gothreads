package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUnitTripConfirmName(t *testing.T) {
	for _, tc := range []struct{ name, title, want string }{
		{"My look", "Dinner", "My look"},
		{"", "Dinner", "Dinner"},
		{"", "", "Trip look"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			require.Equal(t, tc.want, TripConfirmName(tc.name, tc.title))
		})
	}
}
