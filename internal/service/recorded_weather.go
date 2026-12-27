package service

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/gofrs/uuid/v5"
)

type WeatherLocationBasis string

const (
	WeatherHomeDaily   WeatherLocationBasis = "home_daily"
	WeatherHomeAssumed WeatherLocationBasis = "home_assumed"
	WeatherTrip        WeatherLocationBasis = "trip"
)

type WeatherSource string

const (
	WeatherPastForecast WeatherSource = "open_meteo_past_forecast"
	WeatherArchive      WeatherSource = "open_meteo_archive"
)

type RecordedWeather struct {
	UserID          uuid.UUID
	Day             time.Time
	TempMinC        float64
	TempMaxC        float64
	PrecipitationMM float64
	WeatherCode     int16
	Latitude        float64
	Longitude       float64
	Timezone        string
	LocationName    string
	LocationBasis   WeatherLocationBasis
	Source          WeatherSource
	FetchedAt       time.Time
}

type WeatherDaysInput struct {
	UserID uuid.UUID
	Days   []time.Time
}

type WeatherRangeInput struct {
	UserID  uuid.UUID
	From    time.Time
	Through time.Time
}

type RecordedWeatherReader interface {
	ListDayWeatherByDays(context.Context, WeatherDaysInput) ([]RecordedWeather, error)
	ListDayWeatherInRange(context.Context, WeatherRangeInput) ([]RecordedWeather, error)
}

type RecordedWeatherService struct {
	reader RecordedWeatherReader
}

func NewRecordedWeatherService(reader RecordedWeatherReader) *RecordedWeatherService {
	return &RecordedWeatherService{reader: reader}
}

func (s *RecordedWeatherService) ByDays(ctx context.Context, in WeatherDaysInput) (map[time.Time]RecordedWeather, error) {
	return recordedWeatherByDay(s.reader.ListDayWeatherByDays(ctx, in))
}

func (s *RecordedWeatherService) ByRange(ctx context.Context, in WeatherRangeInput) (map[time.Time]RecordedWeather, error) {
	return recordedWeatherByDay(s.reader.ListDayWeatherInRange(ctx, in))
}

func recordedWeatherByDay(rows []RecordedWeather, err error) (map[time.Time]RecordedWeather, error) {
	if err != nil {
		return nil, err
	}
	byDay := make(map[time.Time]RecordedWeather, len(rows))
	for _, row := range rows {
		byDay[row.Day] = row
	}
	return byDay, nil
}

func CompactRecordedTemperature(celsius float64, units Units) string {
	return fmt.Sprintf("%s°", roundedRecordedTemperature(celsius, units))
}

func ExplicitRecordedTemperature(celsius float64, units Units) string {
	return fmt.Sprintf("%s%s", roundedRecordedTemperature(celsius, units), units.tempSymbol())
}

func roundedRecordedTemperature(celsius float64, units Units) string {
	n := math.Round(units.Temp(celsius))
	if n < 0 {
		return fmt.Sprintf("−%.0f", -n)
	}
	return fmt.Sprintf("%.0f", math.Abs(n))
}

type WeatherHighBadge struct {
	Visible    string
	Accessible string
}

func (w RecordedWeather) Condition() (emoji, label string) {
	switch w.WeatherCode {
	case 61, 63, 65, 66, 67, 80, 81, 82:
		return "☔", "Rain"
	case 0, 1, 2, 3, 45, 48, 51, 53, 55, 56, 57, 71, 73, 75, 77, 85, 86, 95, 96, 99:
		return (Weather{Code: int(w.WeatherCode)}).Condition()
	default:
		return "", "Condition unavailable"
	}
}

func (w RecordedWeather) HighBadge(units Units) WeatherHighBadge {
	emoji, label := w.Condition()
	visible := CompactRecordedTemperature(w.TempMaxC, units)
	if emoji != "" {
		visible = fmt.Sprintf("%s %s", emoji, visible)
	}
	return WeatherHighBadge{Visible: visible, Accessible: fmt.Sprintf("%s · daily high %s", label, ExplicitRecordedTemperature(w.TempMaxC, units))}
}
