package service

import (
	"fmt"
	"slices"
	"strings"
)

type UsualSizeQuery struct {
	Category string
	Brand    string
}

func UsualSize(mine []MySize, in UsualSizeQuery) (Size, bool) {
	if in.Category == "" {
		return Size{}, false
	}
	brand, general := matchingSizes(mine, in)
	if len(brand) == 1 {
		return brand[0].Size, true
	}
	if len(brand) == 0 && len(general) > 0 {
		return general[0].Size, true
	}
	return Size{}, false
}

func UsualSizesText(mine []MySize, in UsualSizeQuery) string {
	if in.Category == "" {
		return ""
	}
	brand, general := matchingSizes(mine, in)

	var parts []string
	if len(brand) > 0 {
		parts = append(parts, fmt.Sprintf("%s in %s", joinSizes(brand), brand[0].Brand))
	}
	switch {
	case len(general) == 1:
		parts = append(parts, fmt.Sprintf("%s in %s", general[0].Size.String(), strings.ToLower(in.Category)))
	case len(general) > 1:
		var names []string
		byName := map[string][]MySize{}
		for _, m := range general {
			name := sizeGroupName(m)
			if _, ok := byName[name]; !ok {
				names = append(names, name)
			}
			byName[name] = append(byName[name], m)
		}
		for _, name := range names {
			parts = append(parts, fmt.Sprintf("%s in %s", joinSizes(byName[name]), name))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return fmt.Sprintf("You're usually %s", strings.Join(parts, ", "))
}

func matchingSizes(mine []MySize, in UsualSizeQuery) (brand, general []MySize) {
	want := strings.TrimSpace(in.Brand)
	for _, m := range mine {
		if m.Category != in.Category {
			continue
		}
		switch {
		case m.Brand == "":
			general = append(general, m)
		case want != "" && strings.EqualFold(strings.TrimSpace(m.Brand), want):
			brand = append(brand, m)
		}
	}
	systems := CategorySizeSystems[in.Category]
	slices.SortStableFunc(general, func(a, b MySize) int {
		return systemRank(systems, a.Size.System) - systemRank(systems, b.Size.System)
	})
	return brand, general
}

func systemRank(systems []SizeSystem, s SizeSystem) int {
	if i := slices.Index(systems, s); i >= 0 {
		return i
	}
	return len(systems)
}

func sizeGroupName(m MySize) string {
	for _, def := range sizeRowDefs {
		if def.category == m.Category && def.system == m.Size.System {
			return strings.ToLower(def.label)
		}
	}
	return strings.ToLower(m.Category)
}

func joinSizes(entries []MySize) string {
	sizes := make([]Size, 0, len(entries))
	for _, e := range entries {
		sizes = append(sizes, e.Size)
	}
	SortSizes(sizes)
	labels := make([]string, 0, len(sizes))
	for _, s := range sizes {
		labels = append(labels, s.String())
	}
	return strings.Join(labels, " or ")
}
