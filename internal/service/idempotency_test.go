package service_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/mocks"
)

func TestUnitIdempotencyService_Prune(t *testing.T) {
	t.Parallel()

	store := mocks.NewMockIdempotencyStore(t)
	store.EXPECT().PruneIdempotencyKeys(mock.Anything).Return(3, nil)

	n, err := service.NewIdempotencyService(store).Prune(t.Context())

	require.NoError(t, err)
	assert.Equal(t, int64(3), n)
}
