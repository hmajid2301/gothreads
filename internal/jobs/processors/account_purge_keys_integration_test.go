package processors_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/jobs"
	jobprocessors "gothreads/internal/jobs/processors"
	"gothreads/internal/service"
	"gothreads/internal/store/queue"
	"gothreads/internal/store/s3"
)

func TestIntegrationAccountPurgeKeys_Process(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		payload func(keys []string) json.RawMessage
		wantErr bool
	}{
		{
			name:    "deletes only the listed keys",
			payload: func(keys []string) json.RawMessage { return mustJSON(t, map[string][]string{"keys": keys}) },
		},
		{
			name:    "rejects malformed json",
			payload: func([]string) json.RawMessage { return json.RawMessage(`{`) },
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			logger := slog.New(slog.NewTextHandler(io.Discard, nil))
			client := newProcessorS3Client(t, logger)
			userID := uuid.Must(uuid.NewV7())
			keys := []string{s3.GenerateItemKey(userID, "a.png"), "outfit-photos/" + uuid.Must(uuid.NewV7()).String() + "/b.png"}
			keep := s3.GenerateItemKey(userID, "keep.png")
			for _, key := range append([]string{keep}, keys...) {
				require.NoError(t, client.UploadImage(t.Context(), userID, []byte("x"), key, "image/png"))
			}

			handler := jobs.NewJobHandler()
			handler.Register(service.AccountPurgeKeysJobKind, &jobprocessors.AccountPurgeKeys{Logger: logger, Svc: service.NewAccountService(nil, client)})

			err := handler.Work(t.Context(), queue.JobArgs{JobKind: service.AccountPurgeKeysJobKind, Payload: tt.payload(keys), UserID: userID.String()})

			_, _, keepErr := client.GetImage(t.Context(), keep)
			assert.NoError(t, keepErr, "unlisted objects survive")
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
