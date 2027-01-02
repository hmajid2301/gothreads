package mcp_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
)

func TestIntegrationMCPCalendarEntries(t *testing.T) {
	t.Parallel()

	env := newIntegrationEnv(t)
	rafi := env.createUser(t, "rafi")
	sami := env.createUser(t, "sami")
	shirt := env.createItem(t, rafi, "Oxford shirt")
	chinos := env.createItem(t, rafi, "Navy chinos")
	joggers := env.createItem(t, rafi, "Grey joggers")
	trainers := env.createItem(t, rafi, "White trainers")
	samiCoat := env.createItem(t, sami, "Sami's coat")
	owner := env.provider.IssueToken(t, map[string]any{"sub": "rafi", "scope": fmt.Sprintf("%s %s", readScope, writeScope)})
	intruder := env.provider.IssueToken(t, map[string]any{"sub": "sami", "scope": fmt.Sprintf("%s %s", readScope, writeScope)})
	today := time.Now().UTC().Format(time.DateOnly)
	office := decodeResult[createdOutfit](t, env.callTool(t, owner, "create_outfit", fmt.Sprintf(`{"name":"Office","item_ids":[%q,%q]}`, shirt.ID, chinos.ID)))
	lounge := decodeResult[createdOutfit](t, env.callTool(t, owner, "create_outfit", fmt.Sprintf(`{"name":"Lounge","item_ids":[%q]}`, joggers.ID)))
	for _, id := range []string{office.ID, lounge.ID} {
		logged := env.callTool(t, owner, "set_calendar_day", fmt.Sprintf(`{"date":%q,"outfit_id":%q}`, today, id))
		require.False(t, logged.IsError, textOf(logged))
	}
	wears := func(itemID fmt.Stringer) []int {
		t.Helper()
		ctx := identity.SetInContext(t.Context(), identity.User{UserID: rafi, IsAuthenticated: true})
		var count, sinceWash int
		require.NoError(t, env.pool.QueryRow(ctx, `SELECT wear_count, wears_since_wash FROM items WHERE id = $1`, itemID).Scan(&count, &sinceWash))
		return []int{count, sinceWash}
	}
	entryArgs := func(outfitID string) string { return fmt.Sprintf(`{"date":%q,"outfit_id":%q}`, today, outfitID) }

	made := env.callTool(t, owner, "set_calendar_main", entryArgs(lounge.ID))

	require.False(t, made.IsError, textOf(made))
	days := decodeResult[calendarEntries](t, made).Days
	require.Len(t, days, 2)
	assert.Equal(t, lounge.ID, days[0].OutfitID)
	assert.True(t, days[0].IsMain)
	assert.NotEmpty(t, days[0].EntryID)
	assert.Equal(t, office.ID, days[1].OutfitID)
	assert.False(t, days[1].IsMain)

	updated := env.callTool(t, owner, "update_outfit", fmt.Sprintf(`{"id":%q,"item_ids":[%q,%q,%q]}`, office.ID, shirt.ID, joggers.ID, trainers.ID))
	require.False(t, updated.IsError, textOf(updated))
	assert.Equal(t, []int{0, 0}, wears(chinos.ID), "editing a worn outfit moves the day's wears")
	assert.Equal(t, []int{1, 1}, wears(trainers.ID))
	assert.Equal(t, []int{1, 1}, wears(joggers.ID), "already worn that day in Lounge, so it still counts once")

	synced := env.callTool(t, owner, "set_calendar_entry_items", fmt.Sprintf(`{"date":%q,"outfit_id":%q,"item_ids":[%q,%q,%q]}`, today, office.ID, shirt.ID, joggers.ID, trainers.ID))

	require.False(t, synced.IsError, textOf(synced))
	entry := decodeResult[calendarEntry](t, synced)
	assert.Equal(t, office.ID, entry.OutfitID)
	assert.False(t, entry.IsMain)
	assert.ElementsMatch(t, []string{shirt.ID.String(), joggers.ID.String(), trainers.ID.String()}, entry.itemIDs())
	assert.Equal(t, []int{0, 0}, wears(chinos.ID), "removed item loses the day's wear")
	assert.Equal(t, []int{1, 1}, wears(trainers.ID), "added item gains a wear")
	assert.Equal(t, []int{1, 1}, wears(shirt.ID))
	assert.Equal(t, []int{1, 1}, wears(joggers.ID), "already worn that day in Lounge, so it still counts once")

	for _, tc := range []struct {
		name  string
		token string
		tool  string
		args  string
		want  string
	}{
		{"main for an outfit not on the day", owner, "set_calendar_main", entryArgs(shirt.ID.String()), "is not on"},
		{"items for an outfit not on the day", owner, "set_calendar_entry_items", fmt.Sprintf(`{"date":"2020-01-01","outfit_id":%q,"item_ids":[%q]}`, office.ID, shirt.ID), "is not on"},
		{"another user's item", owner, "set_calendar_entry_items", fmt.Sprintf(`{"date":%q,"outfit_id":%q,"item_ids":[%q]}`, today, office.ID, samiCoat.ID), "item not found"},
		{"another user's day", intruder, "set_calendar_main", entryArgs(office.ID), "is not on"},
		{"another user's entry items", intruder, "set_calendar_entry_items", fmt.Sprintf(`{"date":%q,"outfit_id":%q,"item_ids":[%q]}`, today, office.ID, samiCoat.ID), "is not on"},
	} {
		res := env.callTool(t, tc.token, tc.tool, tc.args)
		require.True(t, res.IsError, tc.name)
		assert.Contains(t, textOf(res), tc.want, tc.name)
	}
	assert.Equal(t, []int{1, 1}, wears(trainers.ID), "failed calls change nothing")
}

func TestIntegrationMCPCalendarPieces(t *testing.T) {
	t.Parallel()

	env := newIntegrationEnv(t)
	rafi := env.createUser(t, "rafi")
	sami := env.createUser(t, "sami")
	shirt := env.createItem(t, rafi, "Oxford shirt")
	tee := env.createItem(t, rafi, "Sage tee")
	lazies := env.createItem(t, rafi, "Flannel lazies")
	samiCoat := env.createItem(t, sami, "Sami's coat")
	owner := env.provider.IssueToken(t, map[string]any{"sub": "rafi", "scope": fmt.Sprintf("%s %s", readScope, writeScope)})
	reader := env.provider.IssueToken(t, map[string]any{"sub": "rafi", "scope": readScope})
	today := time.Now().UTC().Format(time.DateOnly)
	office := decodeResult[createdOutfit](t, env.callTool(t, owner, "create_outfit", fmt.Sprintf(`{"name":"Office","item_ids":[%q]}`, shirt.ID)))
	logged := env.callTool(t, owner, "set_calendar_day", fmt.Sprintf(`{"date":%q,"outfit_id":%q}`, today, office.ID))
	require.False(t, logged.IsError, textOf(logged))

	added := env.callTool(t, owner, "add_calendar_pieces", fmt.Sprintf(`{"date":%q,"item_ids":[%q,%q],"occasions":["Sleep"]}`, today, lazies.ID, tee.ID))

	require.False(t, added.IsError, textOf(added))
	pjs := decodeResult[calendarEntry](t, added)
	assert.False(t, pjs.IsMain, "the day's main outfit stays main")
	assert.NotEqual(t, office.ID, pjs.OutfitID)
	assert.ElementsMatch(t, []string{lazies.ID.String(), tee.ID.String()}, pjs.itemIDs())
	assert.Equal(t, []string{"Sleep"}, pjs.Occasions)

	tagged := env.callTool(t, owner, "set_calendar_entry_occasions", fmt.Sprintf(`{"date":%q,"outfit_id":%q,"occasions":["lounge","sleep"]}`, today, pjs.OutfitID))

	require.False(t, tagged.IsError, textOf(tagged))
	assert.ElementsMatch(t, []string{"lounge", "Sleep"}, decodeResult[calendarEntry](t, tagged).Occasions, "existing occasions are reused by name")

	cleared := env.callTool(t, owner, "set_calendar_entry_occasions", fmt.Sprintf(`{"date":%q,"outfit_id":%q,"occasions":[]}`, today, pjs.OutfitID))
	require.False(t, cleared.IsError, textOf(cleared))
	assert.Empty(t, decodeResult[calendarEntry](t, cleared).Occasions)

	for _, tc := range []struct {
		name  string
		token string
		tool  string
		args  string
		want  string
	}{
		{"pieces need write", reader, "add_calendar_pieces", fmt.Sprintf(`{"date":%q,"item_ids":[%q]}`, today, tee.ID), "lacks the write scope"},
		{"another user's piece", owner, "add_calendar_pieces", fmt.Sprintf(`{"date":%q,"item_ids":[%q,%q]}`, today, tee.ID, samiCoat.ID), "not found"},
		{"occasions for an outfit not on the day", owner, "set_calendar_entry_occasions", fmt.Sprintf(`{"date":"2020-01-01","outfit_id":%q,"occasions":["sleep"]}`, pjs.OutfitID), "is not on"},
	} {
		res := env.callTool(t, tc.token, tc.tool, tc.args)
		require.True(t, res.IsError, tc.name)
		assert.Contains(t, textOf(res), tc.want, tc.name)
	}
}

type createdOutfit struct {
	ID string `json:"id"`
}

type calendarEntry struct {
	EntryID  string `json:"entry_id"`
	OutfitID string `json:"outfit_id"`
	IsMain    bool     `json:"is_main"`
	Occasions []string `json:"occasions"`
	Items     []struct {
		ID string `json:"id"`
	} `json:"items"`
}

func (e calendarEntry) itemIDs() []string {
	ids := make([]string, len(e.Items))
	for i, it := range e.Items {
		ids[i] = it.ID
	}
	return ids
}

type calendarEntries struct {
	Days []calendarEntry `json:"days"`
}
