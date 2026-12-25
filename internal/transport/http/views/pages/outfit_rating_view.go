package pages

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

const ratingSummaryMaxRunes = 160

var sentenceAbbreviations = []string{"mr", "mrs", "ms", "dr", "st", "vs", "etc", "approx"}

type scoreChipInput struct {
	Label string
	Score *int
	AI    bool
}

func (in scoreChipInput) class() string {
	base := "border-border flex h-10 min-w-12 shrink-0 items-center justify-center rounded-xl border-2 px-2 leading-none shadow-sm"
	switch {
	case in.Score == nil:
		return base + " bg-surface text-muted-foreground"
	case in.AI:
		return base + " bg-primary text-ink"
	default:
		return base + " bg-secondary text-ink"
	}
}

type ratingSectionInput struct {
	ID    string
	Title string
	Flag  string
	Open  bool
}

func (in ratingSectionInput) toggle() string {
	return fmt.Sprintf("%s = !%s", in.Flag, in.Flag)
}

func (in ratingSectionInput) ariaExpanded() string {
	return fmt.Sprintf("%s.toString()", in.Flag)
}

func (in ratingSectionInput) chevron() string {
	return fmt.Sprintf("%s && 'rotate-90'", in.Flag)
}

func ratingAccordionState(reviewOpen bool) string {
	return fmt.Sprintf("{ showReview: %t, showStrengths: false, showImprovements: false }", reviewOpen)
}

func firstSentence(text string) string {
	words := strings.Fields(text)
	for i, w := range words[:max(len(words)-1, 0)] {
		last := w[len(w)-1]
		if last != '.' && last != '!' && last != '?' {
			continue
		}
		if last == '.' && isAbbreviation(strings.TrimSuffix(w, ".")) {
			continue
		}
		return truncateWords(strings.Join(words[:i+1], " "), ratingSummaryMaxRunes)
	}
	return truncateWords(strings.Join(words, " "), ratingSummaryMaxRunes)
}

func isAbbreviation(word string) bool {
	word = strings.ToLower(strings.TrimLeft(word, "(\"'"))
	return utf8.RuneCountInString(word) == 1 || strings.Contains(word, ".") || slices.Contains(sentenceAbbreviations, word)
}

func truncateWords(s string, limit int) string {
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	cut := string([]rune(s)[:limit])
	if i := strings.LastIndex(cut, " "); i > 0 {
		cut = cut[:i]
	}
	return fmt.Sprintf("%s…", strings.TrimRight(cut, " ,;:—-"))
}

var harmonySchemeLabels = map[string]string{
	"neutral":             "Neutral",
	"monochrome":          "Monochrome",
	"analogous":           "Analogous",
	"complementary":       "Complementary",
	"split_complementary": "Split-complementary",
	"triadic":             "Triadic",
	"none":                "No clear scheme",
}

func harmonySchemeLabel(scheme string) string {
	if label, ok := harmonySchemeLabels[scheme]; ok {
		return label
	}
	return harmonySchemeLabels["none"]
}
