package pages

import (
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/a-h/templ"

	"gothreads/internal/service"
	"gothreads/internal/service/ai"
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
	Items       []service.Item
	Outfit      *service.Outfit
	Suggestions []string
	Draft       bool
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
	parts := []string{item.Name, item.Brand, item.Color, item.Category, item.AccessoryType, item.Size.Label()}
	for _, m := range item.Materials {
		parts = append(parts, m.Name)
	}
	return strings.ToLower(strings.Join(parts, " "))
}

type builderRow struct {
	Category      string
	Label         string
	Items         []service.Item
	AlwaysVisible bool
}

var (
	builderRowOrder    = []string{"Outerwear", "Tops", "Dresses", "Bottoms", "Shoes", "Accessories", "", ai.OutdoorCategory}
	builderAlwaysShown = []string{"Tops", "Bottoms", "Shoes"}
)

func builderRowKey(item service.Item) string {
	switch {
	case service.IsOutdoorLayer(item):
		return ai.OutdoorCategory
	case slices.Contains(service.ItemCategories, item.Category):
		return item.Category
	default:
		return ""
	}
}

func builderRowLabel(category string) string {
	switch category {
	case "":
		return "Other"
	case ai.OutdoorCategory:
		return "Outdoor layer"
	default:
		return category
	}
}

func builderRows(items []service.Item, outfit *service.Outfit) []builderRow {
	byRow := map[string][]service.Item{}
	for _, item := range items {
		key := builderRowKey(item)
		byRow[key] = append(byRow[key], item)
	}
	picked := map[string]bool{}
	if outfit != nil {
		for _, item := range outfit.Items {
			picked[builderRowKey(item)] = true
		}
	}
	rows := make([]builderRow, 0, len(builderRowOrder))
	for _, c := range builderRowOrder {
		rows = append(rows, builderRow{
			Category:      c,
			Label:         builderRowLabel(c),
			Items:         byRow[c],
			AlwaysVisible: len(byRow[c]) > 0 || picked[c] || slices.Contains(builderAlwaysShown, c),
		})
	}
	return rows
}

func builderChooseLabel(row builderRow) string {
	return fmt.Sprintf("+ Choose %s", strings.ToLower(row.Label))
}

func builderRowToggleText(row builderRow) string {
	return fmt.Sprintf("open === '%s' ? 'Close' : (rowItems('%s').length ? '+ Add another' : %s)", row.Category, row.Category, jsString(builderChooseLabel(row)))
}

func builderEyebrow(mode builderMode) string {
	switch mode {
	case builderModeDraft:
		return "Draft outfit"
	case builderModeEdit:
		return "Editing outfit"
	default:
		return "New outfit"
	}
}

const builderState = `formEl() { return this.$el.closest('form') }, selectedItems: [], pendingAdds: [], pendingCats: {}, addPending(id, cat) { if (cat !== undefined && !(id in this.pendingCats)) this.pendingCats[id] = cat; if (!this.pendingAdds.includes(id)) this.pendingAdds.push(id) }, donePending(id) { this.pendingAdds = this.pendingAdds.filter(x => x !== id) }, forgetPending(id) { delete this.pendingCats[id] }, pendingIn(c) { return this.pendingAdds.some(id => this.pendingCats[id] === c) }, rowHasPending(c) { return Object.values(this.pendingCats).includes(c) }, addOpen: false, addCat: '', addTab: 'link', addFile: '', startAdd(c) { this.addCat = c === '__outdoor' ? 'Outerwear' : c; this.addOpen = true; this.open = null }, firstEmptyRow() { return ['Tops', 'Bottoms', 'Shoes'].find(c => !this.rowItems(c).length) ?? 'Accessories' }, justAdded: [], reviewUrls: {}, savedIds: [], addJustAdded(d) { if (!this.isSelected(d.id)) this.toggleItem(d); if (!this.savedIds.includes(d.id)) this.savedIds.push(d.id); if (!this.justAdded.includes(d.id)) this.justAdded.push(d.id); this.reviewUrls[d.id] = d.reviewUrl }, leaveTo: '', aiAdded: 0, applySuggestion(items) { const before = new Set((this.undo?.items ?? []).map(i => i.id)); this.setSelectedItems(items.map(i => ({ ...i, ai: !before.has(i.id) && !!i.reason }))); this.aiAdded = this.selectedItems.filter(i => !before.has(i.id)).length; if (before.size && this.aiAdded === 0) { this.undo = null; this.aiNote = 'Your outfit already looks complete' } }, aiLoading: false, aiNote: '', ratingLoading: false, ratingNote: '', aiTimers: {}, undo: null, ratingKey: '', ratedKey: '', naming: false, itemsKey() { return this.selectedItems.map(i => i.id).sort().join() }, startAI(flag, note) { this[flag] = true; this[note] = ''; clearTimeout(this.aiTimers[flag]); clearTimeout(this.aiTimers[note]); this.aiTimers[flag] = setTimeout(() => { if (this[flag]) this[note] = 'Still working, this can take up to a minute…' }, 15000); this.aiTimers[note] = setTimeout(() => { if (this[flag]) { this[flag] = false; this[note] = 'That took too long. Try again.'; if (flag === 'aiLoading') this.undo = null } }, 90000) }, stopAI(flag, note, message = '') { this[flag] = false; this[note] = message; clearTimeout(this.aiTimers[flag]); clearTimeout(this.aiTimers[note]) }, startSuggest() { const f = this.formEl().elements; this.undo = { items: this.selectedItems.map(i => ({ ...i })), name: f.namedItem('name')?.value ?? '', description: f.namedItem('description')?.value ?? '', nameEdited: this.nameEdited }; this.startAI('aiLoading', 'aiNote') }, undoSuggestion() { if (!this.undo) return; const f = this.formEl().elements; this.setSelectedItems(this.undo.items); this.nameEdited = this.undo.nameEdited; if (f.namedItem('name')) f.namedItem('name').value = this.undo.name; if (f.namedItem('description')) f.namedItem('description').value = this.undo.description; this.undo = null }, startRate() { this.ratingKey = this.itemsKey(); this.startAI('ratingLoading', 'ratingNote') }, ratingArrived(el) { this.stopAI('ratingLoading', 'ratingNote'); this.ratedKey = this.ratingKey; setTimeout(() => el.scrollIntoView({ behavior: 'smooth', block: 'start' }), 100) }, open: null, initialKey: '', stateKey() { const f = this.formEl().elements; return JSON.stringify([this.tags, f.namedItem('name')?.value ?? '', f.namedItem('description')?.value ?? '', [...f].filter(e => e.name === 'seasons' && e.checked).map(e => e.value)]) }, get dirty() { return this.initialKey !== '' && (this.stateKey() !== this.initialKey || this.itemsKey() !== [...this.savedIds].sort().join()) }, matches(el, q) { const t = q.trim().toLowerCase(); return t === '' || t.split(/\s+/).every(w => el.dataset.search.includes(w)) }, isSelected(id) { return this.selectedItems.some(i => i.id === id) }, rowOf(i) { if (i.outdoor) return '__outdoor'; return i.category !== '__outdoor' && this.rowOrder.includes(i.category) ? i.category : '' }, rowItems(c) { return this.selectedItems.filter(i => this.rowOf(i) === c) }, sortByRow() { const r = i => this.rowOrder.indexOf(this.rowOf(i)); this.selectedItems = [...this.selectedItems].sort((a, b) => r(a) - r(b)) }, openRow(c) { this.open = c; this.$nextTick(() => this.$refs['row-' + c]?.scrollIntoView({ behavior: 'smooth', block: 'nearest' })) }, toggleRow(c) { this.open === c ? this.open = null : this.openRow(c) }, toggleItem({ id, name, category, imageUrl, layer, outdoor }) { if (this.isSelected(id)) return this.removeItem(id); this.selectedItems.push({ id, name, category, imageUrl, layer: Number(layer ?? 99), outdoor: outdoor === true || outdoor === 'true' }); this.sortByRow() }, pickItem(data) { const adding = !this.isSelected(data.id); this.toggleItem(data); if (adding) this.open = null }, removeItem(id) { this.selectedItems = this.selectedItems.filter(i => i.id !== id) }, swap(id) { const item = this.selectedItems.find(i => i.id === id); if (!item) return; this.removeItem(id); this.openRow(this.rowOf(item)) }, setSelectedItems(items) { this.selectedItems = items.map(i => ({ ...i, layer: Number(i.layer ?? 99), outdoor: i.outdoor === true, ai: i.ai === true })); this.sortByRow() }`

const builderTags = `tags: %s, tagDraft: '', tagError: '', addTag(raw) { const t = String(raw ?? '').trim().toLowerCase().split(/\s+/).filter(Boolean).join(' '); this.tagDraft = ''; if (t === '' || this.tags.includes(t)) return; if ([...t].length > %d) { this.tagError = 'Tags can be at most %d characters'; return } if (this.tags.length >= %d) { this.tagError = 'At most %d tags'; return } this.tagError = ''; this.tags.push(t) }, removeTag(t) { this.tags = this.tags.filter(x => x !== t); this.tagError = '' }`

const builderNaming = `nameEdited: %t, defaultName() { const order = %s; const rank = c => { const i = order.indexOf(c); return i < 0 ? order.length : i }; const core = this.selectedItems.filter(i => !i.outdoor); return [...(core.length ? core : this.selectedItems)].sort((a, b) => rank(a.category) - rank(b.category)).slice(0, 2).map(i => i.name).join(' + ') }`

func builderXData(outfit *service.Outfit) string {
	order, _ := json.Marshal(service.NameCategoryOrder)
	rowOrder, _ := json.Marshal(builderRowOrder)
	tags := []string{}
	if outfit != nil && outfit.Tags != nil {
		tags = outfit.Tags
	}
	tagsJSON, _ := json.Marshal(tags)
	labels := map[string]string{}
	pendingIDs := map[string]string{}
	for _, c := range builderRowOrder {
		labels[c] = builderRowLabel(c)
		pendingIDs[c] = builderPickedListID(c)
	}
	labelsJSON, _ := json.Marshal(labels)
	pendingJSON, _ := json.Marshal(pendingIDs)
	return fmt.Sprintf("{ rowOrder: %s, rowLabels: %s, pickedIds: %s, %s, %s, %s }",
		rowOrder,
		labelsJSON,
		pendingJSON,
		builderState,
		fmt.Sprintf(builderTags, tagsJSON, service.MaxTagLen, service.MaxTagLen, service.MaxTags, service.MaxTags),
		fmt.Sprintf(builderNaming, outfit != nil, order),
	)
}

const builderSnapshot = "$nextTick(() => { initialKey = stateKey(); savedIds = selectedItems.map(i => i.id) })"

func builderEditInit() string {
	return "setSelectedItems(JSON.parse($el.dataset.selected)); " + builderSnapshot
}

func builderDraftInit(existing bool) string {
	watch := "$nextTick(() => { $watch('selectedItems', () => $dispatch('draft-change')); $watch('tags', () => $dispatch('draft-change')); $watch('pendingAdds', () => $dispatch('draft-change')) }); " + builderSnapshot
	if existing {
		return "setSelectedItems(JSON.parse($el.dataset.selected)); " + watch
	}
	return watch
}

var builderTileSizes = map[string]string{
	"Outerwear":        "size-tile-xl",
	"Tops":             "size-tile-lg",
	"Dresses":          "size-tile-lg",
	"Bottoms":          "size-tile-lg",
	ai.OutdoorCategory: "size-tile-lg",
	"Shoes":            "size-tile-md",
}

func builderTileSize(category string) string {
	if size, ok := builderTileSizes[category]; ok {
		return size
	}
	return "size-tile-sm"
}

func builderRowCall(fn, category string) string {
	return fmt.Sprintf("%s('%s')", fn, category)
}

func builderRowID(category string) string {
	if category == "" {
		return "builder-row-other"
	}
	return fmt.Sprintf("builder-row-%s", strings.Trim(strings.ToLower(category), "_"))
}

func builderPickedListID(category string) string {
	return fmt.Sprintf("%s-picked", builderRowID(category))
}

func builderRowVisible(category string) string {
	return fmt.Sprintf("rowItems('%s').length || open === '%s' || rowHasPending('%s')", category, category, category)
}

func builderSuggestVals(category string) string {
	b, _ := json.Marshal(map[string]string{"category": category})
	return string(b)
}

const (
	builderSuggestInclude = "[name='tags'], #selected-items-list input[name='keep_item_ids']"
	builderSuggestRecover = "if (!$event.detail.successful) { stopAI('aiLoading', 'aiNote'); undo = null }"
)

const builderAddButtonClass = "text-ink bg-primary border-border rounded-btn shadow-btn mt-4 w-full cursor-pointer border-3 py-2 font-bold disabled:cursor-not-allowed disabled:opacity-50"

var builderAddChoices = []string{"Outerwear", "Tops", "Dresses", "Bottoms", "Shoes", "Accessories", ""}

func jsString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
