package runtime

import "testing"

func TestFitStyles(t *testing.T) {
	tests := []struct {
		name    string
		text    string
		palette string
		want    string
	}{
		{name: "true color is left alone", text: "\x1b[1;38;5;6mx\x1b[0m", palette: paletteTrueColor, want: "\x1b[1;38;5;6mx\x1b[0m"},
		{name: "plain removes every style sequence", text: "\x1b[1;38;5;6mx\x1b[0m", palette: palettePlain, want: "x"},
		{name: "monochrome keeps attributes", text: "\x1b[1;38;5;6mx\x1b[0m", palette: paletteMonochrome, want: "\x1b[1mx\x1b[0m"},
		{name: "monochrome drops a legacy color", text: "\x1b[4;31mx", palette: paletteMonochrome, want: "\x1b[4mx"},
		{name: "monochrome drops a sequence that was only color", text: "\x1b[38;5;6mx", palette: paletteMonochrome, want: "x"},
		{name: "ansi16 writes an index it already has as a legacy code", text: "\x1b[38;5;6mx", palette: paletteAnsi16, want: "\x1b[36mx"},
		{name: "ansi16 writes a bright index as a bright legacy code", text: "\x1b[38;5;9mx", palette: paletteAnsi16, want: "\x1b[91mx"},
		{name: "ansi16 maps an exact color to the nearest of sixteen", text: "\x1b[38;2;255;0;0mx", palette: paletteAnsi16, want: "\x1b[91mx"},
		{name: "ansi16 keeps a legacy color", text: "\x1b[31mx", palette: paletteAnsi16, want: "\x1b[31mx"},
		{name: "ansi256 keeps an index", text: "\x1b[38;5;200mx", palette: paletteAnsi256, want: "\x1b[38;5;200mx"},
		{name: "ansi256 maps an exact color into the cube", text: "\x1b[38;2;255;0;0mx", palette: paletteAnsi256, want: "\x1b[38;5;196mx"},
		{name: "ansi256 maps an exact background too", text: "\x1b[48;2;0;0;255mx", palette: paletteAnsi256, want: "\x1b[48;5;21mx"},
		{name: "a sequence that is no style is left alone", text: "\x1b[K\x1b[2Ax", palette: palettePlain, want: "\x1b[K\x1b[2Ax"},
		{name: "an empty parameter list is a reset", text: "\x1b[mx", palette: paletteMonochrome, want: "\x1b[0mx"},
		{name: "text without styling is left alone", text: "plain text", palette: palettePlain, want: "plain text"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := fitStyles(test.text, test.palette); got != test.want {
				t.Errorf("fitStyles(%q, %s) = %q, want %q", test.text, test.palette, got, test.want)
			}
		})
	}
}

func TestPaletteRGBFollowsXterm(t *testing.T) {
	tests := []struct {
		index int
		want  [3]int
	}{
		{index: 0, want: [3]int{0, 0, 0}},
		{index: 7, want: [3]int{0xc0, 0xc0, 0xc0}},
		{index: 9, want: [3]int{0xff, 0, 0}},
		// The first color of the cube, and the corner that is exactly red.
		{index: 16, want: [3]int{0, 0, 0}},
		{index: 196, want: [3]int{255, 0, 0}},
		{index: 231, want: [3]int{255, 255, 255}},
		// The gray ramp starts at 8 and steps by 10.
		{index: 232, want: [3]int{8, 8, 8}},
		{index: 255, want: [3]int{238, 238, 238}},
	}
	for _, test := range tests {
		red, green, blue := paletteRGB(test.index)
		if [3]int{red, green, blue} != test.want {
			t.Errorf("paletteRGB(%d) = %v, want %v", test.index, [3]int{red, green, blue}, test.want)
		}
	}
}

func TestNearestIndexNeverLeavesItsRange(t *testing.T) {
	// 0 to 15 follow the user's theme, so Ansi256 must never map into them however dark the color is.
	if got := nearestIndex(0, 0, 0, 16, 255); got < 16 {
		t.Errorf("nearestIndex for black over 16-255 = %d, want at least 16", got)
	}
	if got := nearestIndex(255, 255, 255, 0, 15); got != 15 {
		t.Errorf("nearestIndex for white over 0-15 = %d, want 15", got)
	}
}

func TestHostPaletteDetectionOrder(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want string
	}{
		{name: "a dumb terminal understands nothing", env: map[string]string{"TERM": "dumb", "COLORTERM": "truecolor"}, want: palettePlain},
		{name: "NO_COLOR declines color and nothing else", env: map[string]string{"TERM": "xterm-256color", "NO_COLOR": "1"}, want: paletteMonochrome},
		{name: "an empty NO_COLOR is not set", env: map[string]string{"TERM": "xterm-256color", "NO_COLOR": ""}, want: paletteAnsi256},
		{name: "COLORTERM wins over TERM", env: map[string]string{"TERM": "xterm-256color", "COLORTERM": "truecolor"}, want: paletteTrueColor},
		{name: "24bit is spelled either way", env: map[string]string{"TERM": "xterm", "COLORTERM": "24bit"}, want: paletteTrueColor},
		{name: "TERM mentioning 256color", env: map[string]string{"TERM": "screen-256color"}, want: paletteAnsi256},
		{name: "anything else has sixteen", env: map[string]string{"TERM": "xterm"}, want: paletteAnsi16},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// Set empty rather than unset: detection treats the two the same, and t.Setenv restores whatever the developer's shell had.
			for _, key := range []string{"TERM", "NO_COLOR", "COLORTERM"} {
				t.Setenv(key, test.env[key])
			}
			if got := hostPalette(); got != test.want {
				t.Errorf("hostPalette() = %s, want %s", got, test.want)
			}
		})
	}
}
