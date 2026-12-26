package components_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/transport/http/views/components"
)

func TestUnitMatchJumps(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		jumps []components.Jump
		query string
		want  []string
	}{
		{name: "label prefix", jumps: components.JumpPages, query: "rep", want: []string{"Repairs"}},
		{name: "case insensitive", jumps: components.JumpPages, query: "REP", want: []string{"Repairs"}},
		{name: "alias", jumps: components.JumpPages, query: "tailor", want: []string{"Repairs"}},
		{name: "alias prefix", jumps: components.JumpPages, query: "measure", want: []string{"Sizes"}},
		{name: "alias wash", jumps: components.JumpPages, query: "wash", want: []string{"Laundry"}},
		{name: "alias wants", jumps: components.JumpPages, query: "wants", want: []string{"Wishlist"}},
		{name: "clean-out by label", jumps: components.JumpPages, query: "clean", want: []string{"Clean-out"}},
		{name: "alias declutter", jumps: components.JumpPages, query: "declutter", want: []string{"Clean-out"}},
		{name: "alias stats", jumps: components.JumpPages, query: "stats", want: []string{"Insights"}},
		{name: "taste by label word", jumps: components.JumpPages, query: "taste", want: []string{"Your taste"}},
		{name: "alias preferences", jumps: components.JumpPages, query: "prefer", want: []string{"Your taste"}},
		{name: "substring", jumps: components.JumpPages, query: "lect", want: []string{"Collections"}},
		{name: "prefix ranks before substring", jumps: components.JumpPages, query: "s", want: []string{"Sizes", "Sharing", "Settings", "Insights"}},
		{name: "trims spaces", jumps: components.JumpPages, query: "  trips ", want: []string{"Trips"}},
		{name: "no match", jumps: components.JumpPages, query: "oxford shirt", want: nil},
		{name: "empty query", jumps: components.JumpPages, query: "", want: nil},
		{name: "action", jumps: components.JumpActions, query: "repair", want: []string{"Log a repair"}},
		{name: "action word prefix", jumps: components.JumpActions, query: "outfit", want: []string{"New outfit"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := components.MatchJumps(tt.jumps, tt.query)

			var labels []string
			for _, j := range got {
				labels = append(labels, j.Label)
			}
			assert.Equal(t, tt.want, labels)
		})
	}
}
