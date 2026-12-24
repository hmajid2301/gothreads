package components

import (
	"fmt"
	"strconv"

	"gothreads/internal/service"
)

const minusSign = "\u2212"

func MoneyTotal(m service.Money) string {
	return formatMoney(m, false)
}

func MoneyPerWear(m service.Money) string {
	return formatMoney(m, true)
}

func formatMoney(m service.Money, keepPence bool) string {
	minor, sign := m.Minor, ""
	if minor < 0 {
		minor, sign = -minor, minusSign
	}
	amount := groupThousands(minor / 100)
	if pence := minor % 100; keepPence || pence != 0 {
		amount = fmt.Sprintf("%s.%02d", amount, pence)
	}
	if symbol := CurrencySymbol(m.Currency); symbol != "" {
		return fmt.Sprintf("%s%s%s", sign, symbol, amount)
	}
	return fmt.Sprintf("%s%s %s", sign, amount, m.Currency)
}

func groupThousands(n int64) string {
	digits := strconv.FormatInt(n, 10)
	out := make([]byte, 0, len(digits)+len(digits)/3)
	for i := range len(digits) {
		if i > 0 && (len(digits)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, digits[i])
	}
	return string(out)
}

func CurrencySymbol(currency string) string {
	switch currency {
	case "GBP":
		return "£"
	case "EUR":
		return "€"
	case "USD":
		return "$"
	default:
		return ""
	}
}
