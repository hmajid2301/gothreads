package components

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
)

func TestUnitOutfitCardFacts(t *testing.T) {
	t.Parallel()

	assert.Len(t, outfitCardFacts, 50)
	seen := map[string]bool{}
	for _, fact := range outfitCardFacts {
		assert.NotEmpty(t, strings.TrimSpace(fact))
		assert.LessOrEqual(t, utf8.RuneCountInString(fact), 140, fact)
		assert.False(t, seen[fact], fact)
		seen[fact] = true
	}
}

func TestUnitOutfitCardFact(t *testing.T) {
	t.Parallel()

	tests := []struct {
		id   string
		want string
	}{
		{id: "0193abcd-1234-7000-8000-00007f3a9c21", want: "Oxford cloth is a basketweave cotton, the classic fabric of the button-down shirt."},
		{id: "00000000-0000-0000-0000-000000000000", want: "Mohair comes from the Angora goat, while angora wool comes from the Angora rabbit."},
	}

	for _, tt := range tests {
		t.Run(tt.id, func(t *testing.T) {
			t.Parallel()

			id := uuid.Must(uuid.FromString(tt.id))

			assert.Equal(t, tt.want, outfitCardFact(id))
			assert.Equal(t, outfitCardFact(id), outfitCardFact(uuid.Must(uuid.FromString(tt.id))))
		})
	}

	t.Run("facts do not follow the card type", func(t *testing.T) {
		t.Parallel()

		facts := map[string]bool{}
		for i := range 500 {
			var id uuid.UUID
			id[14], id[15] = byte(i>>8), byte(i)
			if OutfitCardKindFor(id) == OutfitCardSpell {
				facts[outfitCardFact(id)] = true
			}
		}

		assert.Greater(t, len(facts), 40)
	})
}
