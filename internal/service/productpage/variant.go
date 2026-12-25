package productpage

import (
	"fmt"
	"net/url"
	"strings"
	"unicode"
)

type productImage struct {
	URL string
	Alt string
}

type imageRanking struct {
	variantImage string
	colour       string
	otherColours []string
}

func variantID(u *url.URL) string {
	id := strings.TrimSpace(u.Query().Get("variant"))
	if id == "" || strings.IndexFunc(id, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
		return ""
	}
	return id
}

func isColourOption(name string) bool {
	name = strings.TrimSpace(name)
	return strings.EqualFold(name, "colour") || strings.EqualFold(name, "color")
}

// Images that name the chosen colour come first; images naming another colour are dropped.
// An image naming both belongs to the colour with the more specific (longer) match.
func (r imageRanking) rank(images []productImage) []string {
	var matching, rest []string
	seen := map[string]bool{}
	add := func(list *[]string, u string) {
		if u = strings.TrimSpace(u); u != "" && !seen[u] {
			seen[u] = true
			*list = append(*list, u)
		}
	}
	add(&matching, r.variantImage)

	colours := append([]string{r.colour}, r.otherColours...)
	for _, img := range images {
		hay := slug(fmt.Sprintf("%s %s", imagePath(img.URL), img.Alt))
		best, owner := 0, -1
		for i, c := range colours {
			if score := colourScore(c, colours, hay); score > best {
				best, owner = score, i
			}
		}
		switch {
		case owner == 0:
			add(&matching, img.URL)
		case owner < 0:
			add(&rest, img.URL)
		}
	}
	out := append(matching, rest...)
	if len(out) == 0 {
		for _, img := range images {
			add(&out, img.URL)
		}
	}
	return out
}

// Scores how well hay names colour: the full slug scores its length; otherwise a word
// no other colour shares scores that word's length.
func colourScore(colour string, colours []string, hay string) int {
	s := strings.Trim(slug(colour), "-")
	if s == "" {
		return 0
	}
	if strings.Contains(hay, fmt.Sprintf("-%s-", s)) {
		return len(s)
	}
	best := 0
	for _, word := range strings.Split(s, "-") {
		if len(word) > best && !sharedWord(word, colour, colours) && strings.Contains(hay, fmt.Sprintf("-%s-", word)) {
			best = len(word)
		}
	}
	return best
}

func sharedWord(word, colour string, colours []string) bool {
	for _, c := range colours {
		if strings.EqualFold(c, colour) {
			continue
		}
		if strings.Contains(slug(c), fmt.Sprintf("-%s-", word)) {
			return true
		}
	}
	return false
}

func imagePath(raw string) string {
	if u, err := url.Parse(raw); err == nil {
		return u.Path
	}
	return raw
}

func slug(s string) string {
	var b strings.Builder
	b.WriteByte('-')
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else if !strings.HasSuffix(b.String(), "-") {
			b.WriteByte('-')
		}
	}
	if !strings.HasSuffix(b.String(), "-") {
		b.WriteByte('-')
	}
	return b.String()
}

func otherValues(values []string, chosen string) []string {
	var out []string
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" && !strings.EqualFold(v, chosen) {
			out = append(out, v)
		}
	}
	return out
}
