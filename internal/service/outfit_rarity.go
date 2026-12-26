package service

import (
	"context"
	"fmt"

	"github.com/gofrs/uuid/v5"
)

func (s *OutfitService) BestSeasonWornDays(ctx context.Context) (map[uuid.UUID]int, error) {
	rows, err := s.queries.CountOutfitWornDaysByMonth(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to count outfit worn days by month: %w", err)
	}
	months := map[uuid.UUID][]MonthWornDays{}
	for _, row := range rows {
		months[row.OutfitID] = append(months[row.OutfitID], MonthWornDays{Month: row.Month.Time, Days: int(row.WornDays)})
	}
	best := make(map[uuid.UUID]int, len(months))
	for id, m := range months {
		best[id] = BestSeasonWornDays(m)
	}
	return best, nil
}
