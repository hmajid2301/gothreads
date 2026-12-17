package service_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
)

func TestUnitFitLevel(t *testing.T) {
	t.Parallel()

	tests := []struct {
		level service.FitLevel
		valid bool
		label string
		badge string
	}{
		{level: 0, valid: false, label: "", badge: "bg-surface text-text ring-border"},
		{level: 1, valid: true, label: "Doesn't fit", badge: "bg-accent text-ink ring-ink"},
		{level: 2, valid: true, label: "Fits badly", badge: "bg-accent text-ink ring-ink"},
		{level: 3, valid: true, label: "Wearable", badge: "bg-highlight text-ink ring-ink"},
		{level: 4, valid: true, label: "Fits well", badge: "bg-secondary text-ink ring-ink"},
		{level: 5, valid: true, label: "Fits perfectly", badge: "bg-secondary text-ink ring-ink"},
		{level: 6, valid: false, label: "", badge: "bg-surface text-text ring-border"},
	}

	for _, tt := range tests {
		t.Run(tt.label, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.valid, tt.level.Valid())
			assert.Equal(t, tt.label, tt.level.Label())
			assert.Equal(t, tt.badge, tt.level.Badge())
		})
	}
	assert.Equal(t, []service.FitLevel{1, 2, 3, 4, 5}, service.FitLevels)
}

func TestUnitOutfitFit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		items []service.Item
		want  service.FitLevel
	}{
		{name: "no items", want: service.FitNone},
		{name: "only unrated", items: []service.Item{fitItem("Tops", 0), fitItem("Bottoms", 0)}, want: service.FitNone},
		{name: "lowest main piece", items: []service.Item{fitItem("Tops", 4), fitItem("Bottoms", 2)}, want: service.FitBadly},
		{name: "accessory ignored", items: []service.Item{fitItem("Tops", 4), fitItem("Accessories", 1)}, want: service.FitWell},
		{name: "only accessory rated", items: []service.Item{fitItem("Accessories", 1)}, want: service.FitNone},
		{name: "unrated main ignored", items: []service.Item{fitItem("Shoes", 5), fitItem("Tops", 0)}, want: service.FitPerfect},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, service.OutfitFit(tt.items))
		})
	}
}

func TestUnitOutfitBelowMinFit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		items   []service.Item
		minimum service.FitLevel
		outfit  bool
		item    bool
	}{
		{name: "no minimum", items: []service.Item{fitItem("Tops", 1)}, minimum: service.FitNone, outfit: false, item: false},
		{name: "below", items: []service.Item{fitItem("Tops", 2)}, minimum: service.FitWearable, outfit: true, item: true},
		{name: "at minimum", items: []service.Item{fitItem("Tops", 3)}, minimum: service.FitWearable, outfit: false, item: false},
		{name: "accessory only", items: []service.Item{fitItem("Accessories", 1)}, minimum: service.FitWearable, outfit: false, item: false},
		{name: "nothing rated", items: []service.Item{fitItem("Tops", 0)}, minimum: service.FitWearable, outfit: false, item: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.outfit, service.OutfitBelowMinFit(tt.items, tt.minimum))
			assert.Equal(t, tt.item, service.ItemBelowMinFit(tt.items[0], tt.minimum))
		})
	}
}

func TestUnitMinFitChoices(t *testing.T) {
	t.Parallel()

	assert.Equal(t, []service.FitLevel{0, 2, 3, 4, 5}, service.MinFitChoices)
	assert.Equal(t, "Any fit", service.MinFitLabel(service.FitNone))
	assert.Equal(t, "Fits well", service.MinFitLabel(service.FitWell))
}

func TestUnitParseFitFilter(t *testing.T) {
	t.Parallel()

	tests := []struct {
		in   string
		want service.FitFilter
		ok   bool
	}{
		{in: "good", want: service.FitFilterGood, ok: true},
		{in: "poor", want: service.FitFilterPoor, ok: true},
		{in: "unset", want: service.FitFilterUnset, ok: true},
		{in: "bad"},
		{in: ""},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			t.Parallel()
			got, ok := service.ParseFitFilter(tt.in)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.ok, ok)
		})
	}
	assert.True(t, service.ItemFilter{Fit: service.FitFilterPoor}.Active())
}

func TestUnitFitFilterCounts(t *testing.T) {
	t.Parallel()

	items := []service.Item{fitItem("Tops", 0), fitItem("Tops", 1), fitItem("Tops", 2), fitItem("Tops", 3), fitItem("Tops", 4), fitItem("Accessories", 5)}
	assert.Equal(t, map[service.FitFilter]int{service.FitFilterGood: 2, service.FitFilterPoor: 2, service.FitFilterUnset: 1}, service.FitFilterCounts(items))
}

func TestUnitParseFitPose(t *testing.T) {
	t.Parallel()

	tests := []struct {
		in    string
		ok    bool
		label string
	}{
		{in: "front", ok: true, label: "Front"},
		{in: "arms_up", ok: true, label: "Arms up"},
		{in: "sitting", ok: true, label: "Sitting"},
		{in: "Arms up", ok: false},
		{in: "", ok: false},
	}

	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			t.Parallel()
			pose, ok := service.ParseFitPose(tt.in)
			assert.Equal(t, tt.ok, ok)
			if tt.ok {
				assert.Equal(t, tt.label, pose.Label())
			}
		})
	}
	assert.Equal(t, []service.FitPose{"front", "back", "side", "arms_up", "sitting"}, service.FitPoses)
}

func fitItem(category string, level service.FitLevel) service.Item {
	return service.Item{Category: category, Fit: service.ItemFit{Level: level}}
}
