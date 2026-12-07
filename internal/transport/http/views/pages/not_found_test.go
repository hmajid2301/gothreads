package pages_test

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/transport/http/views/pages"
)

func TestUnitNotFound(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		want string
	}{
		{name: "shows tangled gopher", want: `src="/static/img/gopher/not-found.svg"`},
		{name: "has heading", want: "Lost a thread"},
		{name: "links home", want: `href="/"`},
	}

	var buf bytes.Buffer
	require.NoError(t, pages.NotFound().Render(t.Context(), &buf))
	html := buf.String()

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Contains(t, html, tt.want)
		})
	}
}
