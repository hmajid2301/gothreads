package pages

import (
	"encoding/json"
	"fmt"
	"strings"
)

func (s builderSlot) outdoor() bool {
	return s.Chip != ""
}

func (s builderSlot) call(fn string) string {
	return fmt.Sprintf("%s(%s)", fn, jsString(s.Key))
}

func (s builderSlot) firstItem() string {
	return fmt.Sprintf("%s[0]", s.call("slotItems"))
}

func (s builderSlot) secondItem() string {
	return fmt.Sprintf("%s[1]", s.call("slotItems"))
}

func (s builderSlot) filled() string {
	return fmt.Sprintf("%s.length > 0", s.call("slotItems"))
}

func (s builderSlot) empty() string {
	return fmt.Sprintf("!%s.length", s.call("slotItems"))
}

func (s builderSlot) stacked() string {
	return fmt.Sprintf("%s.length > 1", s.call("slotItems"))
}

func (s builderSlot) extra() string {
	return fmt.Sprintf("'+' + (%s.length - 1)", s.call("slotItems"))
}

func (s builderSlot) choosing() string {
	return fmt.Sprintf("picker.slot === %s", jsString(s.Key))
}

func (s builderSlot) expanded() string {
	return fmt.Sprintf("(%s).toString()", s.choosing())
}

func (s builderSlot) ref(kind string) string {
	return fmt.Sprintf("slot-%s-%s", kind, s.Key)
}

func (s builderSlot) open() string {
	return s.call("openSlot")
}

func (s builderSlot) layer() string {
	return fmt.Sprintf("openSlot(%s, true)", jsString(s.Key))
}

func (s builderSlot) remove() string {
	return fmt.Sprintf("removeItem(%s.id)", s.firstItem())
}

func (s builderSlot) removeLabel() string {
	return fmt.Sprintf("'Remove ' + %s?.name", s.firstItem())
}

func (s builderSlot) changeLabel() string {
	return fmt.Sprintf("'Change ' + %s.map(i => i.name).join(' and ')", s.call("slotItems"))
}

func (s builderSlot) frontName() string {
	return fmt.Sprintf("%s?.name", s.firstItem())
}

func (s builderSlot) emptyLabel() string {
	if s.Chip != "" {
		return s.Chip
	}
	return fmt.Sprintf("＋ %s", s.Label)
}

func (s builderSlot) layerLabel() string {
	return fmt.Sprintf("Add a layer to %s", strings.ToLower(s.Label))
}

func builderSlotClass(s builderSlot) string {
	if s.Wide {
		return "col-span-2 flex min-w-0 flex-col gap-1.5"
	}
	return "flex min-w-0 flex-col gap-1.5"
}

var builderSlotRows = map[string]string{"Dresses": "Tops", "": "Accessories"}

const builderSlotState = `desktop: matchMedia('(min-width: 64rem)').matches, outdoorOpen: %t, slotRows: %s, pickerCollection: %s, picker: { slot: '', layer: false }, ` +
	`slotOf(i) { const r = this.rowOf(i); return this.slotRows[r] ?? r }, slotItems(s) { return this.selectedItems.filter(i => this.slotOf(i) === s) }, ` +
	`slotPending(s) { return this.pendingAdds.some(id => { const c = this.pendingSlots[id] ?? this.pendingCats[id]; return (this.slotRows[c] ?? c) === s }) }, ` +
	`showSlot(s) { return this.outdoorOpen || this.picker.slot === s || this.slotItems(s).length > 0 || this.slotPending(s) }, firstEmptySlot() { return ['Tops', 'Bottoms', 'Shoes'].find(s => !this.slotItems(s).length) ?? '' }, ` +
	`openSlot(s, layer = false, focus = true) { const root = this.$root; const sheet = this.$refs.picker; if (this.picker.slot !== s || this.picker.layer !== layer) this.$refs.pickerBody.replaceChildren(); this.picker = { slot: s, layer }; setTimeout(() => { root.dispatchEvent(new CustomEvent('builder-picker', { bubbles: true })); if (focus) sheet.focus() }) }, ` +
	`closePicker(returnTo = this.picker.slot) { if (!this.picker.slot) return; this.picker = { slot: '', layer: false }; const refs = this.$refs; this.$nextTick(() => this.focusSlot(refs, returnTo)) }, ` +
	`focusSlot(refs, s) { [refs['slot-change-' + s], refs['slot-empty-' + s], refs['slot-chip-' + s]].find(el => el?.getClientRects().length)?.focus() }, ` +
	`wrapTab(e) { if (this.desktop) return; const sheet = this.$refs.picker; const controls = [...sheet.querySelectorAll('a[href], button, input')].filter(el => el.tabIndex >= 0 && !el.disabled && el.getClientRects().length); const active = sheet.ownerDocument.activeElement; const edge = e.shiftKey ? (active === sheet || active === controls[0]) : active === controls.at(-1); if (!controls.length || !edge) return; e.preventDefault(); (e.shiftKey ? controls.at(-1) : controls[0]).focus() }, ` +
	`suggestSlot: '', suggestOne() { this.suggestSlot = this.picker.slot; this.startSuggest(); const root = this.$root; setTimeout(() => root.dispatchEvent(new CustomEvent('builder-suggest-one', { bubbles: true }))) }, suggestOneVals() { return JSON.stringify({ category: this.suggestSlot }) }, ` +
	`pickerSelected() { return this.selectedItems.map(i => i.id).join(',') }, pickerSelectedVals() { return JSON.stringify({ selected: this.pickerSelected() }) }, ` +
	`pickerVals() { return JSON.stringify({ selected: this.pickerSelected(), slot: this.picker.slot, layer: this.picker.layer ? '1' : '', collection: this.pickerCollection, only: this.onlyCollection ? '1' : '' }) }, ` +
	`pickFromPicker(d) { if (this.isSelected(d.id)) return this.removeItem(d.id); const s = this.slotOf({ category: d.category, outdoor: d.outdoor === 'true' }); if (!this.picker.layer) this.slotItems(this.picker.slot).forEach(i => this.removeItem(i.id)); this.toggleItem(d); const next = this.desktop ? this.firstEmptySlot() : ''; next ? this.openSlot(next) : this.closePicker(s) }, ` +
	`init() { const root = this.$root; matchMedia('(min-width: 64rem)').addEventListener('change', e => { this.desktop = e.matches; if (!e.matches) this.closePicker(null) }); this.$watch('itemsKey()', () => { if (this.picker.slot) root.dispatchEvent(new CustomEvent('builder-picker-refresh', { bubbles: true })) }); this.$nextTick(() => { const s = this.firstEmptySlot(); if (this.desktop && s) this.openSlot(s, false, false) }) }`

func builderSlotXData(in OutfitBuilderInput) string {
	rows, _ := json.Marshal(builderSlotRows)
	collection := ""
	if in.Collection != nil {
		collection = in.Collection.ID.String()
	}
	return fmt.Sprintf(builderSlotState, in.OutdoorOpen, rows, jsString(collection))
}

const builderNoteFilter = "item in selectedItems.filter(i => i.ai || i.reason || justAdded.includes(i.id))"

func builderSlotEmptyShape(s builderSlot) string {
	if s.Wide {
		return "h-18 gap-2"
	}
	return "h-full flex-col gap-0.5"
}

func builderShowAllClick(in OutfitBuilderInput) string {
	if in.Trip != nil {
		return "onlyCollection = false"
	}
	return "onlyCollection = false; if (picker.slot) openSlot(picker.slot, picker.layer)"
}
