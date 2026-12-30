package runtime

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestTermDecoderNamesKeys(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  []termEvent
	}{
		{name: "a printable key inserts itself", input: "a", want: []termEvent{keyEvent("a", "a")}},
		{name: "an uppercase letter is what was typed", input: "A", want: []termEvent{keyEvent("A", "A")}},
		{name: "the space bar is spelled out", input: " ", want: []termEvent{keyEvent("space", " ")}},
		{name: "a multi-byte character is one key", input: "ä", want: []termEvent{keyEvent("ä", "ä")}},
		{name: "enter", input: "\r", want: []termEvent{keyEvent("enter", "")}},
		{name: "tab", input: "\t", want: []termEvent{keyEvent("tab", "")}},
		{name: "backspace", input: "\x7f", want: []termEvent{keyEvent("backspace", "")}},
		{name: "a control character is ctrl plus its letter", input: "\x03", want: []termEvent{keyEvent("ctrl+c", "")}},
		{name: "arrow keys", input: "\x1b[A\x1b[B\x1b[C\x1b[D", want: []termEvent{
			keyEvent("up", ""), keyEvent("down", ""), keyEvent("right", ""), keyEvent("left", ""),
		}},
		{name: "movement keys", input: "\x1b[H\x1b[F\x1b[5~\x1b[6~", want: []termEvent{
			keyEvent("home", ""), keyEvent("end", ""), keyEvent("pgup", ""), keyEvent("pgdown", ""),
		}},
		{name: "editing keys", input: "\x1b[2~\x1b[3~", want: []termEvent{keyEvent("insert", ""), keyEvent("delete", "")}},
		{name: "function keys from SS3 and CSI", input: "\x1bOP\x1bOR\x1b[15~\x1b[24~", want: []termEvent{
			keyEvent("f1", ""), keyEvent("f3", ""), keyEvent("f5", ""), keyEvent("f12", ""),
		}},
		{name: "shift tab", input: "\x1b[Z", want: []termEvent{keyEvent("shift+tab", "")}},
		{name: "modifiers come in one fixed order", input: "\x1b[1;5A\x1b[1;3A\x1b[1;2A\x1b[1;7D", want: []termEvent{
			keyEvent("ctrl+up", ""), keyEvent("alt+up", ""), keyEvent("shift+up", ""), keyEvent("ctrl+alt+left", ""),
		}},
		{name: "alt is the terminal sending esc first", input: "\x1ba", want: []termEvent{keyEvent("alt+a", "")}},
		{name: "a mouse press reports a cell counted from zero", input: "\x1b[<0;10;5M", want: []termEvent{
			{kind: termMouse, button: "left", x: 9, y: 4},
		}},
		{name: "a wheel and a release", input: "\x1b[<64;1;1M\x1b[<0;1;1m", want: []termEvent{
			{kind: termMouse, button: "wheelup", x: 0, y: 0},
			{kind: termMouse, button: "release", x: 0, y: 0},
		}},
		{name: "a paste arrives as one event", input: "\x1b[200~two words\x1b[201~", want: []termEvent{
			{kind: termPaste, text: "two words"},
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			decoder := &termDecoder{buf: []byte(test.input)}
			got := decoder.decode(true)
			if diff := cmp.Diff(test.want, got, cmp.AllowUnexported(termEvent{})); diff != "" {
				t.Errorf("decode(%q) mismatch (-want +got):\n%s", test.input, diff)
			}
		})
	}
}

func TestTermDecoderWaitsForTheRestOfASequence(t *testing.T) {
	decoder := &termDecoder{}
	decoder.buf = append(decoder.buf, []byte("\x1b[")...)
	if events := decoder.decode(false); len(events) != 0 {
		t.Fatalf("an incomplete sequence decoded to %v", events)
	}
	decoder.buf = append(decoder.buf, 'A')
	want := []termEvent{keyEvent("up", "")}
	if diff := cmp.Diff(want, decoder.decode(false), cmp.AllowUnexported(termEvent{})); diff != "" {
		t.Errorf("the rest of the sequence mismatch (-want +got):\n%s", diff)
	}
}

func TestTermDecoderReadsALoneEscapeOnlyOnceNothingFollows(t *testing.T) {
	decoder := &termDecoder{buf: []byte{0x1b}}
	if events := decoder.decode(false); len(events) != 0 {
		t.Fatalf("a lone escape decoded to %v before anything could follow it", events)
	}
	want := []termEvent{keyEvent("esc", "")}
	if diff := cmp.Diff(want, decoder.decode(true), cmp.AllowUnexported(termEvent{})); diff != "" {
		t.Errorf("flushed escape mismatch (-want +got):\n%s", diff)
	}
}

func TestTermDecoderKeepsAPasteSplitAcrossReads(t *testing.T) {
	decoder := &termDecoder{buf: []byte("\x1b[200~one")}
	if events := decoder.decode(false); len(events) != 0 {
		t.Fatalf("an unfinished paste decoded to %v", events)
	}
	decoder.buf = append(decoder.buf, []byte(" two\x1b[201~")...)
	want := []termEvent{{kind: termPaste, text: "one two"}}
	if diff := cmp.Diff(want, decoder.decode(false), cmp.AllowUnexported(termEvent{})); diff != "" {
		t.Errorf("paste mismatch (-want +got):\n%s", diff)
	}
}

func TestTerminalModeSequences(t *testing.T) {
	setUp, restore := terminalModeSequences(Array{})
	if setUp != "\x1b[?25l" || restore != "\x1b[?25h" {
		t.Errorf("a program that asks for nothing still hides the cursor, got %q and %q", setUp, restore)
	}
}
