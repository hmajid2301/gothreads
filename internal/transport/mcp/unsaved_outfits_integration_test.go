package mcp_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIntegrationMCPUnsavedOutfits(t *testing.T) {
	t.Parallel()

	env := newIntegrationEnv(t)
	omar := env.createUser(t, "omar")
	shirt := env.createItem(t, omar, "Oxford shirt")
	chinos := env.createItem(t, omar, "Navy chinos")
	loafers := env.createItem(t, omar, "Brown loafers")
	token := env.provider.IssueToken(t, map[string]any{"sub": "omar", "scope": fmt.Sprintf("%s %s", readScope, writeScope)})
	today := time.Now().UTC().Format(time.DateOnly)
	type listed struct {
		Outfits []struct {
			ID    string `json:"id"`
			Name  string `json:"name"`
			Saved bool   `json:"saved"`
		} `json:"outfits"`
	}
	list := func(args string) map[string]bool {
		t.Helper()
		saved := map[string]bool{}
		for _, o := range decodeResult[listed](t, env.callTool(t, token, "list_outfits", args)).Outfits {
			saved[o.ID] = o.Saved
		}
		return saved
	}
	office := decodeResult[createdOutfit](t, env.callTool(t, token, "create_outfit", fmt.Sprintf(`{"name":"Office","item_ids":[%q,%q]}`, shirt.ID, chinos.ID)))
	logged := env.callTool(t, token, "set_calendar_day", fmt.Sprintf(`{"date":%q,"outfit_id":%q}`, today, office.ID))
	require.False(t, logged.IsError, textOf(logged))

	swapped := env.callTool(t, token, "set_calendar_entry_items", fmt.Sprintf(`{"date":%q,"outfit_id":%q,"item_ids":[%q,%q,%q]}`, today, office.ID, shirt.ID, chinos.ID, loafers.ID))

	require.False(t, swapped.IsError, textOf(swapped))
	unsaved := decodeResult[calendarEntry](t, swapped).OutfitID
	assert.NotEqual(t, office.ID, unsaved)
	assert.Equal(t, map[string]bool{office.ID: true}, list(`{}`), "list_outfits leaves unsaved outfits out")
	assert.Equal(t, map[string]bool{office.ID: true, unsaved: false}, list(`{"include_unsaved":true}`))

	saved := env.callTool(t, token, "save_outfit", fmt.Sprintf(`{"id":%q,"name":"Office loafers"}`, unsaved))

	require.False(t, saved.IsError, textOf(saved))
	assert.Contains(t, textOf(saved), `"name":"Office loafers"`)
	assert.Equal(t, map[string]bool{office.ID: true, unsaved: true}, list(`{}`))
}
