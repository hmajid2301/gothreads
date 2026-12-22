package carelabel

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

type Kind string

type Heat string

const (
	MachineWash       Kind = "machine_wash"
	HandWash          Kind = "hand_wash"
	GentleWash        Kind = "gentle_wash"
	DoNotWash         Kind = "do_not_wash"
	SimilarColours    Kind = "similar_colours"
	TumbleDry         Kind = "tumble_dry"
	DoNotTumbleDry    Kind = "do_not_tumble_dry"
	DryFlat           Kind = "dry_flat"
	LineDry           Kind = "line_dry"
	DryInShade        Kind = "dry_in_shade"
	DoNotBleach       Kind = "do_not_bleach"
	OxygenBleachOnly  Kind = "oxygen_bleach_only"
	Iron              Kind = "iron"
	DoNotIron         Kind = "do_not_iron"
	NoSteam           Kind = "no_steam"
	DryClean          Kind = "dry_clean"
	DryCleanOnly      Kind = "dry_clean_only"
	DoNotDryClean     Kind = "do_not_dry_clean"
	LeatherSpecialist Kind = "leather_specialist"
	Other             Kind = "other"

	Low    Heat = "low"
	Medium Heat = "medium"
	High   Heat = "high"
)

const MaxInstructions = 24

var ErrInvalid = errors.New("invalid care instruction")

type Instruction struct {
	Kind     Kind   `json:"kind"`
	Text     string `json:"text"`
	MaxTempC *int   `json:"max_temp_c,omitempty"`
	Heat     Heat   `json:"heat,omitempty"`
	Shade    bool   `json:"shade,omitempty"`
}

func Normalize(in []Instruction) ([]Instruction, error) {
	if len(in) > MaxInstructions {
		return nil, fmt.Errorf("failed to validate care instructions: %w: maximum %d instructions", ErrInvalid, MaxInstructions)
	}
	out := make([]Instruction, 0, len(in))
	for i, row := range in {
		row.Text = strings.TrimSpace(row.Text)
		if !row.valid() {
			return nil, fmt.Errorf("failed to validate care instruction %d: %w", i+1, ErrInvalid)
		}
		out = append(out, row)
	}
	return out, nil
}

func (i Instruction) valid() bool {
	switch i.Kind {
	case MachineWash, HandWash, GentleWash, DoNotWash, SimilarColours, TumbleDry, DoNotTumbleDry, DryFlat, LineDry, DryInShade, DoNotBleach, OxygenBleachOnly, Iron, DoNotIron, NoSteam, DryClean, DryCleanOnly, DoNotDryClean, LeatherSpecialist, Other:
	default:
		return false
	}
	if i.Text == "" || utf8.RuneCountInString(i.Text) > 500 {
		return false
	}
	if i.MaxTempC != nil {
		switch i.Kind {
		case MachineWash, HandWash, GentleWash, TumbleDry, Iron, NoSteam:
		default:
			return false
		}
		if *i.MaxTempC < 0 || *i.MaxTempC > 250 {
			return false
		}
	}
	if i.Heat != "" && ((i.Kind != Iron && i.Kind != TumbleDry && i.Kind != NoSteam) || (i.Heat != Low && i.Heat != Medium && i.Heat != High)) {
		return false
	}
	return !i.Shade || i.Kind == DryFlat || i.Kind == LineDry || i.Kind == DryInShade
}
