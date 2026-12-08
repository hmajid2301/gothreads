// Package weather talks to the Open-Meteo geocoding and forecast APIs.
// Neither needs an API key.
package weather

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"gothreads/internal/service"
)

type Client struct {
	geocodingURL string
	forecastURL  string
	httpClient   *http.Client
	cacheTTL     time.Duration
	now          func() time.Time

	mu        sync.Mutex
	forecasts map[string]cachedForecast
}

type NewClientInput struct {
	// GeocodingURL is the base URL of the Open-Meteo geocoding API,
	// e.g. https://geocoding-api.open-meteo.com.
	GeocodingURL string
	// ForecastURL is the base URL of the Open-Meteo forecast API,
	// e.g. https://api.open-meteo.com.
	ForecastURL string
	// CacheTTL is how long a forecast is reused. Zero disables caching.
	CacheTTL time.Duration
	// Now defaults to time.Now; tests override it to expire the cache.
	Now func() time.Time
}

func NewClient(input NewClientInput) *Client {
	now := input.Now
	if now == nil {
		now = time.Now
	}
	return &Client{
		geocodingURL: strings.TrimRight(input.GeocodingURL, "/"),
		forecastURL:  strings.TrimRight(input.ForecastURL, "/"),
		httpClient:   &http.Client{Timeout: 5 * time.Second},
		cacheTTL:     input.CacheTTL,
		now:          now,
		forecasts:    make(map[string]cachedForecast),
	}
}

type geocodeResponse struct {
	Results []struct {
		Name      string  `json:"name"`
		Latitude  float64 `json:"latitude"`
		Longitude float64 `json:"longitude"`
		Admin1    string  `json:"admin1"`
		Country   string  `json:"country"`
	} `json:"results"`
}

// Geocode returns the top match for query as "Name, Region, Country", or
// service.ErrLocationNotFound when there is none.
func (c *Client) Geocode(ctx context.Context, query string) (service.Location, error) {
	params := url.Values{}
	params.Set("name", query)
	params.Set("count", "1")
	params.Set("language", "en")
	params.Set("format", "json")
	reqURL := fmt.Sprintf("%s/v1/search?%s", c.geocodingURL, params.Encode())

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return service.Location{}, fmt.Errorf("failed to build geocoding request: %w", err)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return service.Location{}, fmt.Errorf("failed to call geocoding api: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return service.Location{}, fmt.Errorf("failed to geocode: status %d", resp.StatusCode)
	}

	var body geocodeResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return service.Location{}, fmt.Errorf("failed to decode geocoding response: %w", err)
	}
	if len(body.Results) == 0 {
		return service.Location{}, service.ErrLocationNotFound
	}

	top := body.Results[0]
	return service.Location{
		Name:      joinNonEmpty(top.Name, top.Admin1, top.Country),
		Latitude:  top.Latitude,
		Longitude: top.Longitude,
	}, nil
}

// joinNonEmpty joins the non-empty parts with ", ", skipping a part equal to
// the previous one (e.g. "Singapore, Singapore").
func joinNonEmpty(parts ...string) string {
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p == "" || (len(out) > 0 && strings.EqualFold(out[len(out)-1], p)) {
			continue
		}
		out = append(out, p)
	}
	return strings.Join(out, ", ")
}
