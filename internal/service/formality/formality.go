package formality

import "strings"

const (
	Casual      = "casual"
	SmartCasual = "smart_casual"
	Smart       = "smart"
	Formal      = "formal"
)

var Values = []string{Casual, SmartCasual, Smart, Formal}

var labels = map[string]string{
	Casual:      "Casual",
	SmartCasual: "Smart casual",
	Smart:       "Smart",
	Formal:      "Formal",
}

func Label(value string) string {
	return labels[value]
}

func Rank(value string) (int, bool) {
	for i, v := range Values {
		if v == value {
			return i, true
		}
	}
	return 0, false
}

func Parse(raw string) (string, bool) {
	key := strings.ToLower(strings.TrimSpace(raw))
	key = strings.Join(strings.FieldsFunc(key, func(r rune) bool { return r == ' ' || r == '-' || r == '_' }), "_")
	if _, ok := labels[key]; ok {
		return key, true
	}
	return "", false
}
