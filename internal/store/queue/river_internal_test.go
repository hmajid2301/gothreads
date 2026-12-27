package queue

import (
	"testing"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUnitInsertParams(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		input   EnqueueInput
		want    river.UniqueOpts
		wantErr bool
	}{
		{
			name:  "no dedup key is not unique",
			input: EnqueueInput{Kind: "k", Options: EnqueueOptions{UniquePeriod: time.Hour}},
			want:  river.UniqueOpts{},
		},
		{
			name:  "dedup key is unique by args",
			input: EnqueueInput{Kind: "k", DedupKey: "d"},
			want:  river.UniqueOpts{ByArgs: true},
		},
		{
			name:  "dedup key with period is unique by args and period",
			input: EnqueueInput{Kind: "k", DedupKey: "d", Options: EnqueueOptions{UniquePeriod: 24 * time.Hour, UniqueByQueue: true}},
			want:  river.UniqueOpts{ByArgs: true, ByPeriod: 24 * time.Hour, ByQueue: true},
		},
		{
			name:  "explicit unique states",
			input: EnqueueInput{Kind: "k", DedupKey: "d", Options: EnqueueOptions{UniqueStates: []rivertype.JobState{rivertype.JobStateCompleted, rivertype.JobStateDiscarded}}},
			want:  river.UniqueOpts{ByArgs: true, ByState: []rivertype.JobState{rivertype.JobStateCompleted, rivertype.JobStateDiscarded}},
		},
		{
			name:    "missing kind",
			input:   EnqueueInput{},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			args, opts, err := InsertParams(tt.input)

			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.input.Kind, args.JobKind)
			assert.Equal(t, tt.input.DedupKey, args.DedupKey)
			assert.Equal(t, tt.want, opts.UniqueOpts)
		})
	}
}
