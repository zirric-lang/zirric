package runtime

import (
	"strings"
	"unicode/utf8"

	"github.com/mattn/go-runewidth"
)

// escapeLength returns how long the escape sequence starting at text is, or 1 when it is not one the terminal would swallow whole.
func escapeLength(text string) int {
	if len(text) == 0 || text[0] != 0x1b {
		return 1
	}
	if len(text) == 1 {
		return 1
	}
	switch text[1] {
	case '[':
		for i := 2; i < len(text); i++ {
			if text[i] >= 0x40 && text[i] <= 0x7e {
				return i + 1
			}
		}
		return len(text)
	case ']', 'P', 'X', '^', '_':
		for i := 2; i < len(text); i++ {
			if text[i] == 0x07 {
				return i + 1
			}
			if text[i] == 0x1b && i+1 < len(text) && text[i+1] == '\\' {
				return i + 2
			}
		}
		return len(text)
	}
	return 2
}

// displayWidth counts the cells text occupies on screen. Escape sequences count zero, most characters one, and a wide character two.
func displayWidth(text string) int {
	width := 0
	for index := 0; index < len(text); {
		if text[index] == 0x1b {
			index += escapeLength(text[index:])
			continue
		}
		character, size := utf8.DecodeRuneInString(text[index:])
		width += runewidth.RuneWidth(character)
		index += size
	}
	return width
}

// cutCells returns the longest prefix of text filling at most width cells, keeping the escape sequences inside it and closing any styling it opened.
func cutCells(text string, width int) string {
	if width <= 0 {
		return ""
	}
	var kept strings.Builder
	filled := 0
	styled := false
	for index := 0; index < len(text); {
		if text[index] == 0x1b {
			length := escapeLength(text[index:])
			sequence := text[index : index+length]
			kept.WriteString(sequence)
			if strings.HasSuffix(sequence, "m") {
				styled = sequence != "\x1b[0m"
			}
			index += length
			continue
		}
		character, size := utf8.DecodeRuneInString(text[index:])
		cells := runewidth.RuneWidth(character)
		if filled+cells > width {
			break
		}
		kept.WriteString(text[index : index+size])
		filled += cells
		index += size
	}
	if styled {
		kept.WriteString("\x1b[0m")
	}
	return kept.String()
}
