package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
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
	weatherLongCooldown   = 24 * time.Hour
	weatherSlotHorizon    = 10 * time.Minute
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
	JobID      int64
	Interval   time.Duration
	DailyLimit int
	Horizon    time.Duration
}

type WeatherSlot struct {
	At      time.Time
	Granted bool
	Held    bool
}

type WeatherArchiveAttempt struct {
	BucketStart time.Time
	Selector    string
}

type WeatherSave struct {
	Generation uuid.UUID
	DailyDay   time.Time
	Window     WeatherWindow
	Rows       []RecordedWeather
}

type WeatherSaveResult struct {
	Inserted        int
	AlreadyRecorded int
	Stale           int
}

type WeatherHistoryStore interface {
	ImportRunning(ctx context.Context) (bool, error)
	WeatherHome(ctx context.Context) (WeatherHome, error)
	FillWeatherTimezone(ctx context.Context, in WeatherZoneFill) (bool, error)
	WeatherTrips(ctx context.Context, window WeatherWindow) ([]WeatherTripSpan, error)
	MissingWeatherBuckets(ctx context.Context, scan WeatherBucketScan) ([]time.Time, error)
	MissingWeatherDays(ctx context.Context, window WeatherWindow) ([]time.Time, error)
	RecordedWeatherDays(ctx context.Context, window WeatherWindow) ([]time.Time, error)
	RecentArchiveAttempts(ctx context.Context, window WeatherWindow) ([]WeatherArchiveAttempt, error)
	RecordArchiveAttempt(ctx context.Context, attempt WeatherArchiveAttempt) error
	ReserveWeatherSlot(ctx context.Context, in WeatherReservation) (WeatherSlot, error)
	CooldownWeather(ctx context.Context, until time.Time) (bool, error)
	SaveWeather(ctx context.Context, in WeatherSave) (WeatherSaveResult, error)
}

type WeatherHistoryEvent struct {
	Name   string
	Source string
	Count  int
}

type WeatherBacklog struct {
	Tick              time.Time
	OldestMissingDays int
}

type WeatherHistoryRecorder interface {
	RecordWeatherHistory(ctx context.Context, event WeatherHistoryEvent)
	RecordWeatherBacklog(ctx context.Context, backlog WeatherBacklog)
}

type WeatherHistoryConfig struct {
	Enabled     bool
	MinInterval time.Duration
	DailyLimit  int
	Secret      []byte
}

func (c WeatherHistoryConfig) budget() (time.Duration, int) {
	interval, limit := c.MinInterval, c.DailyLimit
	if interval <= 0 {
		interval = WeatherHistoryMinInterval
	}
	if limit <= 0 {
		limit = WeatherHistoryDailyLimit
	}
	return interval, limit
}

type NewWeatherHistoryServiceInput struct {
	Logger   *slog.Logger
	Store    WeatherHistoryStore
	Provider WeatherHistoryProvider
	Recorder WeatherHistoryRecorder
	Config   WeatherHistoryConfig
	Now      func() time.Time
	Jitter   func(max time.Duration) time.Duration
}

type WeatherHistoryService struct {
	logger   *slog.Logger
	store    WeatherHistoryStore
	provider WeatherHistoryProvider
	recorder WeatherHistoryRecorder
	config   WeatherHistoryConfig
	now      func() time.Time
	jitter   func(max time.Duration) time.Duration
}

func NewWeatherHistoryService(in NewWeatherHistoryServiceInput) *WeatherHistoryService {
	if in.Now == nil {
		in.Now = time.Now
	}
	if in.Jitter == nil {
		in.Jitter = func(limit time.Duration) time.Duration { return time.Duration(rand.Int64N(int64(limit) + 1)) }
	}
	return &WeatherHistoryService{
		logger: in.Logger, store: in.Store, provider: in.Provider, recorder: in.Recorder,
		config: in.Config, now: in.Now, jitter: in.Jitter,
	}
}

func (s *WeatherHistoryService) Enabled() bool { return s.config.Enabled }

type WeatherPlanInput struct {
	Tick time.Time
	From time.Time
}

type WeatherGroup struct {
	Daily       bool
	BucketStart time.Time
	From        time.Time
	Through     time.Time
	Source      WeatherSource
	Selector    string
}

type WeatherPlan struct {
	Skipped  bool
	DailyDay time.Time
	Groups   []WeatherGroup
	Next     time.Time
}

func (s *WeatherHistoryService) Plan(ctx context.Context, in WeatherPlanInput) (WeatherPlan, error) {
	home, skip, err := s.eligibleHome(ctx)
	if err != nil {
		return WeatherPlan{}, err
	}
	if skip {
		s.record(ctx, WeatherHistoryEvent{Name: "users_skipped", Count: 1})
		return WeatherPlan{Skipped: true}, nil
	}
	zone, err := s.homeZone(ctx, home)
	if err != nil {
		return WeatherPlan{}, err
	}
	today := clock.TodayAt(in.Tick, zone)
	dailyDay := WeatherDailyDay(in.Tick, zone)
	plan := WeatherPlan{DailyDay: dailyDay}
	s.record(ctx, WeatherHistoryEvent{Name: "users_discovered", Count: 1})

	daily := WeatherWindow{From: dailyDay.AddDate(0, 0, -weatherCatchUpDays), Through: dailyDay}
	through := daily.From.AddDate(0, 0, -1)
	from := latest(in.From, WeatherHistoryFloor)
	var starts []time.Time
	if !from.After(through) {
		if starts, err = s.store.MissingWeatherBuckets(ctx, WeatherBucketScan{From: from, Through: through, PageSize: weatherBucketPage}); err != nil {
			return WeatherPlan{}, err
		}
	}
	first := in.From.IsZero()
	if !first && len(starts) == 0 {
		return plan, nil
	}
	tripsFrom := daily.From
	if len(starts) > 0 {
		tripsFrom = starts[0]
	}
	trips, err := s.store.WeatherTrips(ctx, WeatherWindow{From: tripsFrom, Through: dailyDay})
	if err != nil {
		return WeatherPlan{}, err
	}
	grouper := weatherGrouper{home: home, trips: trips, today: today, dailyDay: dailyDay, secret: s.config.Secret}

	if first {
		days, err := s.unrecordedDays(ctx, daily)
		if err != nil {
			return WeatherPlan{}, err
		}
		groups, _ := grouper.group(days)
		for _, g := range groups {
			plan.Groups = append(plan.Groups, WeatherGroup{Daily: true, From: daily.From, Through: daily.Through, Source: g.key.source, Selector: g.key.selector})
		}
	}
	if len(starts) == 0 {
		s.recordBacklog(ctx, in.Tick, today, nil)
		return plan, nil
	}
	if plan.Groups, err = s.planBuckets(ctx, planBucketsInput{plan: plan.Groups, starts: starts, through: through, grouper: grouper, first: first, tick: in.Tick}); err != nil {
		return WeatherPlan{}, err
	}
	if len(starts) == weatherBucketPage {
		plan.Next = WeatherBucketEnd(starts[len(starts)-1]).AddDate(0, 0, 1)
	}
	return plan, nil
}

type planBucketsInput struct {
	plan    []WeatherGroup
	starts  []time.Time
	through time.Time
	grouper weatherGrouper
	first   bool
	tick    time.Time
}

func (s *WeatherHistoryService) planBuckets(ctx context.Context, in planBucketsInput) ([]WeatherGroup, error) {
	last := in.starts[len(in.starts)-1]
	days, err := s.store.MissingWeatherDays(ctx, WeatherWindow{From: in.starts[0], Through: earliest(WeatherBucketEnd(last), in.through)})
	if err != nil {
		return nil, err
	}
	if in.first {
		s.recordBacklog(ctx, in.tick, in.grouper.today, days)
	}
	attempts, err := s.store.RecentArchiveAttempts(ctx, WeatherWindow{From: in.starts[0], Through: last})
	if err != nil {
		return nil, err
	}
	in.grouper.splitBuckets = true
	groups, _ := in.grouper.group(days)
	plan := in.plan
	recent := 0
	for _, g := range groups {
		start := WeatherBucketStart(g.days[0].day)
		if g.key.source == WeatherArchive && attempted(attempts, WeatherArchiveAttempt{BucketStart: start, Selector: g.key.selector}) {
			recent++
			continue
		}
		plan = append(plan, WeatherGroup{
			BucketStart: start, From: start, Through: earliest(WeatherBucketEnd(start), in.through),
			Source: g.key.source, Selector: g.key.selector,
		})
	}
	s.record(ctx, WeatherHistoryEvent{Name: "archive_recently_attempted", Source: string(WeatherArchive), Count: recent})
	return plan, nil
}

func (s *WeatherHistoryService) recordBacklog(ctx context.Context, tick, today time.Time, missing []time.Time) {
	if s.recorder == nil {
		return
	}
	age := 0
	if len(missing) > 0 {
		age = int(today.Sub(missing[0]).Hours() / 24)
	}
	s.recorder.RecordWeatherBacklog(ctx, WeatherBacklog{Tick: tick, OldestMissingDays: age})
}

type weatherDay struct {
	day time.Time
	loc WeatherLocation
}

type weatherGroupKey struct {
	source   WeatherSource
	selector string
}

type weatherDayGroup struct {
	key  weatherGroupKey
	loc  WeatherLocation
	days []weatherDay
}

type weatherGrouper struct {
	home     WeatherHome
	trips    []WeatherTripSpan
	today    time.Time
	dailyDay time.Time
	secret   []byte

	splitBuckets bool
}

func (g weatherGrouper) group(days []time.Time) ([]weatherDayGroup, int) {
	var groups []weatherDayGroup
	unresolved := 0
	for _, day := range days {
		if day.Before(WeatherHistoryFloor) || !day.Before(g.today) {
			continue
		}
		loc, ok := ResolveWeatherLocation(WeatherResolveInput{Home: g.home, Trips: g.trips, Day: day, DailyDay: g.dailyDay})
		if !ok {
			unresolved++
			continue
		}
		key := weatherGroupKey{source: WeatherSourceFor(day, g.today), selector: weatherSelector(g.secret, g.home.Generation, loc)}
		bucket := WeatherBucketStart(day)
		i := slices.IndexFunc(groups, func(x weatherDayGroup) bool {
			return x.key == key && (!g.splitBuckets || WeatherBucketStart(x.days[0].day).Equal(bucket))
		})
		if i < 0 {
			groups = append(groups, weatherDayGroup{key: key, loc: loc})
			i = len(groups) - 1
		}
		groups[i].days = append(groups[i].days, weatherDay{day: day, loc: loc})
	}
	return groups, unresolved
}

func attempted(attempts []WeatherArchiveAttempt, a WeatherArchiveAttempt) bool {
	return slices.ContainsFunc(attempts, func(x WeatherArchiveAttempt) bool {
		return x.Selector == a.Selector && x.BucketStart.Equal(a.BucketStart)
	})
}

func weatherSelector(secret []byte, generation uuid.UUID, loc WeatherLocation) string {
	mac := hmac.New(sha256.New, secret)
	_, _ = fmt.Fprintf(mac, "%s|%v|%v|%s", generation, loc.Latitude, loc.Longitude, loc.Name)
	return hex.EncodeToString(mac.Sum(nil))[:32]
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
		return nil, s.providerError(ctx, providerErrorInput{err: err, timezone: true})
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

func (s *WeatherHistoryService) unrecordedDays(ctx context.Context, window WeatherWindow) ([]time.Time, error) {
	recorded, err := s.store.RecordedWeatherDays(ctx, window)
	if err != nil {
		return nil, err
	}
	var days []time.Time
	for day := window.From; !day.After(window.Through); day = day.AddDate(0, 0, 1) {
		if !slices.ContainsFunc(recorded, day.Equal) {
			days = append(days, day)
		}
	}
	return days, nil
}

type WeatherFetchInput struct {
	DailyDay time.Time
	Daily    bool
	Window   WeatherWindow
	Source   WeatherSource
	Selector string
}

type WeatherFetchResult struct {
	Candidates      int
	Filled          int
	Missing         int
	AlreadyRecorded int
	Requested       bool
}

func (s *WeatherHistoryService) Fetch(ctx context.Context, in WeatherFetchInput) (WeatherFetchResult, error) {
	var res WeatherFetchResult
	home, skip, err := s.eligibleHome(ctx)
	if err != nil || skip {
		return res, err
	}
	attempt := WeatherArchiveAttempt{BucketStart: WeatherBucketStart(in.Window.From), Selector: in.Selector}
	if in.Source == WeatherArchive {
		attempts, err := s.store.RecentArchiveAttempts(ctx, WeatherWindow{From: attempt.BucketStart, Through: attempt.BucketStart})
		if err != nil || attempted(attempts, attempt) {
			return res, err
		}
	}
	var days []time.Time
	if in.Daily {
		days, err = s.unrecordedDays(ctx, in.Window)
	} else {
		days, err = s.store.MissingWeatherDays(ctx, in.Window)
	}
	if err != nil || len(days) == 0 {
		return res, err
	}
	trips, err := s.store.WeatherTrips(ctx, in.Window)
	if err != nil {
		return res, err
	}
	grouper := weatherGrouper{home: home, trips: trips, today: clock.TodayAt(s.now(), clock.Resolve(home.Timezone)), dailyDay: in.DailyDay, secret: s.config.Secret}
	groups, _ := grouper.group(days)
	i := slices.IndexFunc(groups, func(g weatherDayGroup) bool {
		return g.key == weatherGroupKey{source: in.Source, selector: in.Selector}
	})
	if i < 0 {
		return res, nil
	}
	group := groups[i]
	res.Candidates = len(group.days)
	s.record(ctx, WeatherHistoryEvent{Name: "candidate_dates", Source: string(in.Source), Count: res.Candidates})

	if err := s.reserve(ctx); err != nil {
		return res, err
	}
	res.Requested = true
	resp, err := s.provider.History(ctx, WeatherHistoryRequest{
		Latitude: group.loc.Latitude, Longitude: group.loc.Longitude, Source: in.Source,
		From: group.days[0].day, Through: group.days[len(group.days)-1].day,
	})
	s.recordRequest(ctx, string(in.Source), err)
	if err != nil {
		err = s.providerError(ctx, providerErrorInput{err: err})
		return res, s.settleFailure(ctx, settleFailureInput{err: err, source: in.Source, attempt: attempt})
	}
	if err := s.saveGroup(ctx, saveGroupInput{res: &res, group: group, resp: resp, home: home, in: in}); err != nil {
		return res, err
	}
	if in.Source == WeatherArchive {
		if err := s.store.RecordArchiveAttempt(ctx, attempt); err != nil {
			return res, err
		}
	}
	return res, nil
}

type saveGroupInput struct {
	res   *WeatherFetchResult
	group weatherDayGroup
	resp  WeatherHistoryResponse
	home  WeatherHome
	in    WeatherFetchInput
}

func (s *WeatherHistoryService) saveGroup(ctx context.Context, g saveGroupInput) error {
	source := g.in.Source
	today := clock.TodayAt(s.now(), g.resp.Zone)
	rows := make([]RecordedWeather, 0, len(g.group.days))
	for _, d := range g.group.days {
		reading, ok := g.resp.Days[d.day]
		finished := d.day.Before(today) && (source != WeatherArchive || WeatherSourceFor(d.day, today) == WeatherArchive)
		if !ok || !finished || !reading.complete() {
			g.res.Missing++
			continue
		}
		rows = append(rows, RecordedWeather{
			UserID: identity.GetFromContext(ctx).UserID, Day: d.day, TempMinC: *reading.TempMinC, TempMaxC: *reading.TempMaxC,
			PrecipitationMM: *reading.PrecipitationMM, WeatherCode: int16(*reading.WeatherCode),
			Latitude: d.loc.Latitude, Longitude: d.loc.Longitude, Timezone: g.resp.Zone.String(),
			LocationName: d.loc.Name, LocationBasis: d.loc.Basis, Source: source,
		})
	}
	if len(rows) > 0 {
		saved, err := s.store.SaveWeather(ctx, WeatherSave{Generation: g.home.Generation, DailyDay: g.in.DailyDay, Window: g.in.Window, Rows: rows})
		if err != nil {
			return err
		}
		g.res.Filled, g.res.AlreadyRecorded = saved.Inserted, saved.AlreadyRecorded
		g.res.Missing += saved.Stale
	}
	s.record(ctx, WeatherHistoryEvent{Name: "filled_dates", Source: string(source), Count: g.res.Filled})
	s.record(ctx, WeatherHistoryEvent{Name: "missing_dates", Source: string(source), Count: g.res.Missing})
	s.record(ctx, WeatherHistoryEvent{Name: "already_recorded_dates", Source: string(source), Count: g.res.AlreadyRecorded})
	return nil
}

type settleFailureInput struct {
	err     error
	source  WeatherSource
	attempt WeatherArchiveAttempt
}

func (s *WeatherHistoryService) settleFailure(ctx context.Context, in settleFailureInput) error {
	var deferErr *WeatherDeferError
	if errors.As(in.err, &deferErr) {
		return in.err
	}
	permanent := errors.Is(in.err, ErrJobPermanent)
	if !permanent && willRetry(ctx) {
		return in.err
	}
	if !permanent {
		s.record(ctx, WeatherHistoryEvent{Name: "exhausted_batches", Source: string(in.source), Count: 1})
	}
	if in.source == WeatherArchive {
		if err := s.store.RecordArchiveAttempt(ctx, in.attempt); err != nil {
			return errors.Join(in.err, err)
		}
	}
	return in.err
}

func (s *WeatherHistoryService) reserve(ctx context.Context) error {
	interval, limit := s.config.budget()
	slot, err := s.store.ReserveWeatherSlot(ctx, WeatherReservation{JobID: JobID(ctx), Interval: interval, DailyLimit: limit, Horizon: weatherSlotHorizon})
	if err != nil {
		return err
	}
	if slot.Granted {
		return nil
	}
	s.record(ctx, WeatherHistoryEvent{Name: "quota_deferrals", Count: 1})
	until := slot.At
	if !slot.Held {
		until = until.Add(s.jitter(weatherSlotHorizon))
	}
	return &WeatherDeferError{Until: until}
}

type providerErrorInput struct {
	err      error
	timezone bool
}

func (s *WeatherHistoryService) providerError(ctx context.Context, in providerErrorInput) error {
	var status *WeatherHistoryStatusError
	if !errors.As(in.err, &status) {
		return in.err
	}
	now := s.now()
	switch {
	case status.Status == http.StatusTooManyRequests:
		until := earliest(latest(status.RetryAfter, now.Add(weatherCooldown)), now.Add(weatherLongCooldown))
		if _, err := s.store.CooldownWeather(ctx, until); err != nil {
			return errors.Join(in.err, err)
		}
		return &WeatherDeferError{Until: until}
	case status.Status == http.StatusUnauthorized || status.Status == http.StatusForbidden || (in.timezone && status.Status >= 400 && status.Status < 500):
		extended, err := s.store.CooldownWeather(ctx, now.Add(weatherLongCooldown))
		if err != nil {
			return errors.Join(in.err, err)
		}
		if extended {
			s.logger.ErrorContext(ctx, "weather history provider rejected the configuration; pausing history lookups",
				slog.Int("status", status.Status), slog.Duration("pause", weatherLongCooldown))
		}
		return fmt.Errorf("%w: %w", ErrJobPermanent, in.err)
	case status.Status >= 400 && status.Status < 500:
		s.logger.ErrorContext(ctx, "weather history provider rejected request", slog.Int("status", status.Status))
		return fmt.Errorf("%w: %w", ErrJobPermanent, in.err)
	default:
		return in.err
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

func latest(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}
