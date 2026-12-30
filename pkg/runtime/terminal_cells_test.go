package runtime

import "testing"

func TestDisplayWidthCountsCells(t *testing.T) {
	tests := []struct {
		name string
		text string
		want int
	}{
		{name: "empty", text: "", want: 0},
		{name: "ascii", text: "hello", want: 5},
		{name: "a code point wider than its bytes", text: "café", want: 4},
		{name: "a wide character takes two cells", text: "日本", want: 4},
		{name: "an escape sequence takes none", text: "\x1b[1;31mred\x1b[0m", want: 3},
		{name: "an operating system command takes none", text: "\x1b]0;title\x07x", want: 1},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := displayWidth(test.text); got != test.want {
				t.Errorf("displayWidth(%q) = %d, want %d", test.text, got, test.want)
			}
		})
	}
}

func TestCutCellsKeepsStylingAndClosesIt(t *testing.T) {
	tests := []struct {
		name  string
		text  string
		width int
		want  string
	}{
		{name: "nothing fits in nothing", text: "abc", width: 0, want: ""},
		{name: "a plain cut", text: "abcdef", width: 3, want: "abc"},
		{name: "a wide character is not split", text: "日本", width: 3, want: "日"},
		{name: "styling is kept and closed", text: "\x1b[1mabcdef", width: 3, want: "\x1b[1mabc\x1b[0m"},
		{name: "styling already closed is not reopened", text: "\x1b[1mab\x1b[0mcdef", width: 4, want: "\x1b[1mab\x1b[0mcd"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := cutCells(test.text, test.width); got != test.want {
				t.Errorf("cutCells(%q, %d) = %q, want %q", test.text, test.width, got, test.want)
			}
		})
	}
}
