package seed

import (
	"context"
	"fmt"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/store"
	"gothreads/internal/store/db"
)

const (
	yearSkipPercent = 12
	yearRunFrom     = "09-02"
	yearRunTo       = "10-12"
)

var YearUniform = OutfitSeed{
	Key: "uniform", Name: "Weekday Uniform", ItemKeys: []string{"chambray", "dark-jeans", "boots"},
	Tags: []string{"business casual"}, Seasons: []string{"autumn", "winter", "spring"}, Occasions: []string{"Work"},
}

var OutfitRatings = map[string]int{"uniform": 9, "office": 7, "commute": 7, "park": 8, "gig": 7, "roast": 7, "market": 6}

var YearSkipsOutfits = []string{"cosy", "brunch", "airport"}

type TripSeed struct {
	Destination   string
	Month         time.Month
	Day, Nights   int
	OutfitKeys    []string
	Latitude, Lon float64
}

var Trips = []TripSeed{
	{Destination: "Lisbon", Month: time.May, Day: 14, Nights: 5, OutfitKeys: []string{"park", "market"}, Latitude: 38.72, Lon: -9.14},
	{Destination: "Edinburgh", Month: time.August, Day: 7, Nights: 4, OutfitKeys: []string{"market", "gig"}, Latitude: 55.95, Lon: -3.19},
	{Destination: "Copenhagen", Month: time.October, Day: 16, Nights: 4, OutfitKeys: []string{"commute", "roast"}, Latitude: 55.68, Lon: 12.57},
	{Destination: "Lake District", Month: time.November, Day: 20, Nights: 3, OutfitKeys: []string{"roast", "market"}, Latitude: 54.46, Lon: -3.09},
}

type YearDaySeed struct {
	Day       time.Time
	OutfitKey string
}

type YearPlanInput struct {
	Today time.Time
	Taken map[time.Time]bool
}

func YearPlan(in YearPlanInput) []YearDaySeed {
	today := dateOnly(in.Today)
	from := time.Date(today.Year(), time.January, 1, 0, 0, 0, 0, time.UTC)
	rng := rand.New(rand.NewPCG(uint64(today.Year()), 7))
	var out []YearDaySeed
	for day := from; day.Before(today); day = day.AddDate(0, 0, 1) {
		roll := rng.IntN(100)
		if in.Taken[day] {
			continue
		}
		if trip, ok := tripOn(day, today); ok {
			out = append(out, YearDaySeed{Day: day, OutfitKey: trip.OutfitKeys[roll%len(trip.OutfitKeys)]})
			continue
		}
		if roll < yearSkipPercent && !inRun(day) {
			continue
		}
		out = append(out, YearDaySeed{Day: day, OutfitKey: yearOutfitFor(day, roll)})
	}
	return out
}

func inRun(day time.Time) bool {
	md := day.Format("01-02")
	return md >= yearRunFrom && md <= yearRunTo
}

func (t TripSeed) span(today time.Time) (depart, ret time.Time) {
	depart = time.Date(today.Year(), t.Month, t.Day, 0, 0, 0, 0, time.UTC)
	return depart, depart.AddDate(0, 0, t.Nights)
}

func tripOn(day, today time.Time) (TripSeed, bool) {
	for _, t := range Trips {
		depart, ret := t.span(today)
		if ret.Before(today) && !day.Before(depart) && !day.After(ret) {
			return t, true
		}
	}
	return TripSeed{}, false
}

func yearOutfitFor(day time.Time, roll int) string {
	summer := day.Month() >= time.June && day.Month() <= time.August
	cold := day.Month() <= time.March || day.Month() >= time.October
	switch day.Weekday() {
	case time.Saturday:
		switch {
		case summer && roll < 60:
			return "park"
		case roll < 70:
			return "market"
		default:
			return "gig"
		}
	case time.Sunday:
		if summer && roll < 50 {
			return "park"
		}
		if roll < 65 {
			return "roast"
		}
		return "market"
	case time.Monday:
		if roll < 75 {
			return "uniform"
		}
		return "office"
	case time.Friday:
		if roll < 55 {
			return "uniform"
		}
		return "gig"
	default:
		switch {
		case roll < 55:
			return "uniform"
		case cold && roll < 80:
			return "commute"
		default:
			return "office"
		}
	}
}

type LoadYearInput struct {
	Pool   *pgxpool.Pool
	UserID uuid.UUID
	Today  time.Time
}

func LoadYear(ctx context.Context, in LoadYearInput) error {
	ctx = identity.SetInContext(ctx, identity.User{UserID: in.UserID, IsAuthenticated: true})
	today := dateOnly(in.Today)
	queries := db.New(in.Pool)
	wears := store.NewWearStore(in.Pool)

	itemIDs, err := seededItemIDs(ctx, queries)
	if err != nil {
		return err
	}
	outfitIDs, err := insertOutfits(ctx, insertOutfitsInput{Queries: queries, UserID: in.UserID, ItemIDs: itemIDs, Seeds: []OutfitSeed{YearUniform}})
	if err != nil {
		return err
	}
	existing, err := seededOutfitIDs(ctx, queries)
	if err != nil {
		return err
	}
	for key, id := range existing {
		outfitIDs[key] = id
	}
	for key, rating := range OutfitRatings {
		score := int16(rating)
		if _, err := queries.SetOutfitManualRating(ctx, db.SetOutfitManualRatingParams{Score: &score, OutfitID: outfitIDs[key], Owner: in.UserID}); err != nil {
			return fmt.Errorf("failed to rate outfit %q: %w", key, err)
		}
	}

	taken := map[time.Time]bool{}
	for _, d := range Calendar {
		day := today.AddDate(0, 0, -d.DaysAgo)
		if !slices.Contains(YearSkipsOutfits, d.OutfitKey) {
			taken[day] = true
			continue
		}
		if err := wears.ClearOutfitDay(ctx, day); err != nil {
			return fmt.Errorf("failed to clear %s: %w", day.Format(time.DateOnly), err)
		}
	}
	if err := insertTrips(ctx, in.Pool, in.UserID, today); err != nil {
		return err
	}
	for _, d := range YearPlan(YearPlanInput{Today: today, Taken: taken}) {
		if _, err := wears.SetOutfitDay(ctx, service.SetOutfitDayParams{Day: d.Day, OutfitID: outfitIDs[d.OutfitKey], Status: service.OutfitDayPlanned}); err != nil {
			return fmt.Errorf("failed to plan %s: %w", d.Day.Format(time.DateOnly), err)
		}
		if _, err := wears.ConfirmOutfitDay(ctx, d.Day); err != nil {
			return fmt.Errorf("failed to log %s: %w", d.Day.Format(time.DateOnly), err)
		}
	}
	return nil
}

func seededItemIDs(ctx context.Context, queries *db.Queries) (map[string]uuid.UUID, error) {
	rows, err := queries.ListItems(ctx, false)
	if err != nil {
		return nil, fmt.Errorf("failed to list seeded items: %w", err)
	}
	byName := make(map[string]uuid.UUID, len(rows))
	for _, row := range rows {
		byName[row.Item.Name] = row.Item.ID
	}
	ids := make(map[string]uuid.UUID, len(Items))
	for _, item := range Items {
		id, ok := byName[item.Name]
		if !ok {
			return nil, fmt.Errorf("failed to find seeded item %q: run Load first", item.Key)
		}
		ids[item.Key] = id
	}
	return ids, nil
}

func seededOutfitIDs(ctx context.Context, queries *db.Queries) (map[string]uuid.UUID, error) {
	rows, err := queries.ListOutfits(ctx, db.ListOutfitsParams{})
	if err != nil {
		return nil, fmt.Errorf("failed to list seeded outfits: %w", err)
	}
	byName := make(map[string]uuid.UUID, len(rows))
	for _, row := range rows {
		byName[row.Name] = row.ID
	}
	ids := make(map[string]uuid.UUID, len(Outfits))
	for _, outfit := range Outfits {
		if id, ok := byName[outfit.Name]; ok {
			ids[outfit.Key] = id
		}
	}
	return ids, nil
}

func insertTrips(ctx context.Context, pool *pgxpool.Pool, userID uuid.UUID, today time.Time) error {
	if _, err := pool.Exec(ctx, `DELETE FROM trips WHERE user_id = $1`, userID); err != nil {
		return fmt.Errorf("failed to clear trips: %w", err)
	}
	queries := db.New(pool)
	for _, t := range Trips {
		depart, ret := t.span(today)
		if !ret.Before(today) {
			continue
		}
		lat, lon := t.Latitude, t.Lon
		if _, err := queries.CreateTrip(ctx, db.CreateTripParams{
			UserID: userID, Destination: t.Destination, Bag: "carry_on", Latitude: &lat, Longitude: &lon,
			DepartOn: pgtype.Date{Time: depart, Valid: true}, ReturnOn: pgtype.Date{Time: ret, Valid: true},
		}); err != nil {
			return fmt.Errorf("failed to create trip to %s: %w", t.Destination, err)
		}
	}
	return nil
}
