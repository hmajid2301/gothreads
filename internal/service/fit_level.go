package service

type FitLevel int

const (
	FitNone      FitLevel = 0
	FitDoesntFit FitLevel = 1
	FitBadly     FitLevel = 2
	FitWearable  FitLevel = 3
	FitWell      FitLevel = 4
	FitPerfect   FitLevel = 5
)

var FitLevels = []FitLevel{FitDoesntFit, FitBadly, FitWearable, FitWell, FitPerfect}

func (l FitLevel) Valid() bool {
	return l >= FitDoesntFit && l <= FitPerfect
}

func (l FitLevel) Label() string {
	switch l {
	case FitDoesntFit:
		return "Doesn't fit"
	case FitBadly:
		return "Fits badly"
	case FitWearable:
		return "Wearable"
	case FitWell:
		return "Fits well"
	case FitPerfect:
		return "Fits perfectly"
	}
	return ""
}

func (l FitLevel) Badge() string {
	switch {
	case l == FitDoesntFit || l == FitBadly:
		return "bg-accent"
	case l == FitWearable:
		return "bg-highlight"
	case l == FitWell || l == FitPerfect:
		return "bg-secondary"
	}
	return "bg-soft"
}

type FitPose string

const (
	FitPoseFront   FitPose = "front"
	FitPoseBack    FitPose = "back"
	FitPoseSide    FitPose = "side"
	FitPoseArmsUp  FitPose = "arms_up"
	FitPoseSitting FitPose = "sitting"
)

var FitPoses = []FitPose{FitPoseFront, FitPoseBack, FitPoseSide, FitPoseArmsUp, FitPoseSitting}

func (p FitPose) Label() string {
	switch p {
	case FitPoseFront:
		return "Front"
	case FitPoseBack:
		return "Back"
	case FitPoseSide:
		return "Side"
	case FitPoseArmsUp:
		return "Arms up"
	case FitPoseSitting:
		return "Sitting"
	}
	return ""
}

func ParseFitPose(s string) (FitPose, bool) {
	for _, p := range FitPoses {
		if string(p) == s {
			return p, true
		}
	}
	return "", false
}

type FitSetBy string

const (
	FitSetByAI  FitSetBy = "ai"
	FitSetByYou FitSetBy = "you"
)
