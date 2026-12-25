package weather_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
	"gothreads/internal/service/weather"
)

func TestUnitClient_Geocode(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		status  int
		body    string
		want    service.Location
		wantErr error
		anyErr  bool
	}{
		{
			name:   "top match with region and country",
			status: http.StatusOK,
			body:   `{"results":[{"name":"London","latitude":51.50853,"longitude":-0.12574,"admin1":"England","country":"United Kingdom","timezone":"Europe/London"}]}`,
			want:   service.Location{Name: "London, England, United Kingdom", Latitude: 51.50853, Longitude: -0.12574, Timezone: "Europe/London"},
		},
		{
			name:   "duplicate parts collapsed",
			status: http.StatusOK,
			body:   `{"results":[{"name":"Singapore","latitude":1.28967,"longitude":103.85007,"country":"Singapore"}]}`,
			want:   service.Location{Name: "Singapore", Latitude: 1.28967, Longitude: 103.85007},
		},
		{
			name:    "no results",
			status:  http.StatusOK,
			body:    `{"generationtime_ms":0.1}`,
			wantErr: service.ErrLocationNotFound,
		},
		{
			name:   "upstream error",
			status: http.StatusInternalServerError,
			body:   `{}`,
			anyErr: true,
		},
		{
			name:   "bad json",
			status: http.StatusOK,
			body:   `{`,
			anyErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "/v1/search", r.URL.Path)
				assert.Equal(t, "London", r.URL.Query().Get("name"))
				assert.Equal(t, "1", r.URL.Query().Get("count"))
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			t.Cleanup(srv.Close)

			client := weather.NewClient(weather.NewClientInput{GeocodingURL: srv.URL + "/"})
			got, err := client.Geocode(t.Context(), "London")

			switch {
			case tt.wantErr != nil:
				require.ErrorIs(t, err, tt.wantErr)
			case tt.anyErr:
				require.Error(t, err)
				assert.NotErrorIs(t, err, service.ErrLocationNotFound)
			default:
				require.NoError(t, err)
				assert.Equal(t, tt.want, got)
			}
		})
	}
}
