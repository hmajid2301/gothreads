package ai

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"

	"github.com/invopop/jsonschema"
	"github.com/openai/openai-go"
)

// schemaString returns a compact JSON Schema for v, derived from the struct's
// json tags so the response shape always matches the Go data model.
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

func sortedKeys[M ~map[string]V, V any](m M) []string {
	return slices.Sorted(maps.Keys(m))
}
