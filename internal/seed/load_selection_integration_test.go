//go:build integration

package seed

import (
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIntegrationSeedLoadItems_Single(t *testing.T) {
	t.Parallel()

	env := setupSeedTest(t)
	ids, err := LoadItems(t.Context(), env.pool, env.photos, env.userID, "bomber")
	require.NoError(t, err)

	require.Len(t, ids, 1)
	assert.NotEqual(t, uuid.Nil, ids["bomber"])
	assert.Equal(t, 1, env.countForUser(t, "items", env.userID))
	assert.Zero(t, env.countForUser(t, "outfits", env.userID))
	assert.Zero(t, env.countForUser(t, "outfit_days", env.userID))
	assert.Zero(t, env.countForUser(t, "wear_history", env.userID))

	require.Len(t, env.photos.uploads, 1)
	assert.NotEmpty(t, env.photos.uploads[0].data)
	assert.Equal(t, "image/jpeg", env.photos.uploads[0].contentType)
	assert.Equal(t, env.userID, env.photos.uploads[0].userID)
}

func TestIntegrationSeedLoadItems_All(t *testing.T) {
	t.Parallel()

	env := setupSeedTest(t)
	ids, err := LoadItems(t.Context(), env.pool, env.photos, env.userID)
	require.NoError(t, err)

	assert.Len(t, ids, len(Items))
	assert.Equal(t, len(Items), env.countForUser(t, "items", env.userID))
	assert.Zero(t, env.countForUser(t, "outfits", env.userID))
	assert.Zero(t, env.countForUser(t, "outfit_days", env.userID))
	assert.Zero(t, env.countForUser(t, "wear_history", env.userID))
}

func TestIntegrationSeedLoadItems_DuplicateKey(t *testing.T) {
	t.Parallel()

	env := setupSeedTest(t)
	ids, err := LoadItems(t.Context(), env.pool, env.photos, env.userID, "bomber", "bomber")
	require.NoError(t, err)

	assert.Len(t, ids, 1)
	assert.Equal(t, 1, env.countForUser(t, "items", env.userID))
}

func TestIntegrationSeedLoadOutfits_DuplicateKey(t *testing.T) {
	t.Parallel()

	env := setupSeedTest(t)
	ids, err := LoadOutfits(t.Context(), env.pool, env.photos, env.userID, "market", "market")
	require.NoError(t, err)

	assert.Len(t, ids, 1)
	assert.Equal(t, 1, env.countForUser(t, "outfits", env.userID))
}

func TestIntegrationSeedLoadItems_UnknownKey(t *testing.T) {
	t.Parallel()

	env := setupSeedTest(t)
	ids, err := LoadItems(t.Context(), env.pool, env.photos, env.userID, "nope")
	require.Error(t, err)
	assert.Nil(t, ids)
	assert.Zero(t, env.countForUser(t, "items", env.userID))
}

func TestIntegrationSeedLoadOutfits_Single(t *testing.T) {
	t.Parallel()

	env := setupSeedTest(t)
	ids, err := LoadOutfits(t.Context(), env.pool, env.photos, env.userID, "market")
	require.NoError(t, err)

	require.Len(t, ids, 1)
	assert.NotEqual(t, uuid.Nil, ids["market"])
	assert.Equal(t, 1, env.countForUser(t, "outfits", env.userID))
	assert.Equal(t, len(mustOutfitSeed(t, "market").ItemKeys), env.countForUser(t, "items", env.userID))
	assert.Zero(t, env.countForUser(t, "outfit_days", env.userID))
	assert.Zero(t, env.countForUser(t, "wear_history", env.userID))
}

func TestIntegrationSeedLoadOutfits_UnknownKey(t *testing.T) {
	t.Parallel()

	env := setupSeedTest(t)
	ids, err := LoadOutfits(t.Context(), env.pool, env.photos, env.userID, "nope")
	require.Error(t, err)
	assert.Nil(t, ids)
	assert.Zero(t, env.countForUser(t, "outfits", env.userID))
}

func TestIntegrationSeedLoad_Additive(t *testing.T) {
	t.Parallel()

	env := setupSeedTest(t)
	first, err := LoadItems(t.Context(), env.pool, env.photos, env.userID, "bomber")
	require.NoError(t, err)
	require.Len(t, first, 1)

	second, err := LoadItems(t.Context(), env.pool, env.photos, env.userID, "leather")
	require.NoError(t, err)
	require.Len(t, second, 1)

	assert.Equal(t, 2, env.countForUser(t, "items", env.userID))
}

func mustOutfitSeed(t *testing.T, key string) OutfitSeed {
	t.Helper()

	for _, outfit := range Outfits {
		if outfit.Key == key {
			return outfit
		}
	}
	t.Fatalf("outfit seed %q not found", key)
	return OutfitSeed{}
}
