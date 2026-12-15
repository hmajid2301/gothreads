package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	MaxMaterials          = 10
	MaxMaterialNameLength = 50
	MaxMaterialPartLength = 30
)

var (
	ErrTooManyMaterials       = errors.New("too many materials")
	ErrMaterialNameMissing    = errors.New("material name missing")
	ErrMaterialNameTooLong    = errors.New("material name too long")
	ErrMaterialPercentInvalid = errors.New("material percent out of range")
	ErrMaterialDuplicate      = errors.New("duplicate material")
	ErrMaterialsOver100       = errors.New("material percentages over 100")
	ErrMaterialPartTooLong    = errors.New("material part name too long")
)

var CommonMaterials = sortedMaterials(
	"Cotton", "Organic cotton", "Linen", "Hemp", "Jute", "Ramie",
	"Wool", "Merino wool", "Lambswool", "Cashmere", "Alpaca", "Mohair", "Angora", "Camel hair", "Silk", "Down", "Feathers",
	"Leather", "Cowhide leather", "Lambskin leather", "Goatskin leather", "Suede", "Nubuck", "Patent leather", "Shearling", "Fur", "Faux leather", "Faux fur",
	"Viscose", "Rayon", "Modal", "Lyocell", "Cupro", "Acetate", "Triacetate",
	"Polyester", "Recycled polyester", "Nylon", "Polyamide", "Recycled nylon", "Elastane", "Acrylic", "Polypropylene", "Polyurethane", "PVC",
	"Denim", "Corduroy", "Velvet", "Velour", "Jersey", "Fleece", "Tweed", "Twill", "Canvas", "Chambray", "Satin", "Chiffon", "Lace", "Mesh", "Gore-Tex",
)

var CommonMaterialParts = []string{"Outer", "Inner", "Lining", "Shell", "Sleeves", "Filling", "Collar", "Cuffs", "Hood", "Trims"}

type Material struct {
	Name    string `json:"name"`
	Percent *int   `json:"percent,omitempty"`
	Part    string `json:"part,omitempty"`
}

func (m Material) String() string {
	s := m.Name
	if m.Percent != nil {
		s = fmt.Sprintf("%d%% %s", *m.Percent, m.Name)
	}
	if m.Part != "" {
		return fmt.Sprintf("%s: %s", m.Part, s)
	}
	return s
}

func FormatMaterials(materials []Material) string {
	parts := make([]string, len(materials))
	for i, m := range materials {
		parts[i] = m.String()
	}
	return strings.Join(parts, ", ")
}

func NormalizeMaterials(in []Material) ([]Material, error) {
	out := make([]Material, 0, len(in))
	seen := map[string]bool{}
	totals := map[string]int{}
	for _, m := range in {
		m.Name = strings.TrimSpace(m.Name)
		m.Part = strings.TrimSpace(m.Part)
		switch {
		case m.Name == "" && m.Percent == nil:
			continue
		case m.Name == "":
			return nil, ErrMaterialNameMissing
		case len([]rune(m.Name)) > MaxMaterialNameLength:
			return nil, ErrMaterialNameTooLong
		case len([]rune(m.Part)) > MaxMaterialPartLength:
			return nil, ErrMaterialPartTooLong
		case m.Percent != nil && (*m.Percent < 1 || *m.Percent > 100):
			return nil, ErrMaterialPercentInvalid
		case seen[materialKey(m)]:
			return nil, ErrMaterialDuplicate
		}
		seen[materialKey(m)] = true
		if m.Percent != nil {
			part := strings.ToLower(m.Part)
			totals[part] += *m.Percent
			if totals[part] > 100 {
				return nil, ErrMaterialsOver100
			}
		}
		out = append(out, m)
	}
	if len(out) > MaxMaterials {
		return nil, ErrTooManyMaterials
	}
	return out, nil
}

func SanitizeMaterials(in []Material) []Material {
	var out []Material
	seen := map[string]bool{}
	totals := map[string]int{}
	for _, m := range in {
		m.Name = strings.TrimSpace(m.Name)
		m.Part = strings.TrimSpace(m.Part)
		if m.Name == "" || len([]rune(m.Name)) > MaxMaterialNameLength || len([]rune(m.Part)) > MaxMaterialPartLength || seen[materialKey(m)] {
			continue
		}
		if m.Percent != nil && (*m.Percent < 1 || *m.Percent > 100) {
			m.Percent = nil
		}
		seen[materialKey(m)] = true
		if m.Percent != nil {
			totals[strings.ToLower(m.Part)] += *m.Percent
		}
		out = append(out, m)
		if len(out) == MaxMaterials {
			break
		}
	}
	for part, total := range totals {
		if total > 100 {
			for i := range out {
				if strings.ToLower(out[i].Part) == part {
					out[i].Percent = nil
				}
			}
		}
	}
	return out
}

func materialKey(m Material) string {
	return strings.ToLower(m.Part) + "\x00" + strings.ToLower(m.Name)
}

var (
	leadingPercent  = regexp.MustCompile(`^(\d{1,3})\s*%\s*(.+)$`)
	trailingPercent = regexp.MustCompile(`^(.+?)\s*:?\s*(\d{1,3})\s*%$`)
)

func ParseMaterials(text string) []Material {
	var out []Material
	for _, part := range strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == ';' || r == '\n' || r == '/' }) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		name, percent := part, ""
		if m := leadingPercent.FindStringSubmatch(part); m != nil {
			percent, name = m[1], m[2]
		} else if m := trailingPercent.FindStringSubmatch(part); m != nil {
			name, percent = m[1], m[2]
		}
		material := Material{Name: materialName(name)}
		if p, err := strconv.Atoi(percent); err == nil {
			material.Percent = &p
		}
		out = append(out, material)
	}
	return SanitizeMaterials(out)
}

func materialName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return name
	}
	return strings.ToUpper(name[:1]) + name[1:]
}

type MaterialNameReader interface {
	ListMaterialNames(ctx context.Context) ([]string, error)
}

func (s *ItemService) ListMaterialSuggestions(ctx context.Context) ([]string, error) {
	used, err := s.queries.ListMaterialNames(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list material names: %w", err)
	}
	return mergeMaterialNames(CommonMaterials, used), nil
}

func mergeMaterialNames(base, extra []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(base)+len(extra))
	for _, name := range slices.Concat(base, extra) {
		key := strings.ToLower(strings.TrimSpace(name))
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, strings.TrimSpace(name))
	}
	slices.SortFunc(out, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	return out
}

func sortedMaterials(names ...string) []string {
	return mergeMaterialNames(names, nil)
}
