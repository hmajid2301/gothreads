package components

import (
	"context"
	"fmt"
	"io"

	"github.com/a-h/templ"

	"gothreads/internal/transport/http/views/components/icons"
)

const defaultIconClass = "h-4 w-4 shrink-0"

func Icon(name, class string) templ.Component {
	return templ.ComponentFunc(func(_ context.Context, w io.Writer) error {
		body, ok := icons.Body(name)
		if !ok {
			return nil
		}
		if class == "" {
			class = defaultIconClass
		}
		_, err := fmt.Fprintf(w, `<svg class="%s" aria-hidden="true" focusable="false" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none">%s</svg>`, templ.EscapeString(class), body)
		if err != nil {
			return fmt.Errorf("failed to render icon %s: %w", name, err)
		}
		return nil
	})
}

func HasIcon(name string) bool {
	_, ok := icons.Body(name)
	return ok
}

func CategoryIcon(category string) string {
	switch category {
	case "Tops":
		return "tops"
	case "Bottoms":
		return "bottoms"
	case "Shoes":
		return "shoes"
	case "Outerwear":
		return "outerwear"
	case "Accessories":
		return "accessories"
	case "Dresses":
		return "dresses"
	default:
		return "basket"
	}
}
