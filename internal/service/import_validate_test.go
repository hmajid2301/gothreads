package service_test

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestUnitValidateExport(t *testing.T) {
	t.Parallel()

	unknown := uuid.Must(uuid.NewV7())
	archived := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name    string
		mutate  func(e *service.Export)
		wantErr string
	}{
		{name: "valid export", mutate: func(*service.Export) {}},
		{name: "item without category", mutate: func(e *service.Export) { e.Items[0].Category = "" }, wantErr: "category is required"},
		{name: "draft without category is fine", mutate: func(e *service.Export) { e.Items[0].Category, e.Items[0].IsDraft = "", true }},
		{name: "unknown swatch", mutate: func(e *service.Export) { e.Items[0].ColorSwatch = "Teal" }, wantErr: "unknown colour swatch"},
		{name: "unknown season", mutate: func(e *service.Export) { e.Items[0].Seasons = []string{"monsoon"} }, wantErr: "unknown season"},
		{name: "unknown formality", mutate: func(e *service.Export) { e.Items[0].Formality = "black_tie" }, wantErr: "unknown formality"},
		{name: "accessory type on a top", mutate: func(e *service.Export) { e.Items[0].AccessoryType = "Hat" }, wantErr: "accessory type"},
		{name: "outerwear type unknown", mutate: func(e *service.Export) { e.Items[2].OuterwearType = "Cape" }, wantErr: "outerwear type"},
		{name: "size system unknown", mutate: func(e *service.Export) { e.Items[0].Size = &service.ExportSize{System: "xx", Value: "M"} }, wantErr: "unknown size system"},
		{name: "fit level out of range", mutate: func(e *service.Export) { e.Items[0].Fit = &service.ExportFit{Level: 9, SetBy: "you"} }, wantErr: "fit level 9"},
		{name: "negative price", mutate: func(e *service.Export) { e.Items[0].Price = &service.ExportMoney{Minor: -1, Currency: "GBP"} }, wantErr: "can't be negative"},
		{name: "bad currency", mutate: func(e *service.Export) { e.Items[0].Price = &service.ExportMoney{Minor: 1, Currency: "gbp"} }, wantErr: "unknown currency"},
		{name: "archive details on an active item", mutate: func(e *service.Export) { e.Items[0].ArchiveDestination = "sold" }, wantErr: "isn't archived"},
		{name: "unknown archive destination", mutate: func(e *service.Export) { e.Items[2].ArchiveDestination = "burnt" }, wantErr: "archive destination"},
		{name: "archive amount needs sold or returned", mutate: func(e *service.Export) {
			e.Items[2].ArchiveDestination = "donated"
		}, wantErr: "sold or returned"},
		{name: "bad left-on date", mutate: func(e *service.Export) { e.Items[2].ArchivedAt, e.Items[2].LeftOn = &archived, "30/11/2026" }, wantErr: "YYYY-MM-DD"},
		{name: "location timezone is kept", mutate: func(e *service.Export) {
			e.Settings.Location = &service.ExportLocation{Name: "Auckland", Timezone: "Pacific/Auckland"}
		}},
		{name: "unknown location timezone", mutate: func(e *service.Export) {
			e.Settings.Location = &service.ExportLocation{Name: "Auckland", Timezone: "Mars/Olympus"}
		}, wantErr: "not a known timezone"},
		{name: "duplicate item id", mutate: func(e *service.Export) { e.Items[1].ID = e.Items[0].ID }, wantErr: "used twice"},
		{name: "duplicate repair photo id", mutate: func(e *service.Export) {
			e.Repairs[0].Photos = append(e.Repairs[0].Photos, e.Repairs[0].Photos[0])
		}, wantErr: "photo id"},
		{name: "duplicate wishlist photo id", mutate: func(e *service.Export) {
			e.Wishlist[0].Photos = append(e.Wishlist[0].Photos, e.Wishlist[0].Photos[0])
		}, wantErr: "photo id"},
		{name: "duplicate item photo id", mutate: func(e *service.Export) {
			id := uuid.Must(uuid.NewV7())
			e.Items[0].Photos = []service.ExportImage{{ID: id}}
			e.Items[1].Photos = []service.ExportImage{{ID: id}}
		}, wantErr: "photo id"},
		{name: "photos without ids are fine", mutate: func(e *service.Export) {
			e.Items[0].Photos = []service.ExportImage{{}, {}}
			e.Repairs[0].Photos[0].Image.ID = uuid.Nil
		}},
		{name: "outfit with an unknown item", mutate: func(e *service.Export) { e.Outfits[0].Items[0].ItemID = unknown }, wantErr: "unknown item"},
		{name: "outfit rating out of range", mutate: func(e *service.Export) { e.Outfits[0].ManualRating = ptrTo(11) }, wantErr: "0 to 10"},
		{name: "upper-case tag", mutate: func(e *service.Export) { e.Outfits[0].Tags = []string{"Work"} }, wantErr: "lower-case"},
		{name: "wear with an unknown item", mutate: func(e *service.Export) { e.WearHistory[0].ItemID = unknown }, wantErr: "unknown item"},
		{name: "wear with an unknown entry", mutate: func(e *service.Export) { e.WearHistory[0].CalendarEntryID = &unknown }, wantErr: "unknown calendar entry"},
		{name: "unknown wear source", mutate: func(e *service.Export) { e.WearHistory[0].Source = "guess" }, wantErr: "unknown source"},
		{name: "wash with an unknown item", mutate: func(e *service.Export) { e.WashEvents[0].ItemID = unknown }, wantErr: "unknown item"},
		{name: "wash without a date", mutate: func(e *service.Export) { e.WashEvents[0].WashedOn = "" }, wantErr: "date is required"},
		{name: "wash with negative wears before", mutate: func(e *service.Export) { e.WashEvents[0].WearsBefore = -1 }, wantErr: "wears before"},
		{name: "wash id used twice", mutate: func(e *service.Export) { e.WashEvents = append(e.WashEvents, e.WashEvents[0]) }, wantErr: "used twice"},
		{name: "insight with an unknown rule", mutate: func(e *service.Export) { e.InsightStates[2].Key = "price_drop:2026-12" }, wantErr: "unknown insight"},
		{name: "insight rule not its key prefix", mutate: func(e *service.Export) { e.InsightStates[2].Rule = "high_cpw" }, wantErr: "doesn't match"},
		{name: "insight with an unknown state", mutate: func(e *service.Export) { e.InsightStates[2].State = "hidden" }, wantErr: "unknown state"},
		{name: "snoozed insight without a date", mutate: func(e *service.Export) { e.InsightStates[1].SnoozeUntil = "" }, wantErr: "snooze date is required"},
		{name: "dismissed insight with a snooze date", mutate: func(e *service.Export) { e.InsightStates[2].SnoozeUntil = "2027-01-01" }, wantErr: "only snoozed"},
		{name: "insight snooze date malformed", mutate: func(e *service.Export) { e.InsightStates[1].SnoozeUntil = "01/01/2027" }, wantErr: "YYYY-MM-DD"},
		{name: "insight listed twice", mutate: func(e *service.Export) { e.InsightStates = append(e.InsightStates, e.InsightStates[0]) }, wantErr: "listed twice"},
		{name: "achievement without a kind", mutate: func(e *service.Export) { e.Achievements[0].Kind = "" }, wantErr: "kind must be 1 to 50"},
		{name: "achievement ref key too long", mutate: func(e *service.Export) { e.Achievements[0].RefKey = strings.Repeat("x", 201) }, wantErr: "ref key is too long"},
		{name: "achievement listed twice", mutate: func(e *service.Export) { e.Achievements = append(e.Achievements, e.Achievements[0]) }, wantErr: "listed twice"},
		{name: "wild pair listed twice in either order", mutate: func(e *service.Export) {
			a, b, _ := strings.Cut(e.Achievements[1].RefKey, ":")
			swapped := e.Achievements[1]
			swapped.RefKey = fmt.Sprintf("%s:%s", b, a)
			e.Achievements = append(e.Achievements, swapped)
		}, wantErr: "listed twice"},
		{name: "achievement without a date", mutate: func(e *service.Export) { e.Achievements[0].EarnedOn = "" }, wantErr: "earned date is required"},
		{name: "achievement payload not an object", mutate: func(e *service.Export) { e.Achievements[1].Payload = json.RawMessage(`[1]`) }, wantErr: "payload must be a JSON object"},
		{name: "achievement with an unknown item", mutate: func(e *service.Export) { e.Achievements[0].ItemID = &unknown }, wantErr: "unknown item"},
		{name: "achievement with an unknown trip", mutate: func(e *service.Export) { e.Achievements[2].TripID = &unknown }, wantErr: "unknown trip"},
		{name: "calendar with an unknown outfit", mutate: func(e *service.Export) { e.Calendar[0].OutfitID = unknown }, wantErr: "unknown outfit"},
		{name: "unknown calendar status", mutate: func(e *service.Export) { e.Calendar[0].Status = "maybe" }, wantErr: "unknown status"},
		{name: "repair kind unknown", mutate: func(e *service.Export) { e.Repairs[0].Kind = "magic" }, wantErr: "unknown kind"},
		{name: "repair done before dropped", mutate: func(e *service.Export) { e.Repairs[0].DoneOn = "2026-10-01" }, wantErr: "done before"},
		{name: "open repair without dropped date", mutate: func(e *service.Export) { e.Repairs[0].DroppedOn = "" }, wantErr: "dropped-off date"},
		{name: "repair photo stage unknown", mutate: func(e *service.Export) { e.Repairs[0].Photos[0].Stage = "during" }, wantErr: "photo stage"},
		{name: "colour rule with two patterns", mutate: func(e *service.Export) {
			e.ColourOverrides[0].SwatchA, e.ColourOverrides[0].SwatchB = "Pattern", "Stripes"
		}, wantErr: "two patterns"},
		{name: "colour rule verdict unknown", mutate: func(e *service.Export) { e.ColourOverrides[0].Verdict = "maybe" }, wantErr: "unknown verdict"},
		{name: "collection name clash", mutate: func(e *service.Export) {
			e.Collections = append(e.Collections, service.ExportCollection{ID: unknown, Name: "CAPSULE"})
		}, wantErr: "same name"},
		{name: "collection with unknown item", mutate: func(e *service.Export) { e.Collections[0].Items[0].ItemID = unknown }, wantErr: "unknown item"},
		{name: "collection target out of range", mutate: func(e *service.Export) { e.Collections[0].TargetCount = ptrTo(500) }, wantErr: "1 to 200"},
		{name: "occasion name clash", mutate: func(e *service.Export) {
			e.Occasions = []service.ExportOccasion{{ID: uuid.Must(uuid.NewV7()), Name: "Work"}, {ID: uuid.Must(uuid.NewV7()), Name: "work"}}
		}, wantErr: "same name"},
		{name: "my size listed twice", mutate: func(e *service.Export) {
			e.Sizes.MySizes = []service.ExportMySize{{Category: "Shoes", System: "uk", Value: "9", Brand: "Nike"}, {Category: "Shoes", System: "uk", Value: "10", Brand: "NIKE"}}
		}, wantErr: "listed twice"},
		{name: "trip too long", mutate: func(e *service.Export) { e.Trips[0].ReturnOn = "2026-12-30" }, wantErr: "1 to 14 days"},
		{name: "trip bag unknown", mutate: func(e *service.Export) { e.Trips[0].Bag = "trunk" }, wantErr: "unknown bag"},
		{name: "trip look with an unpacked item", mutate: func(e *service.Export) { e.Trips[0].Looks[0].ItemIDs = []uuid.UUID{e.Items[2].ID} }, wantErr: "unknown packed item"},
		{name: "trip item worn and packed", mutate: func(e *service.Export) { e.Trips[0].Items[0].Worn = true }, wantErr: "worn and packed"},
		{name: "want kind unknown", mutate: func(e *service.Export) { e.Wishlist[0].Kind = "dream" }, wantErr: "unknown kind"},
		{name: "want photo with unknown link", mutate: func(e *service.Export) { e.Wishlist[0].Photos[0].LinkID = &unknown }, wantErr: "unknown link"},
		{name: "want size half set", mutate: func(e *service.Export) { e.Wishlist[0].SizeSystem = "uk" }, wantErr: "both a system and a value"},
		{name: "fit rule with unknown guide", mutate: func(e *service.Export) { e.Fit.Rules[0].GuideID = &unknown }, wantErr: "unknown guide"},
		{name: "fit rule name too long", mutate: func(e *service.Export) { e.Fit.Rules[0].Name = strings.Repeat("x", 33) }, wantErr: "1 to 32"},
		{name: "fit guide kind unknown", mutate: func(e *service.Export) { e.Fit.Guides[0].Kind = "video" }, wantErr: "unknown kind"},
		{name: "fit event set by unknown", mutate: func(e *service.Export) { e.Fit.Events[0].SetBy = "robot" }, wantErr: "set by"},
		{name: "min fit out of range", mutate: func(e *service.Export) { e.Settings.MinFit = 9 }, wantErr: "minimum fit"},
		{name: "laundry threshold zero", mutate: func(e *service.Export) { e.Settings.LaundryThreshold = 0 }, wantErr: "laundry threshold"},
		{name: "unknown measurement", mutate: func(e *service.Export) {
			e.Sizes.Measurements = []service.ExportMeasurement{{Kind: "wingspan", Value: 10}}
		}, wantErr: "unknown measurement"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			e, err := service.DecodeExport(readFixture(t, "v4.json"))
			require.NoError(t, err)
			tt.mutate(&e)

			errs, _ := service.ValidateExport(&e, nil)

			if tt.wantErr == "" {
				assert.Empty(t, errs)
				return
			}
			assert.Contains(t, strings.Join(errs, "\n"), tt.wantErr)
		})
	}
}

func TestUnitRemapExport(t *testing.T) {
	t.Parallel()

	e, err := service.DecodeExport(readFixture(t, "v4.json"))
	require.NoError(t, err)
	before, err := service.DecodeExport(readFixture(t, "v4.json"))
	require.NoError(t, err)
	oldIDs := map[uuid.UUID]bool{}
	for _, id := range uuidsIn(t, before) {
		oldIDs[id] = true
	}

	service.RemapExport(&e)

	for _, id := range uuidsIn(t, e) {
		assert.False(t, oldIDs[id], "id %s was not remapped", id)
	}
	assert.Equal(t, before.Items[0].Image.File, e.Items[0].Image.File, "zip paths still point at the old entries")
	items := e.Items
	require.NotNil(t, items[0].GroupID)
	assert.Equal(t, *items[0].GroupID, *items[1].GroupID, "copies keep one group")
	assert.Nil(t, items[2].GroupID)
	assert.Equal(t, e.Fit.Checks[0].ID, *items[0].FitCheckID)
	assert.Equal(t, e.Fit.Checks[0].ID, *e.Fit.Events[0].CheckID)
	assert.Equal(t, e.Fit.Guides[0].ID, *e.Fit.Rules[0].GuideID)
	assert.Equal(t, e.Calendar[0].ID, *e.WearHistory[0].CalendarEntryID)
	assert.Equal(t, items[0].ID, e.WearHistory[0].ItemID)
	assert.Equal(t, items[0].ID, e.WashEvents[0].ItemID)
	assert.Equal(t, fmt.Sprintf("repair_due:%s:%s", items[0].ID, e.Repairs[0].ID), e.InsightStates[0].Key, "insight keys follow the item and repair")
	assert.Equal(t, fmt.Sprintf("never_worn:%s", items[1].ID), e.InsightStates[1].Key)
	assert.Equal(t, "spend_spike:2026-12", e.InsightStates[2].Key)
	assert.Equal(t, items[0].ID.String(), e.Achievements[0].RefKey, "achievement keys follow the item")
	assert.Equal(t, &items[0].ID, e.Achievements[0].ItemID)
	pair := []string{items[0].ID.String(), items[1].ID.String()}
	slices.Sort(pair)
	assert.Equal(t, strings.Join(pair, ":"), e.Achievements[1].RefKey, "pair keys stay sorted")
	assert.Equal(t, &e.Trips[0].ID, e.Achievements[2].TripID)
	assert.Equal(t, &e.Outfits[0].ID, e.Achievements[2].OutfitID)
	assert.Equal(t, []service.ExportOutfitItem{{ItemID: items[2].ID, Position: 0}, {ItemID: items[0].ID, Position: 1}}, e.Outfits[0].Items)
	assert.Equal(t, e.Outfits[0].ID, e.Trips[0].DayDrafts[0].OutfitID)
	assert.Equal(t, e.Wishlist[0].Links[0].ID, *e.Wishlist[0].Photos[0].LinkID)

	var rating service.OutfitRatingResult
	require.NoError(t, json.Unmarshal(e.Outfits[0].AIRating, &rating))
	assert.Equal(t, []uuid.UUID{items[0].ID}, rating.ItemIDs)
	assert.Equal(t, items[0].ID, rating.Harmony.Palette[0].ItemID, "harmony palette follows the item")
	assert.Equal(t, items[2].ID, rating.Harmony.Swaps[0].ItemID, "harmony swaps follow the item")
}

func TestUnitRemapExport_DropsUnexportedRefs(t *testing.T) {
	t.Parallel()

	e, err := service.DecodeExport(readFixture(t, "v4.json"))
	require.NoError(t, err)
	e.Fit.Checks = nil
	e.Outfits[0].AIRating = json.RawMessage(`{"v": 2, "feedback": ""}`)

	service.RemapExport(&e)

	assert.Nil(t, e.Items[0].FitCheckID, "an unsaved check isn't exported, so the link is cleared")
	assert.Nil(t, e.Fit.Events[0].CheckID)
	assert.Nil(t, e.Outfits[0].AIRating, "an unreadable rating is dropped")
}

func TestUnitRemapExport_PhotosWithoutIDs(t *testing.T) {
	t.Parallel()

	e, err := service.DecodeExport(readFixture(t, "v4.json"))
	require.NoError(t, err)
	e.Items[0].Photos = []service.ExportImage{{}, {}}
	e.Repairs[0].Photos[0].Image.ID = uuid.Nil

	service.RemapExport(&e)

	assert.False(t, e.Items[0].Photos[0].ID.IsNil())
	assert.NotEqual(t, e.Items[0].Photos[0].ID, e.Items[0].Photos[1].ID)
	assert.False(t, e.Repairs[0].Photos[0].Image.ID.IsNil())
}

func uuidsIn(t *testing.T, e service.Export) []uuid.UUID {
	t.Helper()

	data, err := json.Marshal(e)
	require.NoError(t, err)
	withoutFiles := fileRe.ReplaceAllString(string(data), "")
	var ids []uuid.UUID
	for _, m := range uuidRe.FindAllString(withoutFiles, -1) {
		ids = append(ids, uuid.FromStringOrNil(m))
	}
	require.NotEmpty(t, ids)
	return ids
}

var fileRe = regexp.MustCompile(`"file":"[^"]*"`)

var uuidRe = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

func ptrTo[T any](v T) *T { return &v }
