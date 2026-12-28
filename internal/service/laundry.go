package service

func (l Laundry) AtLimit() bool {
	return l.Threshold > NeverWashThreshold && l.WearsSinceWash >= l.Threshold
}
