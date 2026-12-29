package pages

import (
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/formality"
)

type builderSlot struct {
	Key      string
	Label    string
	Choose   string
	Noun     string
	Chip     string
	Wide     bool
	Optional bool
}

var builderSlotDefs = []builderSlot{
	{Key: ai.OutdoorCategory, Label: "Outdoor layer", Choose: "Choose an outdoor layer", Noun: "outdoor layers", Chip: "＋ Coat", Wide: true, Optional: true},
	{Key: "Outerwear", Label: "Outerwear", Choose: "Choose outerwear", Noun: "outerwear"},
	{Key: "Tops", Label: "Top", Choose: "Choose a top", Noun: "tops"},
	{Key: "Bottoms", Label: "Bottoms", Choose: "Choose bottoms", Noun: "bottoms"},
	{Key: "Shoes", Label: "Shoes", Choose: "Choose shoes", Noun: "shoes"},
	{Key: "Accessories", Label: "Accessory", Choose: "Choose an accessory", Noun: "accessories", Wide: true, Optional: true},
	{Key: ai.OutdoorAccessoriesCategory, Label: "Outdoor accessories", Choose: "Choose outdoor accessories", Noun: "outdoor accessories", Chip: "＋ Scarf & gloves", Wide: true, Optional: true},
}

func builderSlotDef(key string) builderSlot {
	i := slices.IndexFunc(builderSlotDefs, func(s builderSlot) bool { return s.Key == key })
	if i < 0 {
		return builderSlot{Key: key, Label: key, Choose: "Choose a piece", Noun: "pieces"}
	}
	return builderSlotDefs[i]
}

type BuilderPickerView struct {
	Slot        string
	Layer       bool
	Query       string
	Items       []service.Item
	Selected    []uuid.UUID
	NotWorn     map[uuid.UUID]service.NotWornItem
	NotWornOn   bool
	GoesWith    *service.Item
	GoesOn      bool
	Formalities []string
	Formality   string
	Collection  uuid.UUID
	Only        bool
}

func (v BuilderPickerView) slot() builderSlot {
	return builderSlotDef(v.Slot)
}

func (v BuilderPickerView) title() string {
	if v.Layer {
		return fmt.Sprintf("Layer another %s", strings.ToLower(v.slot().Label))
	}
	return v.slot().Choose
}

func (v BuilderPickerView) selected(id uuid.UUID) bool {
	return slices.Contains(v.Selected, id)
}

func (v BuilderPickerView) pressed(id uuid.UUID) string {
	return fmt.Sprintf("%t", v.selected(id))
}

func (v BuilderPickerView) cardLabel(item service.Item) string {
	label := item.Name
	if item.CopyCount > 1 {
		label = fmt.Sprintf("%s, %d copies", label, item.CopyCount)
	}
	if v.selected(item.ID) {
		return fmt.Sprintf("%s (in this outfit)", label)
	}
	return label
}

func (v BuilderPickerView) searchPlaceholder() string {
	return fmt.Sprintf("Search %s by name, brand or colour", v.slot().Noun)
}

func (v BuilderPickerView) searchLabel() string {
	return fmt.Sprintf("Search %s", v.slot().Noun)
}

func (v BuilderPickerView) groupLabel() string {
	return fmt.Sprintf("%s to choose from", v.slot().Label)
}

func (v BuilderPickerView) emptyText() string {
	if v.Query != "" || v.NotWornOn || v.GoesOn || v.Formality != "" {
		return fmt.Sprintf("No %s match those filters.", v.slot().Noun)
	}
	return fmt.Sprintf("No %s in your wardrobe yet.", v.slot().Noun)
}

func (v BuilderPickerView) goesLabel() string {
	return fmt.Sprintf("Goes with %s", v.GoesWith.Name)
}

func (v BuilderPickerView) notWornLabel(id uuid.UUID) string {
	nw, ok := v.NotWorn[id]
	if !ok {
		return ""
	}
	return builderNotWornLabel(nw)
}

func (v BuilderPickerView) showNotWornChip() bool {
	return v.NotWornOn || len(v.NotWorn) > 0
}

type pickerQuery struct {
	goes      bool
	notWorn   bool
	formality string
}

func (v BuilderPickerView) current() pickerQuery {
	return pickerQuery{goes: v.GoesOn, notWorn: v.NotWornOn, formality: v.Formality}
}

func (v BuilderPickerView) url(q pickerQuery) string {
	values := url.Values{"slot": {v.Slot}}
	if v.Layer {
		values.Set("layer", "1")
	}
	if v.Collection != uuid.Nil {
		values.Set("collection", v.Collection.String())
	}
	if v.Only {
		values.Set("only", "1")
	}
	if q.goes {
		values.Set("goes", "1")
	}
	if q.notWorn {
		values.Set("notworn", "1")
	}
	if q.formality != "" {
		values.Set("formality", q.formality)
	}
	return fmt.Sprintf("/outfits/new/picker?%s", values.Encode())
}

func (v BuilderPickerView) searchURL() string {
	return v.url(v.current())
}

type pickerChip struct {
	ID  string
	URL string
	On  bool
}

func (v BuilderPickerView) goesChip() pickerChip {
	q := v.current()
	q.goes = !q.goes
	return pickerChip{ID: "builder-picker-goes", URL: v.url(q), On: v.GoesOn}
}

func (v BuilderPickerView) notWornChip() pickerChip {
	q := v.current()
	q.notWorn = !q.notWorn
	return pickerChip{ID: "builder-picker-notworn", URL: v.url(q), On: v.NotWornOn}
}

func (v BuilderPickerView) formalityChip(value string) pickerChip {
	q := v.current()
	if q.formality == value {
		q.formality = ""
	} else {
		q.formality = value
	}
	return pickerChip{ID: fmt.Sprintf("builder-picker-formality-%s", value), URL: v.url(q), On: v.Formality == value}
}

func (v BuilderPickerView) status() string {
	if len(v.Items) == 1 {
		return "1 piece"
	}
	return fmt.Sprintf("%d %s", len(v.Items), v.slot().Noun)
}

func pickerCardID(item service.Item) string {
	return fmt.Sprintf("builder-picker-item-%s", item.ID)
}

func formalityLabel(value string) string {
	return formality.Label(value)
}

func pickerChipClass() string {
	return "border-border bg-card text-foreground hover:bg-surface aria-pressed:bg-secondary aria-pressed:text-ink inline-flex max-w-full cursor-pointer items-center rounded-full border-2 px-3 py-1 text-xs font-semibold"
}
