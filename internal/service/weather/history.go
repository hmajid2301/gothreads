package weather

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"gothreads/internal/clock"
	"gothreads/internal/service"
)

const (
	historyTimeout   = 10 * time.Second
	historyMaxBody   = 256 << 10
	historyDailyVars = "temperature_2m_min,temperature_2m_max,precipitation_sum,weather_code"
)

var errHistoryRedirect = errors.New("redirect refused")

type HistoryClient struct {
	forecastURL string
	archiveURL  string
	apiKey      string
	httpClient  *http.Client
	now         func() time.Time
}

type HistoryClientInput struct {
	ForecastURL string
	ArchiveURL  string
	APIKey      string
	Now         func() time.Time
}

func NewHistoryClient(in HistoryClientInput) *HistoryClient {
	if in.Now == nil {
		in.Now = time.Now
	}
	return &HistoryClient{
		forecastURL: strings.TrimRight(in.ForecastURL, "/"),
		archiveURL:  strings.TrimRight(in.ArchiveURL, "/"),
		apiKey:      in.APIKey,
		now:         in.Now,
		httpClient: &http.Client{
			Timeout:       historyTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return errHistoryRedirect },
		},
	}
}

type historyResponse struct {
	Timezone   string `json:"timezone"`
	DailyUnits struct {
		TempMin  string `json:"temperature_2m_min"`
		TempMax  string `json:"temperature_2m_max"`
		Precip   string `json:"precipitation_sum"`
		Code     string `json:"weather_code"`
		DateTime string `json:"time"`
	} `json:"daily_units"`
	Daily struct {
		Time    []string   `json:"time"`
		TempMin []*float64 `json:"temperature_2m_min"`
		TempMax []*float64 `json:"temperature_2m_max"`
		Precip  []*float64 `json:"precipitation_sum"`
		Code    []*float64 `json:"weather_code"`
	} `json:"daily"`
}

func (c *HistoryClient) History(ctx context.Context, req service.WeatherHistoryRequest) (service.WeatherHistoryResponse, error) {
	if req.Through.Before(req.From) || req.Through.Sub(req.From) >= 14*24*time.Hour {
		return service.WeatherHistoryResponse{}, fmt.Errorf("failed to request weather history: invalid date span")
	}
	base := c.forecastURL
	path := "v1/forecast"
	if req.Source == service.WeatherArchive {
		base, path = c.archiveURL, "v1/archive"
	}
	params := c.params(service.WeatherCoordinates{Latitude: req.Latitude, Longitude: req.Longitude})
	params.Set("start_date", req.From.Format(time.DateOnly))
	params.Set("end_date", req.Through.Format(time.DateOnly))
	params.Set("daily", historyDailyVars)
	params.Set("temperature_unit", "celsius")
	params.Set("precipitation_unit", "mm")
	params.Set("timeformat", "iso8601")

	var body historyResponse
	if err := c.get(ctx, fmt.Sprintf("%s/%s?%s", base, path, params.Encode()), &body); err != nil {
		return service.WeatherHistoryResponse{}, err
	}
	return decodeHistory(body, req)
}

func (c *HistoryClient) Timezone(ctx context.Context, at service.WeatherCoordinates) (*time.Location, error) {
	params := c.params(at)
	params.Set("forecast_days", "1")
	params.Set("daily", "temperature_2m_max")
	var body historyResponse
	if err := c.get(ctx, fmt.Sprintf("%s/v1/forecast?%s", c.forecastURL, params.Encode()), &body); err != nil {
		return nil, err
	}
	return historyZone(body.Timezone)
}

func (c *HistoryClient) params(at service.WeatherCoordinates) url.Values {
	params := url.Values{}
	params.Set("latitude", strconv.FormatFloat(at.Latitude, 'f', -1, 64))
	params.Set("longitude", strconv.FormatFloat(at.Longitude, 'f', -1, 64))
	params.Set("timezone", "auto")
	if c.apiKey != "" {
		params.Set("apikey", c.apiKey)
	}
	return params
}

func (c *HistoryClient) get(ctx context.Context, reqURL string, out any) error {
	ctx, cancel := context.WithTimeout(ctx, historyTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return errors.New("failed to build weather history request")
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return fmt.Errorf("failed to call weather history api: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return &service.WeatherHistoryStatusError{Status: resp.StatusCode, RetryAfter: retryAfter(resp.Header.Get("Retry-After"), c.now())}
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, historyMaxBody+1))
	if err != nil {
		return fmt.Errorf("failed to read weather history response: %w", err)
	}
	if len(raw) > historyMaxBody {
		return errors.New("failed to read weather history response: body too large")
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("failed to decode weather history response: %w", err)
	}
	return nil
}

func retryAfter(header string, now time.Time) time.Time {
	if header == "" {
		return time.Time{}
	}
	if secs, err := strconv.Atoi(header); err == nil && secs >= 0 {
		return now.Add(time.Duration(secs) * time.Second)
	}
	if at, err := http.ParseTime(header); err == nil {
		return at
	}
	return time.Time{}
}

func historyZone(name string) (*time.Location, error) {
	if !clock.Valid(name) {
		return nil, fmt.Errorf("failed to decode weather history response: unusable timezone %q", name)
	}
	return clock.Resolve(name), nil
}

func decodeHistory(body historyResponse, req service.WeatherHistoryRequest) (service.WeatherHistoryResponse, error) {
	zone, err := historyZone(body.Timezone)
	if err != nil {
		return service.WeatherHistoryResponse{}, err
	}
	u := body.DailyUnits
	if u.TempMin != "°C" || u.TempMax != "°C" || u.Precip != "mm" || u.Code != "wmo code" || u.DateTime != "iso8601" {
		return service.WeatherHistoryResponse{}, errors.New("failed to decode weather history response: unexpected units")
	}
	d := body.Daily
	n := len(d.Time)
	if len(d.TempMin) != n || len(d.TempMax) != n || len(d.Precip) != n || len(d.Code) != n {
		return service.WeatherHistoryResponse{}, errors.New("failed to decode weather history response: daily arrays differ in length")
	}
	days := make(map[time.Time]service.WeatherHistoryReading, n)
	for i, raw := range d.Time {
		day, err := time.Parse(time.DateOnly, raw)
		if err != nil {
			return service.WeatherHistoryResponse{}, fmt.Errorf("failed to decode weather history response: invalid date %q", raw)
		}
		if day.Before(req.From) || day.After(req.Through) {
			return service.WeatherHistoryResponse{}, fmt.Errorf("failed to decode weather history response: unrequested date %s", raw)
		}
		if _, dup := days[day]; dup {
			return service.WeatherHistoryResponse{}, fmt.Errorf("failed to decode weather history response: duplicate date %s", raw)
		}
		reading := service.WeatherHistoryReading{TempMinC: d.TempMin[i], TempMaxC: d.TempMax[i], PrecipitationMM: d.Precip[i]}
		if c := d.Code[i]; c != nil && *c == float64(int(*c)) {
			code := int(*c)
			reading.WeatherCode = &code
		}
		days[day] = reading
	}
	return service.WeatherHistoryResponse{Zone: zone, Days: days}, nil
}
