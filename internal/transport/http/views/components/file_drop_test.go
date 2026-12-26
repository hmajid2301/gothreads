package components

import (
	"bytes"
	"testing"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/require"
)

func TestUnitFileDrop(t *testing.T) {
	for _, tc := range []struct {
		name       string
		autoSubmit bool
	}{
		{name: "manual"},
		{name: "automatic", autoSubmit: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := FileDropInput{
				Name: "archive", Accept: ".zip", Label: "Drop a ZIP here",
				Hint: "Review before importing", AutoSubmit: tc.autoSubmit,
				Attrs: templ.Attributes{"hx-post": "/import"},
			}
			ctx := templ.WithChildren(t.Context(), templ.Raw(`<button type="submit">Review</button>`))
			var out bytes.Buffer

			require.NoError(t, FileDrop(in).Render(ctx, &out))

			for _, fragment := range []string{`<label`, `type="file"`, `name="archive"`, `accept=".zip"`, `hx-post="/import"`, `hx-encoding="multipart/form-data"`, "Drop a ZIP here", "Review before importing", `<button type="submit">Review</button>`} {
				require.Contains(t, out.String(), fragment)
			}
			if tc.autoSubmit {
				require.Contains(t, out.String(), `hx-trigger="change"`)
			} else {
				require.NotContains(t, out.String(), `hx-trigger=`)
			}
		})
	}
}
