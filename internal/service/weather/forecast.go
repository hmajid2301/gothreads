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
	Timezone string `json:"timezone"`
	Daily    struct {
		Time         []string  `json:"time"`
		WeatherCode  []int     `json:"weather_code"`
		TempMax      []float64 `json:"temperature_2m_max"`
		TempMin      []float64 `json:"temperature_2m_min"`
		PrecipChance []*int    `json:"precipitation_probability_max"`
	} `json:"daily"`
	Hourly struct {
		Time         []string  `json:"time"`
		WeatherCode  []int     `json:"weather_code"`
		Temp         []float64 `json:"temperature_2m"`
		PrecipChance []*int    `json:"precipitation_probability"`
	} `json:"hourly"`
}

const hourLayout = "2006-01-02T15:04"

const forecastDays = 16

type cachedForecast struct {
	forecast  service.Forecast
	fetchedAt time.Time
}

func (c *Client) Forecast(ctx context.Context, lat, lon float64) (service.Forecast, error) {
	latStr := strconv.FormatFloat(lat, 'f', 4, 64)
	lonStr := strconv.FormatFloat(lon, 'f', 4, 64)
	key := fmt.Sprintf("%s,%s", latStr, lonStr)
	if forecast, ok := c.cached(key); ok {
		return forecast, nil
	}

	params := url.Values{}
	params.Set("latitude", latStr)
	params.Set("longitude", lonStr)
	params.Set("daily", "weather_code,temperature_2m_max,temperature_2m_min,precipitation_probability_max")
	params.Set("hourly", "weather_code,temperature_2m,precipitation_probability")
	params.Set("timezone", "auto")
	params.Set("forecast_days", strconv.Itoa(forecastDays))
	reqURL := fmt.Sprintf("%s/v1/forecast?%s", c.forecastURL, params.Encode())

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return service.Forecast{}, fmt.Errorf("failed to build forecast request: %w", err)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return service.Forecast{}, fmt.Errorf("failed to call forecast api: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return service.Forecast{}, fmt.Errorf("failed to get forecast: status %d", resp.StatusCode)
	}

	var body forecastResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return service.Forecast{}, fmt.Errorf("failed to decode forecast response: %w", err)
	}
	d := body.Daily
	if len(d.Time) == 0 {
		return service.Forecast{}, fmt.Errorf("failed to get forecast: no daily data")
	}
	if len(d.WeatherCode) != len(d.Time) || len(d.TempMax) != len(d.Time) || len(d.TempMin) != len(d.Time) {
		return service.Forecast{}, fmt.Errorf("failed to get forecast: daily arrays differ in length")
	}

	days := make([]service.DayWeather, len(d.Time))
	for i, raw := range d.Time {
		day, err := time.Parse(time.DateOnly, raw)
		if err != nil {
			return service.Forecast{}, fmt.Errorf("failed to parse forecast day %q: %w", raw, err)
		}
		w := service.Weather{Code: d.WeatherCode[i], TempMin: d.TempMin[i], TempMax: d.TempMax[i]}
		if i < len(d.PrecipChance) && d.PrecipChance[i] != nil {
			w.PrecipChance = *d.PrecipChance[i]
		}
		days[i] = service.DayWeather{Day: day, Weather: w}
	}
	attachHours(days, body)

	forecast := service.Forecast{Timezone: body.Timezone, Days: days}
	c.mu.Lock()
	c.forecasts[key] = cachedForecast{forecast: forecast, fetchedAt: c.now()}
	c.mu.Unlock()
	return forecast, nil
}

func (c *Client) cached(key string) (service.Forecast, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.forecasts[key]
	if !ok || c.now().Sub(entry.fetchedAt) >= c.cacheTTL {
		return service.Forecast{}, false
	}
	return entry.forecast, true
}

func attachHours(days []service.DayWeather, body forecastResponse) {
	h := body.Hourly
	if len(h.WeatherCode) != len(h.Time) || len(h.Temp) != len(h.Time) {
		return
	}
	index := make(map[string]int, len(days))
	for i, d := range days {
		index[d.Day.Format(time.DateOnly)] = i
	}
	for i, raw := range h.Time {
		at, err := time.Parse(hourLayout, raw)
		if err != nil {
			continue
		}
		di, ok := index[at.Format(time.DateOnly)]
		if !ok {
			continue
		}
		hour := service.HourWeather{Time: at, Code: h.WeatherCode[i], Temp: h.Temp[i]}
		if i < len(h.PrecipChance) && h.PrecipChance[i] != nil {
			hour.PrecipChance = *h.PrecipChance[i]
		}
		days[di].Hours = append(days[di].Hours, hour)
	}
}
