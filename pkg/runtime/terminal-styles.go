package runtime

import (
	"strconv"
	"strings"
)

// The palettes terminal.Palette names, from least to most.
const (
	palettePlain      = "Plain"
	paletteMonochrome = "Monochrome"
	paletteAnsi16     = "Ansi16"
	paletteAnsi256    = "Ansi256"
	paletteTrueColor  = "TrueColor"
)

// xterm's default values for the sixteen colors a terminal chooses itself.
// A user's theme overrides them, which is why Ansi256 never maps into this range: what these really look like is unknown.
var ansi16RGB = [16][3]int{
	{0x00, 0x00, 0x00}, {0x80, 0x00, 0x00}, {0x00, 0x80, 0x00}, {0x80, 0x80, 0x00},
	{0x00, 0x00, 0x80}, {0x80, 0x00, 0x80}, {0x00, 0x80, 0x80}, {0xc0, 0xc0, 0xc0},
	{0x80, 0x80, 0x80}, {0xff, 0x00, 0x00}, {0x00, 0xff, 0x00}, {0xff, 0xff, 0x00},
	{0x00, 0x00, 0xff}, {0xff, 0x00, 0xff}, {0x00, 0xff, 0xff}, {0xff, 0xff, 0xff},
}

// The six levels each channel of the 6x6x6 cube at indexes 16-231 takes.
var cubeLevels = [6]int{0, 95, 135, 175, 215, 255}

// sgrColor is one color as an SGR sequence carries it: an index into the 256, or an exact value.
type sgrColor struct {
	index int
	red   int
	green int
	blue  int
	exact bool
}

// paletteRGB returns what index looks like on a terminal that has not been themed.
func paletteRGB(index int) (int, int, int) {
	switch {
	case index < 0:
		return 0, 0, 0
	case index < 16:
		return ansi16RGB[index][0], ansi16RGB[index][1], ansi16RGB[index][2]
	case index < 232:
		offset := index - 16
		return cubeLevels[offset/36], cubeLevels[(offset/6)%6], cubeLevels[offset%6]
	case index < 256:
		gray := 8 + 10*(index-232)
		return gray, gray, gray
	}
	return 0, 0, 0
}

func (color sgrColor) rgb() (int, int, int) {
	if color.exact {
		return color.red, color.green, color.blue
	}
	return paletteRGB(color.index)
}

// nearestIndex returns the index between first and last whose default value is closest, by distance in RGB.
func nearestIndex(red int, green int, blue int, first int, last int) int {
	best := first
	shortest := -1
	for index := first; index <= last; index++ {
		r, g, b := paletteRGB(index)
		distance := (r-red)*(r-red) + (g-green)*(g-green) + (b-blue)*(b-blue)
		if shortest < 0 || distance < shortest {
			shortest = distance
			best = index
		}
	}
	return best
}

// fitStyles rewrites every SGR sequence in text to what palette can show, and leaves any other escape sequence alone.
// It only has to understand the sequences tui.style.paint emits, a closed set owned by the same module.
func fitStyles(text string, palette string) string {
	if palette == paletteTrueColor || !strings.ContainsRune(text, 0x1b) {
		return text
	}
	var out strings.Builder
	for index := 0; index < len(text); {
		if text[index] != 0x1b {
			out.WriteByte(text[index])
			index++
			continue
		}
		length := escapeLength(text[index:])
		sequence := text[index : index+length]
		index += length
		params, isStyle := sgrParams(sequence)
		if !isStyle {
			out.WriteString(sequence)
			continue
		}
		fitted := fitParams(params, palette)
		if len(fitted) > 0 {
			out.WriteString("\x1b[" + strings.Join(fitted, ";") + "m")
		}
	}
	return out.String()
}

// sgrParams returns the parameters of a style sequence, and whether the sequence is one at all.
// An empty parameter list means a reset, which is how `ESC [ m` is written.
func sgrParams(sequence string) ([]string, bool) {
	if !strings.HasPrefix(sequence, "\x1b[") || !strings.HasSuffix(sequence, "m") {
		return nil, false
	}
	body := sequence[2 : len(sequence)-1]
	for i := 0; i < len(body); i++ {
		if (body[i] < '0' || body[i] > '9') && body[i] != ';' {
			return nil, false
		}
	}
	if body == "" {
		return []string{"0"}, true
	}
	return strings.Split(body, ";"), true
}

func fitParams(params []string, palette string) []string {
	if palette == palettePlain {
		return nil
	}
	var out []string
	for index := 0; index < len(params); index++ {
		code, err := strconv.Atoi(orZero(params[index]))
		if err != nil {
			continue
		}
		switch {
		case code == 38 || code == 48:
			color, consumed, ok := extendedColor(params[index+1:])
			index += consumed
			if !ok {
				continue
			}
			out = append(out, colorParams(color, code == 48, palette)...)
		case isColorCode(code):
			if palette != paletteMonochrome {
				out = append(out, strconv.Itoa(code))
			}
		case isAttributeCode(code):
			out = append(out, strconv.Itoa(code))
		}
	}
	return out
}

// extendedColor reads what follows a 38 or 48: `5;<index>` or `2;<red>;<green>;<blue>`.
func extendedColor(rest []string) (sgrColor, int, bool) {
	if len(rest) == 0 {
		return sgrColor{}, 0, false
	}
	switch orZero(rest[0]) {
	case "5":
		if len(rest) < 2 {
			return sgrColor{}, len(rest), false
		}
		index, err := strconv.Atoi(orZero(rest[1]))
		if err != nil || index < 0 || index > 255 {
			return sgrColor{}, 2, false
		}
		return sgrColor{index: index}, 2, true
	case "2":
		if len(rest) < 4 {
			return sgrColor{}, len(rest), false
		}
		parts := [3]int{}
		for i := range parts {
			value, err := strconv.Atoi(orZero(rest[i+1]))
			if err != nil {
				return sgrColor{}, 4, false
			}
			parts[i] = clampChannel(value)
		}
		return sgrColor{exact: true, red: parts[0], green: parts[1], blue: parts[2]}, 4, true
	}
	return sgrColor{}, 1, false
}

// colorParams writes one color as the palette can show it.
// Ansi16 writes the legacy codes rather than `38;5;<index>`, because a terminal with sixteen colors is the one that may not understand the extended form.
func colorParams(color sgrColor, background bool, palette string) []string {
	switch palette {
	case paletteMonochrome:
		return nil
	case paletteAnsi16:
		index := color.index
		if color.exact || index > 15 {
			red, green, blue := color.rgb()
			index = nearestIndex(red, green, blue, 0, 15)
		}
		base := 30
		if background {
			base = 40
		}
		if index > 7 {
			base += 60
			index -= 8
		}
		return []string{strconv.Itoa(base + index)}
	case paletteAnsi256:
		index := color.index
		if color.exact {
			red, green, blue := color.rgb()
			index = nearestIndex(red, green, blue, 16, 255)
		}
		introducer := "38"
		if background {
			introducer = "48"
		}
		return []string{introducer, "5", strconv.Itoa(index)}
	}
	if background {
		return extendedParams("48", color)
	}
	return extendedParams("38", color)
}

func extendedParams(introducer string, color sgrColor) []string {
	if color.exact {
		return []string{introducer, "2", strconv.Itoa(color.red), strconv.Itoa(color.green), strconv.Itoa(color.blue)}
	}
	return []string{introducer, "5", strconv.Itoa(color.index)}
}

// isColorCode covers the legacy color parameters, the two that ask for the terminal's default included.
func isColorCode(code int) bool {
	switch {
	case code >= 30 && code <= 39:
		return true
	case code >= 40 && code <= 49:
		return true
	case code >= 90 && code <= 97:
		return true
	case code >= 100 && code <= 107:
		return true
	}
	return false
}

// isAttributeCode covers the parameters that change how text looks without coloring it, and the resets that turn each of them off.
func isAttributeCode(code int) bool {
	switch {
	case code == 0:
		return true
	case code >= 1 && code <= 9:
		return true
	case code >= 21 && code <= 29:
		return true
	}
	return false
}

func orZero(param string) string {
	if param == "" {
		return "0"
	}
	return param
}

func clampChannel(value int) int {
	if value < 0 {
		return 0
	}
	if value > 255 {
		return 255
	}
	return value
}
