package service

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestUnitSearchTerms(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		query string
		want  []string
	}{
		{name: "empty", query: "", want: []string{}},
		{name: "whitespace only", query: "   ", want: []string{}},
		{name: "single term lowercased", query: "Nike", want: []string{"nike"}},
		{name: "multiple terms", query: "nik  tee", want: []string{"nik", "tee"}},
		{name: "operators are stripped", query: "a & b | !c <-> (d):*", want: []string{"a", "b", "c", "d"}},
		{name: "quotes and apostrophes split terms", query: `Levi's "501"`, want: []string{"levi", "s", "501"}},
		{name: "unicode letters kept", query: "Crème", want: []string{"crème"}},
		{name: "only punctuation", query: "&|!", want: []string{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, itemSearchParams(ItemFilter{Query: tt.query}).Terms)
		})
	}
}
