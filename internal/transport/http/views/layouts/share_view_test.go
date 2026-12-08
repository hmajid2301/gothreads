package layouts_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/transport/http/views/layouts"
)

func TestUnitShareView_URL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		view layouts.ShareView
		path string
		want string
	}{
		{name: "own pages unchanged", path: "/wardrobe", want: "/wardrobe"},
		{name: "share prefixes token", view: layouts.ShareView{Token: "tok"}, path: "/items/1", want: "/s/tok/items/1"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, tt.view.URL(tt.path))
		})
	}
}
