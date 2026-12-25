package service

import "time"

// Kept in one place so a shared "today" resolver can replace the caller's today later.
func IsPastDay(day, today time.Time) bool {
	return day.Before(today)
}

func (d OutfitDay) Unconfirmed(today time.Time) bool {
	return d.Status == OutfitDayPlanned && IsPastDay(d.Day, today)
}
