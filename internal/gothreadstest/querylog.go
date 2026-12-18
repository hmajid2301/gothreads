package gothreadstest

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const sqlcNamePrefix = "-- name: "

type QueryLog struct {
	mu    sync.Mutex
	names []string
}

func (l *QueryLog) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	rest, ok := strings.CutPrefix(data.SQL, sqlcNamePrefix)
	if !ok {
		return ctx
	}
	name, _, _ := strings.Cut(rest, " ")
	l.mu.Lock()
	defer l.mu.Unlock()
	l.names = append(l.names, name)
	return ctx
}

func (l *QueryLog) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (l *QueryLog) Reset() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.names = nil
}

func (l *QueryLog) Names() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]string, len(l.names))
	copy(out, l.names)
	return out
}

func NewDBWithQueryLog(t *testing.T) (*pgxpool.Pool, *QueryLog) {
	t.Helper()
	log := &QueryLog{}
	return newDB(t, log), log
}
