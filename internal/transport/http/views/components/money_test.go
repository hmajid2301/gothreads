package components_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"gothreads/internal/service"
	"gothreads/internal/transport/http/views/components"
)

func TestUnitMoneyFormat(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		money       service.Money
		wantTotal   string
		wantPerWear string
	}{
		{name: "whole pounds drop the pence", money: service.Money{Minor: 8000, Currency: "GBP"}, wantTotal: "£80", wantPerWear: "£80.00"},
		{name: "pence are kept", money: service.Money{Minor: 8050, Currency: "GBP"}, wantTotal: "£80.50", wantPerWear: "£80.50"},
		{name: "thousands separators", money: service.Money{Minor: 124000, Currency: "GBP"}, wantTotal: "£1,240", wantPerWear: "£1,240.00"},
		{name: "millions", money: service.Money{Minor: 123456789, Currency: "EUR"}, wantTotal: "€1,234,567.89", wantPerWear: "€1,234,567.89"},
		{name: "per wear keeps two decimals", money: service.Money{Minor: 150, Currency: "GBP"}, wantTotal: "£1.50", wantPerWear: "£1.50"},
		{name: "zero", money: service.Money{Currency: "GBP"}, wantTotal: "£0", wantPerWear: "£0.00"},
		{name: "negatives use a real minus sign", money: service.Money{Minor: -1500, Currency: "GBP"}, wantTotal: "−£15", wantPerWear: "−£15.00"},
		{name: "currency without a symbol", money: service.Money{Minor: 1250, Currency: "CHF"}, wantTotal: "12.50 CHF", wantPerWear: "12.50 CHF"},
		{name: "negative without a symbol", money: service.Money{Minor: -120000, Currency: "CHF"}, wantTotal: "−1,200 CHF", wantPerWear: "−1,200.00 CHF"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.wantTotal, components.MoneyTotal(tt.money))
			assert.Equal(t, tt.wantPerWear, components.MoneyPerWear(tt.money))
		})
	}
}
