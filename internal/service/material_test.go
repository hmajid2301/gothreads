package service_test

import (
	"strings"
	"testing"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"gothreads/internal/service"
)

func TestUnitNormalizeMaterials(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		in      []service.Material
		want    []service.Material
		wantErr error
	}{
		{
			name: "keeps order, trims and drops blank rows",
			in: []service.Material{
				{Name: " Polyester ", Percent: pct(70)}, {Name: ""}, {Name: "Elastane", Percent: pct(20)}, {Name: "Cowhide leather", Percent: pct(10)},
			},
			want: []service.Material{
				{Name: "Polyester", Percent: pct(70)}, {Name: "Elastane", Percent: pct(20)}, {Name: "Cowhide leather", Percent: pct(10)},
			},
		},
		{name: "percent optional", in: []service.Material{{Name: "Leather"}}, want: []service.Material{{Name: "Leather"}}},
		{name: "empty list", in: nil, want: []service.Material{}},
		{name: "over 100 percent", in: []service.Material{{Name: "Cotton", Percent: pct(80)}, {Name: "Linen", Percent: pct(30)}}, wantErr: service.ErrMaterialsOver100},
		{name: "percent without name", in: []service.Material{{Name: " ", Percent: pct(20)}}, wantErr: service.ErrMaterialNameMissing},
		{name: "percent zero", in: []service.Material{{Name: "Cotton", Percent: pct(0)}}, wantErr: service.ErrMaterialPercentInvalid},
		{name: "duplicate ignoring case", in: []service.Material{{Name: "Cotton"}, {Name: "cotton"}}, wantErr: service.ErrMaterialDuplicate},
		{name: "name too long", in: []service.Material{{Name: strings.Repeat("x", 51)}}, wantErr: service.ErrMaterialNameTooLong},
		{name: "too many", in: manyMaterials(11), wantErr: service.ErrTooManyMaterials},
		{
			name: "same material allowed in different parts",
			in:   []service.Material{{Name: "Cotton", Part: "Outer"}, {Name: "Cotton", Part: "Lining"}},
			want: []service.Material{{Name: "Cotton", Part: "Outer"}, {Name: "Cotton", Part: "Lining"}},
		},
		{
			name:    "duplicate material in same part",
			in:      []service.Material{{Name: "Cotton", Part: "Outer"}, {Name: "cotton", Part: " outer "}},
			wantErr: service.ErrMaterialDuplicate,
		},
		{
			name:    "per part totals over 100",
			in:      []service.Material{{Name: "Cotton", Part: "Outer", Percent: pct(60)}, {Name: "Linen", Part: "Outer", Percent: pct(50)}},
			wantErr: service.ErrMaterialsOver100,
		},
		{
			name: "parts total independently",
			in:   []service.Material{{Name: "Cotton", Part: "Outer", Percent: pct(100)}, {Name: "Linen", Part: "Lining", Percent: pct(100)}},
			want: []service.Material{{Name: "Cotton", Part: "Outer", Percent: pct(100)}, {Name: "Linen", Part: "Lining", Percent: pct(100)}},
		},
		{name: "part too long", in: []service.Material{{Name: "Cotton", Part: strings.Repeat("x", 31)}}, wantErr: service.ErrMaterialPartTooLong},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := service.NormalizeMaterials(tt.in)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitParseMaterials(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   string
		want []service.Material
	}{
		{
			name: "leading percentages",
			in:   "70% polyester, 20% Elastane, 10% Cowhide leather",
			want: []service.Material{{Name: "Polyester", Percent: pct(70)}, {Name: "Elastane", Percent: pct(20)}, {Name: "Cowhide leather", Percent: pct(10)}},
		},
		{
			name: "trailing percentages",
			in:   "Cotton 98%; Elastane: 2%",
			want: []service.Material{{Name: "Cotton", Percent: pct(98)}, {Name: "Elastane", Percent: pct(2)}},
		},
		{name: "names only", in: "Cotton, Elastane", want: []service.Material{{Name: "Cotton"}, {Name: "Elastane"}}},
		{
			name: "drops percentages that add up past 100",
			in:   "100% Polyester, 100% Cotton",
			want: []service.Material{{Name: "Polyester"}, {Name: "Cotton"}},
		},
		{name: "empty", in: " ", want: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, service.ParseMaterials(tt.in))
		})
	}
}

func TestUnitFormatMaterials(t *testing.T) {
	t.Parallel()

	got := service.FormatMaterials([]service.Material{{Name: "Polyester", Percent: pct(70)}, {Name: "Leather"}})
	assert.Equal(t, "70% Polyester, Leather", got)
}

func TestUnitMaterialStringWithPart(t *testing.T) {
	t.Parallel()

	got := service.FormatMaterials([]service.Material{
		{Name: "Cotton", Percent: pct(60), Part: "Outer"},
		{Name: "Fleece", Part: "Lining"},
	})
	assert.Equal(t, "Outer: 60% Cotton, Lining: Fleece", got)
}

func TestUnitItemService_ListMaterialSuggestions(t *testing.T) {
	t.Parallel()

	svc, store, _, _, _, _, _ := newTestItemService(t)
	store.EXPECT().ListMaterialNames(mock.Anything).Return([]string{"cotton", "Bamboo"}, nil)

	got, err := svc.ListMaterialSuggestions(t.Context())
	require.NoError(t, err)
	assert.Contains(t, got, "Bamboo")
	assert.Contains(t, got, "Cotton")
	assert.NotContains(t, got, "cotton")
	assert.Less(t, indexOf(got, "Alpaca"), indexOf(got, "Bamboo"))
}

func TestUnitItemService_UpdateItemRejectsInvalidMaterials(t *testing.T) {
	t.Parallel()

	svc, _, _, _, _, _, _ := newTestItemService(t)
	_, err := svc.UpdateItem(t.Context(), uuid.Must(uuid.NewV7()), service.UpdateItemInput{
		Name: "Tee", Category: "Tops", Materials: []service.Material{{Name: "Cotton", Percent: pct(60)}, {Name: "Linen", Percent: pct(50)}},
	})
	require.ErrorIs(t, err, service.ErrMaterialsOver100)
}

func pct(n int) *int {
	return &n
}

func manyMaterials(n int) []service.Material {
	out := make([]service.Material, n)
	for i := range out {
		out[i] = service.Material{Name: strings.Repeat("m", i+1)}
	}
	return out
}

func indexOf(list []string, s string) int {
	for i, v := range list {
		if v == s {
			return i
		}
	}
	return -1
}
