package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/require"
)

func TestWithAuthenticatedUser(t *testing.T) {
	t.Parallel()

	user := User{UserID: uuid.Must(uuid.NewV7()), Name: "Haseeb", Email: "haseeb@example.com", IsAuthenticated: true}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req = req.WithContext(SetInContext(req.Context(), user))
	w := httptest.NewRecorder()

	called := false
	handler := WithAuthenticatedUser(func(w http.ResponseWriter, r *http.Request, got User) {
		called = true
		require.Equal(t, user, got)
		w.WriteHeader(http.StatusNoContent)
	})

	handler.ServeHTTP(w, req)

	require.True(t, called)
	require.Equal(t, http.StatusNoContent, w.Code)
}
