package service

import "time"

func (l Laundry) AtLimit() bool {
	return l.Threshold > NeverWashThreshold && l.WearsSinceWash >= l.Threshold
}

// The last allowed wear only becomes due once its day is over.
func (l Laundry) Due(today time.Time) bool {
	if !l.AtLimit() {
		return false
	}
	return l.WearsSinceWash > l.Threshold || l.LastWorn.Before(today)
}

func (i Item) DueForWash(today time.Time) bool {
	return i.InWash || i.Laundry.Due(today)
}
