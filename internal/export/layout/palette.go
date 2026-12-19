package layout

// PaletteColor связывает имя цвета с его значением sRGB.
type PaletteColor struct {
	Name string `json:"name"`
	Hex  string `json:"hex"`
}

// StylePreset задаёт фон и цвет текста именами из палитры.
type StylePreset struct {
	BG string `json:"bg"`
	FG string `json:"fg"`
}

// Palette содержит цвета в порядке назначения сериям.
var Palette = []PaletteColor{
	{"blue", "#1D4ED8"},
	{"orange", "#AA3B0E"},
	{"teal", "#0C6B64"},
	{"pink", "#AE174D"},
	{"indigo", "#4338CA"},
	{"green", "#136732"},
	{"purple", "#6D28D9"},
	{"amber", "#88600A"},
	{"red", "#B42318"},
	{"yellow", "#726000"},
	{"slate", "#4B5563"},
	{"paper", "#FFFFFF"},
	{"slate_light", "#F1F3F5"},
	{"green_light", "#E6F4EA"},
	{"red_light", "#FDECEA"},
	{"amber_light", "#FFF4E5"},
}

// StylePresets содержит готовые пары цветов для условного форматирования.
var StylePresets = map[string]StylePreset{
	"good":    {"green_light", "green"},
	"warning": {"amber_light", "amber"},
	"bad":     {"red_light", "red"},
	"muted":   {"slate_light", "slate"},
}
