package service

import "context"

type SizeChartFinder interface {
	FindSizeChart(ctx context.Context, rawURL string) (ProductPage, string, error)
}

type ShoeSizes struct {
	EU string
	US string
}

var mensShoeSizes = map[string]ShoeSizes{
	"1": {EU: "33", US: "2"}, "1.5": {EU: "33.5", US: "2.5"},
	"2": {EU: "34", US: "3"}, "2.5": {EU: "35", US: "3.5"},
	"3": {EU: "35.5", US: "4"}, "3.5": {EU: "36", US: "4.5"},
	"4": {EU: "37", US: "5"}, "4.5": {EU: "37.5", US: "5.5"},
	"5": {EU: "38", US: "6"}, "5.5": {EU: "38.5", US: "6.5"},
	"6": {EU: "39", US: "7"}, "6.5": {EU: "40", US: "7.5"},
	"7": {EU: "40.5", US: "8"}, "7.5": {EU: "41", US: "8.5"},
	"8": {EU: "42", US: "9"}, "8.5": {EU: "42.5", US: "9.5"},
	"9": {EU: "43", US: "10"}, "9.5": {EU: "44", US: "10.5"},
	"10": {EU: "44.5", US: "11"}, "10.5": {EU: "45", US: "11.5"},
	"11": {EU: "46", US: "12"}, "11.5": {EU: "46.5", US: "12.5"},
	"12": {EU: "47", US: "13"}, "12.5": {EU: "48", US: "13.5"},
	"13": {EU: "48.5", US: "14"}, "13.5": {EU: "49", US: "14.5"},
	"14": {EU: "50", US: "15"}, "14.5": {EU: "50.5", US: "15.5"},
	"15": {EU: "51", US: "16"}, "15.5": {EU: "52", US: "16.5"},
	"16": {EU: "52.5", US: "17"},
}

func ShoeConversion(uk string) (ShoeSizes, bool) {
	s, ok := mensShoeSizes[uk]
	return s, ok
}
