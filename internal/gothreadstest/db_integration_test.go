package gothreadstest_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
)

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
