package s3_test

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"io"
	"log/slog"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/config"
	"gothreads/internal/gothreadstest"
	"gothreads/internal/service"
	"gothreads/internal/service/imageprocessing"
	"gothreads/internal/store/s3"
)

func newTestS3Client(t *testing.T) *s3.S3Client {
	t.Helper()
	gothreadstest.SetTestEnvDefaults()

	conf, err := config.LoadConfig(t.Context())
	require.NoError(t, err)

	logger := slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelError}))
	client, err := s3.NewS3Client(conf.S3, logger)
	require.NoError(t, err)
	require.NoError(t, client.EnsureBucket(t.Context()))

	return client
}

func mustCreateTestPNG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 10, 10))
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

func TestIntegrationS3Client_UploadImage(t *testing.T) {
	t.Parallel()

	t.Run("uploads and retrieves image", func(t *testing.T) {
		t.Parallel()

		client := newTestS3Client(t)
		ctx := t.Context()
		userID := uuid.Must(uuid.NewV7())

		key := s3.GenerateItemKey(userID, "test.png")
		data := mustCreateTestPNG(t)

		err := client.UploadImage(ctx, userID, data, key, "image/png")
		require.NoError(t, err)

		gotData, gotCT, err := client.GetImage(ctx, key)
		require.NoError(t, err)
		assert.Equal(t, data, gotData)
		assert.Equal(t, "image/png", gotCT)
	})

	t.Run("overwrites existing key", func(t *testing.T) {
		t.Parallel()

		client := newTestS3Client(t)
		ctx := t.Context()
		userID := uuid.Must(uuid.NewV7())

		key := s3.GenerateItemKey(userID, "overwrite.png")

		err := client.UploadImage(ctx, userID, []byte("first"), key, "image/png")
		require.NoError(t, err)

		err = client.UploadImage(ctx, userID, []byte("second"), key, "image/png")
		require.NoError(t, err)

		gotData, _, err := client.GetImage(ctx, key)
		require.NoError(t, err)
		assert.Equal(t, []byte("second"), gotData)
	})
}

func TestIntegrationS3Client_DeleteImage(t *testing.T) {
	t.Parallel()

	t.Run("deletes uploaded image", func(t *testing.T) {
		t.Parallel()

		client := newTestS3Client(t)
		ctx := t.Context()
		userID := uuid.Must(uuid.NewV7())

		key := s3.GenerateItemKey(userID, "delete.png")
		err := client.UploadImage(ctx, userID, mustCreateTestPNG(t), key, "image/png")
		require.NoError(t, err)

		err = client.DeleteImage(ctx, key)
		require.NoError(t, err)

		_, _, err = client.GetImage(ctx, key)
		assert.Error(t, err)
	})

	t.Run("deletes the thumbnail with the original", func(t *testing.T) {
		t.Parallel()

		client := newTestS3Client(t)
		ctx := t.Context()
		userID := uuid.Must(uuid.NewV7())

		key := s3.GenerateItemKey(userID, "thumbed.png")
		thumbKeys := imageprocessing.ThumbnailKeys(key, imageprocessing.ThumbnailWidth)
		require.NoError(t, client.UploadImage(ctx, userID, mustCreateTestPNG(t), key, "image/png"))
		for _, thumbKey := range thumbKeys {
			require.NoError(t, client.UploadImage(ctx, userID, mustCreateTestPNG(t), thumbKey, "image/png"))
		}

		require.NoError(t, client.DeleteImage(ctx, key))

		for _, thumbKey := range thumbKeys {
			_, _, err := client.GetImage(ctx, thumbKey)
			assert.Error(t, err, thumbKey)
		}
	})

	t.Run("does not fail when deleting non-existent key", func(t *testing.T) {
		t.Parallel()

		client := newTestS3Client(t)
		ctx := t.Context()

		err := client.DeleteImage(ctx, "nonexistent/key.png")
		assert.NoError(t, err)
	})
}

func TestIntegrationS3Client_DeletePrefix(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		objects int
	}{
		{name: "deletes every object under the prefix", objects: 3},
		{name: "succeeds when the prefix is empty", objects: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			client := newTestS3Client(t)
			ctx := t.Context()
			userID := uuid.Must(uuid.NewV7())
			strangerID := uuid.Must(uuid.NewV7())

			keys := make([]string, 0, tt.objects)
			for range tt.objects {
				key := s3.GenerateItemKey(userID, "x.png")
				require.NoError(t, client.UploadImage(ctx, userID, []byte("x"), key, "image/png"))
				keys = append(keys, key)
			}
			strangerKey := s3.GenerateItemKey(strangerID, "keep.png")
			require.NoError(t, client.UploadImage(ctx, strangerID, []byte("keep"), strangerKey, "image/png"))

			deleted, err := client.DeletePrefix(ctx, fmt.Sprintf("items/%s/", userID))
			require.NoError(t, err)
			assert.Equal(t, tt.objects, deleted)

			for _, key := range keys {
				_, _, err := client.GetImage(ctx, key)
				assert.Error(t, err, key)
			}
			_, _, err = client.GetImage(ctx, strangerKey)
			assert.NoError(t, err)
		})
	}
}

func TestUnitS3Client_DeletePrefixRejectsEmpty(t *testing.T) {
	t.Parallel()

	client, err := s3.NewS3Client(config.S3{Region: "us-east-1", Endpoint: "http://localhost:1"}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	require.NoError(t, err)

	_, err = client.DeletePrefix(t.Context(), "")
	assert.Error(t, err)
}

func TestUnitS3Client_DeleteKeysEmpty(t *testing.T) {
	t.Parallel()

	client, err := s3.NewS3Client(config.S3{Region: "us-east-1", Endpoint: "http://localhost:1"}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	require.NoError(t, err)

	deleted, err := client.DeleteKeys(t.Context(), nil)
	require.NoError(t, err)
	assert.Equal(t, 0, deleted)
}

func TestIntegrationS3Client_PutFileOpenObject(t *testing.T) {
	t.Parallel()

	client := newTestS3Client(t)
	key := fmt.Sprintf("imports/%s/%s.zip", uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()))
	body := bytes.NewReader([]byte("zip-bytes"))
	_, err := body.Seek(4, io.SeekStart)
	require.NoError(t, err)

	require.NoError(t, client.PutFile(t.Context(), key, body, "application/zip"))
	rc, err := client.OpenObject(t.Context(), key)
	require.NoError(t, err)
	got, err := io.ReadAll(rc)
	require.NoError(t, err)
	require.NoError(t, rc.Close())

	assert.Equal(t, "zip-bytes", string(got), "the whole file is stored whatever the read offset")
	_, err = client.OpenObject(t.Context(), key+".missing")
	require.ErrorIs(t, err, service.ErrNotFound)
	_, _, err = client.GetImage(t.Context(), key+".missing")
	require.ErrorIs(t, err, service.ErrNotFound)
}

func TestIntegrationS3Client_DeleteKeys(t *testing.T) {
	t.Parallel()

	client := newTestS3Client(t)
	ctx := t.Context()
	userID := uuid.Must(uuid.NewV7())
	strangerID := uuid.Must(uuid.NewV7())

	keys := make([]string, 0, 3)
	for range 3 {
		key := s3.GenerateItemKey(userID, "x.png")
		require.NoError(t, client.UploadImage(ctx, userID, []byte("x"), key, "image/png"))
		keys = append(keys, key)
	}
	strangerKey := s3.GenerateItemKey(strangerID, "keep.png")
	require.NoError(t, client.UploadImage(ctx, strangerID, []byte("keep"), strangerKey, "image/png"))

	deleted, err := client.DeleteKeys(ctx, keys)
	require.NoError(t, err)
	assert.Equal(t, len(keys), deleted)

	for _, key := range keys {
		_, _, err := client.GetImage(ctx, key)
		assert.Error(t, err, key)
	}
	_, _, err = client.GetImage(ctx, strangerKey)
	assert.NoError(t, err)
}

func TestIntegrationS3Client_EnsureBucket(t *testing.T) {
	t.Parallel()

	t.Run("succeeds when bucket already exists", func(t *testing.T) {
		t.Parallel()

		client := newTestS3Client(t)

		err := client.EnsureBucket(t.Context())
		assert.NoError(t, err)
	})
}

func TestGenerateItemKey(t *testing.T) {
	t.Parallel()

	t.Run("generates key with user ID prefix", func(t *testing.T) {
		t.Parallel()

		userID := uuid.Must(uuid.NewV7())
		key := s3.GenerateItemKey(userID, "shirt.png")

		assert.Contains(t, key, "items/"+userID.String())
		assert.Contains(t, key, "shirt.png")
	})

	t.Run("generates unique keys", func(t *testing.T) {
		t.Parallel()

		userID := uuid.Must(uuid.NewV7())
		key1 := s3.GenerateItemKey(userID, "a.png")
		key2 := s3.GenerateItemKey(userID, "a.png")

		assert.NotEqual(t, key1, key2)
	})
}
