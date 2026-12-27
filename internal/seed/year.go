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
	yearSkipPercent  = 12
	priorSkipPercent = 25
	yearRunFrom      = "09-02"
	yearRunTo        = "10-12"
	ownedYearsBefore = 2
	monthsPerYear    = 12
)

var YearAcquired = map[string]string{"court": "01-03", "cat-tee": "04-20", "cap": "04-20"}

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
	WearOn        string
	Extras        []string
}

var Trips = []TripSeed{
	{Destination: "Lisbon", Month: time.May, Day: 14, Nights: 5, OutfitKeys: []string{"park", "market"}, Latitude: 38.72, Lon: -9.14, WearOn: "tan-sneakers", Extras: []string{"runners"}},
	{Destination: "Edinburgh", Month: time.August, Day: 7, Nights: 4, OutfitKeys: []string{"market", "gig"}, Latitude: 55.95, Lon: -3.19, WearOn: "leather", Extras: []string{"runners", "cap"}},
	{Destination: "Copenhagen", Month: time.October, Day: 16, Nights: 4, OutfitKeys: []string{"commute", "roast"}, Latitude: 55.68, Lon: 12.57, WearOn: "boots", Extras: []string{"runners", "suit"}},
	{Destination: "Lake District", Month: time.November, Day: 20, Nights: 3, OutfitKeys: []string{"roast", "market"}, Latitude: 54.46, Lon: -3.09, WearOn: "boots", Extras: []string{"runners"}},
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

func PriorPlan(today time.Time) []YearDaySeed {
	year := dateOnly(today).Year() - 1
	rng := rand.New(rand.NewPCG(uint64(year), 11))
	var out []YearDaySeed
	for day := time.Date(year, time.October, 1, 0, 0, 0, 0, time.UTC); day.Year() == year; day = day.AddDate(0, 0, 1) {
		roll := rng.IntN(100)
		if roll < priorSkipPercent {
			continue
		}
		out = append(out, YearDaySeed{Day: day, OutfitKey: priorOutfitFor(day, roll)})
	}
	return out
}

func priorOutfitFor(day time.Time, roll int) string {
	switch {
	case day.Weekday() == time.Saturday:
		return "market"
	case day.Weekday() == time.Sunday:
		return "roast"
	case roll < 65:
		return "uniform"
	case roll < 85:
		return "office"
	default:
		return "commute"
	}
}

func outfitItemKeys() map[string][]string {
	out := map[string][]string{YearUniform.Key: YearUniform.ItemKeys}
	for _, o := range Outfits {
		out[o.Key] = o.ItemKeys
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
	if err := setAcquired(ctx, in.Pool, itemIDs, today); err != nil {
		return err
	}
	if err := insertTrips(ctx, insertTripsInput{Pool: in.Pool, UserID: in.UserID, Today: today, ItemIDs: itemIDs}); err != nil {
		return err
	}
	for _, d := range slices.Concat(PriorPlan(today), YearPlan(YearPlanInput{Today: today, Taken: taken})) {
		if _, err := wears.SetOutfitDay(ctx, service.SetOutfitDayParams{Day: d.Day, OutfitID: outfitIDs[d.OutfitKey], Status: service.OutfitDayPlanned}); err != nil {
			return fmt.Errorf("failed to plan %s: %w", d.Day.Format(time.DateOnly), err)
		}
		if _, err := wears.ConfirmOutfitDay(ctx, d.Day); err != nil {
			return fmt.Errorf("failed to log %s: %w", d.Day.Format(time.DateOnly), err)
		}
	}
	occasionIDs, err := insertOccasions(ctx, store.NewOccasionStore(in.Pool))
	if err != nil {
		return err
	}
	return logCalendarExtras(ctx, logCalendarInput{WearStore: wears, OutfitIDs: outfitIDs, OccasionIDs: occasionIDs, Today: today})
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

func setAcquired(ctx context.Context, pool *pgxpool.Pool, itemIDs map[string]uuid.UUID, today time.Time) error {
	for i, item := range Items {
		acquired := time.Date(today.Year()-ownedYearsBefore, time.Month(i%monthsPerYear+1), 10, 0, 0, 0, 0, time.UTC)
		if md, ok := YearAcquired[item.Key]; ok {
			day, err := time.Parse("01-02", md)
			if err != nil {
				return fmt.Errorf("failed to parse the acquired date of %q: %w", item.Key, err)
			}
			acquired = time.Date(today.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
		}
		if _, err := pool.Exec(ctx, `UPDATE items SET acquired_on = $2 WHERE id = $1`, itemIDs[item.Key], acquired); err != nil {
			return fmt.Errorf("failed to set the acquired date of %q: %w", item.Key, err)
		}
	}
	return nil
}

type insertTripsInput struct {
	Pool    *pgxpool.Pool
	UserID  uuid.UUID
	Today   time.Time
	ItemIDs map[string]uuid.UUID
}

func insertTrips(ctx context.Context, in insertTripsInput) error {
	if _, err := in.Pool.Exec(ctx, `DELETE FROM trips WHERE user_id = $1`, in.UserID); err != nil {
		return fmt.Errorf("failed to clear trips: %w", err)
	}
	queries := db.New(in.Pool)
	outfits := outfitItemKeys()
	for _, t := range Trips {
		depart, ret := t.span(in.Today)
		if !ret.Before(in.Today) {
			continue
		}
		lat, lon := t.Latitude, t.Lon
		trip, err := queries.CreateTrip(ctx, db.CreateTripParams{
			UserID: in.UserID, Destination: t.Destination, Bag: "carry_on", Latitude: &lat, Longitude: &lon,
			DepartOn: pgtype.Date{Time: depart, Valid: true}, ReturnOn: pgtype.Date{Time: ret, Valid: true},
		})
		if err != nil {
			return fmt.Errorf("failed to create trip to %s: %w", t.Destination, err)
		}
		seen := map[string]bool{}
		for _, o := range t.OutfitKeys {
			for _, key := range outfits[o] {
				if seen[key] {
					continue
				}
				seen[key] = true
				worn := key == t.WearOn
				if err := packTripItem(ctx, in.Pool, packTripItemInput{TripID: trip.ID, ItemID: in.ItemIDs[key], Packed: !worn, Worn: worn}); err != nil {
					return fmt.Errorf("failed to pack %q for %s: %w", key, t.Destination, err)
				}
			}
		}
		for _, key := range t.Extras {
			if err := packTripItem(ctx, in.Pool, packTripItemInput{TripID: trip.ID, ItemID: in.ItemIDs[key], Extra: true, Packed: true}); err != nil {
				return fmt.Errorf("failed to pack extra %q for %s: %w", key, t.Destination, err)
			}
		}
	}
	return nil
}

type packTripItemInput struct {
	TripID, ItemID      uuid.UUID
	Extra, Packed, Worn bool
}

func packTripItem(ctx context.Context, pool *pgxpool.Pool, in packTripItemInput) error {
	_, err := pool.Exec(ctx, `INSERT INTO trip_items (trip_id, item_id, extra, packed, worn) VALUES ($1, $2, $3, $4, $5)`,
		in.TripID, in.ItemID, in.Extra, in.Packed, in.Worn)
	return err
}
