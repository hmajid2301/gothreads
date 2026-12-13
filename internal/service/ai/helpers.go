package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"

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

func (c *AIClient) completeJSON(ctx context.Context, params openai.ChatCompletionNewParams) (string, error) {
	return retryOnce(func() (string, error) {
		resp, err := c.client.Chat.Completions.New(ctx, params)
		if err != nil {
			return "", fmt.Errorf("failed to ai chat: %w", err)
		}
		if len(resp.Choices) == 0 {
			return "", ErrUnparsableResponse
		}
		text := resp.Choices[0].Message.Content
		c.logger.DebugContext(ctx, "ai raw response", "model", params.Model, "response", text)
		if jsonStr, ok := extractJSONObject(text); !ok || !json.Valid([]byte(jsonStr)) {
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
