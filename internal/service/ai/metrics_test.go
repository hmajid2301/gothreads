package ai

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/openai/openai-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUnitAIClientRecordsCalls(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		status  int
		wantErr bool
	}{
		{name: "ok", status: http.StatusOK},
		{name: "provider error", status: http.StatusGone, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if tt.status != http.StatusOK {
					w.WriteHeader(tt.status)
					return
				}
				encodeChatResponse(t, w, `{"name":"x"}`)
			}))
			t.Cleanup(srv.Close)
			rec := &callRecorder{}
			client := NewInstrumentedAIClient(NewAIClientInput{BaseURL: srv.URL, VisionModel: "vision-m", TextModel: "text-m", Calls: rec})

			_, err := client.client.Chat.Completions.New(t.Context(), openai.ChatCompletionNewParams{
				Model:    "text-m",
				Messages: []openai.ChatCompletionMessageParamUnion{openai.UserMessage("hi")},
			})

			rec.mu.Lock()
			defer rec.mu.Unlock()
			require.NotEmpty(t, rec.calls)
			assert.Equal(t, "text-m", rec.calls[0].model)
			assert.Equal(t, tt.wantErr, rec.calls[0].err != nil)
			assert.Equal(t, tt.wantErr, err != nil)
		})
	}
}

func TestUnitAIClientAuthentication(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		apiKey   string
		wantAuth string
	}{
		{name: "local default", wantAuth: "Bearer unused"},
		{name: "cloud key", apiKey: "test-key", wantAuth: "Bearer test-key"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, "/v1/chat/completions", r.URL.Path)
				assert.Equal(t, tt.wantAuth, r.Header.Get("Authorization"))
				encodeChatResponse(t, w, `{"name":"x"}`)
			}))
			t.Cleanup(srv.Close)
			client := NewInstrumentedAIClient(NewAIClientInput{BaseURL: srv.URL, APIKey: tt.apiKey, Calls: &callRecorder{}})

			_, err := client.client.Chat.Completions.New(t.Context(), openai.ChatCompletionNewParams{
				Model:    "glm-5.3",
				Messages: []openai.ChatCompletionMessageParamUnion{openai.UserMessage("hi")},
			})

			require.NoError(t, err)
		})
	}
}

type recordedCall struct {
	model string
	err   error
}

type callRecorder struct {
	mu    sync.Mutex
	calls []recordedCall
}

func (r *callRecorder) Record(_ context.Context, model string, err error, _ time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, recordedCall{model: model, err: err})
}
