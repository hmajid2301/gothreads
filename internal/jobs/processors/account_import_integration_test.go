package processors_test

import (
	"bytes"
	"image"
	"image/png"
	"io"
	"log/slog"
	"os"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/gothreadstest"
	"gothreads/internal/identity"
	"gothreads/internal/jobpayloads"
	"gothreads/internal/jobs"
	jobprocessors "gothreads/internal/jobs/processors"
	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/queue"
)

func TestIntegrationAccountImport_Process(t *testing.T) {
	t.Parallel()

	pool := gothreadstest.NewDB(t)
	owner := gothreadstest.OwnerPool(t, pool)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	objects := newProcessorS3Client(t, logger)
	queueStore, err := queue.New(pool)
	require.NoError(t, err)
	imports := service.NewImportService(service.NewImportServiceInput{
		Logger: logger, Store: store.NewImportStore(pool, queueStore), Objects: objects,
		Exporter: service.NewExportService(store.NewExportStore(pool)),
	})
	handler := jobs.NewJobHandler()
	handler.Register(service.ImportJobKind, &jobprocessors.AccountImport{Svc: imports})

	sourceID := createProcessorUser(t, pool)
	targetID := createProcessorUser(t, pool)
	coverKey := service.ItemImageKey(sourceID, ".png")
	require.NoError(t, objects.PutImage(t.Context(), coverKey, pngFixture(t), "image/png"))
	itemID := uuid.Must(uuid.NewV7())
	_, err = owner.Exec(t.Context(), `INSERT INTO items (id, user_id, name, category, image_url) VALUES ($1, $2, 'Linen shirt', 'Tops', $3)`, itemID, sourceID, "/images/"+coverKey)
	require.NoError(t, err)
	_, err = owner.Exec(t.Context(), `INSERT INTO wear_history (user_id, item_id, worn_on, source) VALUES ($1, $2, '2026-12-01', 'manual')`, sourceID, itemID)
	require.NoError(t, err)
	oldCover := service.ItemImageKey(targetID, ".png")
	require.NoError(t, objects.PutImage(t.Context(), oldCover, pngFixture(t), "image/png"))
	_, err = owner.Exec(t.Context(), `INSERT INTO items (user_id, name, category, image_url) VALUES ($1, 'Doomed', 'Tops', $2)`, targetID, "/images/"+oldCover)
	require.NoError(t, err)

	sourceCtx := identity.SetInContext(t.Context(), identity.User{UserID: sourceID, IsAuthenticated: true})
	export, err := service.NewExportService(store.NewExportStore(pool)).Export(sourceCtx)
	require.NoError(t, err)
	zipFile, err := os.CreateTemp(t.TempDir(), "export-*.zip")
	require.NoError(t, err)
	require.NoError(t, service.WriteExportZip(t.Context(), zipFile, service.WriteExportZipInput{Export: export, Images: objects}))

	targetCtx := identity.SetInContext(t.Context(), identity.User{UserID: targetID, IsAuthenticated: true})
	staged, err := imports.Stage(targetCtx, zipFile)
	require.NoError(t, err)
	require.True(t, staged.CanConfirm(), "summary errors: %v", staged.Summary.Errors)
	assert.Equal(t, 1, staged.Summary.Counts.Photos)
	require.NoError(t, imports.Confirm(targetCtx, staged.ID))

	err = handler.Work(t.Context(), queue.JobArgs{
		JobKind: service.ImportJobKind,
		Payload: mustJSON(t, jobpayloads.AccountImportJob{UserID: targetID, ImportID: staged.ID}),
		UserID:  targetID.String(),
	})
	require.NoError(t, err)

	done, err := imports.Get(targetCtx, staged.ID)
	require.NoError(t, err)
	assert.Equal(t, service.ImportDone, done.Status)
	assert.Empty(t, done.ZipKey, "the staged zip is removed")
	require.NotEmpty(t, done.BackupKey)
	backup, err := objects.OpenObject(t.Context(), done.BackupKey)
	require.NoError(t, err)
	require.NoError(t, backup.Close())

	var name, imageURL string
	var wears int
	require.NoError(t, owner.QueryRow(t.Context(), `SELECT name, image_url, wear_count FROM items WHERE user_id = $1`, targetID).Scan(&name, &imageURL, &wears))
	assert.Equal(t, "Linen shirt", name, "the doomed item is replaced")
	assert.Equal(t, 1, wears)
	assert.NotEqual(t, "/images/"+coverKey, imageURL, "the cover is copied under a new key")
	_, _, err = objects.GetImage(t.Context(), imageURL[len("/images/"):])
	assert.NoError(t, err)

	var purgeKeys []string
	require.NoError(t, owner.QueryRow(t.Context(),
		`SELECT array(SELECT jsonb_array_elements_text(args->'payload'->'keys')) FROM river_job WHERE args->>'kind' = $1 AND args->>'user_id' = $2`,
		service.AccountPurgeKeysJobKind, targetID.String()).Scan(&purgeKeys))
	assert.Equal(t, []string{oldCover}, purgeKeys)

	running, err := imports.Running(targetCtx)
	require.NoError(t, err)
	assert.False(t, running, "the write lock is released")
}

func pngFixture(t *testing.T) []byte {
	t.Helper()

	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	return buf.Bytes()
}
