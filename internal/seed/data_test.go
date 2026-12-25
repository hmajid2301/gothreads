package seed

import (
	"slices"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/colours"
)

func TestUnitSeedLoadRejectsNilPhotoStore(t *testing.T) {
	err := Load(t.Context(), nil, nil, uuid.Nil)
	require.Error(t, err)
	assert.ErrorContains(t, err, "photo store is nil")
}

func TestUnitSeedData(t *testing.T) {
	t.Run("dataset shape", func(t *testing.T) {
		assert.Len(t, Items, 16)
		assert.Len(t, Outfits, 9)
		assert.Len(t, Calendar, 25)
		assert.Equal(t, []string{"Work", "Date", "Night out", "Friday prayer", "Casual"}, Occasions)

		itemKeys := make([]string, 0, len(Items))
		for _, item := range Items {
			itemKeys = append(itemKeys, item.Key)
		}
		assert.Equal(t, itemKeys, uniqueStrings(itemKeys))

		outfitKeys := make([]string, 0, len(Outfits))
		for _, outfit := range Outfits {
			outfitKeys = append(outfitKeys, outfit.Key)
		}
		assert.Equal(t, outfitKeys, uniqueStrings(outfitKeys))
	})

	t.Run("colour overrides are valid pairs", func(t *testing.T) {
		assert.Len(t, ColourOverrides, 2)
		for _, o := range ColourOverrides {
			assert.True(t, colours.Valid(o.A) && colours.Valid(o.B), "%s + %s", o.A, o.B)
			assert.Contains(t, []string{"fine", "clash"}, o.Verdict)
		}
	})

	t.Run("every outfit item key resolves", func(t *testing.T) {
		itemKeys := make(map[string]bool, len(Items))
		for _, item := range Items {
			itemKeys[item.Key] = true
		}
		for _, outfit := range Outfits {
			for _, key := range outfit.ItemKeys {
				assert.True(t, itemKeys[key], "outfit %q references unknown item %q", outfit.Key, key)
			}
		}
	})

	t.Run("accessory types match the category", func(t *testing.T) {
		seeds := slices.Clone(Items)
		for _, archived := range Archived {
			seeds = append(seeds, archived.Item)
		}
		for _, item := range seeds {
			t.Run(item.Key, func(t *testing.T) {
				if item.Category == "Accessories" {
					assert.Contains(t, service.AccessoryTypes, item.Accessory)
					return
				}
				assert.Empty(t, item.Accessory)
			})
		}
	})

	t.Run("every image is embedded", func(t *testing.T) {
		for _, item := range Items {
			data, err := readImage(item.Image)
			require.NoError(t, err, "item %q image %q", item.Key, item.Image)
			assert.NotEmpty(t, data, "item %q image %q", item.Key, item.Image)
		}
	})

	tests := []struct {
		name    string
		mutate  func()
		wantErr string
	}{
		{name: "valid dataset", mutate: func() {}},
		{
			name:    "duplicate item key",
			mutate:  func() { Items = append(slices.Clone(Items), Items[0]) },
			wantErr: "duplicate item key",
		},
		{
			name: "duplicate outfit key",
			mutate: func() {
				Outfits = append(slices.Clone(Outfits), Outfits[0])
			},
			wantErr: "duplicate outfit key",
		},
		{
			name: "outfit references unknown item",
			mutate: func() {
				Outfits = slices.Clone(Outfits)
				Outfits[0].ItemKeys = append(slices.Clone(Outfits[0].ItemKeys), "missing")
			},
			wantErr: "references unknown item",
		},
		{
			name: "missing image",
			mutate: func() {
				Items = slices.Clone(Items)
				Items[0].Image = "images/missing.jpg"
			},
			wantErr: "failed to find image",
		},
		{
			name: "invalid item price",
			mutate: func() {
				Items = slices.Clone(Items)
				Items[0].Price = "120"
			},
			wantErr: "invalid price",
		},
		{
			name: "invalid item season",
			mutate: func() {
				Items = slices.Clone(Items)
				Items[0].Seasons = []string{"monsoon"}
			},
			wantErr: "invalid season",
		},
		{
			name: "archived amount on a destination without one",
			mutate: func() {
				Archived = slices.Clone(Archived)
				Archived[0].Destination = "donated"
			},
			wantErr: "amount without a sale or refund",
		},
		{
			name: "archived key clashes with an item",
			mutate: func() {
				Archived = slices.Clone(Archived)
				Archived[0].Item.Key = Items[0].Key
			},
			wantErr: "duplicate key",
		},
		{
			name: "repair on an unknown item",
			mutate: func() {
				Repairs = slices.Clone(Repairs)
				Repairs[0].ItemKey = "missing"
			},
			wantErr: "repair references unknown item",
		},
		{
			name: "repair with an invalid kind",
			mutate: func() {
				Repairs = slices.Clone(Repairs)
				Repairs[0].Kind = "magic"
			},
			wantErr: "invalid kind",
		},
		{
			name: "repair done before drop-off",
			mutate: func() {
				Repairs = slices.Clone(Repairs)
				Repairs[2].DoneAgo = days(Repairs[2].DroppedAgo + 1)
			},
			wantErr: "done before it was dropped off",
		},
		{
			name: "repair photo with an invalid stage",
			mutate: func() {
				Repairs = slices.Clone(Repairs)
				Repairs[2].Photos = []RepairPhotoSeed{{Stage: "during", Image: "images/leather.jpg"}}
			},
			wantErr: "invalid photo stage",
		},
		{
			name: "invalid outfit season",
			mutate: func() {
				Outfits = slices.Clone(Outfits)
				Outfits[0].Seasons = []string{"monsoon"}
			},
			wantErr: "invalid season",
		},
		{
			name: "uppercase outfit tag",
			mutate: func() {
				Outfits = slices.Clone(Outfits)
				Outfits[0].Tags = []string{"Casual"}
			},
			wantErr: "invalid tag",
		},
		{
			name: "too long outfit tag",
			mutate: func() {
				Outfits = slices.Clone(Outfits)
				Outfits[0].Tags = []string{"this tag is far too long to be valid"}
			},
			wantErr: "invalid tag",
		},
		{
			name: "empty outfit tag",
			mutate: func() {
				Outfits = slices.Clone(Outfits)
				Outfits[0].Tags = []string{""}
			},
			wantErr: "empty tag",
		},
		{
			name: "unknown outfit occasion",
			mutate: func() {
				Outfits = slices.Clone(Outfits)
				Outfits[0].Occasions = []string{"Moon landing"}
			},
			wantErr: "unknown occasion",
		},
		{
			name: "duplicate occasion name",
			mutate: func() {
				Occasions = append(slices.Clone(Occasions), "work")
			},
			wantErr: "duplicate occasion",
		},
		{
			name: "negative calendar days",
			mutate: func() {
				Calendar = slices.Clone(Calendar)
				Calendar[0].DaysAgo = -1
			},
			wantErr: "negative days ago",
		},
		{
			name: "duplicate calendar day",
			mutate: func() {
				Calendar = slices.Clone(Calendar)
				Calendar[1].DaysAgo = Calendar[0].DaysAgo
			},
			wantErr: "duplicate calendar day",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			restore := snapshotDataset()
			t.Cleanup(restore)
			tt.mutate()

			err := Validate()
			if tt.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.ErrorContains(t, err, tt.wantErr)
		})
	}
}

func snapshotDataset() func() {
	items := slices.Clone(Items)
	outfits := slices.Clone(Outfits)
	calendar := slices.Clone(Calendar)
	occasions := slices.Clone(Occasions)
	archived := slices.Clone(Archived)
	repairs := slices.Clone(Repairs)
	return func() {
		Items, Outfits, Calendar, Occasions, Archived, Repairs = items, outfits, calendar, occasions, archived, repairs
	}
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}
