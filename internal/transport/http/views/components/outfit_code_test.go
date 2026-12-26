package components_test

import (
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/transport/http/views/components"
)

func TestUnitOutfitCode(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		id   uuid.UUID
		want string
	}{
		{name: "upper cases the random tail", id: uuid.Must(uuid.FromString("0198a3bf-7f3a-7c21-9d4e-1a2b7f3a9c21")), want: "OUT-7F3A9C21"},
		{name: "keeps leading zeros", id: uuid.Must(uuid.FromString("0198a3bf-0000-7000-8000-00000000000a")), want: "OUT-0000000A"},
		{name: "nil id", id: uuid.Nil, want: "OUT-00000000"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, components.OutfitCode(tt.id))
		})
	}
}
