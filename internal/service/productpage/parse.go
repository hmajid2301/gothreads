package productpage

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/net/html"

	"gothreads/internal/service"
)

type page struct {
	jsonLD []string
	meta   map[string]string
	title  string
	text   strings.Builder
}

type documentSource struct {
	base      *url.URL
	variantID string
	variant   shopifySelection
}

func parse(r io.Reader, base *url.URL) (service.ProductDetails, string, error) {
	raw, err := io.ReadAll(r)
	if err != nil {
		return service.ProductDetails{}, "", fmt.Errorf("failed to read product HTML: %w", err)
	}
	product, _, err := parseDocument(raw, documentSource{base: base, variantID: variantID(base)})
	return product.Details, product.Text, err
}

func parseDocument(raw []byte, source documentSource) (service.ProductPage, careEvidence, error) {
	p, err := collect(bytes.NewReader(raw))
	if err != nil {
		return service.ProductPage{}, careEvidence{}, err
	}

	var d service.ProductDetails
	var variantImage string
	for _, raw := range p.jsonLD {
		if product, ok := findProduct(raw); ok {
			d, variantImage = fromJSONLD(product, source.variantID)
			break
		}
	}

	if d.Title == "" {
		d.Title = firstNonEmpty(p.meta["og:title"], p.meta["twitter:title"], p.title)
	}
	if d.Brand == "" {
		d.Brand = firstNonEmpty(p.meta["product:brand"], p.meta["og:brand"])
	}
	if d.Description == "" {
		d.Description = firstNonEmpty(p.meta["og:description"], p.meta["description"], p.meta["twitter:description"])
	}
	if d.Price == nil {
		d.Price = parseMoney(
			firstNonEmpty(p.meta["product:price:amount"], p.meta["og:price:amount"]),
			firstNonEmpty(p.meta["product:price:currency"], p.meta["og:price:currency"]),
		)
	}
	d.ImageURLs = append(d.ImageURLs, imageURLsFromMeta(p.meta)...)

	d.Title = strings.TrimSpace(d.Title)
	d.Brand = strings.TrimSpace(d.Brand)
	d.Description = strings.TrimSpace(d.Description)
	d.Color = firstNonEmpty(source.variant.colour, d.Color)
	if featured := cleanImageURLs([]string{source.variant.featuredImage}, source.base); len(featured) > 0 {
		d.ImageURLs = append(featured, source.variant.gallery...)
	} else if gallery := cleanImageURLs(source.variant.gallery, source.base); len(gallery) > 0 {
		d.ImageURLs = append([]string{variantImage}, gallery...)
	}
	d.ImageURLs = cleanImageURLs(d.ImageURLs, source.base)
	evidence := readCareEvidence(raw)
	return service.ProductPage{Details: d, Text: summary(p, d, evidence)}, evidence, nil
}

func imageURLsFromMeta(meta map[string]string) []string {
	keys := []string{"og:image", "og:image:url", "og:image:secure_url", "twitter:image", "twitter:image:src"}
	var out []string
	for _, k := range keys {
		if v := strings.TrimSpace(meta[k]); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func cleanImageURLs(urls []string, base *url.URL) []string {
	seen := map[string]int{}
	var out []string
	for _, raw := range urls {
		raw = strings.TrimSpace(raw)
		ref, err := url.Parse(raw)
		if raw == "" || err != nil {
			continue
		}
		resolved := base.ResolveReference(ref)
		if resolved.Scheme != "http" && resolved.Scheme != "https" {
			continue
		}
		u := resolved.String()
		key := strings.TrimPrefix(u, fmt.Sprintf("%s:", resolved.Scheme))
		if i, ok := seen[key]; ok {
			if resolved.Scheme == "https" {
				out[i] = u
			}
			continue
		}
		seen[key] = len(out)
		out = append(out, u)
	}
	return out
}

func summary(p page, d service.ProductDetails, evidence careEvidence) string {
	var b strings.Builder
	if d.Title != "" {
		fmt.Fprintf(&b, "Title: %s\n", d.Title)
	}
	if d.Brand != "" {
		fmt.Fprintf(&b, "Brand: %s\n", d.Brand)
	}
	if d.Description != "" {
		fmt.Fprintf(&b, "Description: %s\n", d.Description)
	}
	if d.Price != nil {
		fmt.Fprintf(&b, "Price: %s %s\n", d.Price.Decimal(), d.Price.Currency)
	}
	if d.Color != "" {
		fmt.Fprintf(&b, "Colour: %s\n", d.Color)
	}
	if len(d.Materials) > 0 {
		fmt.Fprintf(&b, "Material: %s\n", service.FormatMaterials(d.Materials))
	}
	writeCareEvidence(&b, evidence)
	for _, u := range d.ImageURLs {
		fmt.Fprintf(&b, "Image: %s\n", u)
	}
	if body := strings.Join(strings.Fields(p.text.String()), " "); body != "" {
		fmt.Fprintf(&b, "Page text: %s\n", truncateText(body, 4000))
	}
	return strings.TrimSpace(b.String())
}

func writeCareEvidence(out *strings.Builder, evidence careEvidence) {
	if len(evidence.materials) > 0 {
		fmt.Fprintf(out, "Materials evidence:\n%s\n", truncateText(strings.Join(evidence.materials, "\n"), 3000))
	}
	if len(evidence.care) > 0 {
		fmt.Fprintf(out, "Care evidence:\n%s\n", truncateText(strings.Join(evidence.care, "\n"), 3000))
	}
}

func truncateText(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

func collect(r io.Reader) (page, error) {
	p := page{meta: map[string]string{}}
	z := html.NewTokenizer(r)
	var inJSONLD, inTitle, inScript, inStyle bool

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
				inScript = true
				inJSONLD = strings.EqualFold(attr(tok, "type"), "application/ld+json")
			case "style":
				inStyle = true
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
			case !inScript && !inStyle:
				p.text.WriteString(string(z.Text()))
				p.text.WriteByte(' ')
			}
		case html.EndTagToken:
			inJSONLD, inTitle, inScript, inStyle = false, false, false, false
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
		if hasType(t["@type"], "Product") || hasType(t["@type"], "ProductGroup") {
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

func fromJSONLD(product map[string]any, variant string) (service.ProductDetails, string) {
	var images []string
	var variantImage string
	variants, _ := product["hasVariant"].([]any)
	if chosen, ok := matchVariant(variants, variant); ok {
		images, variantImage = rankVariantImages(variantImageInput{product: product, chosen: chosen, variants: variants})
		for _, key := range []string{"offers", "color", "material"} {
			if v, ok := chosen[key]; ok && v != nil {
				product[key] = v
			}
		}
	} else if len(variants) > 0 {
		if first, ok := variants[0].(map[string]any); ok {
			for _, key := range []string{"offers", "image", "color", "material"} {
				if _, ok := product[key]; !ok {
					product[key] = first[key]
				}
			}
		}
	}
	if images == nil {
		images = imageURLsFromJSONLD(product["image"])
	}

	d := service.ProductDetails{
		Title:       str(product["name"]),
		Description: str(product["description"]),
		Category:    itemCategory(str(product["category"])),
		Color:       str(product["color"]),
		Materials:   service.ParseMaterials(strings.Join(strList(product["material"]), ", ")),
		ImageURLs:   images,
	}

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
	return d, variantImage
}

func itemCategory(category string) string {
	for _, c := range service.ItemCategories {
		if strings.EqualFold(c, category) {
			return c
		}
	}
	return ""
}

func matchVariant(variants []any, id string) (map[string]any, bool) {
	if id == "" {
		return nil, false
	}
	for _, el := range variants {
		v, ok := el.(map[string]any)
		if !ok {
			continue
		}
		if str(v["sku"]) == id || str(v["productID"]) == id {
			return v, true
		}
		links := []string{str(v["url"]), str(v["@id"])}
		offers := v["offers"]
		if o, ok := offers.(map[string]any); ok {
			offers = []any{o}
		}
		if list, ok := offers.([]any); ok {
			for _, o := range list {
				if m, ok := o.(map[string]any); ok {
					links = append(links, str(m["url"]))
				}
			}
		}
		for _, link := range links {
			if u, err := url.Parse(link); err == nil && link != "" && u.Query().Get("variant") == id {
				return v, true
			}
		}
	}
	return nil, false
}

type variantImageInput struct {
	product  map[string]any
	chosen   map[string]any
	variants []any
}

func rankVariantImages(input variantImageInput) ([]string, string) {
	var ranking imageRanking
	images := productImagesFromJSONLD(input.chosen["image"])
	if len(images) > 0 {
		ranking.variantImage = images[0].URL
		images = images[1:]
	}
	images = append(images, productImagesFromJSONLD(input.product["image"])...)

	ranking.colour = str(input.chosen["color"])
	if ranking.colour != "" {
		var colours []string
		for _, el := range input.variants {
			if v, ok := el.(map[string]any); ok {
				colours = append(colours, str(v["color"]))
			}
		}
		ranking.otherColours = otherValues(colours, ranking.colour)
	}
	return ranking.rank(images), ranking.variantImage
}

func imageURLsFromJSONLD(v any) []string {
	images := productImagesFromJSONLD(v)
	out := make([]string, 0, len(images))
	for _, img := range images {
		out = append(out, img.URL)
	}
	return out
}

func productImagesFromJSONLD(v any) []productImage {
	var out []productImage
	switch t := v.(type) {
	case string:
		out = append(out, productImage{URL: t})
	case []any:
		for _, el := range t {
			switch img := el.(type) {
			case string:
				out = append(out, productImage{URL: img})
			case map[string]any:
				out = append(out, productImage{URL: firstNonEmpty(str(img["url"]), str(img["contentUrl"])), Alt: imageAlt(img)})
			}
		}
	case map[string]any:
		if u := firstNonEmpty(str(t["url"]), str(t["contentUrl"])); u != "" {
			out = append(out, productImage{URL: u, Alt: imageAlt(t)})
		}
	}
	return out
}

func imageAlt(img map[string]any) string {
	return firstNonEmpty(str(img["name"]), str(img["caption"]), str(img["description"]))
}

func strList(v any) []string {
	switch t := v.(type) {
	case string:
		return []string{t}
	case []any:
		out := make([]string, 0, len(t))
		for _, el := range t {
			if s := str(el); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func str(v any) string {
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	}
	return ""
}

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
	minor, err := strconv.ParseInt(whole+(frac + "00")[:2], 10, 64)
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
