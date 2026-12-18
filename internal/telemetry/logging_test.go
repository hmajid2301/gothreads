package telemetry

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	collectorlogs "go.opentelemetry.io/proto/slim/otlp/collector/logs/v1"
	logspb "go.opentelemetry.io/proto/slim/otlp/logs/v1"
	"google.golang.org/protobuf/proto"
)

func TestUnitLogger(t *testing.T) {
	for _, tc := range []struct {
		name   string
		export bool
	}{
		{name: "stdout only"},
		{name: "stdout and OTLP", export: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			type request struct {
				path string
				body []byte
				err  error
			}
			received := make(chan request, 2)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				received <- request{path: r.URL.Path, body: body, err: err}
				w.Header().Set("Content-Type", "application/x-protobuf")
				w.WriteHeader(http.StatusOK)
			}))
			t.Cleanup(server.Close)

			var stdout bytes.Buffer
			input := LoggerInput{Output: &stdout, Level: slog.LevelWarn, Version: "test-version"}
			if tc.export {
				input.Endpoint = server.URL + "/v1/logs"
			}
			logger, stop, err := NewLogger(t.Context(), input)
			require.NoError(t, err)
			logger = logger.With("model", "text-model")

			logger.InfoContext(t.Context(), "below threshold")
			logger.WarnContext(t.Context(), "ai outfit naming failed, using fallback", "kind", "timeout")
			require.NoError(t, stop(t.Context()))

			require.Contains(t, stdout.String(), "level=WARN")
			require.Contains(t, stdout.String(), "ai outfit naming failed, using fallback")
			require.NotContains(t, stdout.String(), "below threshold")
			if !tc.export {
				require.Empty(t, received)
				return
			}
			require.Len(t, received, 1)
			r := <-received
			require.NoError(t, r.err)
			require.Equal(t, "/v1/logs", r.path)
			var payload collectorlogs.ExportLogsServiceRequest
			require.NoError(t, proto.Unmarshal(r.body, &payload))
			require.Len(t, payload.ResourceLogs, 1)
			resource := payload.ResourceLogs[0]
			attrs := make(map[string]string)
			for _, attr := range resource.Resource.Attributes {
				attrs[attr.Key] = attr.Value.GetStringValue()
			}
			require.Equal(t, "gothreads", attrs["service.name"])
			require.Equal(t, "test-version", attrs["service.version"])
			require.Len(t, resource.ScopeLogs, 1)
			require.Len(t, resource.ScopeLogs[0].LogRecords, 1)
			entry := resource.ScopeLogs[0].LogRecords[0]
			require.Equal(t, logspb.SeverityNumber_SEVERITY_NUMBER_WARN, entry.SeverityNumber)
			require.Equal(t, "ai outfit naming failed, using fallback", entry.Body.GetStringValue())
			attrs = make(map[string]string)
			for _, attr := range entry.Attributes {
				attrs[attr.Key] = attr.Value.GetStringValue()
			}
			require.Equal(t, map[string]string{"model": "text-model", "kind": "timeout"}, attrs)
		})
	}
}
