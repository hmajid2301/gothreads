package service

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/clock"
	"gothreads/internal/service/achievements"
	"gothreads/internal/service/colours"
	"gothreads/internal/service/formality"
)

const ImportMaxListedProblems = 50

var currencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)

type ImportFiles interface {
	Has(file string) bool
	CheckImage(file string) error
}

type importValidator struct {
	errors   []string
	warnings []string
	files    ImportFiles
}

func (v *importValidator) errf(format string, args ...any) {
	v.errors = append(v.errors, fmt.Sprintf(format, args...))
}

func (v *importValidator) warnf(format string, args ...any) {
	v.warnings = append(v.warnings, fmt.Sprintf(format, args...))
}

func ValidateExport(e *Export, files ImportFiles) (errs, warnings []string) {
	v := &importValidator{files: files}
	v.settings(e)
	occasions := v.occasions(e.Occasions)
	items := v.items(e.Items)
	outfits := v.outfits(e.Outfits, items)
	entries := v.calendar(e.Calendar, outfits, items, occasions)
	v.wears(e.WearHistory, items, entries)
	v.washes(e.WashEvents, items)
	v.repairs(e.Repairs, items)
	v.colourOverrides(e.ColourOverrides)
	v.insightStates(e.InsightStates)
	v.collections(e.Collections, items)
	trips := v.trips(e.Trips, items, outfits)
	v.achievements(e.Achievements, achievementRefs{items: items, outfits: outfits, trips: trips})
	v.wishlist(e.Wishlist)
	v.fit(&e.Fit, items)
	v.images(e)
	for _, missing := range e.MissingFiles {
		v.warnf("%s was missing when this export was made.", missing)
	}
	return v.errors, v.warnings
}

func (v *importValidator) images(e *Export) {
	forEachExportImage(e, func(img *ExportImage) {
		switch {
		case img.File == "" || v.files == nil:
		case !v.files.Has(img.File):
			v.warnf("%s is listed in export.json but isn't in the ZIP; it will be skipped.", img.File)
		case v.files.CheckImage(img.File) != nil:
			v.warnf("%s isn't a usable image; it will be skipped.", img.File)
		}
	})
}

func (v *importValidator) settings(e *Export) {
	s := e.Settings
	if s.LaundryThreshold < 1 {
		v.errf("Settings: laundry threshold must be 1 or more.")
	}
	for category, threshold := range s.CategoryLaundryThresholds {
		if threshold < 0 {
			v.errf("Settings: laundry threshold for %s must be 0 or more.", category)
		}
	}
	if s.MinFit < 0 || s.MinFit > int(FitPerfect) {
		v.errf("Settings: minimum fit %d is out of range.", s.MinFit)
	}
	if s.Location != nil && strings.TrimSpace(s.Location.Name) == "" {
		v.errf("Settings: location has no name.")
	}
	if s.Location != nil && s.Location.Timezone != "" && !clock.Valid(s.Location.Timezone) {
		v.errf("Settings: location timezone %q is not a known timezone.", s.Location.Timezone)
	}
	if u := e.Sizes.Units; u != "" && u != string(UnitsMetric) && u != string(UnitsImperial) {
		v.errf("Sizes: unknown units %q.", u)
	}
	kinds := map[string]bool{}
	for _, m := range e.Sizes.Measurements {
		if !slices.Contains(MeasurementKinds, MeasurementKind(m.Kind)) {
			v.errf("Sizes: unknown measurement %q.", m.Kind)
		}
		if m.Value <= 0 {
			v.errf("Sizes: measurement %s must be more than 0.", m.Kind)
		}
		if kinds[m.Kind] {
			v.errf("Sizes: measurement %s is listed twice.", m.Kind)
		}
		kinds[m.Kind] = true
	}
	seen := map[string]bool{}
	for _, m := range e.Sizes.MySizes {
		if m.Category == "" || m.System == "" || m.Value == "" {
			v.errf("Sizes: a saved size is missing its category, system or value.")
			continue
		}
		key := fmt.Sprintf("%s|%s|%s", m.Category, m.System, strings.ToLower(m.Brand))
		if seen[key] {
			v.errf("Sizes: the %s %s size for %q is listed twice.", m.Category, m.System, m.Brand)
		}
		seen[key] = true
	}
}

func (v *importValidator) occasions(list []ExportOccasion) map[uuid.UUID]bool {
	ids := map[uuid.UUID]bool{}
	names := map[string]bool{}
	for _, o := range list {
		where := fmt.Sprintf("Occasion %q", o.Name)
		v.uniqueID(ids, o.ID, where)
		if o.Name != strings.TrimSpace(o.Name) || !lengthBetween(o.Name, 1, 32) {
			v.errf("%s: name must be 1 to 32 characters.", where)
		}
		if names[strings.ToLower(o.Name)] {
			v.errf("%s: another occasion has the same name.", where)
		}
		names[strings.ToLower(o.Name)] = true
	}
	return ids
}

func (v *importValidator) items(list []ExportItem) map[uuid.UUID]bool {
	ids := map[uuid.UUID]bool{}
	photos := map[uuid.UUID]bool{}
	for i := range list {
		item := &list[i]
		where := fmt.Sprintf("Item %q", item.Name)
		v.uniqueID(ids, item.ID, where)
		for _, p := range item.Photos {
			v.photoID(photos, p.ID, where)
		}
		if !item.IsDraft && item.Category == "" {
			v.errf("%s: category is required.", where)
		}
		if item.AccessoryType != "" && (!slices.Contains(AccessoryTypes, item.AccessoryType) || item.Category != "Accessories") {
			v.errf("%s: accessory type %q isn't allowed.", where, item.AccessoryType)
		}
		if item.OuterwearType != "" && (!slices.Contains(OuterwearTypes, item.OuterwearType) || item.Category != "Outerwear") {
			v.errf("%s: outerwear type %q isn't allowed.", where, item.OuterwearType)
		}
		v.swatch(where, item.ColorSwatch)
		v.seasons(where, item.Seasons)
		if item.Size != nil {
			v.size(where, item.Size)
		}
		if len(item.Materials) > 10 {
			v.errf("%s: at most 10 materials.", where)
		}
		if utf8.RuneCountInString(item.WashingDetails) > 2000 {
			v.errf("%s: washing details are longer than 2000 characters.", where)
		}
		v.money(where, "price", item.Price)
		if item.LaundryThreshold != nil && *item.LaundryThreshold < 0 {
			v.errf("%s: laundry threshold must be 0 or more.", where)
		}
		if item.WearsSinceWash < 0 {
			v.errf("%s: wears since wash must be 0 or more.", where)
		}
		if item.Fit != nil {
			if !FitLevel(item.Fit.Level).Valid() {
				v.errf("%s: fit level %d is out of range.", where, item.Fit.Level)
			}
			if item.Fit.SetBy != string(FitSetByAI) && item.Fit.SetBy != string(FitSetByYou) {
				v.errf("%s: fit set by %q isn't allowed.", where, item.Fit.SetBy)
			}
		}
		poses := map[string]bool{}
		for _, p := range item.FitPhotos {
			if _, ok := ParseFitPose(p.Pose); !ok {
				v.errf("%s: unknown fit photo pose %q.", where, p.Pose)
			}
			if poses[p.Pose] {
				v.errf("%s: two fit photos for the %s pose.", where, p.Pose)
			}
			poses[p.Pose] = true
		}
		v.date(where, "acquired on", item.AcquiredOn)
		v.archive(where, item)
		if item.Formality != "" && !slices.Contains(formality.Values, item.Formality) {
			v.errf("%s: unknown formality %q.", where, item.Formality)
		}
	}
	return ids
}

func (v *importValidator) archive(where string, item *ExportItem) {
	if item.ArchivedAt == nil {
		if item.ArchiveDestination != "" || item.ArchiveWhy != "" || item.ArchiveAmount != nil || item.LeftOn != "" {
			v.errf("%s: archive details on an item that isn't archived.", where)
		}
		return
	}
	if item.ArchiveDestination != "" && !archiveOption(ArchiveDestinations, item.ArchiveDestination) {
		v.errf("%s: unknown archive destination %q.", where, item.ArchiveDestination)
	}
	if item.ArchiveWhy != "" && !archiveOption(ArchiveWhys, item.ArchiveWhy) {
		v.errf("%s: unknown archive reason %q.", where, item.ArchiveWhy)
	}
	if item.ArchiveAmount != nil && item.ArchiveDestination != "sold" && item.ArchiveDestination != "returned" {
		v.errf("%s: an archive amount needs the sold or returned destination.", where)
	}
	v.money(where, "archive amount", item.ArchiveAmount)
	v.date(where, "left on", item.LeftOn)
}

func (v *importValidator) outfits(list []ExportOutfit, items map[uuid.UUID]bool) map[uuid.UUID]bool {
	ids := map[uuid.UUID]bool{}
	photos := map[uuid.UUID]bool{}
	for _, o := range list {
		where := fmt.Sprintf("Outfit %q", o.Name)
		v.uniqueID(ids, o.ID, where)
		for _, p := range o.Photos {
			v.photoID(photos, p.ID, where)
		}
		if !o.IsDraft && o.Name == "" {
			v.errf("%s: name is required.", where)
		}
		v.seasons(where, o.Seasons)
		if o.ManualRating != nil && (*o.ManualRating < 0 || *o.ManualRating > 10) {
			v.errf("%s: rating must be 0 to 10.", where)
		}
		tags := map[string]bool{}
		for _, tag := range o.Tags {
			if tag != strings.ToLower(strings.TrimSpace(tag)) || !lengthBetween(tag, 1, 24) {
				v.errf("%s: tag %q must be 1 to 24 lower-case characters.", where, tag)
			}
			if tags[tag] {
				v.errf("%s: tag %q is listed twice.", where, tag)
			}
			tags[tag] = true
		}
		seen := map[uuid.UUID]bool{}
		for _, it := range o.Items {
			v.ref(items, it.ItemID, where, "item")
			if seen[it.ItemID] {
				v.errf("%s: an item is listed twice.", where)
			}
			seen[it.ItemID] = true
		}
	}
	return ids
}

func (v *importValidator) calendar(list []ExportCalendarDay, outfits, items, occasions map[uuid.UUID]bool) map[uuid.UUID]bool {
	ids := map[uuid.UUID]bool{}
	for _, d := range list {
		where := fmt.Sprintf("Calendar entry on %s", d.Date)
		v.uniqueID(ids, d.ID, where)
		v.requiredDate(where, "date", d.Date)
		if d.Status != string(OutfitDayPlanned) && d.Status != string(OutfitDayWorn) {
			v.errf("%s: unknown status %q.", where, d.Status)
		}
		if d.Label != "" && (d.Label != strings.TrimSpace(d.Label) || !lengthBetween(d.Label, 1, 40)) {
			v.errf("%s: label must be 1 to 40 characters.", where)
		}
		v.ref(outfits, d.OutfitID, where, "outfit")
		v.refsUnique(items, d.ItemIDs, where, "item")
		v.refsUnique(occasions, d.OccasionIDs, where, "occasion")
	}
	return ids
}

func (v *importValidator) wears(list []ExportWear, items, entries map[uuid.UUID]bool) {
	ids := map[uuid.UUID]bool{}
	for _, w := range list {
		where := fmt.Sprintf("Wear on %s", w.WornOn)
		v.uniqueID(ids, w.ID, where)
		v.requiredDate(where, "date", w.WornOn)
		if w.Source != string(WearSourceManual) && w.Source != string(WearSourceCalendar) {
			v.errf("%s: unknown source %q.", where, w.Source)
		}
		v.ref(items, w.ItemID, where, "item")
		if w.CalendarEntryID != nil {
			v.ref(entries, *w.CalendarEntryID, where, "calendar entry")
		}
	}
}

func (v *importValidator) washes(list []ExportWash, items map[uuid.UUID]bool) {
	ids := map[uuid.UUID]bool{}
	for _, w := range list {
		where := fmt.Sprintf("Wash on %s", w.WashedOn)
		v.uniqueID(ids, w.ID, where)
		v.requiredDate(where, "date", w.WashedOn)
		if w.WearsBefore < 0 {
			v.errf("%s: wears before must be 0 or more.", where)
		}
		v.ref(items, w.ItemID, where, "item")
	}
}

func (v *importValidator) repairs(list []ExportRepair, items map[uuid.UUID]bool) {
	ids := map[uuid.UUID]bool{}
	photos := map[uuid.UUID]bool{}
	for _, r := range list {
		where := fmt.Sprintf("Repair %q", r.Description)
		v.uniqueID(ids, r.ID, where)
		v.ref(items, r.ItemID, where, "item")
		if !archiveOption(RepairKinds, r.Kind) {
			v.errf("%s: unknown kind %q.", where, r.Kind)
		}
		if !lengthBetween(r.Description, 1, 200) {
			v.errf("%s: description must be 1 to 200 characters.", where)
		}
		v.money(where, "cost", r.Cost)
		if utf8.RuneCountInString(r.DoneBy) > 100 {
			v.errf("%s: done by is longer than 100 characters.", where)
		}
		dropped := v.date(where, "dropped on", r.DroppedOn)
		due := v.date(where, "due on", r.DueOn)
		done := v.date(where, "done on", r.DoneOn)
		if done.IsZero() && dropped.IsZero() {
			v.errf("%s: an open repair needs a dropped-off date.", where)
		}
		if !dropped.IsZero() && !done.IsZero() && done.Before(dropped) {
			v.errf("%s: done before it was dropped off.", where)
		}
		if !dropped.IsZero() && !due.IsZero() && due.Before(dropped) {
			v.errf("%s: due before it was dropped off.", where)
		}
		for _, p := range r.Photos {
			v.photoID(photos, p.Image.ID, where)
			if !archiveOption(RepairPhotoStages, p.Stage) {
				v.errf("%s: unknown photo stage %q.", where, p.Stage)
			}
		}
	}
}

func (v *importValidator) colourOverrides(list []ExportColourOverride) {
	seen := map[string]bool{}
	for _, o := range list {
		where := fmt.Sprintf("Colour rule %s + %s", o.SwatchA, o.SwatchB)
		if !slices.Contains(colours.Swatches, o.SwatchA) || !slices.Contains(colours.Swatches, o.SwatchB) {
			v.errf("%s: unknown colour.", where)
		}
		if isPatternSwatch(o.SwatchA) && isPatternSwatch(o.SwatchB) {
			v.errf("%s: two patterns can't have a rule.", where)
		}
		if o.Verdict != "clash" && o.Verdict != "fine" {
			v.errf("%s: unknown verdict %q.", where, o.Verdict)
		}
		key := o.SwatchA + "|" + o.SwatchB
		if seen[key] {
			v.errf("%s: listed twice.", where)
		}
		seen[key] = true
	}
}

func (v *importValidator) insightStates(list []ExportInsightState) {
	seen := map[string]bool{}
	for _, st := range list {
		where := fmt.Sprintf("Insight %s", st.Key)
		if rule, err := InsightRule(st.Key); err != nil {
			v.errf("%s: unknown insight.", where)
		} else if rule != st.Rule {
			v.errf("%s: rule %q doesn't match the key.", where, st.Rule)
		}
		if !ValidInsightState(st.State) {
			v.errf("%s: unknown state %q.", where, st.State)
		}
		switch {
		case st.State == InsightSnoozed:
			v.requiredDate(where, "snooze date", st.SnoozeUntil)
		case st.SnoozeUntil != "":
			v.errf("%s: only snoozed insights have a snooze date.", where)
		}
		if seen[st.Key] {
			v.errf("%s: listed twice.", where)
		}
		seen[st.Key] = true
	}
}

func isPatternSwatch(s string) bool {
	return s == "Pattern" || s == "Stripes"
}

func (v *importValidator) collections(list []ExportCollection, items map[uuid.UUID]bool) {
	ids := map[uuid.UUID]bool{}
	names := map[string]bool{}
	for _, c := range list {
		where := fmt.Sprintf("Collection %q", c.Name)
		v.uniqueID(ids, c.ID, where)
		if !lengthBetween(strings.TrimSpace(c.Name), 1, 60) {
			v.errf("%s: name must be 1 to 60 characters.", where)
		}
		if names[strings.ToLower(c.Name)] {
			v.errf("%s: another collection has the same name.", where)
		}
		names[strings.ToLower(c.Name)] = true
		if utf8.RuneCountInString(c.Description) > 500 {
			v.errf("%s: description is longer than 500 characters.", where)
		}
		if c.Season != "" && !slices.Contains(CollectionSeasons, c.Season) {
			v.errf("%s: unknown season %q.", where, c.Season)
		}
		if c.TargetCount != nil && (*c.TargetCount < 1 || *c.TargetCount > 200) {
			v.errf("%s: target must be 1 to 200.", where)
		}
		seen := map[uuid.UUID]bool{}
		for _, it := range c.Items {
			v.ref(items, it.ItemID, where, "item")
			if seen[it.ItemID] {
				v.errf("%s: an item is listed twice.", where)
			}
			seen[it.ItemID] = true
		}
	}
}

func (v *importValidator) trips(list []ExportTrip, items, outfits map[uuid.UUID]bool) map[uuid.UUID]bool {
	ids := map[uuid.UUID]bool{}
	for _, t := range list {
		where := fmt.Sprintf("Trip to %q", t.Destination)
		v.uniqueID(ids, t.ID, where)
		if strings.TrimSpace(t.Destination) == "" {
			v.errf("%s: destination is required.", where)
		}
		depart := v.requiredDate(where, "departure", t.DepartOn)
		ret := v.requiredDate(where, "return", t.ReturnOn)
		if !depart.IsZero() && !ret.IsZero() {
			if days := int(ret.Sub(depart).Hours() / 24); days < 0 || days > 13 {
				v.errf("%s: trips last 1 to 14 days.", where)
			}
		}
		if !slices.Contains([]string{"personal_item", "carry_on", "checked"}, t.Bag) {
			v.errf("%s: unknown bag %q.", where, t.Bag)
		}
		if t.ShoeCap != nil && *t.ShoeCap <= 0 {
			v.errf("%s: shoe limit must be more than 0.", where)
		}
		tripItems := map[uuid.UUID]bool{}
		for _, it := range t.Items {
			v.ref(items, it.ItemID, where, "item")
			if tripItems[it.ItemID] {
				v.errf("%s: an item is listed twice.", where)
			}
			tripItems[it.ItemID] = true
			if it.Worn && it.Packed {
				v.errf("%s: an item can't be both worn and packed.", where)
			}
		}
		looks := map[string]bool{}
		for _, l := range t.Looks {
			v.requiredDate(where, "look date", l.Date)
			if looks[l.Date] {
				v.errf("%s: two looks on %s.", where, l.Date)
			}
			looks[l.Date] = true
			v.refsUnique(tripItems, l.ItemIDs, where, "packed item")
		}
		days := map[string]bool{}
		for _, d := range t.DayDrafts {
			v.requiredDate(where, "draft day", d.Day)
			v.ref(outfits, d.OutfitID, where, "outfit")
			if days[d.Day] {
				v.errf("%s: two drafts on %s.", where, d.Day)
			}
			days[d.Day] = true
		}
	}
	return ids
}

type achievementRefs struct {
	items, outfits, trips map[uuid.UUID]bool
}

func (v *importValidator) achievements(list []ExportAchievement, refs achievementRefs) {
	seen := map[string]bool{}
	for _, a := range list {
		where := fmt.Sprintf("Achievement %s %q", a.Kind, a.RefKey)
		if !achievements.Kind(a.Kind).Valid() {
			v.errf("%s: kind must be 1 to 50 characters.", where)
		}
		if !achievements.ValidRefKey(a.RefKey) {
			v.errf("%s: ref key is too long.", where)
		}
		// Remapping with no IDs normalises keys such as wild_pair's sorted pair, as the import will.
		ref := achievements.RemapRefKey(achievements.RemapRefKeyInput{Kind: achievements.Kind(a.Kind), Key: a.RefKey})
		key := fmt.Sprintf("%s\x00%s", a.Kind, ref)
		if seen[key] {
			v.errf("%s: listed twice.", where)
		}
		seen[key] = true
		v.requiredDate(where, "earned date", a.EarnedOn)
		if len(a.Payload) > 0 {
			var obj map[string]any
			if err := json.Unmarshal(a.Payload, &obj); err != nil || obj == nil {
				v.errf("%s: payload must be a JSON object.", where)
			}
		}
		for _, r := range []struct {
			id    *uuid.UUID
			known map[uuid.UUID]bool
			what  string
		}{{a.ItemID, refs.items, "item"}, {a.OutfitID, refs.outfits, "outfit"}, {a.TripID, refs.trips, "trip"}} {
			if r.id != nil {
				v.ref(r.known, *r.id, where, r.what)
			}
		}
	}
}

func (v *importValidator) wishlist(list []ExportWant) {
	ids := map[uuid.UUID]bool{}
	photos := map[uuid.UUID]bool{}
	for _, w := range list {
		where := fmt.Sprintf("Wishlist %q", w.Name)
		v.uniqueID(ids, w.ID, where)
		if w.Kind != "style" && w.Kind != "product" {
			v.errf("%s: unknown kind %q.", where, w.Kind)
		}
		if w.Category != "" && !slices.Contains(ItemCategories, w.Category) {
			v.errf("%s: unknown category %q.", where, w.Category)
		}
		if (w.SizeSystem == "") != (w.SizeValue == "") {
			v.errf("%s: size needs both a system and a value.", where)
		}
		if w.SizeSystem != "" {
			v.size(where, &ExportSize{System: w.SizeSystem, Value: w.SizeValue})
		}
		v.swatch(where, w.Swatch)
		if w.Formality != "" && !slices.Contains(formality.Values, w.Formality) {
			v.errf("%s: unknown formality %q.", where, w.Formality)
		}
		if utf8.RuneCountInString(w.Brand) > 100 {
			v.errf("%s: brand is longer than 100 characters.", where)
		}
		if utf8.RuneCountInString(w.FitLine) > 300 {
			v.errf("%s: fit line is longer than 300 characters.", where)
		}
		links := map[uuid.UUID]bool{}
		for _, l := range w.Links {
			v.uniqueID(ids, l.ID, where+" link")
			links[l.ID] = true
			if l.URL == "" {
				v.errf("%s: a link has no URL.", where)
			}
			v.money(where, "link price", l.Price)
		}
		for _, p := range w.Photos {
			v.photoID(photos, p.Image.ID, where)
			if p.LinkID != nil {
				v.ref(links, *p.LinkID, where, "link")
			}
		}
	}
}

func (v *importValidator) fit(f *ExportFitData, items map[uuid.UUID]bool) {
	guides := map[uuid.UUID]bool{}
	for _, g := range f.Guides {
		where := fmt.Sprintf("Fit guide %q", g.Title)
		v.uniqueID(guides, g.ID, where)
		if g.ItemID != nil {
			v.ref(items, *g.ItemID, where, "item")
		}
		switch g.Kind {
		case "link":
			if g.URL == "" {
				v.errf("%s: a link guide needs a URL.", where)
			}
		case "photo":
			if g.Image == nil || g.Image.File == "" {
				v.warnf("%s: the guide photo is missing; the guide will be skipped.", where)
			}
		default:
			v.errf("%s: unknown kind %q.", where, g.Kind)
		}
		if !lengthBetween(g.Title, 1, 200) {
			v.errf("%s: title must be 1 to 200 characters.", where)
		}
	}
	ruleIDs := map[uuid.UUID]bool{}
	for _, r := range f.Rules {
		where := fmt.Sprintf("Fit rule %q", r.Name)
		v.uniqueID(ruleIDs, r.ID, where)
		if !lengthBetween(r.Name, 1, 32) {
			v.errf("%s: name must be 1 to 32 characters.", where)
		}
		if !lengthBetween(r.Rule, 1, 160) {
			v.errf("%s: rule must be 1 to 160 characters.", where)
		}
		if r.GuideID != nil {
			v.ref(guides, *r.GuideID, where, "guide")
		}
	}
	checks := map[uuid.UUID]bool{}
	for _, c := range f.Checks {
		where := "Fit check"
		v.uniqueID(checks, c.ID, where)
		v.ref(items, c.ItemID, where, "item")
		if !slices.Contains([]string{"pending", "done", "failed", "saved", "discarded"}, c.Status) {
			v.errf("%s: unknown status %q.", where, c.Status)
		}
		v.fitLevel(where, c.Level)
		v.fitLevel(where, c.SavedLevel)
	}
	eventIDs := map[uuid.UUID]bool{}
	for _, e := range f.Events {
		where := "Fit history"
		v.uniqueID(eventIDs, e.ID, where)
		v.ref(items, e.ItemID, where, "item")
		v.fitLevel(where, e.Level)
		if e.SetBy != "" && e.SetBy != string(FitSetByAI) && e.SetBy != string(FitSetByYou) {
			v.errf("%s: set by %q isn't allowed.", where, e.SetBy)
		}
	}
}

func (v *importValidator) fitLevel(where string, level *int) {
	if level != nil && !FitLevel(*level).Valid() {
		v.errf("%s: fit level %d is out of range.", where, *level)
	}
}

func (v *importValidator) uniqueID(seen map[uuid.UUID]bool, id uuid.UUID, where string) {
	if id.IsNil() {
		v.errf("%s: missing id.", where)
		return
	}
	if seen[id] {
		v.errf("%s: id %s is used twice.", where, id)
	}
	seen[id] = true
}

// Older exports may leave photo IDs out; the remap gives those a fresh ID.
func (v *importValidator) photoID(seen map[uuid.UUID]bool, id uuid.UUID, where string) {
	if id.IsNil() {
		return
	}
	if seen[id] {
		v.errf("%s: photo id %s is used twice.", where, id)
	}
	seen[id] = true
}

func (v *importValidator) ref(known map[uuid.UUID]bool, id uuid.UUID, where, what string) {
	if !known[id] {
		v.errf("%s: unknown %s %s.", where, what, id)
	}
}

func (v *importValidator) refsUnique(known map[uuid.UUID]bool, ids []uuid.UUID, where, what string) {
	seen := map[uuid.UUID]bool{}
	for _, id := range ids {
		v.ref(known, id, where, what)
		if seen[id] {
			v.errf("%s: %s %s is listed twice.", where, what, id)
		}
		seen[id] = true
	}
}

func (v *importValidator) swatch(where, swatch string) {
	if swatch != "" && !slices.Contains(colours.Swatches, swatch) {
		v.errf("%s: unknown colour swatch %q.", where, swatch)
	}
}

func (v *importValidator) seasons(where string, seasons []string) {
	for _, s := range seasons {
		if !slices.Contains(Seasons, s) {
			v.errf("%s: unknown season %q.", where, s)
		}
	}
}

func (v *importValidator) size(where string, s *ExportSize) {
	if _, ok := sizeSystemLabels[SizeSystem(s.System)]; !ok {
		v.errf("%s: unknown size system %q.", where, s.System)
	}
	if !lengthBetween(s.Value, 1, 100) {
		v.errf("%s: size must be 1 to 100 characters.", where)
	}
	if len(s.Extra) > 3 {
		v.errf("%s: at most 3 extra sizes.", where)
	}
	if s.Fit != "" && !slices.Contains([]string{"small", "true", "large"}, s.Fit) {
		v.errf("%s: unknown size fit %q.", where, s.Fit)
	}
	if utf8.RuneCountInString(s.FitNote) > 100 {
		v.errf("%s: size note is longer than 100 characters.", where)
	}
}

func (v *importValidator) money(where, what string, m *ExportMoney) {
	if m == nil {
		return
	}
	if m.Minor < 0 {
		v.errf("%s: %s can't be negative.", where, what)
	}
	if !currencyPattern.MatchString(m.Currency) {
		v.errf("%s: %s has an unknown currency %q.", where, what, m.Currency)
	}
}

func (v *importValidator) date(where, what, value string) time.Time {
	if value == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.DateOnly, value)
	if err != nil {
		v.errf("%s: %s %q isn't a YYYY-MM-DD date.", where, what, value)
		return time.Time{}
	}
	return t
}

func (v *importValidator) requiredDate(where, what, value string) time.Time {
	if value == "" {
		v.errf("%s: %s is required.", where, what)
		return time.Time{}
	}
	return v.date(where, what, value)
}

func lengthBetween(s string, lo, hi int) bool {
	n := utf8.RuneCountInString(s)
	return n >= lo && n <= hi
}

func archiveOption(options []ArchiveOption, value string) bool {
	return slices.ContainsFunc(options, func(o ArchiveOption) bool { return o.Value == value })
}
