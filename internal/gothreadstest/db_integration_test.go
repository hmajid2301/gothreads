package gothreadstest_test

import (
	"context"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/identity"
)

func TestIntegrationNewDBUsesAppRole(t *testing.T) {
	t.Parallel()

	userID := uuid.Must(uuid.NewV7())
	tests := []struct {
		name      string
		ctx       func(context.Context) context.Context
		wantUser  string
		wantShare string
	}{
		{name: "no identity", ctx: func(ctx context.Context) context.Context { return ctx }},
		{
			name: "user",
			ctx: func(ctx context.Context) context.Context {
				return identity.SetInContext(ctx, identity.User{UserID: userID, IsAuthenticated: true})
			},
			wantUser: userID.String(),
		},
		{
			name: "share token",
			ctx: func(ctx context.Context) context.Context {
				return identity.SetShareInContext(ctx, identity.Share{Token: "tok"})
			},
			wantShare: "tok",
		},
	}

	pool := gothreadstest.NewDB(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var role, user, share string
			err := pool.QueryRow(tt.ctx(t.Context()), `SELECT current_user, current_setting('app.current_user_id', true), current_setting('app.share_token', true)`).
				Scan(&role, &user, &share)

			require.NoError(t, err)
			assert.Equal(t, "gothreads_app_user", role)
			assert.Equal(t, tt.wantUser, user)
			assert.Equal(t, tt.wantShare, share)
		})
	}
}

func TestIntegrationOwnerPoolRole(t *testing.T) {
	t.Parallel()

	owner := gothreadstest.OwnerPool(t, gothreadstest.NewDB(t))

	var role string
	var bypass bool
	err := owner.QueryRow(t.Context(), `SELECT current_user, rolsuper OR rolbypassrls FROM pg_roles WHERE rolname = current_user`).Scan(&role, &bypass)

	require.NoError(t, err)
	assert.NotEqual(t, "gothreads_app_user", role)
	assert.True(t, bypass, "the owner pool must bypass RLS to seed and assert across users")
}
