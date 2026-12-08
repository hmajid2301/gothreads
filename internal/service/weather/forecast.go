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

type cachedForecast struct {
	weather   service.Weather
	fetchedAt time.Time
}

// Today returns today's forecast at lat/lon. Successful results are cached per
// coordinate (as sent, 4 decimal places) for the configured TTL. Saved
// locations are geocoded once, so repeat lookups hit the same key.
func (c *Client) Today(ctx context.Context, lat, lon float64) (service.Weather, error) {
	latStr := strconv.FormatFloat(lat, 'f', 4, 64)
	lonStr := strconv.FormatFloat(lon, 'f', 4, 64)
	key := fmt.Sprintf("%s,%s", latStr, lonStr)
	if w, ok := c.cached(key); ok {
		return w, nil
	}

	params := url.Values{}
	params.Set("latitude", latStr)
	params.Set("longitude", lonStr)
	params.Set("daily", "weather_code,temperature_2m_max,temperature_2m_min,precipitation_probability_max")
	params.Set("timezone", "auto")
	params.Set("forecast_days", "1")
	reqURL := fmt.Sprintf("%s/v1/forecast?%s", c.forecastURL, params.Encode())

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return service.Weather{}, fmt.Errorf("failed to build forecast request: %w", err)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return service.Weather{}, fmt.Errorf("failed to call forecast api: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return service.Weather{}, fmt.Errorf("failed to get forecast: status %d", resp.StatusCode)
	}

	var body forecastResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return service.Weather{}, fmt.Errorf("failed to decode forecast response: %w", err)
	}
	d := body.Daily
	if len(d.Time) == 0 || len(d.WeatherCode) == 0 || len(d.TempMax) == 0 || len(d.TempMin) == 0 {
		return service.Weather{}, fmt.Errorf("failed to get forecast: no daily data")
	}

	w := service.Weather{Code: d.WeatherCode[0], TempMin: d.TempMin[0], TempMax: d.TempMax[0]}
	if len(d.PrecipChance) > 0 && d.PrecipChance[0] != nil {
		w.PrecipChance = *d.PrecipChance[0]
	}

	c.mu.Lock()
	c.forecasts[key] = cachedForecast{weather: w, fetchedAt: c.now()}
	c.mu.Unlock()
	return w, nil
}

func (c *Client) cached(key string) (service.Weather, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.forecasts[key]
	if !ok || c.now().Sub(entry.fetchedAt) >= c.cacheTTL {
		return service.Weather{}, false
	}
	return entry.weather, true
}
