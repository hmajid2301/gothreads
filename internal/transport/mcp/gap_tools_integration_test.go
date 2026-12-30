package mcp_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/service"
)

func TestIntegrationMCPItemPhotoEdits(t *testing.T) {
	t.Parallel()

	env := newIntegrationEnv(t)
	lena := env.createUser(t, "lena")
	env.createUser(t, "milo")
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: lena, IsAuthenticated: true})
	shirt, err := env.items.CreateItem(ctx, lena, service.CreateItemInput{Name: "Oxford shirt", Category: "Tops", ImageURL: "/images/front.png"})
	require.NoError(t, err)
	_, err = env.pool.Exec(ctx, `INSERT INTO item_photos (user_id, item_id, image_url) VALUES ($1, $2, '/images/back.png')`, lena, shirt.ID)
	require.NoError(t, err)
	owner := env.provider.IssueToken(t, map[string]any{"sub": "lena", "scope": fmt.Sprintf("%s %s", readScope, writeScope)})
	intruder := env.provider.IssueToken(t, map[string]any{"sub": "milo", "scope": fmt.Sprintf("%s %s", readScope, writeScope)})

	before := decodeResult[photoItem](t, env.callTool(t, owner, "get_item", fmt.Sprintf(`{"id":%q}`, shirt.ID)))
	require.Len(t, before.Photos, 2)
	photoID := before.Photos[1].ID
	require.NotEmpty(t, photoID)
	args := fmt.Sprintf(`{"item_id":%q,"photo_id":%q}`, shirt.ID, photoID)

	for _, tool := range []string{"set_item_cover", "delete_item_photo"} {
		foreign := env.callTool(t, intruder, tool, args)
		require.True(t, foreign.IsError, tool)
		assert.Contains(t, textOf(foreign), "not found", tool)
	}

	covered := env.callTool(t, owner, "set_item_cover", args)

	require.False(t, covered.IsError, textOf(covered))
	swapped := decodeResult[photoItem](t, covered)
	assert.Equal(t, "/images/back.png", swapped.ImageURL)
	assert.Equal(t, []photoEntry{{URL: "/images/back.png", Cover: true}, {ID: photoID, URL: "/images/front.png"}}, swapped.Photos)

	deleted := env.callTool(t, owner, "delete_item_photo", args)

	require.False(t, deleted.IsError, textOf(deleted))
	assert.Equal(t, []photoEntry{{URL: "/images/back.png", Cover: true}}, decodeResult[photoItem](t, deleted).Photos)
	again := env.callTool(t, owner, "delete_item_photo", args)
	require.True(t, again.IsError)
	assert.Contains(t, textOf(again), "not found")
}

func TestIntegrationMCPLaundryAndWears(t *testing.T) {
	t.Parallel()

	env := newIntegrationEnv(t)
	nora := env.createUser(t, "nora")
	oscar := env.createUser(t, "oscar")
	chinos := env.createItem(t, nora, "Navy chinos")
	coat := env.createItem(t, oscar, "Oscar's coat")
	owner := env.provider.IssueToken(t, map[string]any{"sub": "nora", "scope": fmt.Sprintf("%s %s", readScope, writeScope)})
	intruder := env.provider.IssueToken(t, map[string]any{"sub": "oscar", "scope": fmt.Sprintf("%s %s", readScope, writeScope)})

	logged := decodeResult[loggedWear](t, env.callTool(t, owner, "log_wear", fmt.Sprintf(`{"item_id":%q}`, chinos.ID)))
	require.NotEmpty(t, logged.WearID)
	assert.Equal(t, 1, logged.WearsSinceWash)

	inWash := env.callTool(t, owner, "set_in_wash", fmt.Sprintf(`{"item_id":%q,"in_wash":true}`, chinos.ID))
	require.False(t, inWash.IsError, textOf(inWash))
	assert.True(t, decodeResult[washState](t, inWash).InWash)
	foreignWash := env.callTool(t, intruder, "set_in_wash", fmt.Sprintf(`{"item_id":%q,"in_wash":true}`, chinos.ID))
	require.True(t, foreignWash.IsError)
	assert.Contains(t, textOf(foreignWash), "item not found")

	washed := env.callTool(t, owner, "mark_washed", fmt.Sprintf(`{"item_ids":[%q,%q]}`, chinos.ID, coat.ID))

	require.False(t, washed.IsError, textOf(washed))
	results := decodeResult[washResults](t, washed).Items
	require.Len(t, results, 2)
	assert.True(t, results[0].Washed)
	assert.False(t, results[1].Washed)
	assert.Equal(t, "item not found", results[1].Error)
	ctx := identity.SetInContext(t.Context(), identity.User{UserID: nora, IsAuthenticated: true})
	stored, err := env.items.GetItem(ctx, chinos.ID)
	require.NoError(t, err)
	assert.False(t, stored.InWash)
	var washes, sinceWash int
	require.NoError(t, env.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM wash_events WHERE item_id = $1), wears_since_wash FROM items WHERE id = $1`, chinos.ID).Scan(&washes, &sinceWash))
	assert.Equal(t, 1, washes)
	assert.Equal(t, 0, sinceWash)

	listed := env.callTool(t, owner, "list_item_wears", fmt.Sprintf(`{"item_id":%q}`, chinos.ID))
	require.False(t, listed.IsError, textOf(listed))
	wears := decodeResult[wearList](t, listed)
	require.Len(t, wears.Wears, 1)
	assert.Equal(t, logged.WearID, wears.Wears[0].ID)
	assert.Equal(t, "manual", wears.Wears[0].Source)
	foreignList := env.callTool(t, intruder, "list_item_wears", fmt.Sprintf(`{"item_id":%q}`, chinos.ID))
	require.True(t, foreignList.IsError)
	assert.Contains(t, textOf(foreignList), "item not found")

	deleteArgs := fmt.Sprintf(`{"item_id":%q,"wear_id":%q}`, chinos.ID, logged.WearID)
	foreignDelete := env.callTool(t, intruder, "delete_wear", deleteArgs)
	require.True(t, foreignDelete.IsError)
	assert.Contains(t, textOf(foreignDelete), "wear event not found")
	wrongItem := env.callTool(t, owner, "delete_wear", fmt.Sprintf(`{"item_id":%q,"wear_id":%q}`, coat.ID, logged.WearID))
	require.True(t, wrongItem.IsError)
	assert.Contains(t, textOf(wrongItem), "wear event not found")

	removed := env.callTool(t, owner, "delete_wear", deleteArgs)

	require.False(t, removed.IsError, textOf(removed))
	assert.Equal(t, 0, decodeResult[loggedWear](t, removed).WearCount)
	empty := decodeResult[wearList](t, env.callTool(t, owner, "list_item_wears", fmt.Sprintf(`{"item_id":%q}`, chinos.ID)))
	assert.Empty(t, empty.Wears)
}

func TestIntegrationMCPDeleteOutfit(t *testing.T) {
	t.Parallel()

	env := newIntegrationEnv(t)
	pia := env.createUser(t, "pia")
	env.createUser(t, "quin")
	shirt := env.createItem(t, pia, "Linen shirt")
	shorts := env.createItem(t, pia, "Navy shorts")
	owner := env.provider.IssueToken(t, map[string]any{"sub": "pia", "scope": fmt.Sprintf("%s %s", readScope, writeScope)})
	intruder := env.provider.IssueToken(t, map[string]any{"sub": "quin", "scope": fmt.Sprintf("%s %s", readScope, writeScope)})
	today := time.Now().UTC().Format(time.DateOnly)
	tomorrow := time.Now().UTC().AddDate(0, 0, 1).Format(time.DateOnly)

	created := decodeResult[createdOutfit](t, env.callTool(t, owner, "create_outfit", fmt.Sprintf(`{"name":"Beach","item_ids":[%q]}`, shirt.ID)))
	planned := env.callTool(t, owner, "set_calendar_day", fmt.Sprintf(`{"date":%q,"outfit_id":%q}`, tomorrow, created.ID))
	require.False(t, planned.IsError, textOf(planned))
	worn := decodeResult[createdOutfit](t, env.callTool(t, owner, "create_outfit", fmt.Sprintf(`{"name":"Harbour","item_ids":[%q, %q]}`, shirt.ID, shorts.ID)))
	logged := env.callTool(t, owner, "set_calendar_day", fmt.Sprintf(`{"date":%q,"outfit_id":%q}`, today, worn.ID))
	require.False(t, logged.IsError, textOf(logged))

	foreign := env.callTool(t, intruder, "delete_outfit", fmt.Sprintf(`{"id":%q}`, created.ID))
	require.True(t, foreign.IsError)
	assert.Contains(t, textOf(foreign), "outfit not found")

	deleted := env.callTool(t, owner, "delete_outfit", fmt.Sprintf(`{"id":%q}`, created.ID))

	require.False(t, deleted.IsError, textOf(deleted))
	gone := env.callTool(t, owner, "get_outfit", fmt.Sprintf(`{"id":%q}`, created.ID))
	require.True(t, gone.IsError)
	assert.Contains(t, textOf(gone), "outfit not found")
	calendar := decodeResult[struct {
		Days []struct{} `json:"days"`
	}](t, env.callTool(t, owner, "get_calendar", fmt.Sprintf(`{"from":%q,"to":%q}`, tomorrow, tomorrow)))
	assert.Empty(t, calendar.Days)
	again := env.callTool(t, owner, "delete_outfit", fmt.Sprintf(`{"id":%q}`, created.ID))
	require.True(t, again.IsError)
	assert.Contains(t, textOf(again), "outfit not found")

	kept := env.callTool(t, owner, "delete_outfit", fmt.Sprintf(`{"id":%q}`, worn.ID))

	require.True(t, kept.IsError)
	assert.Contains(t, textOf(kept), "worn days")
	still := env.callTool(t, owner, "get_outfit", fmt.Sprintf(`{"id":%q}`, worn.ID))
	require.False(t, still.IsError, textOf(still))
}

type photoEntry struct {
	ID    string `json:"id,omitempty"`
	URL   string `json:"url"`
	Cover bool   `json:"cover,omitempty"`
}

type photoItem struct {
	ImageURL string       `json:"image_url"`
	Photos   []photoEntry `json:"photos"`
}

type loggedWear struct {
	WearID         string `json:"wear_id"`
	WearCount      int    `json:"wear_count"`
	WearsSinceWash int    `json:"wears_since_wash"`
}

type washState struct {
	InWash bool `json:"in_wash"`
}

type washResults struct {
	Items []struct {
		Washed bool   `json:"washed"`
		Error  string `json:"error"`
	} `json:"items"`
}

type wearList struct {
	Wears []struct {
		ID         string `json:"id"`
		Source     string `json:"source"`
		OutfitName string `json:"outfit_name"`
	} `json:"wears"`
}
