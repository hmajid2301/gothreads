package store

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestUnitPrefixTSQuery(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		query string
		want  string
	}{
		{name: "empty", query: "", want: ""},
		{name: "whitespace only", query: "   ", want: ""},
		{name: "single term", query: "Nike", want: "nike:*"},
		{name: "multiple terms are and-ed", query: "nik  tee", want: "nik:* & tee:*"},
		{name: "operators are stripped", query: "a & b | !c <-> (d):*", want: "a:* & b:* & c:* & d:*"},
		{name: "quotes and apostrophes split terms", query: `Levi's "501"`, want: "levi:* & s:* & 501:*"},
		{name: "unicode letters kept", query: "Crème", want: "crème:*"},
		{name: "only punctuation", query: "&|!", want: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, prefixTSQuery(tt.query))
		})
	}
}
