package handlers

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"

	"gothreads/internal/service/carelabel"
)

func TestUnitCareFromForm(t *testing.T) {
	for _, tt := range []struct {
		name    string
		values  url.Values
		want    *[]carelabel.Instruction
		invalid bool
	}{
		{name: "legacy request"},
		{name: "removes last row", values: url.Values{"care_present": {"1"}}, want: &[]carelabel.Instruction{}},
		{name: "ordered instruction", values: url.Values{"care_present": {"1"}, "care_kind": {"dry_flat"}, "care_text": {"Dry flat in shade"}, "care_temp": {""}, "care_heat": {""}, "care_shade": {"true"}}, want: &[]carelabel.Instruction{{Kind: carelabel.DryFlat, Text: "Dry flat in shade", Shade: true}}},
		{name: "invalid maximum", values: url.Values{"care_present": {"1"}, "care_kind": {"machine_wash"}, "care_text": {"Wash"}, "care_temp": {"thirty"}, "care_heat": {""}, "care_shade": {"false"}}, invalid: true},
		{name: "invalid kind", values: url.Values{"care_present": {"1"}, "care_kind": {"guess"}, "care_text": {"Wash"}, "care_temp": {""}, "care_heat": {""}, "care_shade": {"false"}}, invalid: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := careFromForm(tt.values)

			if tt.invalid {
				require.ErrorIs(t, err, carelabel.ErrInvalid)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}
