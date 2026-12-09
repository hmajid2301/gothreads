package productpage

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"

	"golang.org/x/net/html"

	"gothreads/internal/service"
)

// page is the raw metadata collected from one HTML document.
type page struct {
	jsonLD []string
	meta   map[string]string
	title  string
}

// parse reads the product details from an HTML document. JSON-LD Product data
// wins over meta tags, which win over <title>.
func parse(r io.Reader) (service.ProductDetails, error) {
	p, err := collect(r)
	if err != nil {
		return service.ProductDetails{}, err
	}

	var d service.ProductDetails
	for _, raw := range p.jsonLD {
		if product, ok := findProduct(raw); ok {
			d = fromJSONLD(product)
			break
		}
	}

	if d.Title == "" {
		d.Title = firstNonEmpty(p.meta["og:title"], p.meta["twitter:title"], p.title)
	}
	if d.Brand == "" {
		d.Brand = firstNonEmpty(p.meta["product:brand"], p.meta["og:brand"])
	}
	if d.Price == nil {
		d.Price = parseMoney(
			firstNonEmpty(p.meta["product:price:amount"], p.meta["og:price:amount"]),
			firstNonEmpty(p.meta["product:price:currency"], p.meta["og:price:currency"]),
		)
	}
	d.Title = strings.TrimSpace(d.Title)
	d.Brand = strings.TrimSpace(d.Brand)
	return d, nil
}

// collect walks the document once, keeping JSON-LD scripts, meta tags and the
// title. Meta keys are lower-cased property or name attributes; the first
// value for a key wins.
func collect(r io.Reader) (page, error) {
	p := page{meta: map[string]string{}}
	z := html.NewTokenizer(r)
	var inJSONLD, inTitle bool

	for {
		switch z.Next() {
		case html.ErrorToken:
			if err := z.Err(); err != io.EOF {
				return page{}, fmt.Errorf("failed to tokenize html: %w", err)
			}
			return p, nil
		case html.StartTagToken, html.SelfClosingTagToken:
			tok := z.Token()
			switch tok.Data {
			case "script":
				inJSONLD = strings.EqualFold(attr(tok, "type"), "application/ld+json")
			case "title":
				inTitle = p.title == ""
			case "meta":
				key := strings.ToLower(firstNonEmpty(attr(tok, "property"), attr(tok, "name")))
				if _, seen := p.meta[key]; key != "" && !seen {
					p.meta[key] = attr(tok, "content")
				}
			}
		case html.TextToken:
			switch {
			case inJSONLD:
				p.jsonLD = append(p.jsonLD, string(z.Text()))
			case inTitle:
				p.title = html.UnescapeString(string(z.Text()))
			}
		case html.EndTagToken:
			inJSONLD, inTitle = false, false
		}
	}
}

func attr(tok html.Token, name string) string {
	for _, a := range tok.Attr {
		if a.Key == name {
			return a.Val
		}
	}
	return ""
}

// findProduct returns the first object with @type Product in a JSON-LD
// document, looking through top-level arrays and @graph.
func findProduct(raw string) (map[string]any, bool) {
	var doc any
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return nil, false
	}
	return searchProduct(doc)
}

func searchProduct(v any) (map[string]any, bool) {
	switch t := v.(type) {
	case []any:
		for _, el := range t {
			if p, ok := searchProduct(el); ok {
				return p, true
			}
		}
	case map[string]any:
		if hasType(t["@type"], "Product") {
			return t, true
		}
		if graph, ok := t["@graph"]; ok {
			return searchProduct(graph)
		}
	}
	return nil, false
}

func hasType(v any, want string) bool {
	switch t := v.(type) {
	case string:
		return t == want
	case []any:
		for _, el := range t {
			if s, ok := el.(string); ok && s == want {
				return true
			}
		}
	}
	return false
}

func fromJSONLD(product map[string]any) service.ProductDetails {
	d := service.ProductDetails{Title: str(product["name"])}

	switch b := product["brand"].(type) {
	case string:
		d.Brand = b
	case map[string]any:
		d.Brand = str(b["name"])
	case []any:
		if len(b) > 0 {
			if m, ok := b[0].(map[string]any); ok {
				d.Brand = str(m["name"])
			} else {
				d.Brand = str(b[0])
			}
		}
	}

	offer := product["offers"]
	if list, ok := offer.([]any); ok && len(list) > 0 {
		offer = list[0]
	}
	if o, ok := offer.(map[string]any); ok {
		currency := str(o["priceCurrency"])
		d.Price = parseMoney(firstNonEmpty(str(o["price"]), str(o["lowPrice"])), currency)
		if d.Price == nil {
			if spec, ok := o["priceSpecification"].(map[string]any); ok {
				d.Price = parseMoney(str(spec["price"]), firstNonEmpty(str(spec["priceCurrency"]), currency))
			}
		}
	}
	return d
}

// str renders a JSON-LD scalar as a string; numbers keep their decimals.
func str(v any) string {
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	}
	return ""
}

// parseMoney turns "79.99", "1,299.00", "£79" or "79,99" plus an ISO currency
// code into Money. It returns nil when either part is missing or unreadable.
func parseMoney(amount, currency string) *service.Money {
	currency = strings.ToUpper(strings.TrimSpace(currency))
	if len(currency) != 3 {
		return nil
	}

	amount = strings.Map(func(r rune) rune {
		if (r >= '0' && r <= '9') || r == '.' || r == ',' {
			return r
		}
		return -1
	}, amount)
	if amount == "" {
		return nil
	}

	// A trailing ",dd" is a decimal comma (79,99 or 1.299,99); other commas
	// and dots before the last separator are thousands separators.
	if i := strings.LastIndexByte(amount, ','); i >= 0 && len(amount)-i-1 <= 2 && !strings.Contains(amount[i:], ".") {
		amount = strings.ReplaceAll(amount[:i], ".", "") + "." + amount[i+1:]
	}
	amount = strings.ReplaceAll(amount, ",", "")

	whole, frac, _ := strings.Cut(amount, ".")
	if whole == "" {
		whole = "0"
	}
	if len(frac) > 2 {
		frac = frac[:2]
	}
	minor, err := strconv.ParseInt(whole+(frac+"00")[:2], 10, 64)
	if err != nil || minor <= 0 {
		return nil
	}
	return &service.Money{Minor: minor, Currency: currency}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}
