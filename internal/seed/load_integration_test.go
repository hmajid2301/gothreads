//go:build integration

package seed

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationSeedLoad(t *testing.T) {
	t.Parallel()

	env := setupSeedTest(t)
	require.NoError(t, env.load(t))

	t.Run("first load seeds rows photos and relative dates", func(t *testing.T) {
		env.assertSeeded(t)
		env.assertImageURLs(t)
		env.assertAccessoryTypes(t)
		env.assertWearDates(t)
		env.assertLaundryState(t)
	})
	t.Run("RLS honours the target user", func(t *testing.T) {
		env.assertRLS(t)
	})
	t.Run("wardrobe leaves gaps and wants match them", func(t *testing.T) {
		env.assertGaps(t)
	})
	t.Run("second load is idempotent", func(t *testing.T) {
		env.photos.reset()
		require.NoError(t, env.load(t))
		env.assertSeeded(t)
		env.assertImageURLs(t)
		env.assertWearDates(t)
		env.assertLaundryState(t)
		env.assertRLS(t)
	})
}

type seedTestEnv struct {
	t           *testing.T
	adminPool   *pgxpool.Pool
	pool        *pgxpool.Pool
	queries     *db.Queries
	photos      *fakePhotoStore
	userID      uuid.UUID
	otherUserID uuid.UUID
	otherItemID uuid.UUID
	today       time.Time
}

func setupSeedTest(t *testing.T) *seedTestEnv {
	t.Helper()

	prodPool := gothreadstest.NewDB(t)
	adminPool := gothreadstest.OwnerPool(t, prodPool)

	userID := createSeedUser(t, adminPool)
	otherUserID := createSeedUser(t, adminPool)
	queries := db.New(prodPool)
	otherItem := createOtherUserItem(t, queries, otherUserID)

	return &seedTestEnv{
		t:           t,
		adminPool:   adminPool,
		pool:        prodPool,
		queries:     queries,
		photos:      &fakePhotoStore{},
		userID:      userID,
		otherUserID: otherUserID,
		otherItemID: otherItem.ID,
		today:       seedDateOnly(time.Now()),
	}
}

func (e *seedTestEnv) load(t *testing.T) error {
	t.Helper()
	return Load(t.Context(), e.pool, e.photos, e.userID)
}

func (e *seedTestEnv) authCtx(t *testing.T, userID uuid.UUID) context.Context {
	t.Helper()
	return identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
}

func (e *seedTestEnv) assertSeeded(t *testing.T) {
	t.Helper()

	assert.Equal(t, len(Items)+len(Archived), e.countForUser(t, "items", e.userID))

	var archived int
	require.NoError(t, e.adminPool.QueryRow(t.Context(),
		"SELECT COUNT(*) FROM items WHERE user_id = $1 AND archived_at IS NOT NULL AND left_on IS NOT NULL", e.userID,
	).Scan(&archived))
	assert.Equal(t, len(Archived), archived)
	assert.Equal(t, len(Outfits), e.countForUser(t, "outfits", e.userID))
	assert.Equal(t, len(Calendar)+len(Planned), e.countForUser(t, "outfit_days", e.userID))
	assert.Equal(t, expectedWearTotal(), e.countForUser(t, "wear_history", e.userID))
	assert.Equal(t, expectedTagTotal(), e.countForUser(t, "outfit_tags", e.userID))
	assert.Equal(t, len(Occasions), e.countForUser(t, "occasions", e.userID))
	assert.Equal(t, expectedDayOccasionTotal(), e.countForUser(t, "outfit_day_occasions", e.userID))
	assert.Equal(t, len(ColourOverrides), e.countForUser(t, "colour_overrides", e.userID))
	assert.Equal(t, len(Collections), e.countForUser(t, "collections", e.userID))
	assert.Equal(t, expectedCollectionItemTotal(), e.countForUser(t, "collection_items", e.userID))
	assert.Equal(t, len(Wants), e.countForUser(t, "wants", e.userID))
	var styled int
	require.NoError(t, e.adminPool.QueryRow(t.Context(),
		"SELECT COUNT(*) FROM wants WHERE user_id = $1 AND swatch <> '' AND formality <> ''", e.userID,
	).Scan(&styled))
	assert.Equal(t, 2, styled)

	assert.Equal(t, len(Repairs), e.countForUser(t, "item_repairs", e.userID))
	assert.Equal(t, expectedRepairPhotoTotal(), e.countForUser(t, "item_repair_photos", e.userID))
	var atRepair int
	require.NoError(t, e.adminPool.QueryRow(t.Context(),
		"SELECT COUNT(*) FROM items WHERE user_id = $1 AND at_repair", e.userID,
	).Scan(&atRepair))
	assert.Equal(t, expectedOpenRepairTotal(), atRepair)

	var planned int
	require.NoError(t, e.adminPool.QueryRow(t.Context(),
		"SELECT COUNT(*) FROM outfit_days WHERE user_id = $1 AND status = 'planned' AND worn_on > $2", e.userID, e.today,
	).Scan(&planned))
	assert.Equal(t, len(Planned), planned)

	var cutouts int
	require.NoError(t, e.adminPool.QueryRow(t.Context(),
		"SELECT COUNT(*) FROM items WHERE user_id = $1 AND image_luminance IS NOT NULL AND image_url LIKE '%_webp'", e.userID,
	).Scan(&cutouts))
	assert.Equal(t, len(Items), cutouts)
}

func (e *seedTestEnv) assertGaps(t *testing.T) {
	t.Helper()

	ctx := e.authCtx(t, e.userID)
	gaps := service.NewOutfitGapsService(service.OutfitGapsServiceInput{
		Items:    gothreadstest.NewItemService(e.pool),
		Formula:  service.NewOutfitFormulaService(store.NewSettingsStore(e.queries), store.NewColourOverrideStore(e.pool)),
		Wishlist: store.NewWishlistStore(e.pool),
		Jobs:     store.NewItemUploadStore(e.queries),
	})

	got, err := gaps.Gaps(ctx, service.GapScope{UserID: e.userID})
	require.NoError(t, err)

	assert.GreaterOrEqual(t, len(got.Gaps), 5)
	assert.True(t, slices.ContainsFunc(got.Gaps, func(g service.Gap) bool {
		return g.Wanted || len(g.WantedIn) > 0
	}), "a seeded want shows as on the wishlist")
}

func (e *seedTestEnv) assertImageURLs(t *testing.T) {
	t.Helper()

	seeds := slices.Clone(Items)
	for _, archived := range Archived {
		seeds = append(seeds, archived.Item)
	}
	require.Len(t, e.photos.uploads, len(seeds)+expectedRepairPhotoTotal())
	expected := make(map[string]string, len(seeds))
	for i, item := range seeds {
		upload := e.photos.uploads[i]
		contentType, ext := "image/jpeg", "_jpg"
		if i < len(Items) {
			contentType, ext = "image/webp", "_webp"
		}
		assert.Equal(t, e.userID, upload.userID)
		assert.Equal(t, contentType, upload.contentType, item.Name)
		assert.NotEmpty(t, upload.data)
		assert.True(t, strings.HasPrefix(upload.key, fmt.Sprintf("items/%s/", e.userID.String())))
		assert.True(t, strings.HasSuffix(upload.key, ext), upload.key)
		expected[item.Name] = fmt.Sprintf("/images/%s", upload.key)
	}

	rows, err := e.adminPool.Query(t.Context(), "SELECT name, image_url FROM items WHERE user_id = $1", e.userID)
	require.NoError(t, err)
	defer rows.Close()

	got := make(map[string]string, len(Items))
	for rows.Next() {
		var name string
		var imageURL *string
		require.NoError(t, rows.Scan(&name, &imageURL))
		require.NotNil(t, imageURL)
		got[name] = *imageURL
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, expected, got)
}

func (e *seedTestEnv) assertAccessoryTypes(t *testing.T) {
	t.Helper()

	expected := make(map[string]*string, len(Items)+len(Archived))
	seeds := slices.Clone(Items)
	for _, archived := range Archived {
		seeds = append(seeds, archived.Item)
	}
	for _, item := range seeds {
		var accessory *string
		if item.Accessory != "" {
			accessory = &item.Accessory
		}
		expected[item.Name] = accessory
	}

	rows, err := e.adminPool.Query(t.Context(), "SELECT name, accessory_type FROM items WHERE user_id = $1", e.userID)
	require.NoError(t, err)
	defer rows.Close()

	got := make(map[string]*string, len(expected))
	for rows.Next() {
		var name string
		var accessory *string
		require.NoError(t, rows.Scan(&name, &accessory))
		got[name] = accessory
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, expected, got)
}

func (e *seedTestEnv) assertWearDates(t *testing.T) {
	t.Helper()

	itemsByKey := make(map[string]ItemSeed, len(Items))
	for _, item := range Items {
		itemsByKey[item.Key] = item
	}
	outfitsByKey := make(map[string]OutfitSeed, len(Outfits))
	for _, outfit := range Outfits {
		outfitsByKey[outfit.Key] = outfit
	}

	expectedDays := make(map[string]string, len(Calendar)+len(Planned))
	for _, day := range Planned {
		expectedDays[e.today.AddDate(0, 0, day.DaysAhead).Format(time.DateOnly)] = outfitsByKey[day.OutfitKey].Name
	}
	expectedWears := make(map[string]int)
	for _, day := range Calendar {
		date := e.today.AddDate(0, 0, -day.DaysAgo).Format(time.DateOnly)
		outfit := outfitsByKey[day.OutfitKey]
		expectedDays[date] = outfit.Name
		if !day.Worn {
			continue
		}
		for _, itemKey := range outfit.ItemKeys {
			expectedWears[fmt.Sprintf("%s|%s", date, itemsByKey[itemKey].Name)]++
		}
	}

	dayRows, err := e.adminPool.Query(t.Context(),
		"SELECT d.worn_on, o.name FROM outfit_days d JOIN outfits o ON o.id = d.outfit_id WHERE d.user_id = $1",
		e.userID,
	)
	require.NoError(t, err)
	defer dayRows.Close()

	gotDays := make(map[string]string, len(Calendar))
	for dayRows.Next() {
		var wornOn time.Time
		var outfitName string
		require.NoError(t, dayRows.Scan(&wornOn, &outfitName))
		gotDays[wornOn.Format(time.DateOnly)] = outfitName
	}
	require.NoError(t, dayRows.Err())
	assert.Equal(t, expectedDays, gotDays)

	wearRows, err := e.adminPool.Query(t.Context(),
		"SELECT w.worn_on, i.name FROM wear_history w JOIN items i ON i.id = w.item_id WHERE w.user_id = $1",
		e.userID,
	)
	require.NoError(t, err)
	defer wearRows.Close()

	gotWears := make(map[string]int)
	for wearRows.Next() {
		var wornOn time.Time
		var itemName string
		require.NoError(t, wearRows.Scan(&wornOn, &itemName))
		gotWears[fmt.Sprintf("%s|%s", wornOn.Format(time.DateOnly), itemName)]++
	}
	require.NoError(t, wearRows.Err())
	assert.Equal(t, expectedWears, gotWears)
}

func (e *seedTestEnv) assertLaundryState(t *testing.T) {
	t.Helper()

	expectedWears := expectedCalendarWears()
	seedsByName := make(map[string]ItemSeed, len(Items))
	for _, item := range Items {
		seedsByName[item.Name] = item
	}

	rows, err := e.queries.ListItems(e.authCtx(t, e.userID), false)
	require.NoError(t, err)
	require.Len(t, rows, len(Items))

	var due []string
	for _, row := range rows {
		seedItem := seedsByName[row.Item.Name]
		wantWears := expectedWears[seedItem.Key]
		assert.Equal(t, int32(wantWears), row.Item.WearCount, row.Item.Name)
		assert.Equal(t, int32(wantWears), row.Item.WearsSinceWash, row.Item.Name)
		threshold := service.EffectiveLaundryThreshold(service.LaundryThresholdInput{
			Resolved: int(row.LaundryThreshold), Inherited: row.LaundryInherited, Category: row.Item.Category, Materials: service.DecodeMaterials(row.Item.Materials),
		})
		if seedItem.Threshold > 0 {
			assert.Equal(t, seedItem.Threshold, threshold, row.Item.Name)
		}
		if threshold > service.NeverWashThreshold && int(row.Item.WearsSinceWash) >= threshold {
			due = append(due, row.Item.Name)
		}
	}
	assert.ElementsMatch(t, []string{
		"Navy Check Suit",
		"Chambray Shirt",
		"Dark Straight Jeans",
	}, due)
}

func (e *seedTestEnv) assertRLS(t *testing.T) {
	t.Helper()

	assert.Equal(t, len(Items)+len(Archived), e.countForUser(t, "items", e.userID))
	assert.Equal(t, len(Outfits), e.countForUser(t, "outfits", e.userID))
	assert.Equal(t, len(Calendar)+len(Planned), e.countForUser(t, "outfit_days", e.userID))
	assert.Equal(t, expectedWearTotal(), e.countForUser(t, "wear_history", e.userID))

	assert.Equal(t, 1, e.countForUser(t, "items", e.otherUserID))
	assert.Zero(t, e.countForUser(t, "outfits", e.otherUserID))
	assert.Zero(t, e.countForUser(t, "outfit_days", e.otherUserID))
	assert.Zero(t, e.countForUser(t, "wear_history", e.otherUserID))

	otherItems, err := e.queries.ListItems(e.authCtx(t, e.otherUserID), false)
	require.NoError(t, err)
	require.Len(t, otherItems, 1)
	assert.Equal(t, e.otherItemID, otherItems[0].Item.ID)

	e.assertAppRoleRLS(t)
}

func (e *seedTestEnv) assertAppRoleRLS(t *testing.T) {
	t.Helper()

	var withoutIdentity int
	require.NoError(t, e.pool.QueryRow(t.Context(), "SELECT COUNT(*) FROM items").Scan(&withoutIdentity))
	assert.Zero(t, withoutIdentity, "RLS must deny all rows without identity")

	var withIdentity int
	require.NoError(t, e.pool.QueryRow(e.authCtx(t, e.userID), "SELECT COUNT(*) FROM items").Scan(&withIdentity))
	assert.Equal(t, len(Items)+len(Archived), withIdentity, "RLS must scope rows to the target identity")
}

func (e *seedTestEnv) countForUser(t *testing.T, table string, userID uuid.UUID) int {
	t.Helper()

	var count int
	query := fmt.Sprintf("SELECT COUNT(*) FROM %s WHERE user_id = $1", table)
	require.NoError(t, e.adminPool.QueryRow(t.Context(), query, userID).Scan(&count))
	return count
}

type fakePhotoStore struct {
	uploads []fakeUpload
}

type fakeUpload struct {
	userID      uuid.UUID
	data        []byte
	key         string
	contentType string
}

func (f *fakePhotoStore) UploadImage(_ context.Context, userID uuid.UUID, data []byte, key string, contentType string) error {
	f.uploads = append(f.uploads, fakeUpload{
		userID:      userID,
		data:        slices.Clone(data),
		key:         key,
		contentType: contentType,
	})
	return nil
}

func (f *fakePhotoStore) reset() {
	f.uploads = nil
}

func createSeedUser(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()

	id := uuid.Must(uuid.NewV7())
	_, err := pool.Exec(t.Context(),
		`INSERT INTO users (id, email, name, oauth_subject, oauth_provider) VALUES ($1, $2, $3, $4, $5)`,
		id, fmt.Sprintf("%s@test.com", id.String()), "Test User", fmt.Sprintf("test-sub-%s", id.String()), "test",
	)
	require.NoError(t, err)
	return id
}

func createOtherUserItem(t *testing.T, queries *db.Queries, userID uuid.UUID) db.Item {
	t.Helper()

	ctx := identity.SetInContext(t.Context(), identity.User{UserID: userID, IsAuthenticated: true})
	item, err := queries.CreateItem(ctx, db.CreateItemParams{
		UserID:    userID,
		Name:      "Other user item",
		Category:  "Tops",
		Materials: []byte("[]"),
		SizeExtra: []byte("[]"),
		Seasons:   []string{},
	})
	require.NoError(t, err)
	return item
}

func seedDateOnly(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func expectedCalendarWears() map[string]int {
	outfitsByKey := make(map[string]OutfitSeed, len(Outfits))
	for _, outfit := range Outfits {
		outfitsByKey[outfit.Key] = outfit
	}
	wears := make(map[string]int, len(Items))
	for _, day := range Calendar {
		if !day.Worn {
			continue
		}
		for _, itemKey := range outfitsByKey[day.OutfitKey].ItemKeys {
			wears[itemKey]++
		}
	}
	return wears
}

func expectedRepairPhotoTotal() int {
	total := 0
	for _, repair := range Repairs {
		total += len(repair.Photos)
	}
	return total
}

func expectedOpenRepairTotal() int {
	total := 0
	for _, repair := range Repairs {
		if repair.DoneAgo == nil {
			total++
		}
	}
	return total
}

func expectedWearTotal() int {
	total := 0
	for _, count := range expectedCalendarWears() {
		total += count
	}
	return total
}

func expectedDayOccasionTotal() int {
	perOutfit := make(map[string]int, len(Outfits))
	for _, outfit := range Outfits {
		perOutfit[outfit.Key] = len(outfit.Occasions)
	}
	total := 0
	for _, day := range Calendar {
		total += perOutfit[day.OutfitKey]
	}
	for _, day := range Planned {
		total += perOutfit[day.OutfitKey]
	}
	return total
}

func expectedTagTotal() int {
	total := 0
	for _, outfit := range Outfits {
		total += len(outfit.Tags)
	}
	return total
}

func expectedCollectionItemTotal() int {
	total := 0
	for _, c := range Collections {
		total += len(c.ItemKeys)
	}
	return total
}
