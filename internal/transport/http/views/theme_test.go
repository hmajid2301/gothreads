package views_test

import (
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUnitThemeTokens(t *testing.T) {
	t.Parallel()

	css := readThemeCSS(t)
	templates := readTemplates(t)
	maps.Copy(templates, readStaticPages(t))

	tests := []struct {
		name  string
		check func(file string, lineNo int, line string) []string
	}{
		{
			name: "no undefined colour tokens",
			check: func(_ string, _ int, line string) []string {
				var bad []string
				for _, m := range tokenUsageRe.FindAllStringSubmatch(line, -1) {
					prefix, name := m[1], m[2]
					if isBuiltinUtility(prefix, name) || isCustomUtility(css, prefix, name) {
						continue
					}
					ns := "color"
					if prefix == "shadow" {
						ns = "shadow"
					}
					if !strings.Contains(css, fmt.Sprintf("--%s-%s:", ns, name)) {
						bad = append(bad, fmt.Sprintf("%s-%s", prefix, name))
					}
				}
				return bad
			},
		},
		{
			name: "no arbitrary values",
			check: func(_ string, _ int, line string) []string {
				return arbitraryValueRe.FindAllString(line, -1)
			},
		},
		{
			name: "no inline style colours",
			check: func(_ string, _ int, line string) []string {
				return inlineStyleRe.FindAllString(line, -1)
			},
		},
		{
			name: "no ink on neutral surfaces",
			check: func(_ string, _ int, line string) []string {
				bad := inkMisuseRe.FindAllString(line, -1)
				for _, classes := range classLists(line) {
					if neutralBgRe.MatchString(classes) && inkRe.MatchString(classes) {
						bad = append(bad, classes)
					}
				}
				return bad
			},
		},
		{
			name: "no raw palette colours",
			check: func(_ string, _ int, line string) []string {
				return rawPaletteRe.FindAllString(line, -1)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var problems []string
			for file, content := range templates {
				for i, line := range strings.Split(content, "\n") {
					if strings.HasPrefix(strings.TrimSpace(line), "//") {
						continue
					}
					for _, p := range tt.check(file, i+1, line) {
						problems = append(problems, fmt.Sprintf("%s:%d %s", file, i+1, p))
					}
				}
			}
			assert.Empty(t, problems)
		})
	}

	t.Run("contrast pairings stay above the WCAG minimums", func(t *testing.T) {
		t.Parallel()

		sources := readViewGoFiles(t)
		maps.Copy(sources, templates)

		for _, tt := range contrastChecks {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()

				var problems []string
				for file, content := range sources {
					if tt.files != nil && !tt.files[file] {
						continue
					}
					for i, line := range strings.Split(content, "\n") {
						if strings.HasPrefix(strings.TrimSpace(line), "//") {
							continue
						}
						for _, classes := range classLists(line) {
							if tt.bad(classes) && !contrastExceptionFor(file, classes) {
								problems = append(problems, fmt.Sprintf("%s:%d %s", file, i+1, classes))
							}
						}
					}
				}
				assert.Empty(t, problems)
			})
		}
	})

	t.Run("neutral surfaces inside ink text set their own colour", func(t *testing.T) {
		t.Parallel()

		var problems []string
		for file, content := range templates {
			for _, p := range inheritedInkOnNeutral(css, content) {
				problems = append(problems, fmt.Sprintf("%s: %s", file, p))
			}
		}
		assert.Empty(t, problems)
	})

	t.Run("ink text on pastels", func(t *testing.T) {
		t.Parallel()

		var problems []string
		for file, content := range templates {
			for _, attr := range classAttrRe.FindAllString(content, -1) {
				if pastelBgRe.MatchString(attr) && lightTextRe.MatchString(attr) {
					problems = append(problems, fmt.Sprintf("%s: %s", file, attr))
				}
			}
		}
		assert.Empty(t, problems)
	})
}

var (
	tokenUsageRe = regexp.MustCompile(
		`(?:^|[\s"'{:!])(bg|text|border(?:-[trblxy])?|ring|outline|from|via|to|fill|stroke|divide|placeholder|shadow)-([a-z0-9][a-z0-9-]*)(?:/\d+)?\b`,
	)
	arbitraryValueRe = regexp.MustCompile(`[a-z][a-z0-9:-]*-\[[^\]]+\]`)
	inlineStyleRe    = regexp.MustCompile(`style="[^"]*(?:shadow|color)[^"]*"`)
	rawPaletteRe     = regexp.MustCompile(`\b(?:red|green|blue|yellow)-\d{2,3}\b`)
	classAttrRe      = regexp.MustCompile(`class=(?:"[^"]*"|\{[^}]*\})`)
	pastelBgRe       = regexp.MustCompile(`(?:^|[\s"])bg-(?:primary|accent|secondary|info|highlight|cat-[a-z]+)(?:-light)?(?:/\d+)?(?:[\s"]|$)`)
	lightTextRe      = regexp.MustCompile(`(?:^|[\s"])text-(?:foreground|white)(?:/\d+)?(?:[\s"]|$)`)
	// ink stays plum in dark mode, so it is unreadable on card, surface and background.
	neutralBgRe     = regexp.MustCompile(`(?:^|[\s"'])bg-(?:card|surface|background)(?:[\s"']|$)`)
	inkRe           = regexp.MustCompile(`(?:^|[\s"'])(?:text|ring)-ink(?:[\s"']|$)`)
	inkMisuseRe     = regexp.MustCompile(`hover:text-ink\b|\bbg-ink text-background\b`)
	doubleQuoteRe   = regexp.MustCompile(`"[^"]*"`)
	customUtilityRe = regexp.MustCompile(`(?m)^@utility ([a-z][a-z0-9-]*?)(-\*)? \{`)
	singleQuoteRe   = regexp.MustCompile(`'[^']*'`)

	builtinNames = map[string]bool{
		"white": true, "black": true, "transparent": true, "current": true, "inherit": true,
		"left": true, "right": true, "center": true, "justify": true, "start": true, "end": true,
		"dashed": true, "dotted": true, "solid": true, "none": true, "double": true,
		"t": true, "b": true, "l": true, "r": true, "x": true, "y": true,
		"ellipsis": true, "clip": true, "wrap": true, "nowrap": true, "balance": true, "pretty": true,
		"cover": true, "contain": true, "offset": true,
	}
	svgAttributes       = map[string]bool{"width": true, "linecap": true, "linejoin": true, "dasharray": true, "dashoffset": true, "anchor": true}
	builtinPatterns     = regexp.MustCompile(
		`^(?:\d+|\d*xs|sm|md|lg|\d*xl|base|gradient-to-[a-z]+|opacity-\d+|offset-\d+|inset)$`,
	)
)

func TestUnitInheritedInkOnNeutral(t *testing.T) {
	t.Parallel()

	css := readThemeCSS(t)
	tests := []struct {
		name string
		html string
		bad  bool
	}{
		{
			name: "old duplicate banner chip inherits ink on a card",
			html: `<div class="border-border bg-highlight text-ink rounded-card"><ul><li><a href={ templ.SafeURL(u) } class="border-border bg-card flex items-center gap-2 text-xs font-semibold">{ name }</a></li></ul></div>`,
			bad:  true,
		},
		{
			name: "chip that sets its own text colour",
			html: `<div class="bg-highlight text-ink"><a class="bg-card text-foreground text-xs">x</a></div>`,
		},
		{
			name: "a nearer foreground resets the ink",
			html: `<div class="bg-highlight text-ink"><div class="text-foreground"><span class="bg-surface">x</span></div></div>`,
		},
		{
			name: "void elements and quoted angle brackets do not break nesting",
			html: `<div class="bg-highlight text-ink"><img src="a.png" class="h-4"/><input x-show="n > 1" class="bg-card text-foreground"/></div><p class="bg-card">ok</p>`,
		},
		{
			name: "a closed ink block no longer applies",
			html: `<div class="bg-highlight text-ink"></div><p class="bg-card">ok</p>`,
		},
		{
			name: "a dark-mode text colour fixes the only theme where ink fails",
			html: `<div class="bg-highlight text-ink"><span class="bg-card dark:text-foreground">x</span></div>`,
		},
		{
			name: "a hover or breakpoint text colour does not count as setting one",
			html: `<div class="bg-highlight text-ink"><span class="bg-card hover:text-foreground md:text-foreground">x</span></div>`,
			bad:  true,
		},
		{
			name: "an alpine class binding before the static class is not read as the class",
			html: `<div class="bg-highlight text-ink"><span :class="open && 'text-foreground'" class="bg-card">x</span></div>`,
			bad:  true,
		},
		{
			name: "known gap: a child component lives in another file and is not seen",
			html: `<div class="bg-highlight text-ink">@components.Chip()</div>`,
		},
		{
			name: "known gap: classes from a Go helper are not seen",
			html: `<div class="bg-highlight text-ink"><span class={ chipClass() }>x</span></div>`,
		},
		{
			name: "known gap: a class expression is read only up to its first closing brace",
			html: `<div class="bg-highlight text-ink"><span class={ chip(Opts{Big: true}), "bg-card" }>x</span></div>`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := inheritedInkOnNeutral(css, tt.html)

			assert.Equal(t, tt.bad, len(got) > 0, got)
		})
	}
}

var (
	tagRe      = regexp.MustCompile(`<(/?)([a-zA-Z][a-zA-Z0-9-]*)((?:[^>"'{]|"[^"]*"|'[^']*'|\{[^}]*\})*?)(/?)>`)
	classValRe = regexp.MustCompile(`(?:^|\s)class=("[^"]*"|\{[^}]*\})`)
	textUseRe  = regexp.MustCompile(`(?:^|[\s"'{])((?:[a-z0-9-]+:)*)text-([a-z][a-z0-9-]*)`)
	voidTags   = map[string]bool{"img": true, "input": true, "br": true, "hr": true, "meta": true, "link": true, "source": true, "area": true, "col": true, "wbr": true}
)

func inheritedInkOnNeutral(css, content string) []string {
	type frame struct {
		tag string
		ink bool
	}
	var stack []frame
	var problems []string
	for _, m := range tagRe.FindAllStringSubmatch(content, -1) {
		closing, tag, attrs, selfClosing := m[1] == "/", strings.ToLower(m[2]), m[3], m[4] == "/"
		if closing {
			for i := len(stack) - 1; i >= 0; i-- {
				if stack[i].tag == tag {
					stack = stack[:i]
					break
				}
			}
			continue
		}
		inherited := len(stack) > 0 && stack[len(stack)-1].ink
		classes := ""
		if c := classValRe.FindStringSubmatch(attrs); c != nil {
			classes = c[1]
		}
		colour, ink := textColour(css, classes)
		if !colour && inherited && !voidTags[tag] && neutralBgRe.MatchString(strings.Trim(classes, `{}`)) {
			problems = append(problems, classes)
		}
		if !colour {
			ink = inherited
		}
		if !selfClosing && !voidTags[tag] {
			stack = append(stack, frame{tag: tag, ink: ink})
		}
	}
	return problems
}

func textColour(css, classes string) (set, ink bool) {
	for _, m := range textUseRe.FindAllStringSubmatch(classes, -1) {
		variant, name := m[1], m[2]
		if variant != "" && variant != "dark:" {
			continue
		}
		if name == "white" || name == "black" || strings.Contains(css, fmt.Sprintf("--color-%s:", name)) {
			set = true
			ink = ink || (variant == "" && name == "ink")
		}
	}
	return set, ink
}

func classLists(line string) []string {
	var out []string
	for _, s := range doubleQuoteRe.FindAllString(line, -1) {
		if inner := singleQuoteRe.FindAllString(s, -1); len(inner) > 0 {
			out = append(out, inner...)
			continue
		}
		out = append(out, s)
	}
	return out
}

func isCustomUtility(css, prefix, name string) bool {
	for _, m := range customUtilityRe.FindAllStringSubmatch(css, -1) {
		utility, functional := m[1], m[2] != ""
		full := fmt.Sprintf("%s-%s", prefix, name)
		if full == utility || (functional && strings.HasPrefix(full, fmt.Sprintf("%s-", utility))) {
			return true
		}
	}
	return false
}

func isBuiltinUtility(_ string, name string) bool {
	return builtinNames[name] || svgAttributes[name] || builtinPatterns.MatchString(name)
}

func TestUnitDarkModeIsQuiet(t *testing.T) {
	t.Parallel()

	css := []byte(readThemeCSS(t))
	darkBlock := regexp.MustCompile(`(?s)\[data-theme="dark"\] \{(.*?)\n\}`).FindStringSubmatch(string(css))
	require.Len(t, darkBlock, 2)
	templates := readTemplates(t)

	tests := []struct {
		name string
		ok   bool
	}{
		{name: "dark shadow is not sherbet orange", ok: !strings.Contains(darkBlock[1], "--color-shadow: #FF9A4D")},
		{name: "tilted cards keep one shadow colour", ok: !regexp.MustCompile(`\.card-tilt[^{]*\{\s*--color-shadow`).Match(css)},
		{name: "dark variant follows data-theme", ok: strings.Contains(string(css), "@custom-variant dark (&:where([data-theme=dark], [data-theme=dark] *));")},
		{name: "item card photos dim in dark mode", ok: strings.Contains(templates["components/item_thumb.templ"], "dark:brightness-90")},
		{name: "item tiles dim in dark mode", ok: strings.Contains(templates["components/item_tiles.templ"], "dark:brightness-90")},
		{name: "item gallery photos dim in dark mode", ok: strings.Count(templates["pages/item_gallery.templ"], "dark:brightness-90") >= 3},
		{name: "default focus ring does not use plum ink", ok: regexp.MustCompile(`:focus-visible \{\s*outline: 3px solid var\(--color-primary-strong\);`).Match(css)},
		{name: "placeholders use the muted token", ok: regexp.MustCompile(`::placeholder \{\s*color: var\(--color-muted-foreground\);`).Match(css)},
		{name: "dark photo backdrop is light", ok: strings.Contains(darkBlock[1], "--color-photo: #EDE6EF")},
		{name: "item card cut-outs sit on the photo backdrop", ok: strings.Contains(templates["components/item_thumb.templ"], "PhotoBackdrop(PhotoBackdropInput{")},
		{name: "item tile cut-outs sit on the photo backdrop", ok: strings.Contains(templates["components/item_tiles.templ"], "PhotoBackdrop(PhotoBackdropInput{")},
		{name: "outfit layout cut-outs sit on the item backdrop", ok: strings.Contains(templates["components/outfit_layout.templ"], "ItemBackdrop(item)")},
		{name: "shared outfit cut-outs sit on the photo backdrop", ok: strings.Count(templates["pages/shared_outfit.templ"], "bg-photo") >= 3},
		{name: "item gallery cut-outs sit on the photo backdrop", ok: strings.Count(templates["pages/item_gallery.templ"], "bg-photo") >= 3},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.True(t, tt.ok)
		})
	}
}

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok)
	return filepath.Join(filepath.Dir(file), "..", "..", "..", "..")
}

func readThemeCSS(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repoRoot(t), "static", "css", "input.css"))
	require.NoError(t, err)
	return string(b)
}

func readTemplates(t *testing.T) map[string]string {
	t.Helper()
	root := filepath.Join(repoRoot(t), "internal", "transport", "http", "views")
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".templ") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("failed to read %s: %w", path, err)
		}
		rel, _ := filepath.Rel(root, path)
		out[rel] = string(b)
		return nil
	})
	require.NoError(t, err)
	require.NotEmpty(t, out)
	return out
}

func readViewGoFiles(t *testing.T) map[string]string {
	t.Helper()
	root := filepath.Join(repoRoot(t), "internal", "transport", "http", "views")
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_templ.go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("failed to read %s: %w", path, err)
		}
		rel, _ := filepath.Rel(root, path)
		out[rel] = string(b)
		return nil
	})
	require.NoError(t, err)
	return out
}

func readStaticPages(t *testing.T) map[string]string {
	t.Helper()
	root := repoRoot(t)
	paths, err := filepath.Glob(filepath.Join(root, "static", "*.html"))
	require.NoError(t, err)
	require.NotEmpty(t, paths)
	out := map[string]string{}
	for _, path := range paths {
		b, err := os.ReadFile(path)
		require.NoError(t, err)
		rel, _ := filepath.Rel(root, path)
		out[rel] = string(b)
	}
	return out
}

type contrastCheck struct {
	name  string
	files map[string]bool
	bad   func(classes string) bool
}

type contrastException struct {
	file    string
	classes string
	reason  string
}

var contrastChecks = []contrastCheck{
	{
		name:  "chip counts keep at least 80% opacity",
		files: map[string]bool{"components/filter_chip.templ": true, "components/segmented_tabs.templ": true, "pages/wardrobe_rail.templ": true, "pages/outfits.templ": true},
		bad: func(classes string) bool {
			return hasUtility(classes, "tabular-nums") && slices.ContainsFunc(lightTokens(classes), func(u string) bool {
				return dimOpacityRe.MatchString(u)
			})
		},
	},
	{
		name: "light focus indicators use primary-strong, not primary",
		bad: func(classes string) bool {
			return hasFocusUtility(classes, "ring-primary") || hasFocusUtility(classes, "outline-primary")
		},
	},
	{
		name: "ink focus indicators are inset so they never sit on the dark page",
		bad: func(classes string) bool {
			return (hasFocusUtility(classes, "ring-ink") || hasFocusUtility(classes, "outline-ink")) && !isInsetFocus(classes)
		},
	},
	{
		name: "inset orange focus indicators never sit on a pastel",
		bad: func(classes string) bool {
			orange := hasFocusUtility(classes, "ring-primary-strong") || hasFocusUtility(classes, "outline-primary-strong")
			return orange && isInsetFocus(classes) && pastelBgRe.MatchString(classes)
		},
	},
	{
		name: "orange text uses primary-strong in light mode",
		bad: func(classes string) bool {
			return slices.ContainsFunc(lightTokens(classes), func(u string) bool { return lightPrimaryTextRe.MatchString(u) })
		},
	},
	{
		name: "primary-strong text only sits on white cards",
		bad: func(classes string) bool {
			if !hasUtility(classes, "text-primary-strong") || hasUtility(classes, "animate-spin") {
				return false
			}
			return creamSurfaceRe.MatchString(classes) || !hasUtility(classes, "bg-card")
		},
	},
}

var contrastExceptions = []contrastException{
	{file: "pages/outfits.templ", classes: `"text-primary-strong mr-1"`, reason: "favourite star on the white outfit card, 4.60:1"},
	{file: "pages/calendar_pane.templ", classes: "hover:text-primary-strong", reason: "outfit name hover inside the white day-pane card, 4.60:1"},
	{file: "pages/outfit_ai_events.templ", classes: `"text-primary-strong"`, reason: "aria-hidden list arrows on the white AI card, graphics need 3:1"},
}

var (
	dimOpacityRe       = regexp.MustCompile(`^opacity-[1-7]\d$`)
	lightPrimaryTextRe = regexp.MustCompile(`^text-primary(?:/\d+)?$`)
	creamSurfaceRe     = regexp.MustCompile(`(?:^|[\s"'])bg-(?:background|surface|primary-light)(?:[\s"']|$)`)
)

func contrastExceptionFor(file, classes string) bool {
	return slices.ContainsFunc(contrastExceptions, func(e contrastException) bool {
		return e.file == file && strings.Contains(classes, e.classes)
	})
}

func lightTokens(classes string) []string {
	var out []string
	for _, tok := range strings.Fields(strings.Trim(classes, `"'`)) {
		if strings.Contains(tok, "dark:") {
			continue
		}
		out = append(out, tok[strings.LastIndex(tok, ":")+1:])
	}
	return out
}

func hasUtility(classes, utility string) bool {
	return slices.Contains(lightTokens(classes), utility)
}

func hasFocusUtility(classes, utility string) bool {
	for _, tok := range strings.Fields(strings.Trim(classes, `"'`)) {
		i := strings.LastIndex(tok, ":")
		if i > 0 && strings.Contains(tok[:i], "focus") && !strings.Contains(tok[:i], "dark:") && tok[i+1:] == utility {
			return true
		}
	}
	return false
}

func isInsetFocus(classes string) bool {
	for _, tok := range strings.Fields(strings.Trim(classes, `"'`)) {
		i := strings.LastIndex(tok, ":")
		if i > 0 && strings.Contains(tok[:i], "focus") && (strings.HasPrefix(tok[i+1:], "-outline-offset-") || tok[i+1:] == "ring-inset") {
			return true
		}
	}
	return false
}
