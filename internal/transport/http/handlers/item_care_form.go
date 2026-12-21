package handlers

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"gothreads/internal/service/carelabel"
)

func careFromForm(form url.Values) (*[]carelabel.Instruction, error) {
	if !form.Has("care_present") {
		return nil, nil
	}
	kinds, texts := form["care_kind"], form["care_text"]
	temps, heats, shades := form["care_temp"], form["care_heat"], form["care_shade"]
	if len(kinds) != len(texts) || len(kinds) != len(temps) || len(kinds) != len(heats) || len(kinds) != len(shades) {
		return nil, fmt.Errorf("failed to parse care rows: %w", carelabel.ErrInvalid)
	}
	rows := make([]carelabel.Instruction, 0, len(kinds))
	for i, kind := range kinds {
		row := carelabel.Instruction{Kind: carelabel.Kind(kind), Text: texts[i], Heat: carelabel.Heat(heats[i]), Shade: shades[i] == "true"}
		if raw := strings.TrimSpace(temps[i]); raw != "" {
			temp, err := strconv.Atoi(raw)
			if err != nil {
				return nil, fmt.Errorf("failed to parse care temperature: %w", carelabel.ErrInvalid)
			}
			row.MaxTempC = &temp
		}
		rows = append(rows, row)
	}
	rows, err := carelabel.Normalize(rows)
	if err != nil {
		return nil, err
	}
	return &rows, nil
}
