package seed

import (
	"os"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUnitSeedData(t *testing.T) {
	t.Run("dataset shape", func(t *testing.T) {
		assert.Len(t, Items, 16)
		assert.Len(t, Outfits, 9)
		assert.Len(t, Wears, 63)
		assert.Len(t, Calendar, 25)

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

	t.Run("every image exists on disk", func(t *testing.T) {
		for _, item := range Items {
			info, err := os.Stat(resolveImage(item.Image))
			require.NoError(t, err, "item %q image %q", item.Key, item.Image)
			assert.Positive(t, info.Size(), "item %q image %q", item.Key, item.Image)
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
			name: "empty outfit tag",
			mutate: func() {
				Outfits = slices.Clone(Outfits)
				Outfits[0].Tags = []string{""}
			},
			wantErr: "empty tag",
		},
		{
			name: "negative wear days",
			mutate: func() {
				Wears = slices.Clone(Wears)
				Wears[0].DaysAgo = -1
			},
			wantErr: "negative days ago",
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
	wears := slices.Clone(Wears)
	calendar := slices.Clone(Calendar)
	return func() {
		Items, Outfits, Wears, Calendar = items, outfits, wears, calendar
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
