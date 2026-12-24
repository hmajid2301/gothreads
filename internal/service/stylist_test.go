package service_test

import (
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/ai"
	"gothreads/internal/service/mocks"
)

func TestUnitStylistBuildContext(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 24, 8, 0, 0, 0, time.UTC)
	userID := uuid.Must(uuid.NewV7())
	shirtID := uuid.Must(uuid.NewV7())
	jeansID := uuid.Must(uuid.NewV7())

	items := mocks.NewMockItemLister(t)
	items.EXPECT().ListItems(mock.Anything).Return([]service.Item{
		{ID: shirtID, Name: "Blue shirt", Category: "Tops", ColorSwatch: "Blue", Formality: "casual", Seasons: []string{"spring", "summer"}, WearCount: 5, Favourite: true},
		{ID: jeansID, Name: "Jeans", Category: "Bottoms", ColorSwatch: "Blue", Formality: "casual", InWash: true},
		{ID: uuid.Must(uuid.NewV7()), Name: "Old coat", Category: "Outerwear", Archived: true},
		{ID: uuid.Must(uuid.NewV7()), Name: "Draft tee", Category: "Tops", IsDraft: true},
	}, nil)

	calendar := mocks.NewMockStylistCalendar(t)
	calendar.EXPECT().ListRange(mock.Anything, now, now.Add(7*24*time.Hour)).Return([]service.OutfitDay{
		{Day: now, Status: service.OutfitDayPlanned, OutfitName: "Work look", Occasions: []service.Occasion{{Name: "Meeting"}}},
	}, nil)

	weather := mocks.NewMockStylistWeather(t)
	weather.EXPECT().Forecast(mock.Anything).Return(map[string]service.Weather{
		"2026-12-24": {Code: 0, TempMin: 5, TempMax: 12, PrecipChance: 10},
	}, nil)

	wishlist := mocks.NewMockStylistWishlist(t)
	wishlist.EXPECT().ListWants(mock.Anything).Return([]service.Want{
		{Name: "Leather jacket", Category: "Outerwear"},
	}, nil)

	gaps := mocks.NewMockStylistGaps(t)
	gaps.EXPECT().Gaps(mock.Anything, service.GapScope{UserID: userID}).Return(service.GapsResult{
		Gaps: []service.Gap{
			{Name: "Navy Bottoms · casual", NewOutfits: 3},
			{Name: "White Sneakers · smart", NewOutfits: 1},
		},
	}, nil)

	svc := service.NewStylistService(service.StylistServiceInput{
		Items: items, Calendar: calendar, Weather: weather, Wishlist: wishlist, Gaps: gaps, Now: func() time.Time { return now },
	})

	ctx, err := svc.BuildContext(t.Context(), userID)
	require.NoError(t, err)

	require.Len(t, ctx.Wardrobe, 2)
	assert.Equal(t, ai.ChatItem{ID: shirtID.String(), Name: "Blue shirt", Category: "Tops", Swatch: "Blue", Formality: "casual", Seasons: []string{"spring", "summer"}, WearCount: 5, Favourite: true}, ctx.Wardrobe[0])
	assert.Equal(t, ai.ChatItem{ID: jeansID.String(), Name: "Jeans", Category: "Bottoms", Swatch: "Blue", Formality: "casual", InWash: true}, ctx.Wardrobe[1])

	require.Len(t, ctx.Calendar, 1)
	assert.Equal(t, "2026-12-24", ctx.Calendar[0].Date)
	assert.Equal(t, "planned", ctx.Calendar[0].Status)
	assert.Equal(t, "Work look", ctx.Calendar[0].OutfitName)
	assert.Equal(t, []string{"Meeting"}, ctx.Calendar[0].Occasions)

	assert.Equal(t, "2026-12-24: Clear 5–12°C (10% rain)\n", ctx.Weather)

	require.Len(t, ctx.Wishlist, 1)
	assert.Equal(t, ai.ChatWant{Name: "Leather jacket", Category: "Outerwear"}, ctx.Wishlist[0])

	require.Len(t, ctx.Gaps, 2)
	assert.Equal(t, ai.ChatGap{Description: "Navy Bottoms · casual", NewOutfits: 3}, ctx.Gaps[0])
	assert.Equal(t, ai.ChatGap{Description: "White Sneakers · smart", NewOutfits: 1}, ctx.Gaps[1])
}

func TestUnitStylistBuildContext_EmptyWardrobe(t *testing.T) {
	t.Parallel()

	items := mocks.NewMockItemLister(t)
	items.EXPECT().ListItems(mock.Anything).Return(nil, nil)

	svc := service.NewStylistService(service.StylistServiceInput{Items: items, Now: time.Now})

	_, err := svc.BuildContext(t.Context(), uuid.Must(uuid.NewV7()))
	require.ErrorIs(t, err, service.ErrEmptyWardrobe)
}

func TestUnitStylistTurnLifecycle(t *testing.T) {
	t.Parallel()

	now := time.Now()
	svc := service.NewStylistService(service.StylistServiceInput{Now: func() time.Time { return now }})

	userID := uuid.Must(uuid.NewV7())
	turnID, err := svc.BeginTurn(t.Context(), userID, "what should I wear tomorrow")
	require.NoError(t, err)

	gotUser, gotMsg, err := svc.TakeTurn(t.Context(), turnID)
	require.NoError(t, err)
	assert.Equal(t, userID, gotUser)
	assert.Equal(t, "what should I wear tomorrow", gotMsg)

	_, _, err = svc.TakeTurn(t.Context(), turnID)
	require.ErrorIs(t, err, service.ErrTurnNotFound)
}

func TestUnitStylistTurnExpires(t *testing.T) {
	t.Parallel()

	now := time.Now()
	svc := service.NewStylistService(service.StylistServiceInput{Now: func() time.Time { return now }})

	turnID, err := svc.BeginTurn(t.Context(), uuid.Must(uuid.NewV7()), "hi")
	require.NoError(t, err)

	now = now.Add(6 * time.Minute)

	_, _, err = svc.TakeTurn(t.Context(), turnID)
	require.ErrorIs(t, err, service.ErrTurnNotFound)
}

func TestUnitStylistStream(t *testing.T) {
	t.Parallel()

	items := mocks.NewMockItemLister(t)
	items.EXPECT().ListItems(mock.Anything).Return([]service.Item{
		{ID: uuid.Must(uuid.NewV7()), Name: "Shirt", Category: "Tops"},
	}, nil)

	styler := mocks.NewMockStyler(t)
	styler.EXPECT().StreamChat(mock.Anything, mock.MatchedBy(func(in ai.ChatInput) bool {
		return in.Message == "dress me" && len(in.Context.Wardrobe) == 1
	})).Return(&ai.ChatStream{}, nil)

	svc := service.NewStylistService(service.StylistServiceInput{
		Items: items, Styler: styler, Now: time.Now,
	})

	stream, err := svc.Stream(t.Context(), uuid.Must(uuid.NewV7()), "dress me")
	require.NoError(t, err)
	assert.NotNil(t, stream)
}
