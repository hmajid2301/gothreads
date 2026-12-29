package pages

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/transport/http/views/components"
)

type builderItem struct {
	ID        string               `json:"id"`
	Name      string               `json:"name"`
	Category  string               `json:"category"`
	ImageURL  string               `json:"imageUrl"`
	Layer     int                  `json:"layer"`
	Outdoor   bool                 `json:"outdoor"`
	PhotoTone components.PhotoTone `json:"photoTone"`
}

type OutfitBuilderInput struct {
	Items       []service.Item
	Outfit      *service.Outfit
	Suggestions []string
	Draft       bool
	Trip        *BuilderTrip
	Preselected []service.Item
	Reuse       BuilderReuse
	Plan        *BuilderPlan
	Collection  *BuilderCollection
	OutdoorOpen bool
}

type BuilderReuse struct {
	Match   service.Outfit
	ItemIDs []uuid.UUID
	Editing bool
}

func (in BuilderReuse) itemsKey() string {
	ids := make([]string, len(in.ItemIDs))
	for i, id := range in.ItemIDs {
		ids[i] = id.String()
	}
	slices.Sort(ids)
	return strings.Join(ids, ",")
}

func builderItemData(item service.Item) templ.Attributes {
	return templ.Attributes{
		"data-id":         item.ID.String(),
		"data-name":       item.Name,
		"data-category":   item.Category,
		"data-image-url":  components.Thumb(item.ImageURL),
		"data-layer":      fmt.Sprintf("%d", service.FlatLayLayer(item)),
		"data-outdoor":    fmt.Sprintf("%t", service.IsOutdoorLayer(item)),
		"data-photo-tone": string(components.Tone(item.ImageLuminance)),
	}
}

func builderNotWornLabel(nw service.NotWornItem) string {
	switch {
	case nw.Never:
		return "never worn"
	case nw.Days == 1:
		return "1 day"
	default:
		return fmt.Sprintf("%d days", nw.Days)
	}
}

type BuilderCollection struct {
	ID      uuid.UUID
	Name    string
	Members map[uuid.UUID]bool
}

func (in OutfitBuilderInput) collectionMembers() map[uuid.UUID]bool {
	if in.Collection == nil {
		return nil
	}
	return in.Collection.Members
}

type BuilderPlan struct {
	Day      time.Time
	Season   string
	Location string
	Weather  *service.Weather
	Modal    bool
	Week     bool
}

func (p BuilderPlan) calendarView() string {
	if p.Week {
		return "week"
	}
	return "month"
}

func (in OutfitBuilderInput) inModal() bool {
	return in.Plan != nil && in.Plan.Modal
}

func (p BuilderPlan) label() string {
	return p.Day.Format("Mon 2 Jan")
}

func (in OutfitBuilderInput) seasons() []string {
	if in.Outfit == nil && in.Plan != nil && in.Plan.Season != "" {
		return []string{in.Plan.Season}
	}
	return builderSeasons(in.Outfit)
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
	if in.Outfit == nil || in.Outfit.ID == uuid.Nil {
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
		out[i] = builderItem{ID: item.ID.String(), Name: item.Name, Category: item.Category, ImageURL: components.Thumb(item.ImageURL), Layer: service.FlatLayLayer(item), Outdoor: service.IsOutdoorLayer(item), PhotoTone: components.Tone(item.ImageLuminance)}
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
	if in.Trip != nil {
		return in.Trip.backURL()
	}
	if in.Plan != nil {
		return fmt.Sprintf("/calendar?month=%s", in.Plan.Day.Format("2006-01"))
	}
	switch in.mode() {
	case builderModeDraft:
		return "/outfits?tab=drafts"
	case builderModeEdit:
		return fmt.Sprintf("/outfits/%s", in.outfitID())
	default:
		return "/outfits"
	}
}

func builderActivePage(in OutfitBuilderInput) string {
	if in.Trip != nil {
		return "trips"
	}
	return "outfits"
}

func builderBackLabel(in OutfitBuilderInput) string {
	if in.Trip != nil {
		return "Back to trip"
	}
	if in.mode() == builderModeEdit {
		return "Back to outfit"
	}
	if in.Plan != nil {
		return "Back to calendar"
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
		attrs["@htmx:before-request"] = "$refs.autosave?.remove()"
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

type builderRow struct {
	Category      string
	Label         string
	Items         []service.Item
	AlwaysVisible bool
}

var (
	builderRowOrder    = []string{"Outerwear", "Tops", "Dresses", "Bottoms", "Shoes", "Accessories", "", ai.OutdoorCategory, ai.OutdoorAccessoriesCategory}
	builderAlwaysShown = []string{"Tops", "Bottoms", "Shoes"}
)

func builderRowKey(item service.Item) string {
	row := service.OutfitItemRow(item)
	if row == ai.OutdoorCategory || row == ai.OutdoorAccessoriesCategory || slices.Contains(service.ItemCategories, row) {
		return row
	}
	return ""
}

func builderRowLabel(category string) string {
	switch category {
	case "":
		return "Other"
	case ai.OutdoorCategory:
		return "Outdoor layer"
	case ai.OutdoorAccessoriesCategory:
		return "Outdoor accessories"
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

const builderState = `formEl() { return this.$el.closest('form') }, selectedItems: [], pickOrder: [], pendingAdds: [], pendingCats: {}, pendingSlots: {}, addPending(id, cat) { if (cat !== undefined && !(id in this.pendingCats)) { this.pendingCats[id] = cat; this.pendingSlots[id] = this.addSlot } if (!this.pendingAdds.includes(id)) this.pendingAdds.push(id) }, donePending(id) { this.pendingAdds = this.pendingAdds.filter(x => x !== id) }, forgetPending(id) { delete this.pendingCats[id] }, pendingIn(c) { return this.pendingAdds.some(id => this.pendingCats[id] === c) }, rowHasPending(c) { return Object.values(this.pendingCats).includes(c) }, addOpen: false, addCat: '', addSlot: '', addTab: 'link', addFile: '', startAdd(c) { this.addSlot = c; this.addCat = c === '__outdoor' ? 'Outerwear' : c === '__outdoor_accessories' ? 'Accessories' : c; this.addOpen = true; this.open = null }, firstEmptyRow() { return ['Tops', 'Bottoms', 'Shoes'].find(c => !this.rowItems(c).length) ?? 'Accessories' }, justAdded: [], reviewUrls: {}, savedIds: [], addJustAdded(d) { if (!this.isSelected(d.id)) this.toggleItem(d); if (!this.savedIds.includes(d.id)) this.savedIds.push(d.id); if (!this.justAdded.includes(d.id)) this.justAdded.push(d.id); this.reviewUrls[d.id] = d.reviewUrl }, leaveTo: '', aiAdded: 0, applySuggestion(items, name = '', description = '') { const before = new Set((this.undo?.items ?? []).map(i => i.id)); const f = this.formEl().elements; this.setSelectedItems(items.map(i => ({ ...i, ai: !before.has(i.id) && !!i.reason }))); if (name && f.namedItem('name')) { this.nameEdited = true; f.namedItem('name').value = name } if (f.namedItem('description')) f.namedItem('description').value = description; this.aiAdded = this.selectedItems.filter(i => !before.has(i.id)).length; if (before.size && this.aiAdded === 0) { this.undo = null; this.aiNote = 'Your outfit already looks complete' } }, aiLoading: false, aiJob: '', aiCancelled: [], cancelJob: '', suggestStarted(id) { if (this.aiLoading && !this.aiCancelled.includes(id)) this.aiJob = id }, suggestLive(id) { return !this.aiCancelled.includes(id) }, cancelSuggest() { const id = this.aiJob; if (!id) return; this.aiCancelled.push(id); this.cancelJob = id; this.aiJob = ''; this.stopAI('aiLoading', 'aiNote'); this.undo = null; const form = this.formEl(); setTimeout(() => form.dispatchEvent(new CustomEvent('builder-suggest-cancel', { bubbles: true }))) }, cancelVals() { return JSON.stringify({ job_id: this.cancelJob }) }, aiNote: '', ratingLoading: false, ratingNote: '', aiTimers: {}, undo: null, ratingKey: '', ratedKey: '', naming: false, itemsKey() { return this.selectedItems.map(i => i.id).sort().join() }, startAI(flag, note) { this[flag] = true; this[note] = ''; clearTimeout(this.aiTimers[flag]); clearTimeout(this.aiTimers[note]); this.aiTimers[flag] = setTimeout(() => { if (this[flag]) this[note] = 'Still working, this can take up to a minute…' }, 15000); this.aiTimers[note] = setTimeout(() => { if (this[flag]) { this[flag] = false; this[note] = 'That took too long. Try again.'; if (flag === 'aiLoading') this.undo = null } }, 90000) }, stopAI(flag, note, message = '') { this[flag] = false; this[note] = message; clearTimeout(this.aiTimers[flag]); clearTimeout(this.aiTimers[note]) }, startSuggest() { this.aiJob = ''; const f = this.formEl().elements; this.undo = { items: this.selectedItems.map(i => ({ ...i })), name: f.namedItem('name')?.value ?? '', description: f.namedItem('description')?.value ?? '', nameEdited: this.nameEdited }; this.startAI('aiLoading', 'aiNote') }, undoSuggestion() { if (!this.undo) return; const f = this.formEl().elements; this.setSelectedItems(this.undo.items); this.nameEdited = this.undo.nameEdited; if (f.namedItem('name')) f.namedItem('name').value = this.undo.name; if (f.namedItem('description')) f.namedItem('description').value = this.undo.description; this.undo = null }, startRate() { this.ratingKey = this.itemsKey(); this.startAI('ratingLoading', 'ratingNote') }, ratingArrived(el) { this.stopAI('ratingLoading', 'ratingNote'); this.ratedKey = this.ratingKey; setTimeout(() => el.scrollIntoView({ behavior: 'smooth', block: 'start' }), 100) }, open: null, initialKey: '', stateKey() { const f = this.formEl().elements; return JSON.stringify([this.tags, f.namedItem('name')?.value ?? '', f.namedItem('description')?.value ?? '', [...f].filter(e => e.name === 'seasons' && e.checked).map(e => e.value)]) }, get dirty() { return this.initialKey !== '' && (this.stateKey() !== this.initialKey || this.itemsKey() !== [...this.savedIds].sort().join()) }, matches(el, q) { const t = q.trim().toLowerCase(); return t === '' || t.split(/\s+/).every(w => el.dataset.search.includes(w)) }, isSelected(id) { return this.selectedItems.some(i => i.id === id) }, rowOf(i) { if (i.outdoor) return i.category === 'Accessories' ? '__outdoor_accessories' : '__outdoor'; return i.category !== '__outdoor' && i.category !== '__outdoor_accessories' && this.rowOrder.includes(i.category) ? i.category : '' }, rowItems(c) { return this.selectedItems.filter(i => this.rowOf(i) === c) }, sortByRow() { const r = i => this.rowOrder.indexOf(this.rowOf(i)); this.selectedItems = [...this.selectedItems].sort((a, b) => r(a) - r(b)) }, openRow(c) { this.open = c; this.$nextTick(() => this.$refs['row-' + c]?.scrollIntoView({ behavior: 'smooth', block: 'nearest' })) }, toggleRow(c) { this.open === c ? this.open = null : this.openRow(c) }, toggleItem({ id, name, category, imageUrl, layer, outdoor, photoTone }) { if (this.isSelected(id)) return this.removeItem(id); this.selectedItems.push({ id, name, category, imageUrl, layer: Number(layer ?? 99), outdoor: outdoor === true || outdoor === 'true', photoTone: photoTone ?? '' }); this.pickOrder = [...this.pickOrder.filter(x => x !== id), id]; this.sortByRow() }, pickItem(data) { const adding = !this.isSelected(data.id); this.toggleItem(data); if (adding) this.open = null }, removeItem(id) { this.selectedItems = this.selectedItems.filter(i => i.id !== id); this.pickOrder = this.pickOrder.filter(x => x !== id) }, swap(id) { const item = this.selectedItems.find(i => i.id === id); if (!item) return; this.removeItem(id); this.openRow(this.rowOf(item)) }, setSelectedItems(items) { this.selectedItems = items.map(i => ({ ...i, layer: Number(i.layer ?? 99), outdoor: i.outdoor === true, ai: i.ai === true })); this.pickOrder = this.selectedItems.map(i => i.id); this.sortByRow() }, gopherIds() { const ids = new Set(this.selectedItems.map(i => i.id)); return this.pickOrder.filter(id => ids.has(id)).join(',') }`

const builderTags = `tags: %s, tagDraft: '', tagError: '', addTag(raw) { const t = String(raw ?? '').trim().toLowerCase().split(/\s+/).filter(Boolean).join(' '); this.tagDraft = ''; if (t === '' || this.tags.includes(t)) return; if ([...t].length > %d) { this.tagError = 'Tags can be at most %d characters'; return } if (this.tags.length >= %d) { this.tagError = 'At most %d tags'; return } this.tagError = ''; this.tags.push(t) }, removeTag(t) { this.tags = this.tags.filter(x => x !== t); this.tagError = '' }`

const builderNaming = `nameEdited: %t, defaultName() { const order = %s; const rank = c => { const i = order.indexOf(c); return i < 0 ? order.length : i }; const core = this.selectedItems.filter(i => !i.outdoor); return [...(core.length ? core : this.selectedItems)].sort((a, b) => rank(a.category) - rank(b.category)).slice(0, 2).map(i => i.name).join(' + ') }`

func builderXData(in OutfitBuilderInput) string {
	outfit := in.Outfit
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
	return fmt.Sprintf("{ onlyCollection: %t, rowOrder: %s, rowLabels: %s, pickedIds: %s, %s, %s, %s%s%s }",
		in.Collection != nil,
		rowOrder,
		labelsJSON,
		pendingJSON,
		builderState,
		fmt.Sprintf(builderTags, tagsJSON, service.MaxTagLen, service.MaxTagLen, service.MaxTags, service.MaxTags),
		fmt.Sprintf(builderNaming, outfit != nil, order),
		builderTripState(in),
		builderCanvasState(in),
	)
}

func builderCanvasState(in OutfitBuilderInput) string {
	if in.Trip != nil {
		return ""
	}
	return fmt.Sprintf(", %s", builderSlotXData(in))
}

const builderSnapshot = "$nextTick(() => { initialKey = stateKey(); savedIds = selectedItems.map(i => i.id) })"

func builderEditInit() string {
	return "setSelectedItems(JSON.parse($el.dataset.selected)); " + builderSnapshot
}

func (in OutfitBuilderInput) selected() []service.Item {
	if in.Outfit != nil {
		return in.Outfit.Items
	}
	return in.Preselected
}

func builderDraftInit(existing bool) string {
	watch := "$nextTick(() => { $watch('selectedItems', () => $dispatch('draft-change')); $watch('tags', () => $dispatch('draft-change')); $watch('pendingAdds', () => $dispatch('draft-change')) }); " + builderSnapshot
	if existing {
		return "setSelectedItems(JSON.parse($el.dataset.selected)); " + watch
	}
	return watch
}

var builderTileSizes = map[string]string{
	"Outerwear":                   "size-tile-xl",
	"Tops":                        "size-tile-lg",
	"Dresses":                     "size-tile-lg",
	"Bottoms":                     "size-tile-lg",
	ai.OutdoorCategory:            "size-tile-lg",
	ai.OutdoorAccessoriesCategory: "size-tile-sm",
	"Shoes":                       "size-tile-md",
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
	builderSuggestInclude = "[name='tags'], #selected-items-list input[name='keep_item_ids'], #outfit-suggestion-brief, #outfit-planned-on"
	builderSuggestRecover = "if (!$event.detail.successful) { stopAI('aiLoading', 'aiNote'); undo = null }"
)

const builderAddButtonClass = "text-ink bg-primary border-border rounded-btn shadow-btn mt-4 w-full cursor-pointer border-3 py-2 font-bold disabled:cursor-not-allowed disabled:opacity-50"

var builderAddChoices = []string{"Outerwear", "Tops", "Dresses", "Bottoms", "Shoes", "Accessories", ""}

func jsString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

const builderNameInclude = "#selected-items-list input[name='item_ids'], #outfit-description, #outfit-name, #name-outfit-context"

func builderNameSuggest() components.AIButtonInput {
	return components.AIButtonInput{
		Label:        "Suggest",
		PendingLabel: "Naming…",
		Action:       service.AIOutfitName,
		Size:         components.AIButtonSmall,
		Attrs: templ.Attributes{
			"hx-post":             "/outfits/name",
			"hx-include":          builderNameInclude,
			"hx-swap":             "none",
			"@click":              "naming = true",
			"@htmx:after-request": "naming = false",
			":disabled":           "selectedItems.length === 0 || naming",
			"aria-label":          "Suggest a name",
			"title":               "Pick some items, then let AI name the outfit",
		},
	}
}

func builderFinishButton(trip *BuilderTrip) components.AIButtonInput {
	in := components.AIButtonInput{
		Label:        "Finish with AI",
		PendingLabel: "Thinking…",
		Action:       service.AIOutfitSuggest,
		Attrs: templ.Attributes{
			"hx-post":             builderSuggestURL(trip),
			"hx-include":          builderSuggestFields(trip),
			"hx-swap":             "none",
			"@click":              "startSuggest()",
			"@htmx:after-request": builderSuggestRecover,
			":disabled":           "aiLoading",
			"title":               "Uses your preferences, tags and selected pieces.",
		},
		Cancel: builderSuggestCancel,
	}
	if trip != nil {
		in.Label = "Dress with AI"
		in.LabelExpr = "bagOnly ? 'Finish from bag' : (selectedItems.length ? 'Finish with AI' : 'Dress with AI')"
		in.Action = service.AITripSuggest
	}
	return in
}

var builderSuggestCancel = templ.Attributes{"@click": "cancelSuggest()", ":disabled": "!aiJob"}

func builderAIPending(in components.AIButtonInput) components.AIButtonInput {
	in.State = components.AIPending
	return in
}

func (in OutfitBuilderInput) detailsOpen() bool {
	o := in.Outfit
	return o != nil && (o.Description != "" || len(o.Tags) > 0 || len(o.Seasons) > 0)
}
