package productpage

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"golang.org/x/net/html"
)

type careEvidence struct {
	materials       []string
	care            []string
	materialControl bool
	careControl     bool
	guideLink       string
	productName     string
}

func (e careEvidence) missing() bool {
	return (e.materialControl && len(e.materials) == 0) || (e.careControl && len(e.care) == 0)
}

func readCareEvidence(raw []byte) careEvidence {
	doc, err := html.Parse(bytes.NewReader(raw))
	if err != nil {
		return careEvidence{}
	}
	var out careEvidence
	var controls []*html.Node
	panels := map[string]*html.Node{}
	labelled := map[string]*html.Node{}
	var flight strings.Builder
	walkProduct(doc, func(n *html.Node) {
		switch n.Data {
		case "script":
			if n.FirstChild == nil {
				return
			}
			call := strings.TrimSpace(n.FirstChild.Data)
			encoded, ok := strings.CutPrefix(call, "self.__next_f.push(")
			if !ok {
				return
			}
			encoded = strings.TrimSuffix(strings.TrimSuffix(encoded, ";"), ")")
			var chunk []json.RawMessage
			if json.Unmarshal([]byte(encoded), &chunk) == nil && len(chunk) == 2 && string(chunk[0]) == "1" {
				var s string
				if json.Unmarshal(chunk[1], &s) == nil {
					flight.WriteString(s)
				}
			}
		case "h1":
			if out.productName == "" {
				out.productName = nodeText(n)
			}
		}
		switch n.Data {
		case "button", "summary", "h2", "h3", "h4":
			controls = append(controls, n)
		default:
			if nodeAttr(n, "role") == "tab" {
				controls = append(controls, n)
			}
		}
		if id := nodeAttr(n, "id"); id != "" {
			panels[id] = n
		}
		if nodeAttr(n, "role") == "region" || nodeAttr(n, "role") == "tabpanel" {
			if id := nodeAttr(n, "aria-labelledby"); id != "" {
				labelled[id] = n
			}
		}
	})
	for _, n := range controls {
		section := careSection(nodeText(n))
		if section == "" {
			continue
		}
		panel := panels[nodeAttr(n, "aria-controls")]
		if panel == nil {
			panel = labelled[nodeAttr(n, "id")]
		}
		if panel == nil && n.Data == "summary" && n.Parent.Data == "details" {
			panel = n.Parent
		}
		var text []string
		if panel != nil {
			if s := nodeText(panel); s != "" && careSection(s) == "" {
				text = strings.Split(s, "\n")
			}
		} else if n.Data == "h2" || n.Data == "h3" || n.Data == "h4" {
			for sibling := n.NextSibling; sibling != nil; sibling = sibling.NextSibling {
				if sibling.Type != html.ElementNode {
					continue
				}
				if sibling.Data != "p" && sibling.Data != "ul" && sibling.Data != "ol" && sibling.Data != "div" && sibling.Data != "table" && sibling.Data != "dl" {
					break
				}
				if s := nodeText(sibling); s != "" {
					text = append(text, strings.Split(s, "\n")...)
				}
			}
		}
		switch section {
		case "materials":
			out.materialControl = true
			if len(out.materials) == 0 {
				out.materials = text
			}
		case "care":
			out.careControl = true
			if out.guideLink == "" && panel != nil {
				out.guideLink = matchedGuide(panel, out.productName)
			}
			if len(out.care) == 0 {
				out.care = text
			}
		}
	}
	embedded := embeddedCareEvidence(flight.String(), out.productName)
	if len(out.materials) == 0 {
		out.materials = embedded.materials
	}
	if len(out.care) == 0 {
		out.care = embedded.care
	}
	return out
}

func matchedGuide(panel *html.Node, product string) string {
	var link string
	walkProduct(panel, func(n *html.Node) {
		if n.Data == "a" && guideTitleMatches(nodeText(n), product) && link == "" {
			link = nodeAttr(n, "href")
		}
	})
	return link
}

func guideTitleMatches(title, product string) bool {
	name := strings.ToLower(product)
	if name == "" {
		return false
	}
	title = strings.ToLower(title)
	return title == fmt.Sprintf("%s care guide", name) || title == fmt.Sprintf("care guide for %s", name)
}

func careSection(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "material", "materials", "fabric", "composition", "fabric & composition", "fabric composition", "material composition", "materials & sustainability":
		return "materials"
	case "care", "care instructions", "washing instructions", "washing & care", "product care", "wash care":
		return "care"
	}
	return ""
}

func walkProduct(n *html.Node, visit func(*html.Node)) {
	if n.Type == html.ElementNode {
		switch n.Data {
		case "nav", "aside", "footer", "style", "template":
			return
		}
		for _, attr := range []string{"id", "data-testid", "class"} {
			label := strings.ToLower(nodeAttr(n, attr))
			if strings.Contains(label, "recommendation") || strings.Contains(label, "related-products") || strings.Contains(label, "shop-the-look") {
				return
			}
		}
		visit(n)
	}
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		walkProduct(child, visit)
	}
}

func nodeAttr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func nodeText(root *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		switch n.Type {
		case html.TextNode:
			b.WriteString(n.Data)
			b.WriteByte(' ')
		case html.ElementNode:
			switch n.Data {
			case "script", "style", "template", "svg":
				return
			case "summary", "a":
				if n != root {
					return
				}
			case "img":
				b.WriteString(nodeAttr(n, "alt"))
				b.WriteByte(' ')
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
		switch n.Data {
		case "li", "p", "br", "tr", "summary":
			b.WriteByte('\n')
		}
	}
	walk(root)
	lines := strings.Split(b.String(), "\n")
	out := lines[:0]
	for _, s := range lines {
		if s = strings.Join(strings.Fields(s), " "); s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, "\n")
}

var (
	careProductObject       = regexp.MustCompile(`\{\s*"(?:models|productName|primaryCollectionId)"\s*:`)
	careCollectionReference = regexp.MustCompile(`"primaryCollection"\s*:\s*\{\s*"_id"\s*:\s*"([a-zA-Z0-9-]+)"\s*,\s*"productType"\s*:\s*"[^"\\]*"\s*\}\s*,\s*"primaryCollectionProductType"\s*:\s*"[^"\\]*"\s*,\s*"primaryCollectionTitle"\s*:\s*("(?:[^"\\]|\\.)*")`)
)

type careProduct struct {
	ProductName           string
	PrimaryCollectionID   string `json:"primaryCollectionId"`
	CollectionComposition struct {
		GarmentParts []struct {
			GarmentPart struct {
				Name string `json:"garmentPartName"`
			}
			Materials []struct {
				Name       string `json:"materialName"`
				Percentage *int
			}
		}
	}
	Care map[string]struct {
		CareInstructions []struct{ Instruction string }
	}
}

func embeddedCareEvidence(flight, name string) careEvidence {
	if name == "" {
		return careEvidence{}
	}
	var collection string
	for _, match := range careCollectionReference.FindAllStringSubmatch(flight, -1) {
		var title string
		if json.Unmarshal([]byte(match[2]), &title) == nil && strings.EqualFold(title, name) {
			if collection != "" && collection != match[1] {
				return careEvidence{}
			}
			collection = match[1]
		}
	}
	var out careEvidence
	for _, match := range careProductObject.FindAllStringIndex(flight, 128) {
		var product careProduct
		if json.NewDecoder(strings.NewReader(flight[match[0]:])).Decode(&product) != nil {
			continue
		}
		if !strings.EqualFold(product.ProductName, name) && (collection == "" || collection != product.PrimaryCollectionID) {
			continue
		}
		found := product.evidence()
		if len(found.materials) == 0 && len(found.care) == 0 {
			continue
		}
		if len(out.materials) != 0 || len(out.care) != 0 {
			return careEvidence{}
		}
		out = found
	}
	return out
}

func (p careProduct) evidence() careEvidence {
	var out careEvidence
	for _, part := range p.CollectionComposition.GarmentParts {
		for _, material := range part.Materials {
			name := strings.TrimSpace(material.Name)
			if name == "" {
				continue
			}
			if material.Percentage != nil {
				name = fmt.Sprintf("%d%% %s", *material.Percentage, name)
			}
			if label := strings.TrimSpace(part.GarmentPart.Name); label != "" {
				name = fmt.Sprintf("%s: %s", label, name)
			}
			out.materials = append(out.materials, name)
		}
	}
	for _, category := range []string{"washing", "bleaching", "drying", "ironing", "professionalCare", "dryCleaning"} {
		for _, row := range p.Care[category].CareInstructions {
			if text := strings.TrimSpace(row.Instruction); text != "" {
				out.care = append(out.care, text)
			}
		}
	}
	return out
}
