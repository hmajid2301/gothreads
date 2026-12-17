package service

import "github.com/gofrs/uuid/v5"

var fitRuleNamespace = uuid.Must(uuid.FromString("6f1d3c2e-8a4b-4f0e-9b7a-2c5d8e1f0a37"))

var DefaultFitRules = buildDefaultFitRules(map[string][][2]string{
	"Outerwear": {
		{"Shoulders", "Seam sits on the shoulder bone"},
		{"Sleeves", "Cuff ends at the wrist bone"},
		{"Hem", "Hem sits at the waistband"},
		{"Chest", "Closes without pulling"},
		{"Room to layer", "Fits over a knit or hoodie"},
	},
	"Tops": {
		{"Shoulders", "Seam sits on the shoulder bone"},
		{"Sleeves", "Sleeves end where they should, without bunching"},
		{"Chest", "No pulling across the chest or buttons"},
		{"Length", "Hem covers the waistband with arms raised"},
	},
	"Bottoms": {
		{"Waist", "Sits at the waist without a belt or gaping"},
		{"Seat", "No pulling or sagging across the seat"},
		{"Thighs", "Room to sit without strain"},
		{"Length", "Hem breaks where you want it on the shoe"},
	},
	"Dresses": {
		{"Shoulders", "Straps or seams sit flat on the shoulders"},
		{"Bust", "No gaping or pulling at the bust"},
		{"Waist", "Waistline sits at your natural waist"},
		{"Length", "Hem falls where you want it when sitting and standing"},
	},
	"Shoes": {
		{"Length", "About a thumb's width past the longest toe"},
		{"Width", "No pinching across the widest part of the foot"},
		{"Heel", "Heel doesn't slip when walking"},
	},
	"Accessories": {
		{"Size", "Sits comfortably without pressing or sliding"},
		{"Proportion", "Looks in proportion to your frame"},
		{"Comfort", "Can wear it all day without adjusting"},
	},
})

func buildDefaultFitRules(src map[string][][2]string) map[string][]FitRule {
	out := make(map[string][]FitRule, len(src))
	for category, rules := range src {
		list := make([]FitRule, len(rules))
		for i, r := range rules {
			list[i] = FitRule{
				ID:       uuid.NewV5(fitRuleNamespace, category+"/"+r[0]),
				Category: category,
				Position: i,
				Name:     r[0],
				Rule:     r[1],
				BuiltIn:  true,
			}
		}
		out[category] = list
	}
	return out
}

func defaultFitRules(category string) []FitRule {
	rules := DefaultFitRules[category]
	out := make([]FitRule, len(rules))
	copy(out, rules)
	return out
}
