package weather

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"gothreads/internal/service"
)

type forecastResponse struct {
	Daily struct {
		Time         []string  `json:"time"`
		WeatherCode  []int     `json:"weather_code"`
		TempMax      []float64 `json:"temperature_2m_max"`
		TempMin      []float64 `json:"temperature_2m_min"`
		PrecipChance []*int    `json:"precipitation_probability_max"`
	} `json:"daily"`
}

// forecastDays is how far ahead forecasts go; accuracy drops off after a week.
const forecastDays = 7

type cachedForecast struct {
	days      []service.DayWeather
	fetchedAt time.Time
}

// Forecast returns the daily forecast at lat/lon from today (local time there)
// for the next week. Successful results are cached per coordinate (as sent,
// 4 decimal places) for the configured TTL. Saved locations are geocoded once,
// so repeat lookups hit the same key.
func (c *Client) Forecast(ctx context.Context, lat, lon float64) ([]service.DayWeather, error) {
	latStr := strconv.FormatFloat(lat, 'f', 4, 64)
	lonStr := strconv.FormatFloat(lon, 'f', 4, 64)
	key := fmt.Sprintf("%s,%s", latStr, lonStr)
	if days, ok := c.cached(key); ok {
		return days, nil
	}

	params := url.Values{}
	params.Set("latitude", latStr)
	params.Set("longitude", lonStr)
	params.Set("daily", "weather_code,temperature_2m_max,temperature_2m_min,precipitation_probability_max")
	params.Set("timezone", "auto")
	params.Set("forecast_days", strconv.Itoa(forecastDays))
	reqURL := fmt.Sprintf("%s/v1/forecast?%s", c.forecastURL, params.Encode())

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to build forecast request: %w", err)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to call forecast api: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("failed to get forecast: status %d", resp.StatusCode)
	}

	var body forecastResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, fmt.Errorf("failed to decode forecast response: %w", err)
	}
	d := body.Daily
	if len(d.Time) == 0 {
		return nil, fmt.Errorf("failed to get forecast: no daily data")
	}
	if len(d.WeatherCode) != len(d.Time) || len(d.TempMax) != len(d.Time) || len(d.TempMin) != len(d.Time) {
		return nil, fmt.Errorf("failed to get forecast: daily arrays differ in length")
	}

	days := make([]service.DayWeather, len(d.Time))
	for i, raw := range d.Time {
		day, err := time.Parse(time.DateOnly, raw)
		if err != nil {
			return nil, fmt.Errorf("failed to parse forecast day %q: %w", raw, err)
		}
		w := service.Weather{Code: d.WeatherCode[i], TempMin: d.TempMin[i], TempMax: d.TempMax[i]}
		if i < len(d.PrecipChance) && d.PrecipChance[i] != nil {
			w.PrecipChance = *d.PrecipChance[i]
		}
		days[i] = service.DayWeather{Day: day, Weather: w}
	}

	c.mu.Lock()
	c.forecasts[key] = cachedForecast{days: days, fetchedAt: c.now()}
	c.mu.Unlock()
	return days, nil
}

func (c *Client) cached(key string) ([]service.DayWeather, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.forecasts[key]
	if !ok || c.now().Sub(entry.fetchedAt) >= c.cacheTTL {
		return nil, false
	}
	return entry.days, true
}
