package components

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/require"

	"gothreads/internal/service/carelabel"
)

func TestUnitCareIcon(t *testing.T) {
	for _, tt := range []struct {
		name        string
		instruction carelabel.Instruction
		icon        string
	}{
		{name: "high iron", instruction: carelabel.Instruction{Kind: "iron", Heat: "high"}, icon: "ironing-3"},
		{name: "low tumble", instruction: carelabel.Instruction{Kind: "tumble_dry", Heat: "low"}, icon: "wash-dry-1"},
		{name: "leather specialist", instruction: carelabel.Instruction{Kind: "leather_specialist"}, icon: "wash-leather"},
		{name: "unspecified tumble heat", instruction: carelabel.Instruction{Kind: "tumble_dry"}},
		{name: "unrecognised instruction", instruction: carelabel.Instruction{Kind: "other"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var got, want bytes.Buffer
			err := CareIcon(tt.instruction).Render(t.Context(), &got)
			require.NoError(t, err)

			if tt.icon == "" {
				require.Empty(t, got.String())
				return
			}
			require.NoError(t, Icon(tt.icon, "size-6 shrink-0").Render(t.Context(), &want))
			require.Contains(t, got.String(), `aria-hidden="true"`)
			require.Equal(t, want.String(), got.String())
		})
	}
}
