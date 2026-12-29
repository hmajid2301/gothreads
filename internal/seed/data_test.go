package seed

import (
	"slices"
	"testing"
	"time"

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
	t.Run("sizes are valid and leave some measurements to estimate", func(t *testing.T) {
		var owned []service.OwnedSize
		for _, item := range Items {
			if item.Size == nil {
				continue
			}
			got, err := service.NormalizeSize(item.Category, *item.Size)
			require.NoErrorf(t, err, "item %s", item.Key)
			assert.Equalf(t, *item.Size, got, "item %s", item.Key)
			owned = append(owned, service.OwnedSize{Category: item.Category, Size: got, Count: 1})
		}
		var measured []service.Measurement
		for kind, value := range Measurements {
			_, err := service.ParseMeasurement(kind, service.MeasurementInput(kind, value, service.UnitsMetric), service.UnitsMetric)
			require.NoError(t, err)
			measured = append(measured, service.Measurement{Kind: kind, Value: value})
		}

		estimates := service.EstimateMeasurements(owned, measured)

		for _, kind := range []service.MeasurementKind{service.MeasureChest, service.MeasureNeck, service.MeasureWaist, service.MeasureInsideLeg, service.MeasureFootLength} {
			assert.Containsf(t, estimates, kind, "estimate for %s", kind)
		}
	})

	t.Run("dataset shape", func(t *testing.T) {
		assert.Len(t, Items, 16)
		assert.Len(t, Outfits, 9)
		assert.Len(t, Calendar, 25)
		assert.Len(t, Planned, 2)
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
		{
			name:    "planned day for an unknown outfit",
			mutate:  func() { Planned = []PlannedDaySeed{{OutfitKey: "moon", DaysAhead: 1}} },
			wantErr: "planned day references unknown outfit",
		},
		{
			name:    "planned day in the past",
			mutate:  func() { Planned = []PlannedDaySeed{{OutfitKey: "office", DaysAhead: 0}} },
			wantErr: "must be ahead",
		},
		{
			name:    "planned day clashes with the inbox plan",
			mutate:  func() { Planned = []PlannedDaySeed{{OutfitKey: "office", DaysAhead: InboxPlannedDaysAhead}} },
			wantErr: "duplicate planned day",
		},
		{
			name: "duplicate planned day",
			mutate: func() {
				Planned = []PlannedDaySeed{{OutfitKey: "office", DaysAhead: 1}, {OutfitKey: "gig", DaysAhead: 1}}
			},
			wantErr: "duplicate planned day",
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

func TestUnitSeedYearPlan(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		today    time.Time
		minDays  int
		wantTrip int
	}{
		{name: "late December has a full year", today: time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC), minDays: 300, wantTrip: 4},
		{name: "mid-year stops at yesterday", today: time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC), minDays: 140, wantTrip: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			taken := map[time.Time]bool{tt.today.AddDate(0, 0, -3): true}
			plan := YearPlan(YearPlanInput{Today: tt.today, Taken: taken})

			assert.GreaterOrEqual(t, len(plan), tt.minDays)
			assert.Equal(t, plan, YearPlan(YearPlanInput{Today: tt.today, Taken: taken}), "deterministic")
			known := map[string]bool{YearUniform.Key: true}
			for _, o := range Outfits {
				known[o.Key] = true
			}
			counts := map[string]int{}
			seen := map[time.Time]bool{}
			for _, d := range plan {
				assert.True(t, d.Day.Before(tt.today), "only past days")
				assert.Equal(t, tt.today.Year(), d.Day.Year())
				assert.False(t, taken[d.Day], "skips days the base calendar has")
				assert.False(t, seen[d.Day], "one outfit a day")
				assert.True(t, known[d.OutfitKey], "unknown outfit %q", d.OutfitKey)
				assert.NotContains(t, YearSkipsOutfits, d.OutfitKey)
				seen[d.Day] = true
				counts[d.OutfitKey]++
			}
			for key, n := range counts {
				assert.LessOrEqual(t, n, counts[YearUniform.Key], "the uniform leads, not %q", key)
			}

			trips := 0
			for _, trip := range Trips {
				if !time.Date(tt.today.Year(), trip.Month, trip.Day+trip.Nights, 0, 0, 0, 0, time.UTC).Before(tt.today) {
					continue
				}
				trips++
			}
			assert.Equal(t, tt.wantTrip, trips)
		})
	}

	t.Run("trips only once they have ended", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name  string
			day   time.Time
			today time.Time
			want  bool
		}{
			{name: "a day of a finished trip", day: time.Date(2026, 5, 15, 0, 0, 0, 0, time.UTC), today: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), want: true},
			{name: "a day of a trip still under way", day: time.Date(2026, 5, 15, 0, 0, 0, 0, time.UTC), today: time.Date(2026, 5, 17, 0, 0, 0, 0, time.UTC)},
			{name: "a day outside any trip", day: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC), today: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)},
		}
		for _, tt := range tests {
			_, got := tripOn(tt.day, tt.today)
			assert.Equal(t, tt.want, got, tt.name)
		}
	})

	t.Run("the autumn run is unbroken", func(t *testing.T) {
		t.Parallel()

		plan := YearPlan(YearPlanInput{Today: time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)})
		seen := map[time.Time]bool{}
		for _, d := range plan {
			seen[d.Day] = true
		}
		for day := time.Date(2026, 9, 2, 0, 0, 0, 0, time.UTC); !day.After(time.Date(2026, 10, 12, 0, 0, 0, 0, time.UTC)); day = day.AddDate(0, 0, 1) {
			assert.True(t, seen[day], "missing %s", day.Format(time.DateOnly))
		}
	})

	t.Run("ratings name real outfits", func(t *testing.T) {
		t.Parallel()

		known := map[string]bool{YearUniform.Key: true}
		for _, o := range Outfits {
			known[o.Key] = true
		}
		for key := range OutfitRatings {
			assert.True(t, known[key], "rating for unknown outfit %q", key)
		}
		for _, key := range YearUniform.ItemKeys {
			_, err := resolveItems(key)
			assert.NoError(t, err)
		}
	})
}

func TestUnitSeedPriorPlan(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		today   time.Time
		minDays int
	}{
		{name: "late December", today: time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC), minDays: 60},
		{name: "early January", today: time.Date(2027, 1, 4, 0, 0, 0, 0, time.UTC), minDays: 60},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			plan := PriorPlan(tt.today)

			assert.GreaterOrEqual(t, len(plan), tt.minDays)
			assert.Equal(t, plan, PriorPlan(tt.today), "deterministic")
			bought := map[string]bool{}
			for key := range YearAcquired {
				bought[key] = true
			}
			outfits := outfitItemKeys()
			for _, d := range plan {
				assert.Equal(t, tt.today.Year()-1, d.Day.Year())
				assert.GreaterOrEqual(t, d.Day.Month(), time.October)
				for _, key := range outfits[d.OutfitKey] {
					assert.False(t, bought[key], "%s is worn before it was bought", key)
				}
			}
		})
	}
}

func TestUnitSeedYearShopping(t *testing.T) {
	t.Parallel()

	outfits := outfitItemKeys()
	for key, md := range YearAcquired {
		_, err := resolveItems(key)
		require.NoError(t, err)
		_, err = time.Parse("01-02", md)
		require.NoError(t, err, key)
	}
	for _, trip := range Trips {
		var planned []string
		for _, o := range trip.OutfitKeys {
			planned = append(planned, outfits[o]...)
		}
		assert.Contains(t, planned, trip.WearOn, "%s: wear on departure must be in a trip outfit", trip.Destination)
		assert.Contains(t, trip.Extras, "runners", "%s: the runners come along every time", trip.Destination)
		for _, key := range trip.Extras {
			_, err := resolveItems(key)
			require.NoError(t, err)
			assert.NotContains(t, planned, key, "%s: extras are never worn on the trip", trip.Destination)
		}
	}
}

func snapshotDataset() func() {
	items := slices.Clone(Items)
	outfits := slices.Clone(Outfits)
	calendar := slices.Clone(Calendar)
	occasions := slices.Clone(Occasions)
	archived := slices.Clone(Archived)
	repairs := slices.Clone(Repairs)
	planned := slices.Clone(Planned)
	return func() {
		Items, Outfits, Calendar, Occasions, Archived, Repairs, Planned = items, outfits, calendar, occasions, archived, repairs, planned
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
