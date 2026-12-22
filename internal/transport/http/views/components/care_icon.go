package components

import (
	"github.com/a-h/templ"
	"gothreads/internal/service/carelabel"
)

var careIcons = map[carelabel.Kind]string{
	carelabel.MachineWash: "wash", carelabel.HandWash: "wash-hand", carelabel.GentleWash: "wash-gentle", carelabel.DoNotWash: "wash-off", carelabel.SimilarColours: "color-filter",
	carelabel.DoNotTumbleDry: "wash-tumble-off", carelabel.DryFlat: "wash-dry-flat", carelabel.DryInShade: "wash-dry-shade", carelabel.LineDry: "wash-dry-hang",
	carelabel.DoNotBleach: "bleach-off", carelabel.OxygenBleachOnly: "bleach-no-chlorine",
	carelabel.Iron: "ironing", carelabel.DoNotIron: "ironing-off", carelabel.NoSteam: "ironing-steam-off",
	carelabel.DryClean: "wash-dryclean", carelabel.DryCleanOnly: "wash-dryclean", carelabel.DoNotDryClean: "wash-dryclean-off",
	carelabel.LeatherSpecialist: "wash-leather",
}

func CareIcon(instruction carelabel.Instruction) templ.Component {
	name := careIcons[instruction.Kind]
	switch instruction.Kind {
	case carelabel.TumbleDry:
		if instruction.Heat == carelabel.Low {
			name = "wash-dry-1"
		}
	case carelabel.Iron:
		switch instruction.Heat {
		case carelabel.Low:
			name = "ironing-1"
		case carelabel.Medium:
			name = "ironing-2"
		case carelabel.High:
			name = "ironing-3"
		}
	}
	return Icon(name, "size-6 shrink-0")
}
