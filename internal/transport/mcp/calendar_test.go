package mcp_test

import (
	"fmt"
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
