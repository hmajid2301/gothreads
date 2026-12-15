package pages

import (
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/a-h/templ"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/components"
)

type builderItem struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category"`
	ImageURL string `json:"imageUrl"`
	Layer    int    `json:"layer"`
	Outdoor  bool   `json:"outdoor"`
}

type OutfitBuilderInput struct {
	Items           []service.Item
	Outfit          *service.Outfit
	Suggestions     []string
	HideAccessories bool
	Draft           bool
}

func (in OutfitBuilderInput) mode() builderMode {
	switch {
	case in.Outfit == nil:
		return builderModeNew
	case in.Draft:
		return builderModeDraft
	default:
		return builderModeEdit
	}
}

func (in OutfitBuilderInput) outfitID() string {
	if in.Outfit == nil {
		return ""
	}
	return in.Outfit.ID.String()
}

func draftOutfitName(outfit service.Outfit) string {
	if outfit.Name == "" {
		return "Untitled draft"
	}
	return outfit.Name
}

const outdoorFilter = "__outdoor"

type builderMode int

const (
	builderModeNew builderMode = iota
	builderModeDraft
	builderModeEdit
)

func selectedBuilderItems(items []service.Item) []builderItem {
	out := make([]builderItem, len(items))
	for i, item := range items {
		out[i] = builderItem{ID: item.ID.String(), Name: item.Name, Category: item.Category, ImageURL: components.Thumb(item.ImageURL), Layer: service.FlatLayLayer(item), Outdoor: service.IsOutdoorLayer(item)}
	}
	return out
}

func builderTitle(mode builderMode) string {
	if mode == builderModeEdit {
		return "Edit Outfit"
	}
	return "Build Outfit"
}

func builderBackURL(in OutfitBuilderInput) string {
	switch in.mode() {
	case builderModeDraft:
		return "/outfits?tab=drafts"
	case builderModeEdit:
		return fmt.Sprintf("/outfits/%s", in.outfitID())
	default:
		return "/outfits"
	}
}

func builderBackLabel(mode builderMode) string {
	if mode == builderModeEdit {
		return "Back to outfit"
	}
	return "Back to outfits"
}

func builderSubmitFallback(mode builderMode) string {
	switch mode {
	case builderModeDraft:
		return "Save outfit"
	case builderModeEdit:
		return "Save changes"
	default:
		return "Create outfit"
	}
}

func builderSubmitAttrs(mode builderMode, outfitID string, oob bool) templ.Attributes {
	attrs := templ.Attributes{}
	switch mode {
	case builderModeNew:
		attrs["hx-post"] = "/outfits"
		attrs["@click"] = "$refs.autosave?.remove()"
	case builderModeDraft:
		attrs["hx-post"] = fmt.Sprintf("/outfits/%s/publish", outfitID)
	case builderModeEdit:
		attrs["hx-put"] = fmt.Sprintf("/outfits/%s", outfitID)
	}
	if oob {
		attrs["hx-swap-oob"] = "true"
	}
	return attrs
}

func builderSubmitInline(mode builderMode) string {
	switch mode {
	case builderModeDraft:
		return "Save Outfit"
	case builderModeEdit:
		return "Save Changes"
	default:
		return "Create Outfit"
	}
}

func builderSubmitLabel(mode builderMode) string {
	return fmt.Sprintf("'%s (' + selectedItems.length + (selectedItems.length === 1 ? ' item)' : ' items)')", builderSubmitFallback(mode))
}

func outfitsSubtitle(count int, filter service.OutfitFilter) string {
	if !filter.Active() {
		return fmt.Sprintf("%d outfits saved", count)
	}
	var parts []string
	if filter.Favourite {
		parts = append(parts, "favourite")
	}
	if filter.Season != "" {
		parts = append(parts, service.SeasonLabel(filter.Season))
	}
	if filter.Tag != "" {
		parts = append(parts, "#"+filter.Tag)
	}
	return fmt.Sprintf("%d %s outfits", count, strings.Join(parts, " "))
}

// outfitsURL builds the list URL for a filter. Every chip keeps the other filters.
func outfitsURL(filter service.OutfitFilter) string {
	vals := url.Values{}
	if filter.Tag != "" {
		vals.Set("tag", filter.Tag)
	}
	if filter.Favourite {
		vals.Set("fav", "1")
	}
	if filter.Season != "" {
		vals.Set("season", filter.Season)
	}
	if len(vals) == 0 {
		return "/outfits"
	}
	return "/outfits?" + vals.Encode()
}

func withTag(filter service.OutfitFilter, tag string) service.OutfitFilter {
	filter.Tag = tag
	return filter
}

func withFavourite(filter service.OutfitFilter, favourite bool) service.OutfitFilter {
	filter.Favourite = favourite
	return filter
}

func withSeason(filter service.OutfitFilter, season string) service.OutfitFilter {
	filter.Season = season
	return filter
}

func builderSeasons(outfit *service.Outfit) []string {
	if outfit == nil {
		return nil
	}
	return outfit.Seasons
}

func builderName(outfit *service.Outfit) string {
	if outfit == nil {
		return ""
	}
	return outfit.Name
}

func builderDescription(outfit *service.Outfit) string {
	if outfit == nil {
		return ""
	}
	return outfit.Description
}

func builderSearchText(item service.Item) string {
	parts := []string{item.Name, item.Brand, item.Color, item.Category, item.AccessoryType, item.Size}
	for _, m := range item.Materials {
		parts = append(parts, m.Name)
	}
	return strings.ToLower(strings.Join(parts, " "))
}

func builderCategories(items []service.Item) []string {
	present := map[string]bool{}
	for _, item := range items {
		present[item.Category] = true
	}
	out := make([]string, 0, len(service.ItemCategories))
	for _, c := range service.ItemCategories {
		if present[c] {
			out = append(out, c)
		}
	}
	return out
}

type builderSlotRows struct {
	Body    [][]string
	Side    []string
	Hidden  []string
	Outdoor bool
}

func hiddenSlotLabel(category string) string {
	if category == "" {
		return "Other"
	}
	return category
}

func hasOutdoorLayer(items []service.Item) bool {
	return slices.ContainsFunc(items, service.IsOutdoorLayer)
}

func hasCategory(items []service.Item, category string) bool {
	return slices.ContainsFunc(items, func(item service.Item) bool { return item.Category == category })
}

var builderBodyRows = [][]string{{"Outerwear", "Tops", "Dresses"}, {"Bottoms"}, {"Shoes"}}

func builderSlots(items []service.Item, outfit *service.Outfit) builderSlotRows {
	present := map[string]bool{}
	for _, item := range items {
		present[item.Category] = true
	}
	var rows builderSlotRows
	rows.Outdoor = hasOutdoorLayer(items) || outfit != nil && hasOutdoorLayer(outfit.Items)
	for _, row := range builderBodyRows {
		var kept []string
		for _, c := range row {
			if present[c] {
				kept = append(kept, c)
			}
		}
		if len(kept) > 0 {
			rows.Body = append(rows.Body, kept)
		}
	}
	if present["Accessories"] {
		rows.Side = append(rows.Side, "Accessories")
	}
	if present[""] {
		rows.Side = append(rows.Side, "")
	}
	for _, c := range append(slices.Clone(service.ItemCategories), "") {
		if !present[c] {
			rows.Hidden = append(rows.Hidden, c)
		}
	}
	return rows
}

const builderState = `selectedItems: [], pendingAdds: [], addPending(id) { if (!this.pendingAdds.includes(id)) this.pendingAdds.push(id) }, donePending(id) { this.pendingAdds = this.pendingAdds.filter(x => x !== id) }, aiLoading: false, aiNote: '', ratingLoading: false, ratingNote: '', aiTimers: {}, undo: null, ratingKey: '', ratedKey: '', naming: false, itemsKey() { return this.selectedItems.map(i => i.id).sort().join() }, startAI(flag, note) { this[flag] = true; this[note] = ''; clearTimeout(this.aiTimers[flag]); clearTimeout(this.aiTimers[note]); this.aiTimers[flag] = setTimeout(() => { if (this[flag]) this[note] = 'Still working, this can take up to a minute…' }, 15000); this.aiTimers[note] = setTimeout(() => { if (this[flag]) { this[flag] = false; this[note] = 'That took too long. Try again.'; if (flag === 'aiLoading') this.undo = null } }, 90000) }, stopAI(flag, note, message = '') { this[flag] = false; this[note] = message; clearTimeout(this.aiTimers[flag]); clearTimeout(this.aiTimers[note]) }, startSuggest() { const f = this.$root.elements; this.undo = { items: this.selectedItems.map(i => ({ ...i })), name: f.namedItem('name')?.value ?? '', description: f.namedItem('description')?.value ?? '', nameEdited: this.nameEdited }; this.startAI('aiLoading', 'aiNote') }, undoSuggestion() { if (!this.undo) return; const f = this.$root.elements; this.setSelectedItems(this.undo.items, true); this.nameEdited = this.undo.nameEdited; if (f.namedItem('name')) f.namedItem('name').value = this.undo.name; if (f.namedItem('description')) f.namedItem('description').value = this.undo.description; this.undo = null }, startRate() { this.ratingKey = this.itemsKey(); this.startAI('ratingLoading', 'ratingNote') }, ratingArrived(el) { this.stopAI('ratingLoading', 'ratingNote'); this.ratedKey = this.ratingKey; setTimeout(() => el.scrollIntoView({ behavior: 'smooth', block: 'start' }), 100) }, dragIndex: null, dragItem: null, overLay: false, view: 'lay', query: '', category: '', matches(el) { const q = this.query.trim().toLowerCase(); if (q !== '') return q.split(/\s+/).every(t => el.dataset.search.includes(t)); if (this.category === '__outdoor') return el.dataset.outdoor === 'true'; if (this.category === '') return el.dataset.outdoor !== 'true' && !(this.hideAccessories && el.dataset.category === 'Accessories'); return el.dataset.category === this.category }, isSelected(id) { return this.selectedItems.some(i => i.id === id) }, inCat(c) { return this.selectedItems.filter(i => c === '__outdoor' ? i.outdoor : i.category === c && !i.outdoor) }, tileClass(c) { return { Outerwear: 'size-tile-xl', __outdoor: 'size-tile-lg', Tops: 'size-tile-lg', Dresses: 'size-tile-lg', Bottoms: 'size-tile-lg', Shoes: 'size-tile-md' }[c] || 'size-tile-sm' }, sortByLayer() { this.selectedItems.sort((a, b) => (a.layer ?? 99) - (b.layer ?? 99)) }, toggleItem({ id, name, category, imageUrl, layer, outdoor }) { if (this.isSelected(id)) return this.removeItem(id); const item = { id, name, category, imageUrl, layer: Number(layer ?? 99), outdoor: outdoor === true || outdoor === 'true' }; const at = this.selectedItems.findIndex(i => (i.layer ?? 99) > item.layer); at === -1 ? this.selectedItems.push(item) : this.selectedItems.splice(at, 0, item) }, removeItem(id) { this.selectedItems = this.selectedItems.filter(i => i.id !== id) }, setSelectedItems(items, keepOrder = false) { this.selectedItems = items.map(i => ({ ...i, layer: Number(i.layer ?? 99), outdoor: i.outdoor === true })); if (!keepOrder) this.sortByLayer() }, pick(c) { this.category = c; this.$nextTick(() => this.$refs.wardrobe.scrollIntoView({ behavior: 'smooth', block: 'nearest' })) }, dropOnLay() { if (this.dragItem && !this.isSelected(this.dragItem.id)) this.toggleItem(this.dragItem); this.dragItem = null; this.overLay = false }, dropAt(i) { if (this.dragIndex === null || this.dragIndex === i) return; const arr = this.selectedItems; const [moved] = arr.splice(this.dragIndex, 1); arr.splice(i, 0, moved); this.dragIndex = null }`

const builderTags = `tags: %s, tagDraft: '', tagError: '', addTag(raw) { const t = String(raw ?? '').trim().toLowerCase().split(/\s+/).filter(Boolean).join(' '); this.tagDraft = ''; if (t === '' || this.tags.includes(t)) return; if ([...t].length > %d) { this.tagError = 'Tags can be at most %d characters'; return } if (this.tags.length >= %d) { this.tagError = 'At most %d tags'; return } this.tagError = ''; this.tags.push(t) }, removeTag(t) { this.tags = this.tags.filter(x => x !== t); this.tagError = '' }`

const builderNaming = `nameEdited: %t, defaultName() { const order = %s; const rank = c => { const i = order.indexOf(c); return i < 0 ? order.length : i }; const core = this.selectedItems.filter(i => !i.outdoor); return [...(core.length ? core : this.selectedItems)].sort((a, b) => rank(a.category) - rank(b.category)).slice(0, 2).map(i => i.name).join(' + ') }`

func builderXData(outfit *service.Outfit, hideAccessories bool) string {
	order, _ := json.Marshal(service.NameCategoryOrder)
	tags := []string{}
	if outfit != nil && outfit.Tags != nil {
		tags = outfit.Tags
	}
	tagsJSON, _ := json.Marshal(tags)
	return fmt.Sprintf("{ hideAccessories: %t, %s, %s, %s }",
		hideAccessories,
		builderState,
		fmt.Sprintf(builderTags, tagsJSON, service.MaxTagLen, service.MaxTagLen, service.MaxTags, service.MaxTags),
		fmt.Sprintf(builderNaming, outfit != nil, order),
	)
}

func builderDraftInit(existing bool) string {
	watch := "$nextTick(() => { $watch('selectedItems', () => $dispatch('draft-change')); $watch('tags', () => $dispatch('draft-change')); $watch('pendingAdds', () => $dispatch('draft-change')) })"
	if existing {
		return "setSelectedItems(JSON.parse($el.dataset.selected), true); " + watch
	}
	return watch
}

func jsString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
