package handlers

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
)

func TestUnitSafeReturnTo(t *testing.T) {
	t.Parallel()

	id := uuid.Must(uuid.NewV7())
	editPath := fmt.Sprintf("/outfits/%s/edit", id)

	tests := []struct {
		name   string
		raw    string
		want   string
		wantOK bool
	}{
		{name: "outfit edit path", raw: editPath, want: editPath, wantOK: true},
		{name: "upper case uuid is canonicalised", raw: fmt.Sprintf("/outfits/%s/edit", strings.ToUpper(id.String())), want: editPath, wantOK: true},
		{name: "empty", raw: ""},
		{name: "absolute url", raw: "https://evil.example"},
		{name: "absolute url with outfit path", raw: fmt.Sprintf("https://evil.example%s", editPath)},
		{name: "protocol relative", raw: "//evil.example"},
		{name: "protocol relative with outfit path", raw: fmt.Sprintf("//evil.example%s", editPath)},
		{name: "backslash host", raw: fmt.Sprintf("/\\evil.example%s", editPath)},
		{name: "backslash in path", raw: fmt.Sprintf("/outfits\\%s/edit", id)},
		{name: "not a uuid", raw: "/outfits/not-a-uuid/edit"},
		{name: "braced uuid", raw: fmt.Sprintf("/outfits/{%s}/edit", id)},
		{name: "dot dot segments", raw: fmt.Sprintf("/outfits/%s/../../admin", id)},
		{name: "dot dot before edit", raw: fmt.Sprintf("/outfits/x/../%s/edit", id)},
		{name: "item path", raw: fmt.Sprintf("/items/%s", id)},
		{name: "outfit view path", raw: fmt.Sprintf("/outfits/%s", id)},
		{name: "trailing slash", raw: editPath + "/"},
		{name: "trailing segment", raw: editPath + "/extra"},
		{name: "query", raw: editPath + "?x=1"},
		{name: "empty query", raw: editPath + "?"},
		{name: "fragment", raw: editPath + "#top"},
		{name: "encoded slash", raw: fmt.Sprintf("/outfits%%2F%s/edit", id)},
		{name: "relative path", raw: fmt.Sprintf("outfits/%s/edit", id)},
		{name: "javascript scheme", raw: "javascript:alert(1)"},
		{name: "double slash in path", raw: fmt.Sprintf("/outfits//%s/edit", id)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, ok := safeReturnTo(tt.raw)
			assert.Equal(t, tt.wantOK, ok)
			assert.Equal(t, tt.want, got)
		})
	}
}
