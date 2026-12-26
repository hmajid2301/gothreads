package achievements_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/clock"
	"gothreads/internal/service/achievements"
	"gothreads/internal/service/achievements/mocks"
)

func TestUnitServiceSweep(t *testing.T) {
	t.Parallel()

	boots := id(1)
	now := time.Date(2026, 12, 26, 1, 0, 0, 0, time.UTC)
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	require.NoError(t, err)
	loaded := achievements.Snapshot{Items: items(item(boots, 1)), Wears: wears(w(boots, "2026-12-20"))}

	tests := []struct {
		name      string
		zone      *time.Location
		rules     []achievements.Rule
		loadErr   error
		want      achievements.RecordInput
		wantError string
	}{
		{
			name:  "records every rule's awards with the backfill cutoff in the user's zone",
			zone:  tokyo,
			rules: []achievements.Rule{rule(t, achievements.KindFirstWear), rule(t, achievements.KindCenturion)},
			want: achievements.RecordInput{
				Awards:     []achievements.Award{{Kind: achievements.KindFirstWear, RefKey: boots.String(), ItemID: boots, EarnedOn: day("2026-12-20")}},
				Kinds:      []achievements.Kind{achievements.KindFirstWear, achievements.KindCenturion},
				SeenBefore: day("2026-12-20"),
			},
		},
		{
			name:      "rejects an award of another kind",
			zone:      time.UTC,
			rules:     []achievements.Rule{stubRule{kind: "a", award: achievements.Award{Kind: "b", EarnedOn: today}}},
			wantError: `rule a returned kind "b"`,
		},
		{
			name:      "rejects an award without a date",
			zone:      time.UTC,
			rules:     []achievements.Rule{stubRule{kind: "a", award: achievements.Award{Kind: "a"}}},
			wantError: "earned_on is required",
		},
		{
			name:      "load failure",
			zone:      time.UTC,
			loadErr:   errors.New("boom"),
			wantError: "failed to load achievements snapshot",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			store := mocks.NewMockStore(t)
			store.EXPECT().LoadSnapshot(mock.Anything).Return(loaded, tt.loadErr)
			if tt.wantError == "" {
				store.EXPECT().Record(mock.Anything, tt.want).Return(1, nil)
			}
			svc := achievements.NewService(achievements.NewServiceInput{Store: store, Rules: tt.rules}).WithNow(func() time.Time { return now })

			n, err := svc.Sweep(clock.WithLocation(t.Context(), tt.zone))

			if tt.wantError != "" {
				require.ErrorContains(t, err, tt.wantError)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, 1, n)
		})
	}
}

func TestUnitServiceProgress(t *testing.T) {
	t.Parallel()

	boots := id(1)
	store := mocks.NewMockStore(t)
	store.EXPECT().LoadSnapshot(mock.Anything).Return(achievements.Snapshot{Items: items(named(boots, "Boots", 64))}, nil)
	svc := achievements.NewService(achievements.NewServiceInput{Store: store, Rules: []achievements.Rule{rule(t, achievements.KindCenturion), rule(t, achievements.KindFirstWear)}})

	got, err := svc.Progress(t.Context())

	require.NoError(t, err)
	assert.Equal(t, []achievements.Progress{{Kind: achievements.KindCenturion, ItemID: boots, Label: "Boots", Current: 64, Target: 100}}, got)
}

type stubRule struct {
	kind  achievements.Kind
	award achievements.Award
}

func (r stubRule) Kind() achievements.Kind { return r.kind }

func (r stubRule) Evaluate(context.Context, achievements.Snapshot) ([]achievements.Award, error) {
	return []achievements.Award{r.award}, nil
}

func (r stubRule) Progress(context.Context, achievements.Snapshot) []achievements.Progress {
	return nil
}
