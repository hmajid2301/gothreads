package pages

import (
	"fmt"

	"gothreads/internal/service"
)

func fitSourceLine(f service.ItemFit) string {
	switch {
	case !f.Level.Valid():
		return "Tap a level, or run a fit check from your photos"
	case f.SetBy == service.FitSetByAI:
		return fmt.Sprintf("AI check · %s · tap a level to change", f.SetAt.Format("2 Jan"))
	default:
		return fmt.Sprintf("Set by you · %s", f.SetAt.Format("2 Jan"))
	}
}

func fitEventLine(e service.FitEvent) string {
	if e.SetBy == service.FitSetByAI {
		return fmt.Sprintf("AI check · %s", e.CreatedAt.Format("2 Jan"))
	}
	return fmt.Sprintf("set by you · %s", e.CreatedAt.Format("2 Jan"))
}

func setByWord(by service.FitSetBy) string {
	if by == service.FitSetByAI {
		return "AI check"
	}
	return "you"
}

func firstPose(photos []service.FitPhoto) string {
	if len(photos) == 0 {
		return ""
	}
	return string(photos[0].Pose)
}

func pinFill(status string) string {
	switch status {
	case "ok":
		return "bg-secondary"
	case "watch":
		return "bg-highlight"
	}
	return "bg-accent"
}

func pinStyle(f service.FitFinding) string {
	return fmt.Sprintf("left:%d%%;top:%d%%", int(*f.X*100), int(*f.Y*100))
}
