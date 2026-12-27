package clock

import (
	"context"
	"sync"
	"time"
	// The container image ships no zoneinfo, so embed it.
	_ "time/tzdata"
)

const CookieName = "tz"

type (
	contextKey struct{}
	nowKey     struct{}
)

type zone struct {
	once    sync.Once
	resolve func() *time.Location
	loc     *time.Location
}

func WithLocation(ctx context.Context, loc *time.Location) context.Context {
	return WithResolver(ctx, func() *time.Location { return loc })
}

// WithResolver defers the lookup until something asks for today, so requests that never do skip it.
func WithResolver(ctx context.Context, resolve func() *time.Location) context.Context {
	return context.WithValue(ctx, contextKey{}, &zone{resolve: resolve})
}

func Location(ctx context.Context) *time.Location {
	z, ok := ctx.Value(contextKey{}).(*zone)
	if !ok {
		return time.UTC
	}
	z.once.Do(func() { z.loc = z.resolve() })
	if z.loc == nil {
		return time.UTC
	}
	return z.loc
}

func Resolve(names ...string) *time.Location {
	for _, name := range names {
		if loc, ok := load(name); ok {
			return loc
		}
	}
	return time.UTC
}

func Valid(name string) bool {
	_, ok := load(name)
	return ok
}

func WithNow(ctx context.Context, now time.Time) context.Context {
	return context.WithValue(ctx, nowKey{}, now)
}

func Now(ctx context.Context) time.Time {
	if now, ok := ctx.Value(nowKey{}).(time.Time); ok {
		return now
	}
	return time.Now()
}

func Today(ctx context.Context) time.Time {
	return TodayAt(Now(ctx), Location(ctx))
}

// TodayAt returns the calendar day in loc as midnight UTC, the form DATE columns are compared in.
func TodayAt(now time.Time, loc *time.Location) time.Time {
	y, m, d := now.In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func load(name string) (*time.Location, bool) {
	if name == "" || name == "Local" {
		return nil, false
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, false
	}
	return loc, true
}
