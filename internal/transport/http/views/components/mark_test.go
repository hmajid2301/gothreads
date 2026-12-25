package components_test

import (
	"bytes"
	"regexp"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/transport/http/views/components"
)

func TestUnitMark(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		text string
		want string
	}{
		{name: "wraps text", text: "rules", want: "rules"},
		{name: "escapes", text: "<b>", want: "&lt;b&gt;"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			el := renderElement(t, components.Mark(tt.text), "mark")

			assert.ElementsMatch(t, []string{"mark-highlight", "bg-transparent", "px-1", "text-inherit"}, el.classes)
			assert.Equal(t, tt.want, el.inner)
		})
	}
}

func TestUnitEyebrow(t *testing.T) {
	t.Parallel()

	base := []string{"text-sm", "font-semibold", "tracking-wider", "uppercase"}

	tests := []struct {
		name    string
		text    string
		class   string
		want    string
		colour  string
		notWant string
	}{
		{name: "default colour", text: "Fitting room", want: "Fitting room", colour: "text-muted-foreground"},
		{name: "override colour", text: "Fitting room", class: "text-foreground", want: "Fitting room", colour: "text-foreground", notWant: "text-muted-foreground"},
		{name: "escapes", text: "<b>", want: "&lt;b&gt;", colour: "text-muted-foreground"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			el := renderElement(t, components.Eyebrow(tt.text, tt.class), "p")

			assert.Subset(t, el.classes, append(base, tt.colour))
			if tt.notWant != "" {
				assert.NotContains(t, el.classes, tt.notWant)
			}
			assert.Equal(t, tt.want, el.inner)
		})
	}
}

type renderedElement struct {
	attrs   string
	classes []string
	inner   string
}

func renderElement(t *testing.T, c templ.Component, tag string) renderedElement {
	t.Helper()

	var buf bytes.Buffer
	require.NoError(t, c.Render(t.Context(), &buf))

	re := regexp.MustCompile(`(?s)^\s*<` + tag + `\b([^>]*)>(.*)</` + tag + `>\s*$`)
	m := re.FindStringSubmatch(buf.String())
	require.NotNil(t, m, "expected a single <%s> element, got %q", tag, buf.String())

	cm := regexp.MustCompile(`class="([^"]*)"`).FindStringSubmatch(m[1])
	require.NotNil(t, cm, "expected a class attribute on <%s>", tag)

	return renderedElement{attrs: m[1], classes: strings.Fields(cm[1]), inner: strings.TrimSpace(m[2])}
}
