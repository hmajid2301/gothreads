package e2e

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestE2ESmockerRegistrationPreservesExistingMocks(t *testing.T) {
	paths := []string{"/e2e/mock-registration/first", "/e2e/mock-registration/second"}
	for _, path := range paths {
		registerSmockerMocks(t, fmt.Sprintf(`
- request:
    method: GET
    path: %s
  response:
    status: 204
`, path))
	}

	for _, path := range paths {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, smockerURL(path), nil)
		require.NoError(t, err)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
		require.Equal(t, http.StatusNoContent, resp.StatusCode, "%s", path)
	}
}
