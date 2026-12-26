package service

import (
	"slices"
	"strings"
)

var NeverWashCategories = []string{"Shoes", "Accessories"}

var neverWashMaterialWords = []string{"leather", "suede", "nubuck"}

var imitationWords = []string{"faux", "vegan", "imitation", "synthetic", "pu "}

var mainMaterialParts = []string{"", "outer", "shell"}

type LaundryThresholdInput struct {
	Resolved  int
	Inherited bool
	Category  string
	Materials []Material
}

// Inherited means neither the item nor its category has a user-set threshold,
// so Resolved is the account-wide default.
func EffectiveLaundryThreshold(in LaundryThresholdInput) int {
	if in.Inherited && DefaultsToNeverWash(in.Category, in.Materials) {
		return NeverWashThreshold
	}
	return in.Resolved
}

func DefaultsToNeverWash(category string, materials []Material) bool {
	if slices.Contains(NeverWashCategories, category) {
		return true
	}
	return mainlyNeverWashMaterial(materials)
}

// Without percentages the first main-part material is taken as the main one,
// so a "Cotton, Leather" label is not read as a leather item.
func mainlyNeverWashMaterial(materials []Material) bool {
	var main []Material
	for _, m := range materials {
		if slices.Contains(mainMaterialParts, strings.ToLower(strings.TrimSpace(m.Part))) {
			main = append(main, m)
		}
	}
	if len(main) == 0 {
		return false
	}
	if !slices.ContainsFunc(main, func(m Material) bool { return m.Percent != nil }) {
		return isNeverWashMaterial(main[0].Name)
	}
	return slices.ContainsFunc(main, func(m Material) bool {
		return m.Percent != nil && *m.Percent >= 50 && isNeverWashMaterial(m.Name)
	})
}

func isNeverWashMaterial(name string) bool {
	name = strings.ToLower(name)
	if slices.ContainsFunc(imitationWords, func(word string) bool { return strings.Contains(name, word) }) {
		return false
	}
	return slices.ContainsFunc(neverWashMaterialWords, func(word string) bool { return strings.Contains(name, word) })
}

func (i Item) EffectiveLaundryThreshold(resolved int, inherited bool) int {
	return EffectiveLaundryThreshold(LaundryThresholdInput{Resolved: resolved, Inherited: inherited, Category: i.Category, Materials: i.Materials})
}
