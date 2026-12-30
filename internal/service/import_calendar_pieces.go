package service

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"
)

func ConvertCalendarPieces(e *Export) {
	c := newPieceConverter(e)
	order := make([]int, len(e.Calendar))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		return cmp.Or(cmp.Compare(e.Calendar[a].Date, e.Calendar[b].Date), e.Calendar[a].CreatedAt.Compare(e.Calendar[b].CreatedAt))
	})
	for _, i := range order {
		d := &e.Calendar[i]
		ids := c.dayPieces(*d)
		d.ItemIDs = nil
		if len(ids) == 0 {
			continue
		}
		base, ok := c.outfits[d.OutfitID]
		if !ok || pieceKey(outfitItemIDs(*base)) == pieceKey(ids) {
			continue
		}
		d.OutfitID = c.outfitFor(pieceSet{ids: ids, base: *base})
	}
}

type pieceConverter struct {
	e        *Export
	outfits  map[uuid.UUID]*ExportOutfit
	archived map[uuid.UUID]bool
	items    map[uuid.UUID]Item
	wears    map[uuid.UUID][]uuid.UUID
	created  map[string]uuid.UUID
}

func newPieceConverter(e *Export) *pieceConverter {
	c := &pieceConverter{e: e, outfits: map[uuid.UUID]*ExportOutfit{}, archived: map[uuid.UUID]bool{}, items: map[uuid.UUID]Item{}, wears: map[uuid.UUID][]uuid.UUID{}, created: map[string]uuid.UUID{}}
	for i := range e.Outfits {
		c.outfits[e.Outfits[i].ID] = &e.Outfits[i]
	}
	for _, item := range e.Items {
		c.archived[item.ID] = item.ArchivedAt != nil
		c.items[item.ID] = Item{
			ID: item.ID, Name: item.Name, Category: item.Category, AccessoryType: item.AccessoryType,
			OuterwearType: item.OuterwearType, OutdoorLayer: item.OutdoorLayer,
		}
	}
	for _, w := range e.WearHistory {
		if w.CalendarEntryID != nil && !slices.Contains(c.wears[*w.CalendarEntryID], w.ItemID) {
			c.wears[*w.CalendarEntryID] = append(c.wears[*w.CalendarEntryID], w.ItemID)
		}
	}
	return c
}

func (c *pieceConverter) dayPieces(d ExportCalendarDay) []uuid.UUID {
	if d.Status == string(OutfitDayWorn) {
		if logged := c.wears[d.ID]; len(logged) > 0 {
			return logged
		}
	}
	return slices.Compact(slices.SortedFunc(slices.Values(d.ItemIDs), func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) }))
}

type pieceSet struct {
	ids  []uuid.UUID
	base ExportOutfit
}

func (c *pieceConverter) outfitFor(in pieceSet) uuid.UUID {
	key := pieceKey(in.ids)
	if id, ok := c.created[key]; ok {
		return id
	}
	if id, ok := c.reusable(key); ok {
		return id
	}
	items := piecePositions(in.base, in.ids)
	named := make([]Item, 0, len(items))
	for _, it := range items {
		named = append(named, c.items[it.ItemID])
	}
	outfit := ExportOutfit{
		ID: uuid.Must(uuid.NewV7()), Name: DefaultOutfitName(named), Unsaved: true,
		Tags: slices.Clone(in.base.Tags), Seasons: slices.Clone(in.base.Seasons), Items: items, CreatedAt: time.Now().UTC(),
	}
	c.e.Outfits = append(c.e.Outfits, outfit)
	c.outfits = map[uuid.UUID]*ExportOutfit{}
	for i := range c.e.Outfits {
		c.outfits[c.e.Outfits[i].ID] = &c.e.Outfits[i]
	}
	c.created[key] = outfit.ID
	return outfit.ID
}

func (c *pieceConverter) reusable(key string) (uuid.UUID, bool) {
	var best *ExportOutfit
	bestWorn := ""
	for i := range c.e.Outfits {
		o := &c.e.Outfits[i]
		if o.IsDraft || pieceKey(outfitItemIDs(*o)) != key || slices.ContainsFunc(o.Items, func(it ExportOutfitItem) bool { return c.archived[it.ItemID] }) {
			continue
		}
		worn := c.lastWorn(o.ID)
		if best == nil || (!o.Unsaved && best.Unsaved) || (o.Unsaved == best.Unsaved && (worn > bestWorn || (worn == bestWorn && o.CreatedAt.After(best.CreatedAt)))) {
			best, bestWorn = o, worn
		}
	}
	if best == nil {
		return uuid.Nil, false
	}
	return best.ID, true
}

func (c *pieceConverter) lastWorn(outfitID uuid.UUID) string {
	last := ""
	for _, d := range c.e.Calendar {
		if d.OutfitID == outfitID && d.Status == string(OutfitDayWorn) && d.Date > last {
			last = d.Date
		}
	}
	return last
}

func outfitItemIDs(o ExportOutfit) []uuid.UUID {
	ids := make([]uuid.UUID, len(o.Items))
	for i, it := range o.Items {
		ids[i] = it.ItemID
	}
	return ids
}

func pieceKey(ids []uuid.UUID) string {
	keys := make([]string, 0, len(ids))
	for _, id := range ids {
		keys = append(keys, id.String())
	}
	slices.Sort(keys)
	return strings.Join(slices.Compact(keys), ",")
}

func piecePositions(base ExportOutfit, ids []uuid.UUID) []ExportOutfitItem {
	rank := func(id uuid.UUID) int {
		if i := slices.IndexFunc(base.Items, func(it ExportOutfitItem) bool { return it.ItemID == id }); i >= 0 {
			return base.Items[i].Position
		}
		return len(base.Items) + 1000
	}
	sorted := slices.Clone(ids)
	slices.SortStableFunc(sorted, func(a, b uuid.UUID) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), strings.Compare(a.String(), b.String()))
	})
	items := make([]ExportOutfitItem, len(sorted))
	for i, id := range sorted {
		items[i] = ExportOutfitItem{ItemID: id, Position: i}
	}
	return items
}
