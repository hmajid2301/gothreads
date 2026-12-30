package mcp_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"gothreads/internal/service"
)

func TestUnitMCPCalendarWarnings(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	today := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	tee := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "White Crew Tee", Category: "Tops"}
	shirt := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Oxford Shirt", Category: "Tops", InWash: true}
	chinos := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Navy Chinos", Category: "Bottoms"}
	entry := func(offset int, status service.OutfitDayStatus, name string, items ...service.Item) service.OutfitDay {
		return service.OutfitDay{ID: uuid.Must(uuid.NewV7()), Day: today.AddDate(0, 0, offset), Status: status, OutfitName: name, Items: items}
	}
	days := []service.OutfitDay{
		entry(-2, service.OutfitDayWorn, "Tuesday", tee),
		entry(-1, service.OutfitDayWorn, "Wednesday", tee),
		entry(0, service.OutfitDayPlanned, "Office", tee, shirt),
		entry(1, service.OutfitDayPlanned, "Chinos day", chinos),
	}
	listRange := func(env *testEnv) {
		env.calendar.EXPECT().ListRange(mock.Anything, today.AddDate(0, 0, -15), today.AddDate(0, 0, 1)).Return(days, nil)
	}
	inWash := fmt.Sprintf(`{"blocking":true,"item_ids":[%q],"kind":"in_wash","message":"Oxford Shirt in the wash"}`, shirt.ID)
	streak := fmt.Sprintf(`{"item_ids":[%q],"kind":"streak","message":"White Crew Tee 3 days running"}`, tee.ID)

	tests := []toolCase{
		{
			name: "planned days carry the web calendar's warnings and quiet days have none", tool: "get_calendar", args: `{"from":"2026-12-17","to":"2026-12-19"}`,
			setup: func(env *testEnv) {
				listRange(env)
				env.weather.EXPECT().Forecast(mock.Anything).Return(map[string]service.Weather{"2026-12-19": {TempMax: 14}}, nil)
			},
			wantJSON: []string{
				`"date":"2026-12-17"`,
				fmt.Sprintf(`"outfit_name":"Office","status":"planned","warnings":[%s,%s]}`, inWash, streak),
				`"outfit_name":"Chinos day","status":"planned"}`,
			},
			wantNot: []string{`"date":"2026-12-16"`, `"cold"`},
		},
		{
			name: "a cold forecast warns about the missing outer layer", tool: "get_calendar", args: `{"from":"2026-12-19","to":"2026-12-19"}`,
			setup: func(env *testEnv) {
				env.calendar.EXPECT().ListRange(mock.Anything, today.AddDate(0, 0, -13), today.AddDate(0, 0, 1)).Return(days, nil)
				env.weather.EXPECT().Forecast(mock.Anything).Return(map[string]service.Weather{"2026-12-19": {TempMax: 2}}, nil)
			},
			wantJSON: []string{`"warnings":[{"blocking":true,"kind":"cold","message":"2°C and no outer layer"}]`},
			wantNot:  []string{`"Office"`},
		},
		{
			name: "item warnings still come through without a forecast", tool: "get_calendar", args: `{"from":"2026-12-17","to":"2026-12-19"}`,
			setup: func(env *testEnv) {
				listRange(env)
				env.weather.EXPECT().Forecast(mock.Anything).Return(nil, assert.AnError)
			},
			wantJSON: []string{inWash, streak},
		},
		{
			name: "listing days fails", tool: "get_calendar", args: `{"from":"2026-12-17","to":"2026-12-19"}`,
			setup: func(env *testEnv) {
				env.calendar.EXPECT().ListRange(mock.Anything, mock.Anything, mock.Anything).Return(nil, assert.AnError)
			},
			wantError: "failed to run get_calendar",
		},
	}

	runToolCases(t, userID, tests)
}

func TestUnitMCPCalendarEntries(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	day := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	mainID := uuid.Must(uuid.NewV7())
	otherID := uuid.Must(uuid.NewV7())
	strangerID := uuid.Must(uuid.NewV7())
	mainEntry := uuid.Must(uuid.NewV7())
	otherEntry := uuid.Must(uuid.NewV7())
	shirt := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Oxford Shirt", Category: "Tops"}
	joggers := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Grey Joggers", Category: "Bottoms"}
	foreign := uuid.Must(uuid.NewV7())
	before := []service.OutfitDay{
		{ID: mainEntry, Day: day, OutfitID: mainID, OutfitName: "Office", Status: service.OutfitDayWorn, Main: true},
		{ID: otherEntry, Day: day, OutfitID: otherID, OutfitName: "Gym", Status: service.OutfitDayWorn, Items: []service.Item{shirt}},
	}
	after := []service.OutfitDay{
		{ID: otherEntry, Day: day, OutfitID: otherID, OutfitName: "Gym", Status: service.OutfitDayWorn, Main: true, Items: []service.Item{shirt, joggers}},
		{ID: mainEntry, Day: day, OutfitID: mainID, OutfitName: "Office", Status: service.OutfitDayWorn},
	}
	mainArgs := func(outfitID uuid.UUID) string {
		return fmt.Sprintf(`{"date":"2026-12-18","outfit_id":%q}`, outfitID)
	}
	itemsArgs := func(outfitID uuid.UUID, itemIDs ...uuid.UUID) string {
		quoted := make([]string, len(itemIDs))
		for i, id := range itemIDs {
			quoted[i] = fmt.Sprintf("%q", id)
		}
		return fmt.Sprintf(`{"date":"2026-12-18","outfit_id":%q,"item_ids":[%s]}`, outfitID, strings.Join(quoted, ","))
	}
	listDay := func(env *testEnv, days ...[]service.OutfitDay) {
		for _, d := range days {
			env.calendar.EXPECT().ListRange(mock.Anything, day, day).Return(d, nil).Once()
		}
	}
	ownItems := func(env *testEnv) {
		env.items.EXPECT().GetItem(mock.Anything, shirt.ID).Return(shirt, nil)
		env.items.EXPECT().GetItem(mock.Anything, joggers.ID).Return(joggers, nil)
	}

	tests := []toolCase{
		{name: "set main needs write", tool: "set_calendar_main", args: mainArgs(otherID), wantError: "lacks the write scope"},
		{
			name: "set main makes the outfit's entry main and lists the day", scopes: writeScope, tool: "set_calendar_main", args: mainArgs(otherID),
			setup: func(env *testEnv) {
				listDay(env, before, after)
				env.calendar.EXPECT().MakeMain(mock.Anything, service.EntryRef{Day: day, ID: otherEntry}).Return(nil)
			},
			wantJSON: []string{
				fmt.Sprintf(`{"date":"2026-12-18","entry_id":%q,"is_main":true,"items":[`, otherEntry),
				fmt.Sprintf(`"outfit_id":%q,"outfit_name":"Gym","status":"worn"}`, otherID),
				fmt.Sprintf(`{"date":"2026-12-18","entry_id":%q,"is_main":false,"outfit_id":%q`, mainEntry, mainID),
			},
		},
		{
			name: "set main with an outfit not on the day", scopes: writeScope, tool: "set_calendar_main", args: mainArgs(strangerID),
			setup: func(env *testEnv) {
				listDay(env, before)
			},
			wantError: fmt.Sprintf("outfit %s is not on 2026-12-18: no planned outfit for day", strangerID),
		},
		{
			name: "set main when the entry went away meanwhile", scopes: writeScope, tool: "set_calendar_main", args: mainArgs(otherID),
			setup: func(env *testEnv) {
				listDay(env, before)
				env.calendar.EXPECT().MakeMain(mock.Anything, mock.Anything).Return(service.ErrOutfitDayNotFound)
			},
			wantError: "no planned outfit for day",
		},
		{name: "set main with a bad date", scopes: writeScope, tool: "set_calendar_main", args: fmt.Sprintf(`{"date":"18/12","outfit_id":%q}`, otherID), wantError: "YYYY-MM-DD"},
		{
			name: "set main hides internal errors", scopes: writeScope, tool: "set_calendar_main", args: mainArgs(otherID),
			setup: func(env *testEnv) {
				listDay(env, before)
				env.calendar.EXPECT().MakeMain(mock.Anything, mock.Anything).Return(assert.AnError)
			},
			wantError: "failed to run set_calendar_main",
		},
		{name: "set entry items needs write", tool: "set_calendar_entry_items", args: itemsArgs(otherID, shirt.ID), wantError: "lacks the write scope"},
		{
			name: "set entry items replaces the day's items and returns the entry", scopes: writeScope, tool: "set_calendar_entry_items", args: itemsArgs(otherID, shirt.ID, joggers.ID),
			setup: func(env *testEnv) {
				ownItems(env)
				listDay(env, before, after)
				env.calendar.EXPECT().SetEntryItems(mock.Anything, service.SetCalendarEntryItemsInput{
					Ref: service.EntryRef{Day: day, ID: otherEntry}, ItemIDs: []uuid.UUID{shirt.ID, joggers.ID},
				}).Return(service.OutfitDay{ID: otherEntry}, nil)
			},
			wantJSON: []string{
				fmt.Sprintf(`"entry_id":%q`, otherEntry),
				fmt.Sprintf(`"id":%q`, shirt.ID),
				fmt.Sprintf(`"id":%q`, joggers.ID),
				fmt.Sprintf(`"outfit_id":%q,"outfit_name":"Gym"`, otherID),
			},
			wantNot: []string{mainEntry.String()},
		},
		{
			name: "set entry items with an outfit not on the day", scopes: writeScope, tool: "set_calendar_entry_items", args: itemsArgs(strangerID, shirt.ID, joggers.ID),
			setup: func(env *testEnv) {
				ownItems(env)
				listDay(env, before)
			},
			wantError: fmt.Sprintf("outfit %s is not on 2026-12-18: no planned outfit for day", strangerID),
		},
		{
			name: "set entry items with an unknown or another user's item", scopes: writeScope, tool: "set_calendar_entry_items", args: itemsArgs(otherID, shirt.ID, foreign),
			setup: func(env *testEnv) {
				env.items.EXPECT().GetItem(mock.Anything, shirt.ID).Return(shirt, nil)
				env.items.EXPECT().GetItem(mock.Anything, foreign).Return(service.Item{}, service.ErrItemNotFound)
			},
			wantError: "item not found",
		},
		{name: "set entry items with no items", scopes: writeScope, tool: "set_calendar_entry_items", args: itemsArgs(otherID), wantError: "between 1 and 30 items"},
		{name: "set entry items with a bad item id", scopes: writeScope, tool: "set_calendar_entry_items", args: fmt.Sprintf(`{"date":"2026-12-18","outfit_id":%q,"item_ids":["x"]}`, otherID), wantError: `"x" is not a valid id`},
		{
			name: "set entry items hides internal errors", scopes: writeScope, tool: "set_calendar_entry_items", args: itemsArgs(otherID, shirt.ID, joggers.ID),
			setup: func(env *testEnv) {
				ownItems(env)
				listDay(env, before)
				env.calendar.EXPECT().SetEntryItems(mock.Anything, mock.Anything).Return(service.OutfitDay{}, assert.AnError)
			},
			wantError: "failed to run set_calendar_entry_items",
		},
	}

	runToolCases(t, userID, tests)
}
