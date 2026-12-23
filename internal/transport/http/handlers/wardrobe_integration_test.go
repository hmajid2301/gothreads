package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
)

func TestIntegrationWardrobeQueries(t *testing.T) {
	t.Parallel()

	pool, log := gothreadstest.NewDBWithQueryLog(t)
	handler := newIntegrationWardrobeHandler(pool)
	items := gothreadstest.NewItemService(pool)
	userID := createUser(t, pool)
	ctx := authContext(t.Context(), userID)
	for _, name := range []string{"Oxford Shirt", "Selvedge Jeans"} {
		_, err := items.CreateItem(ctx, userID, service.CreateItemInput{Name: name, Category: "Tops"})
		require.NoError(t, err)
	}
	coat, err := items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Retired Coat", Category: "Outerwear"})
	require.NoError(t, err)
	_, err = items.SetItemArchived(ctx, service.SetItemArchivedInput{ItemID: coat.ID, Archived: true})
	require.NoError(t, err)

	tests := []struct {
		name      string
		url       string
		wantNames []string
		want      []string
		missing   []string
	}{
		{
			name:      "closet",
			url:       "/wardrobe",
			wantNames: []string{"ListItems", "CountWardrobeItems", "ListItemFilterValues"},
			want:      []string{"Oxford Shirt", "Selvedge Jeans", "Show archived (1)"},
			missing:   []string{"Retired Coat"},
		},
		{
			name:      "archived view",
			url:       "/wardrobe?archived=1",
			wantNames: []string{"ListItems", "CountWardrobeItems", "ListItemFilterValues"},
			want:      []string{"Retired Coat"},
			missing:   []string{"Oxford Shirt", "Selvedge Jeans"},
		},
		{
			name:      "filtered",
			url:       "/wardrobe?q=shirt",
			wantNames: []string{"SearchItems", "CountWardrobeItems", "ListItemFilterValues"},
			want:      []string{"Oxford Shirt"},
			missing:   []string{"Selvedge Jeans", "Retired Coat"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			log.Reset()
			w := httptest.NewRecorder()
			handler.ShowWardrobe(w, authedRequest(t, http.MethodGet, tt.url, nil, userID))

			require.Equal(t, http.StatusOK, w.Code)
			assert.Equal(t, tt.wantNames, log.Names())
			body := w.Body.String()
			for _, s := range tt.want {
				assert.Contains(t, body, s)
			}
			for _, s := range tt.missing {
				assert.NotContains(t, body, s)
			}
		})
	}
}
