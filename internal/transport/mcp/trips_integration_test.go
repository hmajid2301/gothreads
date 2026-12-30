package mcp_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIntegrationMCPTrips(t *testing.T) {
	t.Parallel()

	env := newIntegrationEnv(t)
	rafi := env.createUser(t, "rafi")
	sami := env.createUser(t, "sami")
	shirt := env.createItem(t, rafi, "Oxford shirt")
	chinos := env.createItem(t, rafi, "Navy chinos")
	scarf := env.createItem(t, rafi, "Wool scarf")
	samiCoat := env.createItem(t, sami, "Sami's coat")
	owner := env.provider.IssueToken(t, map[string]any{"sub": "rafi", "scope": fmt.Sprintf("%s %s", readScope, writeScope)})
	intruder := env.provider.IssueToken(t, map[string]any{"sub": "sami", "scope": fmt.Sprintf("%s %s", readScope, writeScope)})
	depart := time.Now().UTC().AddDate(0, 0, 30)
	departOn, secondDay := depart.Format(time.DateOnly), depart.AddDate(0, 0, 1).Format(time.DateOnly)
	returnOn := depart.AddDate(0, 0, 3).Format(time.DateOnly)
	office := decodeResult[createdOutfit](t, env.callTool(t, owner, "create_outfit", fmt.Sprintf(`{"name":"Office","item_ids":[%q,%q]}`, shirt.ID, chinos.ID)))

	created := env.callTool(t, owner, "create_trip", fmt.Sprintf(`{"destination":"Lisbon","depart":%q,"return":%q}`, departOn, returnOn))

	require.False(t, created.IsError, textOf(created))
	lisbon := decodeResult[tripResult](t, created)
	assert.Equal(t, "Lisbon", lisbon.Destination)
	assert.Equal(t, 4, lisbon.DayCount)
	assert.Empty(t, lisbon.Days)

	planned := env.callTool(t, owner, "set_trip_day", fmt.Sprintf(`{"trip_id":%q,"date":%q,"outfit_id":%q}`, lisbon.ID, secondDay, office.ID))
	require.False(t, planned.IsError, textOf(planned))
	extras := env.callTool(t, owner, "add_trip_extras", fmt.Sprintf(`{"trip_id":%q,"item_ids":[%q]}`, lisbon.ID, scarf.ID))
	require.False(t, extras.IsError, textOf(extras))

	got := decodeResult[tripResult](t, env.callTool(t, owner, "get_trip", fmt.Sprintf(`{"trip_id":%q}`, lisbon.ID)))

	require.Len(t, got.Days, 1)
	assert.Equal(t, secondDay, got.Days[0].Date)
	assert.Equal(t, "planned", got.Days[0].Status)
	assert.Equal(t, office.ID, got.Days[0].OutfitID)
	assert.Len(t, got.Days[0].Items, 2)
	packed := map[string]bool{}
	for _, row := range got.Packing.Items {
		packed[row.Name] = row.Extra
	}
	assert.Equal(t, map[string]bool{"Oxford shirt": false, "Navy chinos": false, "Wool scarf": true}, packed)
	assert.Equal(t, 3, got.Packing.ToPack)

	worn := env.callTool(t, owner, "set_trip_packing", fmt.Sprintf(`{"trip_id":%q,"item_ids":[%q,%q],"worn":true}`, lisbon.ID, shirt.ID, chinos.ID))

	require.False(t, worn.IsError, textOf(worn))
	got = decodeResult[tripResult](t, env.callTool(t, owner, "get_trip", fmt.Sprintf(`{"trip_id":%q}`, lisbon.ID)))
	assert.Equal(t, 1, got.Packing.ToPack)
	assert.Equal(t, 2, got.Packing.Worn)
	wornRows := map[string]bool{}
	for _, row := range got.Packing.Items {
		wornRows[row.Name] = row.Worn
	}
	assert.Equal(t, map[string]bool{"Oxford shirt": true, "Navy chinos": true, "Wool scarf": false}, wornRows)

	calendar := decodeResult[calendarEntries](t, env.callTool(t, owner, "get_calendar", fmt.Sprintf(`{"from":%q,"to":%q}`, departOn, returnOn)))
	require.Len(t, calendar.Days, 1, "a planned trip day is on the calendar")
	assert.Equal(t, office.ID, calendar.Days[0].OutfitID)

	for _, tc := range []struct {
		name  string
		token string
		tool  string
		args  string
		want  string
	}{
		{"another user's trip", intruder, "get_trip", fmt.Sprintf(`{"trip_id":%q}`, lisbon.ID), "not found"},
		{"another user's trip day", intruder, "clear_trip_day", fmt.Sprintf(`{"trip_id":%q,"date":%q}`, lisbon.ID, secondDay), "not found"},
		{"another user's trip packing", intruder, "set_trip_packing", fmt.Sprintf(`{"trip_id":%q,"item_ids":[%q],"packed":true}`, lisbon.ID, scarf.ID), "not found"},
		{"an item not on the packing list", owner, "set_trip_packing", fmt.Sprintf(`{"trip_id":%q,"item_ids":[%q],"packed":true}`, lisbon.ID, samiCoat.ID), "isn't on the trip's packing list"},
		{"another user's item", owner, "add_trip_extras", fmt.Sprintf(`{"trip_id":%q,"item_ids":[%q]}`, lisbon.ID, samiCoat.ID), "not found"},
		{"an overlapping trip", owner, "create_trip", fmt.Sprintf(`{"destination":"Porto","depart":%q,"return":%q}`, secondDay, returnOn), "overlaps another trip: Lisbon"},
	} {
		res := env.callTool(t, tc.token, tc.tool, tc.args)
		require.True(t, res.IsError, tc.name)
		assert.Contains(t, textOf(res), tc.want, tc.name)
	}

	cleared := env.callTool(t, owner, "clear_trip_day", fmt.Sprintf(`{"trip_id":%q,"date":%q}`, lisbon.ID, secondDay))

	require.False(t, cleared.IsError, textOf(cleared))
	assert.Empty(t, decodeResult[tripResult](t, cleared).Days)
	calendar = decodeResult[calendarEntries](t, env.callTool(t, owner, "get_calendar", fmt.Sprintf(`{"from":%q,"to":%q}`, departOn, returnOn)))
	assert.Empty(t, calendar.Days, "clearing a trip day clears the calendar day")

	deleted := env.callTool(t, owner, "delete_trip", fmt.Sprintf(`{"trip_id":%q}`, lisbon.ID))

	require.False(t, deleted.IsError, textOf(deleted))
	trips := decodeResult[struct {
		Trips []tripResult `json:"trips"`
	}](t, env.callTool(t, owner, "list_trips", `{}`))
	assert.Empty(t, trips.Trips)
}

type tripResult struct {
	ID          string `json:"id"`
	Destination string `json:"destination"`
	DayCount    int    `json:"day_count"`
	Days        []struct {
		Date     string `json:"date"`
		Status   string `json:"status"`
		OutfitID string `json:"outfit_id"`
		Items    []struct {
			ID string `json:"id"`
		} `json:"items"`
	} `json:"days"`
	Packing struct {
		Items []struct {
			Name  string `json:"name"`
			Extra bool   `json:"extra"`
			Worn  bool   `json:"worn"`
		} `json:"items"`
		ToPack int `json:"to_pack"`
		Worn   int `json:"worn"`
	} `json:"packing"`
}
