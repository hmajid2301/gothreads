package components

const (
	// bg-photo-deep is #B39BC5 in light mode (L≈0.37). Above L 0.62 a cut-out contrasts more with it
	// than with the white card, so mid greys around L 0.5 stay on the card. In dark mode bg-photo-deep
	// is #7D6181 and the backdrop it replaces, #EDE6EF, has L≈0.80, so anything above 0.375 sits
	// below 2:1 on #EDE6EF and moves to the deep backdrop.
	LightModeDeepLuminance = 0.62
	DarkModeDeepLuminance  = 0.375
)

type PhotoTone string

const (
	PhotoToneUnknown PhotoTone = ""
	PhotoToneDark    PhotoTone = "dark"
	PhotoToneDim     PhotoTone = "dim"
	PhotoToneLight   PhotoTone = "light"
)

func Tone(luminance *float32) PhotoTone {
	switch {
	case luminance == nil:
		return PhotoToneUnknown
	case *luminance > LightModeDeepLuminance:
		return PhotoToneLight
	case *luminance > DarkModeDeepLuminance:
		return PhotoToneDim
	default:
		return PhotoToneDark
	}
}

type PhotoFrame int

const (
	PhotoFrameNone PhotoFrame = iota
	PhotoFrameSolid
	PhotoFrameSurface
)

type PhotoBackdropInput struct {
	Luminance *float32
	Frame     PhotoFrame
}

func PhotoBackdrop(in PhotoBackdropInput) string {
	tone := Tone(in.Luminance)
	switch {
	case tone == PhotoToneLight:
		return "bg-photo-deep"
	case tone == PhotoToneDim && in.Frame == PhotoFrameSolid:
		return "bg-photo dark:bg-photo-deep"
	case tone == PhotoToneDim && in.Frame == PhotoFrameSurface:
		return "bg-surface dark:bg-photo-deep"
	case tone == PhotoToneDim:
		return "dark:bg-photo-deep"
	case in.Frame == PhotoFrameSolid:
		return "bg-photo"
	case in.Frame == PhotoFrameSurface:
		return "bg-surface dark:bg-photo"
	default:
		return "dark:bg-photo"
	}
}

func PhotoCutout(luminance *float32) string {
	if luminance == nil {
		return ""
	}
	return "photo-cutout"
}

func PhotoCutoutSoft(luminance *float32) string {
	if luminance == nil {
		return ""
	}
	return "photo-cutout-soft"
}
