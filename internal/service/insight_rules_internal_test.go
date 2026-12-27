package service

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestUnitHumanAge(t *testing.T) {
	t.Parallel()

	tests := []struct {
		days int
		want string
	}{
		{days: 1, want: "1 day"},
		{days: 12, want: "12 days"},
		{days: 30, want: "30 days"},
		{days: 31, want: "1 month"},
		{days: 75, want: "2 months"},
		{days: 152, want: "5 months"},
		{days: 340, want: "11 months"},
		{days: 360, want: "1 year"},
		{days: 1081, want: "3 years"},
	}
	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, humanAge(tt.days))
		})
	}
}

func TestUnitCapInsights(t *testing.T) {
	t.Parallel()

	var all []Insight
	for _, rule := range InsightRules {
		for i := range 3 {
			all = append(all, Insight{Key: fmt.Sprintf("%s:%d", rule, i), Rule: rule})
		}
	}

	tests := []struct {
		name       string
		cards      []Insight
		suppressed map[string]bool
		want       []string
	}{
		{
			name: "two per rule, seven in total, cost per wear last",
			cards: all,
			want:  []string{"cold_snap:0", "cold_snap:1", "stuck_wash:0", "stuck_wash:1", "repair_due:0", "repair_due:1", "never_worn:0"},
		},
		{
			name:       "suppressed keys are skipped before the caps",
			cards:      all,
			suppressed: map[string]bool{"cold_snap:0": true, "cold_snap:1": true, "cold_snap:2": true, "stuck_wash:0": true},
			want:       []string{"stuck_wash:1", "stuck_wash:2", "repair_due:0", "repair_due:1", "never_worn:0", "never_worn:1", "spend_spike:0"},
		},
		{
			name:  "one cost per wear card fills a spare slot after the other rules",
			cards: []Insight{{Key: "high_cpw:0", Rule: RuleHighCPW}, {Key: "high_cpw:1", Rule: RuleHighCPW}, {Key: "never_worn:0", Rule: RuleNeverWorn}},
			want:  []string{"never_worn:0", "high_cpw:0"},
		},
		{
			name:  "only cost per wear cards",
			cards: []Insight{{Key: "high_cpw:0", Rule: RuleHighCPW}, {Key: "high_cpw:1", Rule: RuleHighCPW}, {Key: "high_cpw:2", Rule: RuleHighCPW}},
			want:  []string{"high_cpw:0"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var got []string
			for _, c := range capInsights(tt.cards, tt.suppressed) {
				got = append(got, c.Key)
			}
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUnitInsightMoney(t *testing.T) {
	t.Parallel()

	tests := []struct {
		money Money
		want  string
	}{
		{Money{Minor: 13333, Currency: "GBP"}, "£133"},
		{Money{Minor: 2000, Currency: "GBP"}, "£20"},
		{Money{Minor: 94, Currency: "GBP"}, "£0.94"},
		{Money{Minor: 1050, Currency: "EUR"}, "€11"},
		{Money{Minor: 500, Currency: "CHF"}, "5 CHF"},
	}
	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, insightMoney(tt.money))
		})
	}
}
