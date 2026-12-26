package service

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUnitAIActions(t *testing.T) {
	photos := map[AIAction]int{
		AIStyleMatches: 6, AIBuyCheck: 4, AIOutfitRate: 8, AIItemFit: 5,
		AIOutfitName: 3, AIOutfitSuggest: 0, AIOutfitGapsRank: 0, AICalendarFill: 0, AIHomeSurprise: 0, AIStylistChat: 0, AITasteRefresh: 0,
	}
	require.Len(t, AIActions, int(aiActionEnd)-1)
	require.Len(t, photos, len(AIActions))
	for action := AIAction(1); action < aiActionEnd; action++ {
		t.Run(fmt.Sprint(action), func(t *testing.T) {
			disclosure, ok := AIActions[action]
			require.True(t, ok)
			require.NotEmpty(t, disclosure.Sends)
			require.NotEmpty(t, disclosure.NotSent)
			require.Contains(t, photos, action)
			require.Equal(t, photos[action], disclosure.MaxPhotos)
		})
	}
}

func TestUnitAIStylistChatSummary(t *testing.T) {
	require.Equal(t, "threads sees your wardrobe, calendar, wishlist and this week's weather", AIActions[AIStylistChat].Summary)
}
