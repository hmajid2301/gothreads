package achievements

import (
	"fmt"
	"slices"
	"strings"
)

var registry = map[Kind]Rule{}

func register(rules ...Rule) {
	for _, r := range rules {
		if _, dup := registry[r.Kind()]; dup {
			panic(fmt.Sprintf("achievement rule %s registered twice", r.Kind()))
		}
		registry[r.Kind()] = r
	}
}

func Rules() []Rule {
	rules := make([]Rule, 0, len(registry))
	for _, r := range registry {
		rules = append(rules, r)
	}
	slices.SortFunc(rules, func(a, b Rule) int { return strings.Compare(string(a.Kind()), string(b.Kind())) })
	return rules
}

func Kinds() []Kind {
	rules := Rules()
	kinds := make([]Kind, len(rules))
	for i, r := range rules {
		kinds[i] = r.Kind()
	}
	return kinds
}
