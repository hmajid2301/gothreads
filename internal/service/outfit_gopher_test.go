package service_test

import (
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/store/db"
)

func TestUnitListBuilderGopherItems(t *testing.T) {
	t.Parallel()

	owner := uuid.FromStringOrNil("01a00000-0000-7000-8000-000000000001")
	other := uuid.FromStringOrNil("01a00000-0000-7000-8000-000000000002")
	tee := service.Item{ID: uuid.FromStringOrNil("01a00000-0000-7000-8000-000000000003"), UserID: owner, Name: "White Tee", Category: "Tops", ColorSwatch: "White"}
	jumper := service.Item{ID: uuid.FromStringOrNil("01a00000-0000-7000-8000-000000000004"), UserID: owner, Name: "Jumper", Category: "Outerwear", OuterwearType: "Jumper"}
	ids := []uuid.UUID{tee.ID, other, jumper.ID}

	for _, tt := range []struct {
		name string
		user identity.User
		want []service.Item
	}{
		{name: "owned only in request order", user: identity.User{UserID: owner, IsAuthenticated: true}, want: []service.Item{tee, jumper}},
		{name: "unauthenticated"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			svc, queries, _, _, _ := newTestOutfitService(t)
			if tt.user.IsAuthenticated {
				queries.EXPECT().ListBuilderGopherItems(mock.Anything, db.ListBuilderGopherItemsParams{UserID: owner, ItemIds: ids}).Return([]db.ListBuilderGopherItemsRow{
					{ID: tee.ID, Name: tee.Name, Category: tee.Category, ColorSwatch: &tee.ColorSwatch},
					{ID: jumper.ID, Name: jumper.Name, Category: jumper.Category, OuterwearType: &jumper.OuterwearType},
				}, nil).Once()
			}

			got, err := svc.ListBuilderGopherItems(identity.SetInContext(t.Context(), tt.user), ids)

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
