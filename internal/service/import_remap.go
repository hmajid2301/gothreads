package service

import (
	"encoding/json"
	"strings"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/service/achievements"
)

type importIDs map[uuid.UUID]uuid.UUID

func (m importIDs) id(old uuid.UUID) uuid.UUID {
	if old.IsNil() {
		return old
	}
	if id, ok := m[old]; ok {
		return id
	}
	id := uuid.Must(uuid.NewV7())
	m[old] = id
	return id
}

func (m importIDs) photo(old uuid.UUID) uuid.UUID {
	if old.IsNil() {
		return uuid.Must(uuid.NewV7())
	}
	return m.id(old)
}

func (m importIDs) known(old *uuid.UUID) *uuid.UUID {
	if old == nil {
		return nil
	}
	id, ok := m[*old]
	if !ok {
		return nil
	}
	return &id
}

func (m importIDs) ptr(old *uuid.UUID) *uuid.UUID {
	if old == nil {
		return nil
	}
	id := m.id(*old)
	return &id
}

// References to rows the export leaves out (unsaved fit checks) are cleared.
func RemapExport(e *Export) {
	ids := importIDs{}
	for i := range e.Occasions {
		e.Occasions[i].ID = ids.id(e.Occasions[i].ID)
	}
	for i := range e.Items {
		e.Items[i].ID = ids.id(e.Items[i].ID)
		for j := range e.Items[i].Photos {
			e.Items[i].Photos[j].ID = ids.photo(e.Items[i].Photos[j].ID)
		}
	}
	for i := range e.Fit.Guides {
		g := &e.Fit.Guides[i]
		g.ID = ids.id(g.ID)
		g.ItemID = ids.ptr(g.ItemID)
	}
	for i := range e.Fit.Rules {
		r := &e.Fit.Rules[i]
		r.ID = ids.id(r.ID)
		r.GuideID = ids.known(r.GuideID)
	}
	for i := range e.Fit.Checks {
		c := &e.Fit.Checks[i]
		c.ID = ids.id(c.ID)
		c.ItemID = ids.id(c.ItemID)
	}
	for i := range e.Fit.Events {
		ev := &e.Fit.Events[i]
		ev.ID = ids.id(ev.ID)
		ev.ItemID = ids.id(ev.ItemID)
		ev.CheckID = ids.known(ev.CheckID)
	}
	for i := range e.Items {
		e.Items[i].FitCheckID = ids.known(e.Items[i].FitCheckID)
		e.Items[i].GroupID = ids.ptr(e.Items[i].GroupID)
	}
	for i := range e.Repairs {
		r := &e.Repairs[i]
		r.ID = ids.id(r.ID)
		r.ItemID = ids.id(r.ItemID)
		for j := range r.Photos {
			r.Photos[j].Image.ID = ids.photo(r.Photos[j].Image.ID)
		}
	}
	for i := range e.Outfits {
		o := &e.Outfits[i]
		o.ID = ids.id(o.ID)
		for j := range o.Items {
			o.Items[j].ItemID = ids.id(o.Items[j].ItemID)
		}
		for j := range o.Photos {
			o.Photos[j].ID = ids.photo(o.Photos[j].ID)
		}
	}
	for i := range e.Calendar {
		d := &e.Calendar[i]
		d.ID = ids.id(d.ID)
		d.OutfitID = ids.id(d.OutfitID)
		d.ItemIDs = remapIDs(ids, d.ItemIDs)
		d.OccasionIDs = remapIDs(ids, d.OccasionIDs)
	}
	for i := range e.WearHistory {
		w := &e.WearHistory[i]
		w.ID = ids.id(w.ID)
		w.ItemID = ids.id(w.ItemID)
		w.CalendarEntryID = ids.ptr(w.CalendarEntryID)
	}
	for i := range e.WashEvents {
		w := &e.WashEvents[i]
		w.ID = ids.id(w.ID)
		w.ItemID = ids.id(w.ItemID)
	}
	for i := range e.Collections {
		c := &e.Collections[i]
		c.ID = ids.id(c.ID)
		for j := range c.Items {
			c.Items[j].ItemID = ids.id(c.Items[j].ItemID)
		}
	}
	for i := range e.Trips {
		t := &e.Trips[i]
		t.ID = ids.id(t.ID)
		for j := range t.Items {
			t.Items[j].ItemID = ids.id(t.Items[j].ItemID)
		}
		for j := range t.Looks {
			t.Looks[j].ItemIDs = remapIDs(ids, t.Looks[j].ItemIDs)
		}
		for j := range t.DayDrafts {
			t.DayDrafts[j].OutfitID = ids.id(t.DayDrafts[j].OutfitID)
		}
	}
	for i := range e.Wishlist {
		w := &e.Wishlist[i]
		w.ID = ids.id(w.ID)
		for j := range w.Links {
			w.Links[j].ID = ids.id(w.Links[j].ID)
		}
		for j := range w.Photos {
			w.Photos[j].Image.ID = ids.photo(w.Photos[j].Image.ID)
			w.Photos[j].LinkID = ids.ptr(w.Photos[j].LinkID)
		}
	}
	for i := range e.Outfits {
		e.Outfits[i].AIRating = remapRating(ids, e.Outfits[i].AIRating)
	}
	for i := range e.InsightStates {
		e.InsightStates[i].Key = remapInsightKey(ids, e.InsightStates[i].Key)
	}
	for i := range e.Achievements {
		a := &e.Achievements[i]
		a.ItemID, a.OutfitID, a.TripID = ids.known(a.ItemID), ids.known(a.OutfitID), ids.known(a.TripID)
		a.RefKey = achievements.RemapRefKey(achievements.RemapRefKeyInput{Kind: achievements.Kind(a.Kind), Key: a.RefKey, IDs: ids})
	}
}

// Keys embed item and repair IDs (never_worn:<item>, repair_due:<item>:<repair>), so they follow the new IDs.
func remapInsightKey(ids importIDs, key string) string {
	parts := strings.Split(key, ":")
	for i, part := range parts {
		old, err := uuid.FromString(part)
		if err != nil {
			continue
		}
		if id, ok := ids[old]; ok {
			parts[i] = id.String()
		}
	}
	return strings.Join(parts, ":")
}

func remapIDs(ids importIDs, list []uuid.UUID) []uuid.UUID {
	if list == nil {
		return nil
	}
	out := make([]uuid.UUID, len(list))
	for i, id := range list {
		out[i] = ids.id(id)
	}
	return out
}

func remapRating(ids importIDs, raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	rating, err := decodeOutfitRatingResult(raw)
	if err != nil {
		return nil
	}
	known := func(id uuid.UUID) (uuid.UUID, bool) {
		n, ok := ids[id]
		return n, ok
	}
	var itemIDs []uuid.UUID
	for _, id := range rating.ItemIDs {
		if n, ok := known(id); ok {
			itemIDs = append(itemIDs, n)
		}
	}
	rating.ItemIDs = itemIDs
	if h := rating.Harmony; h != nil {
		for i := range h.Palette {
			h.Palette[i].ItemID, _ = known(h.Palette[i].ItemID)
		}
		for i := range h.Swaps {
			h.Swaps[i].ItemID, _ = known(h.Swaps[i].ItemID)
		}
	}
	out, err := json.Marshal(rating)
	if err != nil {
		return nil
	}
	return out
}
