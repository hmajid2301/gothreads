package service_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
)

func TestUnitExportService_Export(t *testing.T) {
	t.Parallel()

	stored := service.Export{User: service.ExportUser{Email: "me@example.com"}, Items: []service.ExportItem{{Name: "Tee"}}}

	tests := []struct {
		name     string
		storeErr error
	}{
		{name: "stamps version and time"},
		{name: "wraps store error", storeErr: assert.AnError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			store := mocks.NewMockExportStore(t)
			store.EXPECT().Export(mock.Anything).Return(stored, tt.storeErr)

			before := time.Now().UTC()
			got, err := service.NewExportService(store).Export(t.Context())
			if tt.storeErr != nil {
				require.ErrorIs(t, err, tt.storeErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, service.ExportVersion, got.Version)
			assert.False(t, got.ExportedAt.Before(before))
			assert.Equal(t, time.UTC, got.ExportedAt.Location())
			assert.Equal(t, stored.User, got.User)
			assert.Equal(t, stored.Items, got.Items)
		})
	}
}
