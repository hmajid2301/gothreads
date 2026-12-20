package service

import (
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/require"
)

func TestUnitCarePhotoChoiceStaysBoundToPreview(t *testing.T) {
	owner := uuid.FromStringOrNil("11111111-1111-1111-1111-111111111111")
	id := uuid.FromStringOrNil("22222222-2222-2222-2222-222222222222")
	oldKey := "items/11111111-1111-1111-1111-111111111111/coat.jpg"
	newKey := "items/11111111-1111-1111-1111-111111111111/photos/22222222-2222-2222-2222-222222222222/label.jpg"
	preview := imageProxyURL(oldKey)
	for _, tt := range []struct {
		name string
		item Item
		want string
	}{
		{"still cover", Item{ID: id, UserID: owner, ImageURL: preview}, oldKey},
		{"former cover now in gallery", Item{ID: id, UserID: owner, ImageURL: imageProxyURL(newKey), Photos: []ItemPhoto{{ImageURL: preview}}}, oldKey},
		{"photo no longer belongs to item", Item{ID: id, UserID: owner, ImageURL: imageProxyURL(newKey)}, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			key, err := carePhotoKey(tt.item, carePhotoChoice{Owner: owner, Photo: preview})
			if tt.want == "" {
				require.ErrorIs(t, err, ErrItemNotFound)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, tt.want, key)
		})
	}
}

func TestUnitItemCoverKey(t *testing.T) {
	owner := uuid.FromStringOrNil("11111111-1111-1111-1111-111111111111")
	id := uuid.FromStringOrNil("22222222-2222-2222-2222-222222222222")
	prefix := "items/11111111-1111-1111-1111-111111111111/"
	for _, tt := range []struct {
		name, key, want string
		owner           uuid.UUID
	}{
		{"owned cover", prefix + "coat.jpg", prefix + "coat.jpg", owner},
		{"owned gallery cover", prefix + "photos/22222222-2222-2222-2222-222222222222/coat.jpg", prefix + "photos/22222222-2222-2222-2222-222222222222/coat.jpg", owner},
		{"wrong owner", prefix + "coat.jpg", "", id},
		{"wrong gallery", prefix + "photos/other/coat.jpg", "", owner},
		{"traversal", prefix + "../coat.jpg", "", owner},
	} {
		t.Run(tt.name, func(t *testing.T) {
			item := Item{ID: id, UserID: owner, ImageURL: imageProxyURL(tt.key)}
			require.Equal(t, tt.want, itemCoverKey(item, tt.owner))
		})
	}
}
