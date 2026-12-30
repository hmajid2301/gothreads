package mcp_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestUnitMCPUpdateOutfit(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	outfitID := uuid.Must(uuid.NewV7())
	shirt := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Oxford shirt"}
	chinos := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Navy chinos"}
	loafers := service.Item{ID: uuid.Must(uuid.NewV7()), Name: "Suede loafers"}
	lastWorn := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	office := service.Outfit{
		ID: outfitID, Name: "Office", Description: "Monday look", Tags: []string{"work"}, Seasons: []string{"autumn"},
		Favourite: true, WornCount: 7, LastWorn: lastWorn, Items: []service.Item{shirt, chinos},
	}
	keep := service.CreateOutfitInput{
		Name: "Office", Description: "Monday look", Tags: []string{"work"}, Seasons: []string{"autumn"},
		ItemIDs: []uuid.UUID{shirt.ID, chinos.ID},
	}

	tests := []struct {
		name      string
		scopes    string
		args      string
		setup     func(env *testEnv)
		wantError string
		wantJSON  []string
	}{
		{
			name: "needs write scope", args: fmt.Sprintf(`{"id":%q,"name":"Desk"}`, outfitID),
			wantError: "lacks the write scope",
		},
		{
			name: "renames and keeps every unsent field", scopes: writeScope,
			args: fmt.Sprintf(`{"id":%q,"name":" Friday office "}`, outfitID),
			setup: func(env *testEnv) {
				want := keep
				want.Name = "Friday office"
				renamed := office
				renamed.Name = "Friday office"
				env.outfits.EXPECT().GetOutfit(mock.Anything, outfitID).Return(office, nil).Once()
				env.outfits.EXPECT().UpdateOutfit(mock.Anything, outfitID, want).Return(service.Outfit{ID: outfitID, Name: "Friday office"}, nil)
				env.outfits.EXPECT().GetOutfit(mock.Anything, outfitID).Return(renamed, nil).Once()
			},
			wantJSON: []string{`"name":"Friday office"`, `"description":"Monday look"`, `"worn_count":7`, `"last_worn":"2026-12-01"`, `"favourite":true`},
		},
		{
			name: "empty description clears it", scopes: writeScope,
			args: fmt.Sprintf(`{"id":%q,"description":""}`, outfitID),
			setup: func(env *testEnv) {
				want := keep
				want.Description = ""
				env.outfits.EXPECT().GetOutfit(mock.Anything, outfitID).Return(office, nil).Twice()
				env.outfits.EXPECT().UpdateOutfit(mock.Anything, outfitID, want).Return(office, nil)
			},
			wantJSON: []string{`"name":"Office"`},
		},
		{
			name: "tags and seasons replace the lists", scopes: writeScope,
			args: fmt.Sprintf(`{"id":%q,"tags":["smart","date night"],"seasons":["winter","spring"]}`, outfitID),
			setup: func(env *testEnv) {
				want := keep
				want.Tags = []string{"smart", "date night"}
				want.Seasons = []string{"winter", "spring"}
				env.outfits.EXPECT().GetOutfit(mock.Anything, outfitID).Return(office, nil).Twice()
				env.outfits.EXPECT().UpdateOutfit(mock.Anything, outfitID, want).Return(office, nil)
			},
			wantJSON: []string{`"id"`},
		},
		{
			name: "empty tags and seasons clear them", scopes: writeScope,
			args: fmt.Sprintf(`{"id":%q,"tags":[],"seasons":[]}`, outfitID),
			setup: func(env *testEnv) {
				want := keep
				want.Tags = []string{}
				want.Seasons = []string{}
				env.outfits.EXPECT().GetOutfit(mock.Anything, outfitID).Return(office, nil).Twice()
				env.outfits.EXPECT().UpdateOutfit(mock.Anything, outfitID, want).Return(office, nil)
			},
			wantJSON: []string{`"id"`},
		},
		{
			name: "item ids replace the items after an ownership check", scopes: writeScope,
			args: fmt.Sprintf(`{"id":%q,"item_ids":[%q,%q]}`, outfitID, loafers.ID, shirt.ID),
			setup: func(env *testEnv) {
				want := keep
				want.ItemIDs = []uuid.UUID{loafers.ID, shirt.ID}
				env.items.EXPECT().GetItem(mock.Anything, loafers.ID).Return(loafers, nil)
				env.items.EXPECT().GetItem(mock.Anything, shirt.ID).Return(shirt, nil)
				env.outfits.EXPECT().GetOutfit(mock.Anything, outfitID).Return(office, nil).Twice()
				env.outfits.EXPECT().UpdateOutfit(mock.Anything, outfitID, want).Return(office, nil)
			},
			wantJSON: []string{`"id"`},
		},
		{
			name: "foreign item is not found", scopes: writeScope,
			args: fmt.Sprintf(`{"id":%q,"item_ids":[%q]}`, outfitID, loafers.ID),
			setup: func(env *testEnv) {
				env.items.EXPECT().GetItem(mock.Anything, loafers.ID).Return(service.Item{}, service.ErrItemNotFound)
			},
			wantError: "item not found",
		},
		{
			name: "empty name is rejected", scopes: writeScope,
			args:      fmt.Sprintf(`{"id":%q,"name":"  "}`, outfitID),
			wantError: "name can't be empty",
		},
		{
			name: "long name is rejected", scopes: writeScope,
			args:      fmt.Sprintf(`{"id":%q,"name":%q}`, outfitID, strings.Repeat("a", 256)),
			wantError: "name must be at most 255 characters",
		},
		{
			name: "empty item ids are rejected", scopes: writeScope,
			args:      fmt.Sprintf(`{"id":%q,"item_ids":[]}`, outfitID),
			wantError: "an outfit needs between 1 and 30 items",
		},
		{
			name: "bad season is rejected", scopes: writeScope,
			args:      fmt.Sprintf(`{"id":%q,"seasons":["monsoon"]}`, outfitID),
			wantError: "season must be spring, summer, autumn or winter",
		},
		{
			name: "no fields is rejected", scopes: writeScope,
			args:      fmt.Sprintf(`{"id":%q}`, outfitID),
			wantError: "send at least one field to change",
		},
		{
			name: "not found", scopes: writeScope,
			args: fmt.Sprintf(`{"id":%q,"name":"Desk"}`, outfitID),
			setup: func(env *testEnv) {
				env.outfits.EXPECT().GetOutfit(mock.Anything, outfitID).Return(service.Outfit{}, service.ErrOutfitNotFound)
			},
			wantError: "outfit not found",
		},
		{
			name: "drafts are rejected", scopes: writeScope,
			args: fmt.Sprintf(`{"id":%q,"description":"Smart"}`, outfitID),
			setup: func(env *testEnv) {
				env.outfits.EXPECT().GetOutfit(mock.Anything, outfitID).Return(service.Outfit{ID: outfitID, IsDraft: true}, nil)
			},
			wantError: "outfit is a draft",
		},
		{
			name: "invalid tags from the service are readable", scopes: writeScope,
			args: fmt.Sprintf(`{"id":%q,"tags":[%q]}`, outfitID, strings.Repeat("t", 30)),
			setup: func(env *testEnv) {
				env.outfits.EXPECT().GetOutfit(mock.Anything, outfitID).Return(office, nil).Once()
				env.outfits.EXPECT().UpdateOutfit(mock.Anything, outfitID, mock.Anything).
					Return(service.Outfit{}, fmt.Errorf("failed to normalize tags: tag is longer than 24 characters: %w", service.ErrInvalidOutfit))
			},
			wantError: "tag is longer than 24 characters",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newTestEnv(t)
			env.users.EXPECT().GetUserByOAuthSub(mock.Anything, "user-sub").Return(service.User{ID: userID}, nil)
			if tt.setup != nil {
				tt.setup(env)
			}
			token := env.provider.IssueToken(t, map[string]any{"sub": "user-sub", "scope": strings.TrimSpace(readScope + " " + tt.scopes)})

			result := env.callTool(t, token, "update_outfit", tt.args)

			if tt.wantError != "" {
				require.True(t, result.IsError, "expected tool error")
				assert.Contains(t, textOf(result), tt.wantError)
				return
			}
			require.False(t, result.IsError, textOf(result))
			raw, err := json.Marshal(result.StructuredContent)
			require.NoError(t, err)
			for _, want := range tt.wantJSON {
				assert.Contains(t, string(raw), want)
			}
		})
	}
}

func TestUnitMCPDeleteOutfit(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	outfitID := uuid.Must(uuid.NewV7())
	args := fmt.Sprintf(`{"id":%q}`, outfitID)

	tests := []toolCase{
		{name: "needs write scope", tool: "delete_outfit", args: args, wantError: "lacks the write scope"},
		{
			name: "deletes the outfit", scopes: writeScope, tool: "delete_outfit", args: args,
			setup: func(env *testEnv) {
				env.outfits.EXPECT().DeleteOutfit(mock.Anything, outfitID).Return(nil)
			},
			wantJSON: []string{`{"ok":true}`},
		},
		{
			name: "another user's outfit is not found", scopes: writeScope, tool: "delete_outfit", args: args,
			setup: func(env *testEnv) {
				env.outfits.EXPECT().DeleteOutfit(mock.Anything, outfitID).Return(service.ErrOutfitNotFound)
			},
			wantError: "outfit not found",
		},
		{name: "bad id", scopes: writeScope, tool: "delete_outfit", args: `{"id":"office"}`, wantError: `"office" is not a valid id`},
		{
			name: "hides internal errors", scopes: writeScope, tool: "delete_outfit", args: args,
			setup: func(env *testEnv) {
				env.outfits.EXPECT().DeleteOutfit(mock.Anything, outfitID).Return(assert.AnError)
			},
			wantError: "failed to run delete_outfit",
		},
	}

	runToolCases(t, userID, tests)
}

func TestUnitMCPListOutfitsUnsaved(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	saved := service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Office"}
	unsaved := service.Outfit{ID: uuid.Must(uuid.NewV7()), Name: "Grey Tee + Chinos", Unsaved: true}

	tests := []toolCase{
		{
			name: "lists saved outfits by default", tool: "list_outfits", args: `{}`,
			setup: func(env *testEnv) {
				env.outfits.EXPECT().FilterOutfits(mock.Anything, service.OutfitFilter{}).Return([]service.Outfit{saved}, nil)
			},
			wantJSON: []string{`"name":"Office","saved":true`},
			wantNot:  []string{"Grey Tee"},
		},
		{
			name: "include_unsaved adds unsaved outfits", tool: "list_outfits", args: `{"include_unsaved":true}`,
			setup: func(env *testEnv) {
				env.outfits.EXPECT().FilterOutfits(mock.Anything, service.OutfitFilter{Saved: service.OutfitsSavedAndUnsaved}).Return([]service.Outfit{saved, unsaved}, nil)
			},
			wantJSON: []string{`"name":"Office","saved":true`, `"name":"Grey Tee + Chinos","saved":false`},
		},
	}

	runToolCases(t, userID, tests)
}

func TestUnitMCPSaveOutfit(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	outfitID := uuid.Must(uuid.NewV7())

	tests := []toolCase{
		{name: "needs write scope", tool: "save_outfit", args: fmt.Sprintf(`{"id":%q}`, outfitID), wantError: "lacks the write scope"},
		{
			name: "saves and renames the outfit", scopes: writeScope, tool: "save_outfit", args: fmt.Sprintf(`{"id":%q,"name":"Chinos Friday"}`, outfitID),
			setup: func(env *testEnv) {
				env.outfits.EXPECT().SaveOutfit(mock.Anything, service.SaveOutfitInput{ID: outfitID, Name: "Chinos Friday"}).Return(service.Outfit{ID: outfitID, Name: "Chinos Friday"}, nil)
				env.outfits.EXPECT().GetOutfit(mock.Anything, outfitID).Return(service.Outfit{ID: outfitID, Name: "Chinos Friday"}, nil)
			},
			wantJSON: []string{`"name":"Chinos Friday","saved":true`},
		},
		{
			name: "keeps the name when none is sent", scopes: writeScope, tool: "save_outfit", args: fmt.Sprintf(`{"id":%q}`, outfitID),
			setup: func(env *testEnv) {
				env.outfits.EXPECT().SaveOutfit(mock.Anything, service.SaveOutfitInput{ID: outfitID}).Return(service.Outfit{ID: outfitID, Name: "Grey Tee + Chinos"}, nil)
				env.outfits.EXPECT().GetOutfit(mock.Anything, outfitID).Return(service.Outfit{ID: outfitID, Name: "Grey Tee + Chinos"}, nil)
			},
			wantJSON: []string{`"name":"Grey Tee + Chinos","saved":true`},
		},
		{
			name: "a missing outfit is not found", scopes: writeScope, tool: "save_outfit", args: fmt.Sprintf(`{"id":%q}`, outfitID),
			setup: func(env *testEnv) {
				env.outfits.EXPECT().SaveOutfit(mock.Anything, mock.Anything).Return(service.Outfit{}, service.ErrOutfitNotFound)
			},
			wantError: "outfit not found",
		},
		{name: "bad id", scopes: writeScope, tool: "save_outfit", args: `{"id":"office"}`, wantError: `"office" is not a valid id`},
	}

	runToolCases(t, userID, tests)
}
