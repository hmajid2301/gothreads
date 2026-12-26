package mcp_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/achievements"
)

func TestUnitMCPListAchievements(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	itemID := uuid.Must(uuid.NewV7())
	seen := time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)
	boots := achievements.Achievement{
		Kind: achievements.KindCenturion, RefKey: itemID.String(), ItemID: itemID,
		Payload: map[string]any{"wears": 100}, EarnedOn: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), SeenAt: &seen,
	}

	tests := []struct {
		name      string
		args      string
		setup     func(env *testEnv)
		wantError string
		wantJSON  []string
	}{
		{
			name: "lists everything by default", args: `{}`,
			setup: func(env *testEnv) {
				env.achievements.EXPECT().List(mock.Anything, achievements.ListInput{}).Return([]achievements.Achievement{boots}, nil)
			},
			wantJSON: []string{`"kind":"centurion"`, `"earned_on":"2026-12-01"`, `"seen":true`, `"payload":{"wears":100}`, itemID.String()},
		},
		{
			name: "filters by day and kind", args: `{"since":"2026-11-01","kind":"first_wear"}`,
			setup: func(env *testEnv) {
				env.achievements.EXPECT().List(mock.Anything, achievements.ListInput{Since: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), Kind: achievements.KindFirstWear}).
					Return(nil, nil)
			},
			wantJSON: []string{`"achievements":[]`},
		},
		{name: "rejects an unknown kind", args: `{"kind":"best_dressed"}`, wantError: "unknown kind"},
		{name: "rejects a bad date", args: `{"since":"yesterday"}`, wantError: "YYYY-MM-DD"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newTestEnv(t)
			env.users.EXPECT().GetUserByOAuthSub(mock.Anything, "user-sub").Return(service.User{ID: userID}, nil)
			if tt.setup != nil {
				tt.setup(env)
			}

			token := env.provider.IssueToken(t, map[string]any{"sub": "user-sub", "scope": readScope})
			result := env.callTool(t, token, "list_achievements", tt.args)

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
