package gothreadstest_test

import (
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"

	"gothreads/internal/gothreadstest"
)

func TestUnitQueryLog_RecordsSqlcNames(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		sql  []string
		want []string
	}{
		{name: "sqlc statement", sql: []string{"-- name: ListOutfits :many\nSELECT 1"}, want: []string{"ListOutfits"}},
		{name: "role switch is ignored", sql: []string{"SET ROLE gothreads_app_user"}, want: []string{}},
		{name: "rls context is ignored", sql: []string{"SELECT set_config('app.current_user_id', $1, false)"}, want: []string{}},
		{
			name: "keeps order",
			sql:  []string{"-- name: ListOutfits :many\nSELECT 1", "-- name: ListOutfitTags :many\nSELECT 2"},
			want: []string{"ListOutfits", "ListOutfitTags"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			log := &gothreadstest.QueryLog{}

			for _, sql := range tt.sql {
				log.TraceQueryStart(t.Context(), nil, pgx.TraceQueryStartData{SQL: sql})
			}

			assert.Equal(t, tt.want, log.Names())
		})
	}
}

func TestUnitQueryLog_Reset(t *testing.T) {
	t.Parallel()
	log := &gothreadstest.QueryLog{}
	log.TraceQueryStart(t.Context(), nil, pgx.TraceQueryStartData{SQL: "-- name: ListOutfits :many\nSELECT 1"})

	log.Reset()

	assert.Empty(t, log.Names())
}
