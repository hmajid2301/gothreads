package jobpayloads_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/jobpayloads"
)

func TestUnitOutfitSuggestJob_AllTags(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		raw   string
		want  []string
		brief string
	}{
		{name: "old payload with occasion", raw: `{"job_id":"0193f6a0-0000-7000-8000-000000000000","occasion":"Date Night"}`, want: []string{"Date Night"}},
		{name: "new payload with tags", raw: `{"job_id":"0193f6a0-0000-7000-8000-000000000000","tags":["work","rainy"]}`, want: []string{"work", "rainy"}},
		{name: "neither", raw: `{"job_id":"0193f6a0-0000-7000-8000-000000000000"}`, want: nil},
		{name: "job with brief", raw: `{"job_id":"0193f6a0-0000-7000-8000-000000000000","brief":"Rainy dinner"}`, brief: "Rainy dinner"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var job jobpayloads.OutfitSuggestJob
			require.NoError(t, json.Unmarshal([]byte(tt.raw), &job))
			assert.Equal(t, tt.want, job.AllTags())
			assert.Equal(t, tt.brief, job.Brief)
			state, err := jobpayloads.MarshalOutfitSuggestState(jobpayloads.OutfitSuggestState{Brief: job.Brief})
			require.NoError(t, err)
			if tt.brief == "" {
				assert.NotContains(t, string(state), `"brief"`)
			} else {
				assert.Contains(t, string(state), `"brief":"Rainy dinner"`)
			}
		})
	}
}
