package productpage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"golang.org/x/net/html"

	"gothreads/internal/service"
)

const (
	maxChartRunes      = 3000
	maxSizeGuidePages  = 2
	headingLookbehind  = 200
	sizeGuideLinkLimit = 50
)

var (
	sizeGuideWords = regexp.MustCompile(`(?i)size[\s_-]*(guide|chart)|sizing|fit[\s_-]*guide|measurements|how to measure`)
	sizeLetterOrCm = regexp.MustCompile(`(?i)\b(XXS|XS|S|M|L|XL|XXL|XXXL)\b|\d{2,3}\s?(cm|in)\b|\d{2,3}\s?-\s?\d{2,3}`)
)

type anchor struct {
	href string
	text string
}

type chartScan struct {
	chart string
	links []anchor
}

func (c *Client) FindSizeChart(ctx context.Context, rawURL string) (service.ProductPage, string, error) {
	u, err := parseURL(rawURL)
	if err != nil {
		return service.ProductPage{}, "", err
	}
	raw, final, err := c.fetchHTML(ctx, u)
	if err != nil {
		var status statusError
		if errors.As(err, &status) {
			if fallback, oerr := c.fetchOEmbed(ctx, u); oerr == nil {
				return fallback, "", nil
			}
		}
		return service.ProductPage{}, "", err
	}

	details, text, err := parse(bytes.NewReader(raw), final)
	if err != nil {
		return service.ProductPage{}, "", fmt.Errorf("failed to parse product page: %w: %w", service.ErrProductPageUnavailable, err)
	}
	page := service.ProductPage{Details: details, Text: text}

	scan := chartFromHTML(bytes.NewReader(raw))
	if scan.chart != "" {
		return page, scan.chart, nil
	}
	for _, guide := range sizeGuideLinks(final, scan.links) {
		body, _, err := c.fetchHTML(ctx, guide)
		if err != nil {
			continue
		}
		if chart := chartFromHTML(bytes.NewReader(body)).chart; chart != "" {
			return page, chart, nil
		}
	}
	return page, "", nil
}

func (c *Client) fetchHTML(ctx context.Context, u *url.URL) ([]byte, *url.URL, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to build product page request: %w", err)
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	req.Header.Set("Accept-Language", "en-GB,en;q=0.9")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || isTimeout(err) {
			return nil, nil, fmt.Errorf("failed to fetch product page: %w: %w: %w", service.ErrProductPageUnavailable, service.ErrProductPageTimeout, err)
		}
		return nil, nil, fmt.Errorf("failed to fetch product page: %w: %w", service.ErrProductPageUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("failed to fetch product page: %w: %w: %w", service.ErrProductPageUnavailable, statusReason(resp.StatusCode), statusError(resp.StatusCode))
	}
	if ct := resp.Header.Get("Content-Type"); ct != "" && !strings.Contains(ct, "html") {
		return nil, nil, fmt.Errorf("failed to fetch product page: %w: content type %q", service.ErrProductPageUnavailable, ct)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxPageBytes))
	if err != nil {
		return nil, nil, fmt.Errorf("failed to read product page: %w: %w", service.ErrProductPageUnavailable, err)
	}
	return body, resp.Request.URL, nil
}

type tableBuild struct {
	heading string
	caption string
	rows    [][]string
	row     []string
	cell    strings.Builder
	inCell  bool
}

func chartFromHTML(r io.Reader) chartScan {
	var (
		scan                     chartScan
		recent                   strings.Builder
		tables                   []*tableBuild
		charts                   []string
		inScript, inStyle, inCap bool
		link                     *anchor
	)
	z := html.NewTokenizer(r)
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break
		}
		tok := z.Token()
		switch tt {
		case html.StartTagToken, html.SelfClosingTagToken:
			switch tok.Data {
			case "script":
				inScript = true
			case "style":
				inStyle = true
			case "table":
				tables = append(tables, &tableBuild{heading: tail(recent.String(), headingLookbehind)})
			case "caption":
				inCap = true
			case "tr":
				if t := top(tables); t != nil {
					t.row = nil
				}
			case "td", "th":
				if t := top(tables); t != nil {
					t.inCell = true
					t.cell.Reset()
				}
			case "a":
				if len(scan.links) < sizeGuideLinkLimit {
					link = &anchor{href: attr(tok, "href")}
				}
			}
		case html.EndTagToken:
			switch tok.Data {
			case "script":
				inScript = false
			case "style":
				inStyle = false
			case "caption":
				inCap = false
			case "td", "th":
				if t := top(tables); t != nil && t.inCell {
					t.row = append(t.row, strings.Join(strings.Fields(t.cell.String()), " "))
					t.inCell = false
				}
			case "tr":
				if t := top(tables); t != nil && len(t.row) > 0 {
					t.rows = append(t.rows, t.row)
					t.row = nil
				}
			case "table":
				if t := top(tables); t != nil {
					tables = tables[:len(tables)-1]
					if chart := t.render(); chart != "" {
						charts = append(charts, chart)
					}
				}
			case "a":
				if link != nil {
					link.text = strings.TrimSpace(link.text)
					scan.links = append(scan.links, *link)
					link = nil
				}
			}
		case html.TextToken:
			if inScript || inStyle {
				continue
			}
			text := string(tok.Data)
			if link != nil {
				link.text += text
			}
			t := top(tables)
			switch {
			case t != nil && inCap:
				t.caption += text
			case t != nil && t.inCell:
				t.cell.WriteString(text)
			default:
				recent.WriteString(text)
				recent.WriteByte(' ')
			}
		}
	}
	scan.chart = truncateText(strings.Join(charts, "\n\n"), maxChartRunes)
	return scan
}

func (t *tableBuild) render() string {
	caption := strings.Join(strings.Fields(t.caption), " ")
	if len(t.rows) == 0 || !sizeGuideWords.MatchString(t.heading+" "+caption) {
		return ""
	}
	var cells, sized int
	lines := make([]string, 0, len(t.rows)+1)
	if caption != "" {
		lines = append(lines, caption)
	}
	for _, row := range t.rows {
		for _, c := range row {
			cells++
			if sizeLetterOrCm.MatchString(c) {
				sized++
			}
		}
		lines = append(lines, strings.Join(row, " | "))
	}
	if sized == 0 || cells == 0 {
		return ""
	}
	return strings.Join(lines, "\n")
}

func top(tables []*tableBuild) *tableBuild {
	if len(tables) == 0 {
		return nil
	}
	return tables[len(tables)-1]
}

func tail(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[len(r)-n:])
}

func sizeGuideLinks(base *url.URL, links []anchor) []*url.URL {
	seen := map[string]bool{}
	var out []*url.URL
	for _, l := range links {
		if !sizeGuideWords.MatchString(l.text) && !sizeGuideWords.MatchString(l.href) {
			continue
		}
		ref, err := url.Parse(strings.TrimSpace(l.href))
		if err != nil {
			continue
		}
		u := base.ResolveReference(ref)
		u.Fragment = ""
		if (u.Scheme != "http" && u.Scheme != "https") || u.Host != base.Host || seen[u.String()] {
			continue
		}
		seen[u.String()] = true
		out = append(out, u)
		if len(out) == maxSizeGuidePages {
			break
		}
	}
	return out
}
