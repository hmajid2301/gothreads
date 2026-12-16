package handlers

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"gothreads/internal/service"
)

type sizeEntryRequest struct {
	System string `json:"system" validate:"required,max=20"`
	Value  string `json:"value" validate:"required,max=20"`
}

type sizeRequest struct {
	System  string             `json:"system" validate:"omitempty,max=20"`
	Value   string             `json:"value" validate:"max=20"`
	Extra   []sizeEntryRequest `json:"extra" validate:"max=3,dive"`
	Fit     string             `json:"fit" validate:"omitempty,oneof=small true large"`
	FitNote string             `json:"fit_note" validate:"max=100"`
}

func itemSizeFromRequest(in sizeRequest) service.ItemSize {
	out := service.ItemSize{Fit: service.Fit(in.Fit), FitNote: in.FitNote}
	system := strings.TrimSpace(in.System)
	if system == "" {
		return out
	}
	out.Main = &service.Size{System: service.SizeSystem(system), Value: in.Value}
	for _, e := range in.Extra {
		out.Extra = append(out.Extra, service.Size{System: service.SizeSystem(e.System), Value: e.Value})
	}
	return out
}

func itemSizeFromForm(r *http.Request) service.ItemSize {
	out := service.ItemSize{
		Fit:     service.Fit(strings.TrimSpace(r.FormValue("size_fit"))),
		FitNote: strings.TrimSpace(r.FormValue("size_fit_note")),
	}
	system := strings.TrimSpace(r.FormValue("size_system"))
	if system == "" {
		return out
	}
	out.Main = &service.Size{System: service.SizeSystem(system), Value: r.FormValue("size_value")}

	systems := r.Form["size_extra_system[]"]
	values := r.Form["size_extra_value[]"]
	for i, s := range systems {
		s = strings.TrimSpace(s)
		if s == "" || i >= len(values) || strings.TrimSpace(values[i]) == "" {
			continue
		}
		out.Extra = append(out.Extra, service.Size{System: service.SizeSystem(s), Value: values[i]})
	}
	return out
}

func sizeErrorMessage(err error) (string, bool) {
	var systemErr service.SizeSystemError
	switch {
	case errors.As(err, &systemErr):
		return fmt.Sprintf("Size system %s isn't used for %s", service.SystemLabel(systemErr.System), systemErr.Category), true
	case errors.Is(err, service.ErrSizeSystemNotAllowed):
		return "That size system isn't used for this category", true
	case errors.Is(err, service.ErrOtherSizeTooLong):
		return fmt.Sprintf("Size text must be %d characters or fewer", service.MaxOtherSizeLen), true
	case errors.Is(err, service.ErrSizeValueInvalid):
		return fmt.Sprintf("That size isn't valid for the chosen system. Other sizes can be up to %d characters", service.MaxOtherSizeLen), true
	case errors.Is(err, service.ErrTooManyExtraSizes):
		return fmt.Sprintf("Add up to %d extra sizes", service.MaxExtraSizes), true
	case errors.Is(err, service.ErrExtraSizeWithoutMain):
		return "Pick a main size before adding extra sizes", true
	case errors.Is(err, service.ErrFitInvalid):
		return "Fit must be runs small, true to size or runs large", true
	case errors.Is(err, service.ErrFitNoteTooLong):
		return fmt.Sprintf("Fit notes must be at most %d characters", service.MaxFitNoteLength), true
	}
	return "", false
}
