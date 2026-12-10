package handlers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"gothreads/internal/service"
)

var errMaterialPercent = errors.New("material percent is not a whole number")

type materialRequest struct {
	Name    string `json:"name"`
	Percent *int   `json:"percent"`
	Part    string `json:"part"`
}

type materialSuggester interface {
	ListMaterialSuggestions(ctx context.Context) ([]string, error)
}

func materialsFromForm(r *http.Request) ([]service.Material, error) {
	names := r.Form["material_name"]
	percents := r.Form["material_percent"]
	parts := r.Form["material_part"]
	var materials []service.Material
	for i, name := range names {
		material := service.Material{Name: strings.TrimSpace(name)}
		if i < len(parts) {
			material.Part = strings.TrimSpace(parts[i])
		}
		if i < len(percents) && strings.TrimSpace(percents[i]) != "" {
			p, err := strconv.Atoi(strings.TrimSpace(percents[i]))
			if err != nil {
				return nil, fmt.Errorf("failed to parse material percent %q: %w", percents[i], errMaterialPercent)
			}
			material.Percent = &p
		}
		materials = append(materials, material)
	}
	return materials, nil
}

func materialsFromRequest(in []materialRequest) []service.Material {
	if len(in) == 0 {
		return nil
	}
	materials := make([]service.Material, len(in))
	for i, m := range in {
		materials[i] = service.Material{Name: m.Name, Percent: m.Percent, Part: m.Part}
	}
	return materials
}

func materialErrorMessage(err error) (string, bool) {
	switch {
	case errors.Is(err, errMaterialPercent), errors.Is(err, service.ErrMaterialPercentInvalid):
		return "Material percentages must be whole numbers from 1 to 100", true
	case errors.Is(err, service.ErrMaterialsOver100):
		return "Material percentages add up to more than 100%", true
	case errors.Is(err, service.ErrMaterialNameMissing):
		return "Give each material percentage a material name", true
	case errors.Is(err, service.ErrMaterialNameTooLong):
		return fmt.Sprintf("Material names must be at most %d characters", service.MaxMaterialNameLength), true
	case errors.Is(err, service.ErrMaterialPartTooLong):
		return fmt.Sprintf("Material part names must be at most %d characters", service.MaxMaterialPartLength), true
	case errors.Is(err, service.ErrMaterialDuplicate):
		return "Each material can only be listed once", true
	case errors.Is(err, service.ErrTooManyMaterials):
		return fmt.Sprintf("Add up to %d materials", service.MaxMaterials), true
	}
	return "", false
}

func materialSuggestions(ctx context.Context, logger *slog.Logger, suggester materialSuggester) []string {
	names, err := suggester.ListMaterialSuggestions(ctx)
	if err != nil {
		logger.WarnContext(ctx, "failed to list material suggestions", slog.Any("error", err))
		return service.CommonMaterials
	}
	return names
}
