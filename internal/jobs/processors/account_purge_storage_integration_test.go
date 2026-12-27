package processors_test

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/config"
	"gothreads/internal/gothreadstest"
	"gothreads/internal/jobs"
	jobprocessors "gothreads/internal/jobs/processors"
	"gothreads/internal/service"
	"gothreads/internal/store/queue"
	"gothreads/internal/store/s3"
)

func TestIntegrationAccountPurgeStorage_Process(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		payload func(uuid.UUID) json.RawMessage
		wantErr bool
	}{
		{
			name:    "purges every object of a deleted user",
			payload: func(id uuid.UUID) json.RawMessage { return mustJSON(t, map[string]string{"user_id": id.String()}) },
		},
		{
			name:    "rejects a payload without a user",
			payload: func(uuid.UUID) json.RawMessage { return json.RawMessage(`{}`) },
			wantErr: true,
		},
		{
			name:    "rejects malformed json",
			payload: func(uuid.UUID) json.RawMessage { return json.RawMessage(`{`) },
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			logger := slog.New(slog.NewTextHandler(io.Discard, nil))
			client := newProcessorS3Client(t, logger)
			userID := uuid.Must(uuid.NewV7())
			strangerID := uuid.Must(uuid.NewV7())
			keys := []string{s3.GenerateItemKey(userID, "a.png"), s3.GenerateItemKey(userID, "b.png"), fmt.Sprintf("items/%s/fit/%s/front.png", userID, uuid.Must(uuid.NewV7()))}
			for _, key := range keys {
				require.NoError(t, client.UploadImage(t.Context(), userID, []byte("x"), key, "image/png"))
			}
			for _, key := range []string{fmt.Sprintf("imports/%s/a.zip", userID), fmt.Sprintf("backups/%s/b.zip", userID), fmt.Sprintf("og/%s/%s/v.png", userID, uuid.Must(uuid.NewV7()))} {
				require.NoError(t, client.PutImage(t.Context(), key, []byte("zip"), "application/zip"))
				keys = append(keys, key)
			}
			strangerKey := s3.GenerateItemKey(strangerID, "keep.png")
			require.NoError(t, client.UploadImage(t.Context(), strangerID, []byte("x"), strangerKey, "image/png"))

			handler := jobs.NewJobHandler()
			handler.Register(service.AccountPurgeStorageJobKind, &jobprocessors.AccountPurgeStorage{
				Logger: logger,
				Svc:    service.NewAccountService(nil, client),
			})

			err := handler.Work(t.Context(), queue.JobArgs{
				JobKind: service.AccountPurgeStorageJobKind,
				Payload: tt.payload(userID),
				UserID:  userID.String(),
			})

			_, _, strangerErr := client.GetImage(t.Context(), strangerKey)
			assert.NoError(t, strangerErr, "other users' objects survive")
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			for _, key := range keys {
				_, _, err := client.GetImage(t.Context(), key)
				assert.Error(t, err, key)
			}
		})
	}
}

func newProcessorS3Client(t *testing.T, logger *slog.Logger) *s3.S3Client {
	t.Helper()
	gothreadstest.SetTestEnvDefaults()

	conf, err := config.LoadConfig(t.Context())
	require.NoError(t, err)
	client, err := s3.NewS3Client(conf.S3, logger)
	require.NoError(t, err)
	require.NoError(t, client.EnsureBucket(t.Context()))
	return client
}
