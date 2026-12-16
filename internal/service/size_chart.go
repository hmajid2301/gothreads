package service

import "context"

type SizeChartFinder interface {
	FindSizeChart(ctx context.Context, rawURL string) (ProductPage, string, error)
}
