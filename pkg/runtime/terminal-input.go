package runtime

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

type termEventKind int

const (
	termKey termEventKind = iota
	termPaste
	termMouse
	termResize
)

// termEvent is one decoded terminal event, before it becomes a terminal.Event value.
type termEvent struct {
	kind   termEventKind
	name   string
	text   string
	button string
	x      int
	y      int
	width  int
	height int
}

// termDecoder turns raw terminal bytes into events, keeping whatever is not yet a whole sequence.
// A terminal splits an escape sequence across reads at its whim, so the bytes of one are decoded wherever they happen to arrive.
type termDecoder struct {
	buf     []byte
	paste   []byte
	inPaste bool
}

const pasteEnd = "\x1b[201~"

// decode consumes what it can and returns the events it recognized.
// flush reads an incomplete escape sequence as the keys it is made of, which is the only way to tell a lone ESC from the start of one.
func (d *termDecoder) decode(flush bool) []termEvent {
	var out []termEvent
	for len(d.buf) > 0 {
		if d.inPaste {
			taken, done := d.pasteStep(flush)
			if !taken {
				return out
			}
			if done {
				out = append(out, termEvent{kind: termPaste, text: string(d.paste)})
				d.paste = nil
				d.inPaste = false
			}
			continue
		}
		events, used, ok := d.step(flush)
		if !ok {
			return out
		}
		d.buf = d.buf[used:]
		for _, event := range events {
			if event.kind == termKey && event.name == "_pastestart" {
				d.inPaste = true
				continue
			}
			if event.kind == termKey && event.name == "" {
				continue
			}
			out = append(out, event)
		}
	}
	return out
}

// pasteStep moves one step through a paste. taken reports whether it could, done whether the paste ended here.
func (d *termDecoder) pasteStep(flush bool) (bool, bool) {
	if strings.HasPrefix(string(d.buf), pasteEnd) {
		d.buf = d.buf[len(pasteEnd):]
		return true, true
	}
	if !flush && len(d.buf) < len(pasteEnd) && strings.HasPrefix(pasteEnd, string(d.buf)) {
		return false, false
	}
	d.paste = append(d.paste, d.buf[0])
	d.buf = d.buf[1:]
	return true, false
}

func (d *termDecoder) step(flush bool) ([]termEvent, int, bool) {
	b := d.buf
	switch {
	case b[0] == 0x1b:
		return d.escape(flush)
	case b[0] == 0x20:
		return single(keyEvent("space", " ")), 1, true
	case b[0] < 0x20 || b[0] == 0x7f:
		return single(controlKey(b[0])), 1, true
	}
	if !utf8.FullRune(b) {
		if !flush {
			return nil, 0, false
		}
		return nil, 1, true
	}
	character, size := utf8.DecodeRune(b)
	if character == utf8.RuneError {
		return nil, size, true
	}
	text := string(character)
	return single(keyEvent(text, text)), size, true
}

func (d *termDecoder) escape(flush bool) ([]termEvent, int, bool) {
	b := d.buf
	if len(b) == 1 {
		if !flush {
			return nil, 0, false
		}
		return single(keyEvent("esc", "")), 1, true
	}
	switch b[1] {
	case '[':
		return d.csi(flush)
	case 'O':
		if len(b) < 3 {
			if !flush {
				return nil, 0, false
			}
			return single(keyEvent("esc", "")), 1, true
		}
		if name, ok := ss3Name(b[2]); ok {
			return single(keyEvent(name, "")), 3, true
		}
		return single(keyEvent("alt+O", "")), 2, true
	case 0x1b:
		return single(keyEvent("esc", "")), 1, true
	}
	// Alt is the terminal sending ESC before the key itself, so the key is decoded and then renamed.
	inner := &termDecoder{buf: b[1:]}
	events, used, ok := inner.step(flush)
	if !ok {
		return nil, 0, false
	}
	altered := make([]termEvent, 0, len(events))
	for _, event := range events {
		if event.kind == termKey {
			event.name = withAlt(event.name)
			event.text = ""
		}
		altered = append(altered, event)
	}
	return altered, used + 1, true
}

func (d *termDecoder) csi(flush bool) ([]termEvent, int, bool) {
	b := d.buf
	index := 2
	private := byte(0)
	if index < len(b) && b[index] >= 0x3c && b[index] <= 0x3f {
		private = b[index]
		index++
	}
	start := index
	for index < len(b) && b[index] >= 0x30 && b[index] <= 0x3b {
		index++
	}
	params := string(b[start:index])
	for index < len(b) && b[index] >= 0x20 && b[index] <= 0x2f {
		index++
	}
	if index >= len(b) || b[index] < 0x40 || b[index] > 0x7e {
		if !flush && index >= len(b) {
			return nil, 0, false
		}
		// Not a sequence this terminal speaks: the ESC stands on its own and the rest is read again as itself.
		return single(keyEvent("esc", "")), 1, true
	}
	final := b[index]
	used := index + 1

	if private == '<' && (final == 'M' || final == 'm') {
		return single(mouseEvent(params, final)), used, true
	}
	if private != 0 {
		return nil, used, true
	}

	fields := strings.Split(params, ";")
	mods := 0
	if len(fields) >= 2 {
		if value, err := strconv.Atoi(fields[1]); err == nil && value > 1 {
			mods = value - 1
		}
	}

	if final == '~' {
		first, err := strconv.Atoi(fields[0])
		if err != nil {
			return nil, used, true
		}
		if first == 200 {
			return single(keyEvent("_pastestart", "")), used, true
		}
		if first == 201 {
			return nil, used, true
		}
		name, ok := tildeName(first)
		if !ok {
			return nil, used, true
		}
		return single(keyEvent(applyMods(name, mods), "")), used, true
	}
	name, ok := finalName(final)
	if !ok {
		return nil, used, true
	}
	return single(keyEvent(applyMods(name, mods), "")), used, true
}

func mouseEvent(params string, final byte) termEvent {
	fields := strings.Split(params, ";")
	numbers := make([]int, 3)
	for i := range numbers {
		if i < len(fields) {
			numbers[i], _ = strconv.Atoi(fields[i])
		}
	}
	code := numbers[0]
	button := ""
	switch {
	case code&64 != 0:
		if code&1 == 0 {
			button = "wheelup"
		} else {
			button = "wheeldown"
		}
	case code&32 != 0:
		button = "motion"
	case final == 'm':
		button = "release"
	default:
		switch code & 3 {
		case 0:
			button = "left"
		case 1:
			button = "middle"
		case 2:
			button = "right"
		}
	}
	// A terminal counts its cells from one; a program counts from zero, as it does everywhere else.
	return termEvent{kind: termMouse, button: button, x: numbers[1] - 1, y: numbers[2] - 1}
}

func finalName(final byte) (string, bool) {
	switch final {
	case 'A':
		return "up", true
	case 'B':
		return "down", true
	case 'C':
		return "right", true
	case 'D':
		return "left", true
	case 'F':
		return "end", true
	case 'H':
		return "home", true
	case 'P':
		return "f1", true
	case 'Q':
		return "f2", true
	case 'S':
		return "f4", true
	case 'Z':
		return "shift+tab", true
	}
	return "", false
}

func ss3Name(final byte) (string, bool) {
	if final == 'R' {
		return "f3", true
	}
	return finalName(final)
}

func tildeName(code int) (string, bool) {
	switch code {
	case 1, 7:
		return "home", true
	case 2:
		return "insert", true
	case 3:
		return "delete", true
	case 4, 8:
		return "end", true
	case 5:
		return "pgup", true
	case 6:
		return "pgdown", true
	case 11:
		return "f1", true
	case 12:
		return "f2", true
	case 13:
		return "f3", true
	case 14:
		return "f4", true
	case 15:
		return "f5", true
	case 17:
		return "f6", true
	case 18:
		return "f7", true
	case 19:
		return "f8", true
	case 20:
		return "f9", true
	case 21:
		return "f10", true
	case 23:
		return "f11", true
	case 24:
		return "f12", true
	}
	return "", false
}

func controlKey(code byte) termEvent {
	switch code {
	case 0x00:
		return keyEvent("ctrl+space", "")
	case 0x08, 0x7f:
		return keyEvent("backspace", "")
	case 0x09:
		return keyEvent("tab", "")
	case 0x0a, 0x0d:
		return keyEvent("enter", "")
	case 0x1c:
		return keyEvent("ctrl+\\", "")
	case 0x1d:
		return keyEvent("ctrl+]", "")
	case 0x1e:
		return keyEvent("ctrl+^", "")
	case 0x1f:
		return keyEvent("ctrl+_", "")
	}
	if code >= 0x01 && code <= 0x1a {
		return keyEvent("ctrl+"+string(rune('a'+code-1)), "")
	}
	return keyEvent("", "")
}

// applyMods writes the modifiers a terminal reports as a number, in the one order a name is spelled: ctrl, then alt, then shift.
func applyMods(name string, mods int) string {
	if mods&4 != 0 {
		name = "ctrl+" + name
	}
	if mods&2 != 0 {
		name = withAlt(name)
	}
	if mods&1 != 0 {
		name = withShift(name)
	}
	return name
}

func withAlt(name string) string {
	if rest, found := strings.CutPrefix(name, "ctrl+"); found {
		return "ctrl+alt+" + rest
	}
	return "alt+" + name
}

func withShift(name string) string {
	for _, prefix := range []string{"ctrl+alt+", "ctrl+", "alt+"} {
		if rest, found := strings.CutPrefix(name, prefix); found {
			return prefix + "shift+" + rest
		}
	}
	return "shift+" + name
}

func keyEvent(name string, text string) termEvent {
	return termEvent{kind: termKey, name: name, text: text}
}

func single(event termEvent) []termEvent {
	return []termEvent{event}
}
