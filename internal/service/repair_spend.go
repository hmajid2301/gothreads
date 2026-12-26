package service

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"
)

type RepairSpendRange struct {
	From, Until time.Time
}

type RepairMonthCost struct {
	Month int
	Cost  Money
	Jobs  int
}

type RepairShopCost struct {
	Shop string
	Cost Money
	Jobs int
}

type RepairShopSpend struct {
	Name  string
	Total Money
	Jobs  int
}

type RepairYearSpend struct {
	Year            int
	Currency        string
	Total           Money
	Jobs            int
	Months          [12]int64
	Shops           []RepairShopSpend
	Pending         Money
	PendingJobs     int
	OtherCurrencies []string
}

func (s RepairYearSpend) Empty() bool {
	return s.Jobs == 0 && s.PendingJobs == 0
}

func (s *RepairService) YearSpend(ctx context.Context, year int) (RepairYearSpend, error) {
	from := time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC)
	span := RepairSpendRange{From: from, Until: from.AddDate(1, 0, 0)}
	months, err := s.store.SumRepairCostByMonth(ctx, span)
	if err != nil {
		return RepairYearSpend{}, fmt.Errorf("failed to sum repair costs by month: %w", err)
	}
	shops, err := s.store.SumRepairCostByShop(ctx, span)
	if err != nil {
		return RepairYearSpend{}, fmt.Errorf("failed to sum repair costs by shop: %w", err)
	}
	openOnly := true
	open, err := s.store.ListRepairs(ctx, RepairFilter{Open: &openOnly, WithoutPhotos: true})
	if err != nil {
		return RepairYearSpend{}, fmt.Errorf("failed to list open repairs: %w", err)
	}

	spend := RepairYearSpend{Year: year, Currency: mainRepairCurrency(months, open)}
	if spend.Currency == "" {
		return spend, nil
	}
	spend.Total, spend.Pending = Money{Currency: spend.Currency}, Money{Currency: spend.Currency}
	for _, m := range months {
		if m.Cost.Currency != spend.Currency {
			if !slices.Contains(spend.OtherCurrencies, m.Cost.Currency) {
				spend.OtherCurrencies = append(spend.OtherCurrencies, m.Cost.Currency)
			}
			continue
		}
		spend.Total.Minor += m.Cost.Minor
		spend.Jobs += m.Jobs
		if m.Month >= 1 && m.Month <= 12 {
			spend.Months[m.Month-1] += m.Cost.Minor
		}
	}
	slices.Sort(spend.OtherCurrencies)
	for _, shop := range shops {
		if shop.Cost.Currency == spend.Currency {
			spend.Shops = append(spend.Shops, RepairShopSpend{Name: shop.Shop, Total: shop.Cost, Jobs: shop.Jobs})
		}
	}
	for _, r := range open {
		if r.Cost != nil && r.Cost.Currency == spend.Currency {
			spend.Pending.Minor += r.Cost.Minor
			spend.PendingJobs++
		}
	}
	if spend.Jobs == 0 {
		spend.Total = Money{}
	}
	if spend.PendingJobs == 0 {
		spend.Pending = Money{}
	}
	return spend, nil
}

// The main currency has the most costed jobs this year; open jobs only decide it when nothing is done yet.
func mainRepairCurrency(months []RepairMonthCost, open []Repair) string {
	type tally struct {
		jobs  int
		total int64
	}
	byCurrency := map[string]*tally{}
	add := func(m Money, jobs int) {
		t, ok := byCurrency[m.Currency]
		if !ok {
			t = &tally{}
			byCurrency[m.Currency] = t
		}
		t.jobs += jobs
		t.total += m.Minor
	}
	for _, m := range months {
		add(m.Cost, m.Jobs)
	}
	if len(byCurrency) == 0 {
		for _, r := range open {
			if r.Cost != nil {
				add(*r.Cost, 1)
			}
		}
	}
	currencies := make([]string, 0, len(byCurrency))
	for c := range byCurrency {
		currencies = append(currencies, c)
	}
	slices.SortFunc(currencies, func(a, b string) int {
		ta, tb := byCurrency[a], byCurrency[b]
		return cmp.Or(cmp.Compare(tb.jobs, ta.jobs), cmp.Compare(tb.total, ta.total), cmp.Compare(a, b))
	})
	if len(currencies) == 0 {
		return ""
	}
	return currencies[0]
}
