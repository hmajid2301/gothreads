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

func TestUnitMCPTasteProfile(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	generated := time.Date(2026, 12, 26, 3, 0, 0, 0, time.UTC)
	edited := time.Date(2026, 12, 26, 9, 30, 0, 0, time.UTC)
	profile := service.TasteProfileView{
		Profile: service.TasteProfile{
			Summary: "- You lean towards navy\n- You skip loafers", PendingSummary: "- You favour olive chinos",
			SignalCount: 12, GeneratedAt: &generated, EditedAt: &edited,
		},
		Enabled: true,
	}

	tests := []struct {
		name      string
		scopes    string
		tool      string
		args      string
		setup     func(env *testEnv)
		wantError string
		wantJSON  []string
	}{
		{
			name: "get returns the notes and whether suggestions use them",
			tool: "get_taste_profile", args: `{}`,
			setup: func(env *testEnv) {
				env.taste.EXPECT().Profile(mock.Anything).Return(profile, nil)
			},
			wantJSON: []string{
				`"bullets":["You lean towards navy","You skip loafers"]`, `"pending":["You favour olive chinos"]`,
				`"used_in_suggestions":true`, `"signal_count":12`, `"generated_at":"2026-12-26T03:00:00Z"`, `"edited_at":"2026-12-26T09:30:00Z"`,
			},
		},
		{
			name: "get with no profile yet",
			tool: "get_taste_profile", args: `{}`,
			setup: func(env *testEnv) {
				env.taste.EXPECT().Profile(mock.Anything).Return(service.TasteProfileView{}, nil)
			},
			wantJSON: []string{`"bullets":[]`, `"used_in_suggestions":false`},
		},
		{
			name: "get hides internal errors",
			tool: "get_taste_profile", args: `{}`,
			setup: func(env *testEnv) {
				env.taste.EXPECT().Profile(mock.Anything).Return(service.TasteProfileView{}, fmt.Errorf("pq: secret dsn detail"))
			},
			wantError: "failed to run get_taste_profile",
		},
		{
			name: "update needs write", tool: "update_taste_profile", args: `{"bullets":["Navy"]}`,
			wantError: "lacks the write scope",
		},
		{
			name: "update replaces the notes", scopes: writeScope,
			tool: "update_taste_profile", args: `{"bullets":[" You lean towards navy ","","- No loafers"]}`,
			setup: func(env *testEnv) {
				env.taste.EXPECT().SaveSummary(mock.Anything, "- You lean towards navy\n- No loafers").Return(service.TasteProfile{}, nil)
				saved := profile
				saved.Profile.Summary = "- You lean towards navy\n- No loafers"
				env.taste.EXPECT().Profile(mock.Anything).Return(saved, nil)
			},
			wantJSON: []string{`"bullets":["You lean towards navy","No loafers"]`},
		},
		{
			name: "update with an empty list clears the notes", scopes: writeScope,
			tool: "update_taste_profile", args: `{"bullets":[]}`,
			setup: func(env *testEnv) {
				env.taste.EXPECT().SaveSummary(mock.Anything, "").Return(service.TasteProfile{}, nil)
				env.taste.EXPECT().Profile(mock.Anything).Return(service.TasteProfileView{Enabled: true}, nil)
			},
			wantJSON: []string{`"bullets":[]`},
		},
		{
			name: "update over the length limit", scopes: writeScope,
			tool: "update_taste_profile", args: fmt.Sprintf(`{"bullets":[%q]}`, strings.Repeat("navy ", 300)),
			wantError: "invalid input: taste notes must be at most 1500 characters",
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

			result := env.callTool(t, token, tt.tool, tt.args)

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
