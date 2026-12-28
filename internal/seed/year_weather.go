package seed

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"math/rand/v2"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"gothreads/internal/identity"
	"gothreads/internal/service"
	"gothreads/internal/store"
)

const (
	weatherDailyDays = 30
	weatherWetChance = 30
	daysPerYear      = 365.0
)

// A February gap keeps the year's coverage line below every logged day, as real collection would.
var weatherGap = [2]string{"02-03", "02-23"}

var tripZones = map[string]string{"Lisbon": "Europe/Lisbon", "Copenhagen": "Europe/Copenhagen"}

type LoadYearWeatherInput struct {
	Pool  *pgxpool.Pool
	User  service.User
	Today time.Time
}

func LoadYearWeather(ctx context.Context, in LoadYearWeatherInput) error {
	if in.User.OAuthSubject != fmt.Sprintf("seed:%s", in.User.Email) {
		return nil
	}
	ctx = identity.SetInContext(ctx, identity.User{UserID: in.User.ID, IsAuthenticated: true})
	weather := store.NewDayWeatherStore(in.Pool)
	today := dateOnly(in.Today)
	rng := rand.New(rand.NewPCG(uint64(today.Year()), 11))
	for day := time.Date(today.Year(), time.January, 1, 0, 0, 0, 0, time.UTC); day.Before(today); day = day.AddDate(0, 0, 1) {
		jitter, wetRoll, rain := rng.Float64()*4-2, rng.IntN(100), rng.Float64()*9
		if md := day.Format("01-02"); md >= weatherGap[0] && md <= weatherGap[1] {
			continue
		}
		if err := weather.InsertDayWeather(ctx, seedDayWeather(seedDayWeatherInput{
			userID: in.User.ID, day: day, today: today, jitter: jitter, wet: wetRoll < weatherWetChance, rain: rain,
		})); err != nil {
			return fmt.Errorf("failed to seed weather for %s: %w", day.Format(time.DateOnly), err)
		}
	}
	return nil
}

type seedDayWeatherInput struct {
	userID       uuid.UUID
	day, today   time.Time
	jitter, rain float64
	wet          bool
}

func seedDayWeather(in seedDayWeatherInput) service.RecordedWeather {
	season := -math.Cos(2 * math.Pi * float64(in.day.YearDay()-20) / daysPerYear)
	high := 14 + 8*season + in.jitter
	w := service.RecordedWeather{
		UserID: in.userID, Day: in.day, TempMaxC: high, TempMinC: high - 7 - in.jitter/2, WeatherCode: 2,
		Latitude: 51.51, Longitude: -0.13, Timezone: "Europe/London", LocationName: "London",
		LocationBasis: service.WeatherHomeAssumed, Source: service.WeatherArchive,
	}
	if in.wet {
		w.PrecipitationMM, w.WeatherCode = 1+in.rain, 61
	}
	if in.today.Sub(in.day) <= weatherDailyDays*24*time.Hour {
		w.LocationBasis, w.Source = service.WeatherHomeDaily, service.WeatherPastForecast
	}
	if trip, ok := tripOn(in.day, in.today); ok {
		w.Latitude, w.Longitude, w.LocationName, w.LocationBasis = trip.Latitude, trip.Lon, trip.Destination, service.WeatherTrip
		w.Timezone = cmp.Or(tripZones[trip.Destination], w.Timezone)
		w.TempMaxC += (55 - trip.Latitude) / 3
		w.TempMinC += (55 - trip.Latitude) / 3
	}
	return w
}
