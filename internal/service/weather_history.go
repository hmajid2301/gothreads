package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/gofrs/uuid/v5"

	"gothreads/internal/clock"
	"gothreads/internal/identity"
)

const (
	WeatherHistorySweepJobKind = "weather_history_sweep"
	WeatherHistoryUserJobKind  = "weather_history_user"
	WeatherHistoryFetchJobKind = "weather_history_fetch"
	WeatherHistoryQueue        = "weather_history"

	WeatherHistoryMinInterval = 5 * time.Second
	WeatherHistoryDailyLimit  = 2000

	weatherBucketDays     = 14
	weatherBucketPage     = 16
	weatherArchiveLagDays = 6
	weatherCatchUpDays    = 2
	weatherCooldown       = 15 * time.Minute
)

var WeatherHistoryFloor = time.Date(1940, 1, 1, 0, 0, 0, 0, time.UTC)

type WeatherHome struct {
	Generation uuid.UUID
	Name       string
	Timezone   string
	Latitude   *float64
	Longitude  *float64
}

func (h WeatherHome) Valid() bool {
	return h.Name != "" && validWeatherCoords(h.Latitude, h.Longitude)
}

type WeatherTripSpan struct {
	From      time.Time
	Through   time.Time
	Name      string
	Latitude  *float64
	Longitude *float64
}

type WeatherLocation struct {
	Latitude  float64
	Longitude float64
	Name      string
	Basis     WeatherLocationBasis
}

type WeatherResolveInput struct {
	Home     WeatherHome
	Trips    []WeatherTripSpan
	Day      time.Time
	DailyDay time.Time
}

func ResolveWeatherLocation(in WeatherResolveInput) (WeatherLocation, bool) {
	var matches []WeatherTripSpan
	for _, trip := range in.Trips {
		if !in.Day.Before(trip.From) && !in.Day.After(trip.Through) {
			matches = append(matches, trip)
		}
	}
	switch {
	case len(matches) > 1:
		return WeatherLocation{}, false
	case len(matches) == 1:
		trip := matches[0]
		if !validWeatherCoords(trip.Latitude, trip.Longitude) {
			return WeatherLocation{}, false
		}
		return WeatherLocation{Latitude: *trip.Latitude, Longitude: *trip.Longitude, Name: trip.Name, Basis: WeatherTrip}, true
	case !in.Home.Valid():
		return WeatherLocation{}, false
	}
	basis := WeatherHomeAssumed
	if in.Day.Equal(in.DailyDay) {
		basis = WeatherHomeDaily
	}
	return WeatherLocation{Latitude: *in.Home.Latitude, Longitude: *in.Home.Longitude, Name: in.Home.Name, Basis: basis}, true
}

func (w RecordedWeather) Matches(loc WeatherLocation) bool {
	return w.Latitude == loc.Latitude && w.Longitude == loc.Longitude && w.LocationName == loc.Name && w.LocationBasis == loc.Basis
}

func validWeatherCoords(lat, lon *float64) bool {
	return lat != nil && lon != nil && *lat >= -90 && *lat <= 90 && *lon >= -180 && *lon <= 180
}

func WeatherDailyDay(tick time.Time, zone *time.Location) time.Time {
	return clock.TodayAt(tick, zone).AddDate(0, 0, -1)
}

func WeatherBucketStart(day time.Time) time.Time {
	days := int(day.Sub(WeatherHistoryFloor).Hours() / 24)
	return WeatherHistoryFloor.AddDate(0, 0, days/weatherBucketDays*weatherBucketDays)
}

func WeatherBucketEnd(start time.Time) time.Time {
	return start.AddDate(0, 0, weatherBucketDays-1)
}

func WeatherSourceFor(day, today time.Time) WeatherSource {
	if !day.After(today.AddDate(0, 0, -weatherArchiveLagDays)) {
		return WeatherArchive
	}
	return WeatherPastForecast
}

type WeatherHistoryReading struct {
	TempMinC        *float64
	TempMaxC        *float64
	PrecipitationMM *float64
	WeatherCode     *int
}

func (r WeatherHistoryReading) complete() bool {
	return r.TempMinC != nil && r.TempMaxC != nil && r.PrecipitationMM != nil && r.WeatherCode != nil &&
		*r.TempMinC <= *r.TempMaxC && *r.PrecipitationMM >= 0 && *r.WeatherCode >= 0 && *r.WeatherCode <= 99
}

type WeatherHistoryRequest struct {
	Latitude  float64
	Longitude float64
	From      time.Time
	Through   time.Time
	Source    WeatherSource
}

type WeatherHistoryResponse struct {
	Zone *time.Location
	Days map[time.Time]WeatherHistoryReading
}

type WeatherCoordinates struct {
	Latitude  float64
	Longitude float64
}

type WeatherHistoryStatusError struct {
	Status     int
	RetryAfter time.Time
}

func (e *WeatherHistoryStatusError) Error() string {
	return fmt.Sprintf("weather history provider returned status %d", e.Status)
}

type WeatherDeferError struct {
	Until time.Time
}

func (e *WeatherDeferError) Error() string {
	return fmt.Sprintf("weather history deferred until %s", e.Until.UTC().Format(time.RFC3339))
}

type WeatherHistoryProvider interface {
	History(ctx context.Context, req WeatherHistoryRequest) (WeatherHistoryResponse, error)
	Timezone(ctx context.Context, at WeatherCoordinates) (*time.Location, error)
}

type WeatherWindow struct {
	From    time.Time
	Through time.Time
}

type WeatherBucketScan struct {
	From     time.Time
	Through  time.Time
	PageSize int
}

type WeatherZoneFill struct {
	Home WeatherHome
	Zone string
}

type WeatherReservation struct {
	Now        time.Time
	Interval   time.Duration
	DailyLimit int
}

type WeatherSave struct {
	Generation uuid.UUID
	DailyDay   time.Time
	Window     WeatherWindow
	Rows       []RecordedWeather
}

type WeatherHistoryStore interface {
	ImportRunning(ctx context.Context) (bool, error)
	WeatherHome(ctx context.Context) (WeatherHome, error)
	FillWeatherTimezone(ctx context.Context, in WeatherZoneFill) (bool, error)
	WeatherTrips(ctx context.Context, window WeatherWindow) ([]WeatherTripSpan, error)
	MissingWeatherBuckets(ctx context.Context, scan WeatherBucketScan) ([]time.Time, error)
	MissingWeatherDays(ctx context.Context, window WeatherWindow) ([]time.Time, error)
	RecordedWeatherDays(ctx context.Context, window WeatherWindow) ([]time.Time, error)
	ReserveWeatherSlot(ctx context.Context, in WeatherReservation) (time.Time, error)
	CooldownWeather(ctx context.Context, until time.Time) error
	SaveWeather(ctx context.Context, in WeatherSave) (int, error)
}

type WeatherHistoryEvent struct {
	Name   string
	Source string
	Count  int
}

type WeatherHistoryRecorder interface {
	RecordWeatherHistory(ctx context.Context, event WeatherHistoryEvent)
}

type WeatherHistoryConfig struct {
	Enabled     bool
	MinInterval time.Duration
	DailyLimit  int
}

func (c WeatherHistoryConfig) budget() (time.Duration, int) {
	limit := WeatherHistoryDailyLimit
	if c.DailyLimit > 0 {
		limit = min(c.DailyLimit, WeatherHistoryDailyLimit)
	}
	return max(c.MinInterval, WeatherHistoryMinInterval), limit
}

type NewWeatherHistoryServiceInput struct {
	Logger   *slog.Logger
	Store    WeatherHistoryStore
	Provider WeatherHistoryProvider
	Recorder WeatherHistoryRecorder
	Config   WeatherHistoryConfig
	Now      func() time.Time
}

type WeatherHistoryService struct {
	logger   *slog.Logger
	store    WeatherHistoryStore
	provider WeatherHistoryProvider
	recorder WeatherHistoryRecorder
	config   WeatherHistoryConfig
	now      func() time.Time
}

func NewWeatherHistoryService(in NewWeatherHistoryServiceInput) *WeatherHistoryService {
	if in.Now == nil {
		in.Now = time.Now
	}
	return &WeatherHistoryService{
		logger: in.Logger, store: in.Store, provider: in.Provider, recorder: in.Recorder,
		config: in.Config, now: in.Now,
	}
}

func (s *WeatherHistoryService) Enabled() bool { return s.config.Enabled }

type WeatherPlanInput struct {
	Tick time.Time
	From time.Time
}

type WeatherBucket struct {
	From     time.Time
	Through  time.Time
	Selector string
	Archive  bool
}

type WeatherPlan struct {
	Skipped  bool
	DailyDay time.Time
	Daily    bool
	Buckets  []WeatherBucket
	Next     time.Time
}

func (s *WeatherHistoryService) Plan(ctx context.Context, in WeatherPlanInput) (WeatherPlan, error) {
	home, skip, err := s.eligibleHome(ctx)
	if err != nil || skip {
		s.record(ctx, WeatherHistoryEvent{Name: "users_skipped", Count: 1})
		return WeatherPlan{Skipped: true}, err
	}
	zone, err := s.homeZone(ctx, home)
	if err != nil {
		return WeatherPlan{}, err
	}
	dailyDay := WeatherDailyDay(in.Tick, zone)
	plan := WeatherPlan{DailyDay: dailyDay, Daily: in.From.IsZero()}
	s.record(ctx, WeatherHistoryEvent{Name: "users_discovered", Count: 1})

	through := dailyDay.AddDate(0, 0, -weatherCatchUpDays-1)
	from := in.From
	if from.Before(WeatherHistoryFloor) {
		from = WeatherHistoryFloor
	}
	if from.After(through) {
		return plan, nil
	}
	starts, err := s.store.MissingWeatherBuckets(ctx, WeatherBucketScan{From: from, Through: through, PageSize: weatherBucketPage})
	if err != nil || len(starts) == 0 {
		return plan, err
	}
	trips, err := s.store.WeatherTrips(ctx, WeatherWindow{From: starts[0], Through: WeatherBucketEnd(starts[len(starts)-1])})
	if err != nil {
		return WeatherPlan{}, err
	}
	archiveBefore := clock.TodayAt(in.Tick, zone).AddDate(0, 0, -weatherArchiveLagDays)
	for _, start := range starts {
		end := WeatherBucketEnd(start)
		plan.Buckets = append(plan.Buckets, WeatherBucket{
			From: start, Through: earliest(end, through), Archive: !end.After(archiveBefore),
			Selector: weatherSelector(home, trips, WeatherWindow{From: start, Through: end}),
		})
	}
	if len(starts) == weatherBucketPage {
		plan.Next = WeatherBucketEnd(starts[len(starts)-1]).AddDate(0, 0, 1)
	}
	return plan, nil
}

func weatherSelector(home WeatherHome, trips []WeatherTripSpan, window WeatherWindow) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%v|%v|%s", *home.Latitude, *home.Longitude, home.Name)
	for _, trip := range trips {
		if trip.Through.Before(window.From) || trip.From.After(window.Through) {
			continue
		}
		_, _ = fmt.Fprintf(h, "|%s|%s|%s", trip.From.Format(time.DateOnly), trip.Through.Format(time.DateOnly), trip.Name)
		if trip.Latitude != nil && trip.Longitude != nil {
			_, _ = fmt.Fprintf(h, "|%v|%v", *trip.Latitude, *trip.Longitude)
		}
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func (s *WeatherHistoryService) eligibleHome(ctx context.Context) (WeatherHome, bool, error) {
	running, err := s.store.ImportRunning(ctx)
	if err != nil {
		return WeatherHome{}, false, err
	}
	if running {
		return WeatherHome{}, true, nil
	}
	home, err := s.store.WeatherHome(ctx)
	if err != nil {
		return WeatherHome{}, false, err
	}
	return home, !home.Valid(), nil
}

func (s *WeatherHistoryService) homeZone(ctx context.Context, home WeatherHome) (*time.Location, error) {
	if clock.Valid(home.Timezone) {
		return clock.Resolve(home.Timezone), nil
	}
	if err := s.reserve(ctx); err != nil {
		return nil, err
	}
	zone, err := s.provider.Timezone(ctx, WeatherCoordinates{Latitude: *home.Latitude, Longitude: *home.Longitude})
	s.recordRequest(ctx, "timezone", err)
	if err != nil {
		return nil, s.providerError(ctx, err)
	}
	filled, err := s.store.FillWeatherTimezone(ctx, WeatherZoneFill{Home: home, Zone: zone.String()})
	if err != nil {
		return nil, err
	}
	if !filled {
		return nil, errors.New("failed to fill home timezone: home location changed")
	}
	return zone, nil
}

type WeatherFetchInput struct {
	DailyDay time.Time
	Daily    bool
	Window   WeatherWindow
}

type WeatherFetchResult struct {
	Candidates int
	Filled     int
	Missing    int
}

type weatherDay struct {
	day time.Time
	loc WeatherLocation
}

type weatherGroupKey struct {
	source    WeatherSource
	latitude  float64
	longitude float64
}

func (s *WeatherHistoryService) Fetch(ctx context.Context, in WeatherFetchInput) (WeatherFetchResult, error) {
	var res WeatherFetchResult
	home, skip, err := s.eligibleHome(ctx)
	if err != nil || skip {
		return res, err
	}
	days, err := s.candidates(ctx, in)
	if err != nil || len(days) == 0 {
		return res, err
	}
	trips, err := s.store.WeatherTrips(ctx, in.Window)
	if err != nil {
		return res, err
	}
	today := clock.TodayAt(s.now(), clock.Resolve(home.Timezone))
	groups := map[weatherGroupKey][]weatherDay{}
	for _, day := range days {
		if day.Before(WeatherHistoryFloor) || !day.Before(today) {
			continue
		}
		res.Candidates++
		loc, ok := ResolveWeatherLocation(WeatherResolveInput{Home: home, Trips: trips, Day: day, DailyDay: in.DailyDay})
		if !ok {
			res.Missing++
			continue
		}
		key := weatherGroupKey{source: WeatherSourceFor(day, today), latitude: loc.Latitude, longitude: loc.Longitude}
		groups[key] = append(groups[key], weatherDay{day: day, loc: loc})
	}
	s.record(ctx, WeatherHistoryEvent{Name: "candidate_dates", Count: res.Candidates})

	keys := make([]weatherGroupKey, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	slices.SortFunc(keys, func(a, b weatherGroupKey) int {
		return groups[a][0].day.Compare(groups[b][0].day)
	})
	for _, key := range keys {
		filled, missing, err := s.fetchGroup(ctx, fetchGroupInput{key: key, days: groups[key], home: home, in: in})
		res.Filled += filled
		res.Missing += missing
		if err != nil {
			return res, err
		}
		s.record(ctx, WeatherHistoryEvent{Name: "filled_dates", Source: string(key.source), Count: filled})
		s.record(ctx, WeatherHistoryEvent{Name: "missing_dates", Source: string(key.source), Count: missing})
	}
	return res, nil
}

func (s *WeatherHistoryService) candidates(ctx context.Context, in WeatherFetchInput) ([]time.Time, error) {
	if !in.Daily {
		return s.store.MissingWeatherDays(ctx, in.Window)
	}
	recorded, err := s.store.RecordedWeatherDays(ctx, in.Window)
	if err != nil {
		return nil, err
	}
	var days []time.Time
	for day := in.Window.From; !day.After(in.Window.Through); day = day.AddDate(0, 0, 1) {
		if !slices.ContainsFunc(recorded, day.Equal) {
			days = append(days, day)
		}
	}
	return days, nil
}

type fetchGroupInput struct {
	key  weatherGroupKey
	days []weatherDay
	home WeatherHome
	in   WeatherFetchInput
}

func (s *WeatherHistoryService) fetchGroup(ctx context.Context, g fetchGroupInput) (filled, missing int, err error) {
	if err := s.reserve(ctx); err != nil {
		return 0, 0, err
	}
	resp, err := s.provider.History(ctx, WeatherHistoryRequest{
		Latitude: g.key.latitude, Longitude: g.key.longitude, Source: g.key.source,
		From: g.days[0].day, Through: g.days[len(g.days)-1].day,
	})
	s.recordRequest(ctx, string(g.key.source), err)
	if err != nil {
		return 0, 0, s.providerError(ctx, err)
	}
	today := clock.TodayAt(s.now(), resp.Zone)
	rows := make([]RecordedWeather, 0, len(g.days))
	for _, d := range g.days {
		reading, ok := resp.Days[d.day]
		finished := d.day.Before(today) && (g.key.source != WeatherArchive || WeatherSourceFor(d.day, today) == WeatherArchive)
		if !ok || !finished || !reading.complete() {
			missing++
			continue
		}
		rows = append(rows, RecordedWeather{
			UserID: identity.GetFromContext(ctx).UserID, Day: d.day, TempMinC: *reading.TempMinC, TempMaxC: *reading.TempMaxC,
			PrecipitationMM: *reading.PrecipitationMM, WeatherCode: int16(*reading.WeatherCode),
			Latitude: d.loc.Latitude, Longitude: d.loc.Longitude, Timezone: resp.Zone.String(),
			LocationName: d.loc.Name, LocationBasis: d.loc.Basis, Source: g.key.source,
		})
	}
	if len(rows) == 0 {
		return 0, missing, nil
	}
	saved, err := s.store.SaveWeather(ctx, WeatherSave{Generation: g.home.Generation, DailyDay: g.in.DailyDay, Window: g.in.Window, Rows: rows})
	if err != nil {
		return 0, missing, err
	}
	return saved, missing + len(rows) - saved, nil
}

func (s *WeatherHistoryService) reserve(ctx context.Context) error {
	interval, limit := s.config.budget()
	next, err := s.store.ReserveWeatherSlot(ctx, WeatherReservation{Now: s.now(), Interval: interval, DailyLimit: limit})
	if err != nil {
		return err
	}
	if !next.IsZero() {
		s.record(ctx, WeatherHistoryEvent{Name: "quota_deferrals", Count: 1})
		return &WeatherDeferError{Until: next}
	}
	return nil
}

func (s *WeatherHistoryService) providerError(ctx context.Context, err error) error {
	var status *WeatherHistoryStatusError
	if !errors.As(err, &status) {
		return err
	}
	switch {
	case status.Status == http.StatusTooManyRequests:
		until := status.RetryAfter
		if until.IsZero() {
			until = s.now().Add(weatherCooldown)
		}
		if cerr := s.store.CooldownWeather(ctx, until); cerr != nil {
			return errors.Join(err, cerr)
		}
		return &WeatherDeferError{Until: until}
	case status.Status >= 400 && status.Status < 500:
		s.logger.ErrorContext(ctx, "weather history provider rejected request", slog.Int("status", status.Status))
		return fmt.Errorf("%w: %w", ErrJobPermanent, err)
	default:
		return err
	}
}

func (s *WeatherHistoryService) recordRequest(ctx context.Context, source string, err error) {
	status := "ok"
	var se *WeatherHistoryStatusError
	switch {
	case errors.As(err, &se):
		status = fmt.Sprintf("%d", se.Status)
	case err != nil:
		status = "error"
	}
	s.record(ctx, WeatherHistoryEvent{Name: fmt.Sprintf("requests_%s", status), Source: source, Count: 1})
}

func (s *WeatherHistoryService) record(ctx context.Context, event WeatherHistoryEvent) {
	if s.recorder != nil && event.Count > 0 {
		s.recorder.RecordWeatherHistory(ctx, event)
	}
}

func earliest(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
