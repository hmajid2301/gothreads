package processors_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	appstore "gothreads/internal/store"
	"gothreads/internal/store/db"
)

func TestIntegrationRetiredPhotosAreDeleted(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		run  func(t *testing.T, env *ownershipEnv, f *photoFixture) (gone, kept []string)
	}{
		{
			name: "deleting an item removes its cover, photos, fit photos, guides and repair photos",
			run: func(t *testing.T, env *ownershipEnv, f *photoFixture) ([]string, []string) {
				item := f.item(t, "Oxford shirt")
				cover := f.cover(t, item)
				photo := f.itemPhoto(t, item)
				fit := f.fitPhoto(t, item)
				guide := f.fitGuide(t, item)
				repair := f.repairPhoto(t, item)

				require.NoError(t, env.svc.DeleteItem(env.ctx, item))

				return []string{cover, photo, fit, guide, repair}, nil
			},
		},
		{
			name: "deleting an outfit removes its photos and its planned days' photos",
			run: func(t *testing.T, env *ownershipEnv, f *photoFixture) ([]string, []string) {
				outfit := f.outfit(t, true)
				photo := f.outfitPhoto(t, outfit)
				_, dayPhoto := f.day(t, outfit, "planned")

				n, err := db.New(env.pool).DeleteUnwornOutfit(env.ctx, outfit)
				require.NoError(t, err)
				require.EqualValues(t, 1, n)

				return []string{photo, dayPhoto}, nil
			},
		},
		{
			name: "clearing a day removes its photo and its unsaved outfit's photos",
			run: func(t *testing.T, env *ownershipEnv, f *photoFixture) ([]string, []string) {
				outfit := f.outfit(t, false)
				photo := f.outfitPhoto(t, outfit)
				day, dayPhoto := f.day(t, outfit, "worn")

				require.NoError(t, db.New(env.pool).ClearOutfitDay(env.ctx, day))

				var outfits int
				require.NoError(t, f.owner.QueryRow(t.Context(), `SELECT count(*) FROM outfits WHERE id = $1`, outfit).Scan(&outfits))
				require.Zero(t, outfits, "the unsaved outfit goes with its last day")
				return []string{photo, dayPhoto}, nil
			},
		},
		{
			name: "replacing a day photo removes the old one",
			run: func(t *testing.T, env *ownershipEnv, f *photoFixture) ([]string, []string) {
				day, old := f.day(t, f.outfit(t, true), "worn")
				replacement := f.put(t, service.CalendarPhotoKey(time.Now(), ".png"))

				_, err := db.New(env.pool).SetOutfitDayPhoto(env.ctx, db.SetOutfitDayPhotoParams{EntryID: day, PhotoUrl: proxied(replacement)})
				require.NoError(t, err)

				return []string{old}, []string{replacement}
			},
		},
		{
			name: "deleting an item photo with no ledger row removes it",
			run: func(t *testing.T, env *ownershipEnv, f *photoFixture) ([]string, []string) {
				item := f.item(t, "Chore jacket")
				photo := f.itemPhoto(t, item)
				var photoID uuid.UUID
				require.NoError(t, f.owner.QueryRow(t.Context(), `SELECT id FROM item_photos WHERE item_id = $1`, item).Scan(&photoID))

				require.NoError(t, appstore.NewItemTransactions(env.pool).DeleteItemPhoto(env.ctx, service.DeleteItemPhotoInput{ItemID: item, PhotoID: photoID}))

				return []string{photo}, nil
			},
		},
		{
			name: "a cover another item still uses survives",
			run: func(t *testing.T, env *ownershipEnv, f *photoFixture) ([]string, []string) {
				original := f.item(t, "Selvedge jeans")
				shared := f.cover(t, original)
				copied := f.item(t, "Selvedge jeans copy")
				f.setCover(t, copied, shared)

				require.NoError(t, env.svc.DeleteItem(env.ctx, original))

				require.Empty(t, env.state(t, shared), "a key still in use is never claimed")
				return nil, []string{shared}
			},
		},
		{
			name: "a rolled back delete leaves the object alone",
			run: func(t *testing.T, env *ownershipEnv, f *photoFixture) ([]string, []string) {
				item := f.item(t, "Loafers")
				cover := f.cover(t, item)

				tx, err := env.pool.Begin(env.ctx)
				require.NoError(t, err)
				require.NoError(t, db.New(env.pool).WithTx(tx).DeleteItem(env.ctx, item))
				require.NoError(t, tx.Rollback(env.ctx))

				require.Empty(t, env.state(t, cover))
				return nil, []string{cover}
			},
		},
		{
			name: "a photo moved to the cover in the same transaction is kept",
			run: func(t *testing.T, env *ownershipEnv, f *photoFixture) ([]string, []string) {
				item := f.item(t, "Field jacket")
				photo := f.itemPhoto(t, item)

				tx, err := env.pool.Begin(env.ctx)
				require.NoError(t, err)
				_, err = tx.Exec(env.ctx, `DELETE FROM item_photos WHERE item_id = $1`, item)
				require.NoError(t, err)
				_, err = tx.Exec(env.ctx, `UPDATE items SET image_url = $2 WHERE id = $1`, item, proxied(photo))
				require.NoError(t, err)
				require.NoError(t, tx.Commit(env.ctx))

				require.Empty(t, env.state(t, photo))
				return nil, []string{photo}
			},
		},
		{
			name: "the cleaner keeps a claimed key a row uses again",
			run: func(t *testing.T, env *ownershipEnv, f *photoFixture) ([]string, []string) {
				item := f.item(t, "Knit tie")
				cover := f.cover(t, item)
				_, err := f.owner.Exec(t.Context(),
					`INSERT INTO upload_objects (key, user_id, role, state) VALUES ($1, $2, 'retired', 'claimed_for_delete')`, cover, env.userID)
				require.NoError(t, err)

				env.clean(t)

				require.Equal(t, "adopted", env.state(t, cover))
				return nil, []string{cover}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			env := newOwnershipEnv(t)
			f := &photoFixture{env: env, owner: gothreadstest.OwnerPool(t, env.pool)}

			gone, kept := tt.run(t, env, f)
			env.clean(t)

			for _, key := range gone {
				require.Equal(t, "deleted", env.state(t, key), key)
				require.False(t, env.exists(t, key), key)
			}
			for _, key := range kept {
				require.True(t, env.exists(t, key), key)
			}
		})
	}
}

type photoFixture struct {
	env   *ownershipEnv
	owner *pgxpool.Pool
}

func proxied(key string) string {
	return fmt.Sprintf("/images/%s", key)
}

func (f *photoFixture) put(t *testing.T, key string) string {
	t.Helper()
	require.NoError(t, f.env.storage.UploadImage(t.Context(), f.env.userID, mustCreateProcessorTestPNG(t), key, "image/png"))
	return key
}

func (f *photoFixture) item(t *testing.T, name string) uuid.UUID {
	t.Helper()
	item, err := f.env.svc.CreateItem(f.env.ctx, f.env.userID, service.CreateItemInput{Name: name, Category: "Tops"})
	require.NoError(t, err)
	return item.ID
}

func (f *photoFixture) cover(t *testing.T, item uuid.UUID) string {
	t.Helper()
	key := f.put(t, service.ItemImageKey(f.env.userID, ".png"))
	f.setCover(t, item, key)
	return key
}

func (f *photoFixture) setCover(t *testing.T, item uuid.UUID, key string) {
	t.Helper()
	_, err := f.owner.Exec(t.Context(), `UPDATE items SET image_url = $2 WHERE id = $1`, item, proxied(key))
	require.NoError(t, err)
}

func (f *photoFixture) itemPhoto(t *testing.T, item uuid.UUID) string {
	t.Helper()
	key := f.put(t, service.ItemPhotoKey(f.env.userID, item, ".png"))
	_, err := f.owner.Exec(t.Context(), `INSERT INTO item_photos (user_id, item_id, image_url) VALUES ($1, $2, $3)`, f.env.userID, item, proxied(key))
	require.NoError(t, err)
	return key
}

func (f *photoFixture) fitPhoto(t *testing.T, item uuid.UUID) string {
	t.Helper()
	key := f.put(t, service.FitPhotoKey(f.env.userID, item, ".png"))
	_, err := f.owner.Exec(t.Context(), `INSERT INTO item_fit_photos (user_id, item_id, pose, image_key) VALUES ($1, $2, 'front', $3)`, f.env.userID, item, key)
	require.NoError(t, err)
	return key
}

func (f *photoFixture) fitGuide(t *testing.T, item uuid.UUID) string {
	t.Helper()
	key := f.put(t, service.FitGuideKey(f.env.userID, ".png"))
	_, err := f.owner.Exec(t.Context(),
		`INSERT INTO fit_guides (user_id, category, item_id, kind, image_key, title) VALUES ($1, 'Tops', $2, 'photo', $3, 'Shoulders')`, f.env.userID, item, key)
	require.NoError(t, err)
	return key
}

func (f *photoFixture) repairPhoto(t *testing.T, item uuid.UUID) string {
	t.Helper()
	var repair uuid.UUID
	require.NoError(t, f.owner.QueryRow(t.Context(),
		`INSERT INTO item_repairs (user_id, item_id, kind, description, done_on) VALUES ($1, $2, 'repair', 'Resewn button', current_date) RETURNING id`,
		f.env.userID, item).Scan(&repair))
	key := f.put(t, service.RepairPhotoKey(f.env.userID, repair, ".png"))
	_, err := f.owner.Exec(t.Context(), `INSERT INTO item_repair_photos (user_id, repair_id, stage, image_url) VALUES ($1, $2, 'after', $3)`, f.env.userID, repair, proxied(key))
	require.NoError(t, err)
	return key
}

func (f *photoFixture) outfit(t *testing.T, saved bool) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	require.NoError(t, f.owner.QueryRow(t.Context(),
		`INSERT INTO outfits (user_id, name, saved) VALUES ($1, 'Navy blazer + Chinos', $2) RETURNING id`, f.env.userID, saved).Scan(&id))
	return id
}

func (f *photoFixture) outfitPhoto(t *testing.T, outfit uuid.UUID) string {
	t.Helper()
	key := f.put(t, service.OutfitPhotoKey(outfit, ".png"))
	_, err := f.owner.Exec(t.Context(), `INSERT INTO outfit_photos (user_id, outfit_id, image_url) VALUES ($1, $2, $3)`, f.env.userID, outfit, proxied(key))
	require.NoError(t, err)
	return key
}

func (f *photoFixture) day(t *testing.T, outfit uuid.UUID, status string) (uuid.UUID, string) {
	t.Helper()
	key := f.put(t, service.CalendarPhotoKey(time.Now(), ".png"))
	var id uuid.UUID
	require.NoError(t, f.owner.QueryRow(t.Context(),
		`INSERT INTO outfit_days (user_id, worn_on, outfit_id, status, photo_url) VALUES ($1, current_date, $2, $3, $4) RETURNING id`,
		f.env.userID, outfit, status, proxied(key)).Scan(&id))
	return id, key
}
