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
	parka, err := items.CreateItem(ctx, userID, service.CreateItemInput{Name: "Sold Parka", Category: "Outerwear"})
	require.NoError(t, err)
	_, err = items.SetItemArchived(ctx, service.SetItemArchivedInput{ItemID: parka.ID, Archived: true, Details: service.ArchiveDetails{
		Destination: "sold", Amount: &service.Money{Minor: 3500, Currency: "GBP"},
	}})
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
			wantNames: []string{"ListItems", "CountWardrobeFacets", "ListItems", "ListLastWornDates", "ListItemFilterValues"},
			want:      []string{"Oxford Shirt", "Selvedge Jeans", "Archived (2) →"},
			missing:   []string{"Retired Coat", "Sold Parka"},
		},
		{
			name:      "archived view",
			url:       "/wardrobe?archived=1",
			wantNames: []string{"ListItems", "CountWardrobeFacets", "ListItems", "ListLastWornDates", "ListItemFilterValues", "CountArchivedByDestination"},
			want:      []string{"Retired Coat", "Sold Parka", "Sold · £35", ">No reason</span>", `name="dest" value="sold"`, `name="dest" value="none"`},
			missing:   []string{"Oxford Shirt", "Selvedge Jeans"},
		},
		{
			name:      "archived view filtered by destination",
			url:       "/wardrobe?archived=1&dest=sold",
			wantNames: []string{"SearchItems", "CountWardrobeFacets", "ListItems", "ListLastWornDates", "ListItemFilterValues", "CountArchivedByDestination"},
			want:      []string{"Sold Parka", "Sold · £35", "Went: Sold"},
			missing:   []string{"Retired Coat", "Oxford Shirt"},
		},
		{
			name:      "filtered",
			url:       "/wardrobe?q=shirt",
			wantNames: []string{"SearchItems", "CountWardrobeFacets", "ListItems", "ListLastWornDates", "ListItemFilterValues"},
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
			assert.ElementsMatch(t, tt.wantNames, log.Names())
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
