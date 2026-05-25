package service

import (
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

func toPtr[T any](v T) *T { return &v }

func ptrToString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func ptrToInt64(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

func timeFromTimestamptz(ts pgtype.Timestamptz) time.Time {
	if !ts.Valid {
		return time.Time{}
	}
	return ts.Time
}
