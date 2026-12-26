package layouts

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/transport/http/views/components"
)

func TestUnitSearchJumpsMatchMoreMenu(t *testing.T) {
	t.Parallel()

	for _, group := range moreGroups {
		for _, d := range group.destinations {
			t.Run(d.label, func(t *testing.T) {
				t.Parallel()

				i := slices.IndexFunc(components.JumpPages, func(j components.Jump) bool { return j.Label == d.label })
				require.GreaterOrEqual(t, i, 0, "More destination missing from search jumps")

				jump := components.JumpPages[i]
				assert.Equal(t, d.href, jump.Href)
				assert.Equal(t, d.icon, jump.Icon)
				assert.Equal(t, d.blurb, jump.Blurb)
			})
		}
	}
}
