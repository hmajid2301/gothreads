package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/url"
	"slices"
	"time"

	"github.com/invopop/jsonschema"
	"github.com/openai/openai-go"
)

func schemaString(v any) string {
	r := &jsonschema.Reflector{Anonymous: true, DoNotReference: true}
	s := r.Reflect(v)
	s.Version = ""
	b, err := json.Marshal(s)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func jsonObjectResponseFormat() openai.ChatCompletionNewParamsResponseFormatUnion {
	return openai.ChatCompletionNewParamsResponseFormatUnion{
		OfJSONObject: &openai.ResponseFormatJSONObjectParam{Type: "json_object"},
	}
}

func retryOnce[T any](fn func() (T, error)) (T, error) {
	v, err := fn()
	if err != nil && errors.Is(err, ErrUnparsableResponse) {
		return fn()
	}
	return v, err
}

func (c *AIClient) completeChat(ctx context.Context, params openai.ChatCompletionNewParams) (*openai.ChatCompletion, error) {
	start := time.Now()
	resp, err := c.client.Chat.Completions.New(ctx, params)
	if err != nil {
		attrs := []slog.Attr{slog.String("model", params.Model), slog.Int64("elapsed_ms", time.Since(start).Milliseconds())}
		var apiErr *openai.Error
		var transportErr *url.Error
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			attrs = append(attrs, slog.String("kind", "timeout"))
		case errors.Is(err, context.Canceled):
			attrs = append(attrs, slog.String("kind", "canceled"))
		case errors.As(err, &apiErr):
			attrs = append(attrs, slog.String("kind", "http"), slog.Int("status", apiErr.StatusCode))
		case errors.As(err, &transportErr):
			attrs = append(attrs, slog.String("kind", "transport"))
		default:
			attrs = append(attrs, slog.String("kind", "sdk"))
		}
		c.logger.LogAttrs(ctx, slog.LevelWarn, "ai completion failed", attrs...)
		return resp, err
	}
	if resp == nil {
		resp = &openai.ChatCompletion{}
	}
	if len(resp.Choices) == 0 {
		c.logger.WarnContext(ctx, "ai reply rejected", "model", params.Model, "kind", "no_choices", "elapsed_ms", time.Since(start).Milliseconds())
	}
	return resp, err
}

type modelReply struct {
	model string
	text  string
}

func (c *AIClient) logRejectedReply(ctx context.Context, reply modelReply) {
	const maxReplyRunes = 2048
	text := truncateRunes(reply.text, maxReplyRunes)
	c.logger.WarnContext(ctx, "ai reply rejected", "model", reply.model, "kind", "unparsable_reply", "reply", text, "reply_truncated", len(text) != len(reply.text))
}

type jsonCompletion struct {
	Params  openai.ChatCompletionNewParams
	Private bool
}

func (c *AIClient) completeJSON(ctx context.Context, params openai.ChatCompletionNewParams) (string, error) {
	return c.completeJSONReply(ctx, jsonCompletion{Params: params})
}

func (c *AIClient) completeJSONReply(ctx context.Context, in jsonCompletion) (string, error) {
	return retryOnce(func() (string, error) {
		resp, err := c.completeChat(ctx, in.Params)
		if err != nil {
			return "", fmt.Errorf("failed to ai chat: %w", err)
		}
		if len(resp.Choices) == 0 {
			return "", ErrUnparsableResponse
		}
		text := resp.Choices[0].Message.Content
		if jsonStr, ok := extractJSONObject(text); !ok || !json.Valid([]byte(jsonStr)) {
			if in.Private {
				c.logger.WarnContext(ctx, "ai reply rejected", "model", in.Params.Model, "kind", "unparsable_reply")
			} else {
				c.logRejectedReply(ctx, modelReply{model: in.Params.Model, text: text})
			}
			return text, ErrUnparsableResponse
		}
		return text, nil
	})
}

func sortedKeys[M ~map[string]V, V any](m M) []string {
	return slices.Sorted(maps.Keys(m))
}

const maxItemDescriptionLen = 160

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
