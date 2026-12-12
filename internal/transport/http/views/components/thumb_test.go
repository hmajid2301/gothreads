package components_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/transport/http/views/components"
)

func TestUnitThumb(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "proxied image", in: "/images/items/u/a.png", want: "/images/items/u/a.png?w=480"},
		{name: "empty", in: "", want: ""},
		{name: "external url", in: "https://cdn.example.com/a.jpg", want: "https://cdn.example.com/a.jpg"},
		{name: "already has a query", in: "/images/items/u/a.png?v=2", want: "/images/items/u/a.png?v=2"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, components.Thumb(tt.in))
		})
	}
}
