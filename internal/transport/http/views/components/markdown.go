package components

import (
	"bytes"
	"context"
	"fmt"
	"html"
	"io"
	"strings"

	"github.com/a-h/templ"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/renderer"
	goldhtml "github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/util"
)

// Goldmark stays in safe mode (no WithUnsafe); chatRenderer narrows the output further to
// paragraphs, emphasis, lists, inline code and line breaks. Links and images keep only their text.
var markdown = goldmark.New(
	goldmark.WithRenderer(renderer.NewRenderer(renderer.WithNodeRenderers(
		util.Prioritized(goldhtml.NewRenderer(goldhtml.WithHardWraps()), 1000),
		util.Prioritized(chatRenderer{}, 100),
	))),
)

func Markdown(text string) templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		var buf bytes.Buffer
		if err := markdown.Convert([]byte(text), &buf); err != nil {
			return fmt.Errorf("failed to render markdown: %w", err)
		}
		return templ.Raw(buf.String()).Render(ctx, w)
	})
}

type chatRenderer struct{}

func (chatRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindHeading, renderHeading)
	reg.Register(ast.KindCodeBlock, renderCodeBlock)
	reg.Register(ast.KindFencedCodeBlock, renderCodeBlock)
	reg.Register(ast.KindAutoLink, renderAutoLink)
	reg.Register(ast.KindLink, renderChildrenOnly)
	reg.Register(ast.KindImage, renderChildrenOnly)
	reg.Register(ast.KindBlockquote, renderChildrenOnly)
	reg.Register(ast.KindHTMLBlock, renderNothing)
	reg.Register(ast.KindRawHTML, renderNothing)
	reg.Register(ast.KindThematicBreak, renderNothing)
}

func renderHeading(w util.BufWriter, _ []byte, _ ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		_, _ = w.WriteString("<p><strong>")
	} else {
		_, _ = w.WriteString("</strong></p>\n")
	}
	return ast.WalkContinue, nil
}

func renderCodeBlock(w util.BufWriter, source []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	lines := make([]string, 0, n.Lines().Len())
	for i := range n.Lines().Len() {
		line := n.Lines().At(i)
		lines = append(lines, html.EscapeString(strings.TrimRight(string(line.Value(source)), "\r\n")))
	}
	_, _ = fmt.Fprintf(w, "<p>%s</p>\n", strings.Join(lines, "<br>\n"))
	return ast.WalkSkipChildren, nil
}

func renderAutoLink(w util.BufWriter, source []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		_, _ = w.WriteString(html.EscapeString(string(n.(*ast.AutoLink).Label(source))))
	}
	return ast.WalkSkipChildren, nil
}

func renderChildrenOnly(util.BufWriter, []byte, ast.Node, bool) (ast.WalkStatus, error) {
	return ast.WalkContinue, nil
}

func renderNothing(util.BufWriter, []byte, ast.Node, bool) (ast.WalkStatus, error) {
	return ast.WalkSkipChildren, nil
}
