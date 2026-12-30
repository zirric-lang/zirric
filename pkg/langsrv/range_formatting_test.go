package langsrv

import (
	"testing"

	"github.com/tliron/glsp"
	protocol "github.com/tliron/glsp/protocol_3_16"
)

// applyEdits applies non-overlapping edits the way a client does, last first so earlier positions stay valid.
func applyEdits(t *testing.T, text string, edits []protocol.TextEdit) string {
	t.Helper()
	for i := len(edits) - 1; i >= 0; i-- {
		text = applyEdit(t, text, edits[i])
	}
	return text
}

func TestLineHunksReproduceTheChange(t *testing.T) {
	for _, tt := range []struct{ before, after string }{
		{"a\nb\nc\n", "a\nB\nc\n"},
		{"a\nb\nc\nd\ne\n", "A\nb\nc\nd\nE\n"},
		{"a\nb\n", "a\nx\ny\nb\n"},
		{"a\nx\ny\nb\n", "a\nb\n"},
		{"a\nb", "a\nb\n"},
		{"", "a\n"},
		{"a\nb\nc\n", "c\nb\na\n"},
	} {
		hunks := lineHunks(tt.before, tt.after)
		var edits []protocol.TextEdit
		for _, h := range hunks {
			edits = append(edits, h.edit)
		}
		if got := applyEdits(t, tt.before, edits); got != tt.after {
			t.Errorf("%q -> %q: applying %d hunks gave %q", tt.before, tt.after, len(hunks), got)
		}
	}
	if n := len(lineHunks("a\nb\nc\nd\ne\n", "A\nb\nc\nd\nE\n")); n != 2 {
		t.Errorf("two separate changes should be two hunks, got %d", n)
	}
}

func TestRangeFormattingOnlyTouchesSelection(t *testing.T) {
	src := "fn f() {\n      const x = 1+2\n}\n\nfn g() {\n      const y = 3+4\n}\n"
	ls := newFormattingServer(t, "main.zirr", src)
	format := func(r protocol.Range) string {
		edits, err := ls.textDocumentRangeFormatting(&glsp.Context{}, &protocol.DocumentRangeFormattingParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: "file:///main.zirr"},
			Range:        r,
		})
		if err != nil {
			t.Fatal(err)
		}
		return applyEdits(t, src, edits)
	}

	gOnly := format(protocol.Range{Start: protocol.Position{Line: 4}, End: protocol.Position{Line: 6, Character: 1}})
	if want := "fn f() {\n      const x = 1+2\n}\n\nfn g() {\n\tconst y = 3 + 4\n}\n"; gOnly != want {
		t.Errorf("formatting g:\ngot  %q\nwant %q", gOnly, want)
	}

	// Ending at the start of line 4 leaves line 4 out.
	fOnly := format(protocol.Range{Start: protocol.Position{Line: 1}, End: protocol.Position{Line: 4}})
	if want := "fn f() {\n\tconst x = 1 + 2\n}\n\nfn g() {\n      const y = 3+4\n}\n"; fOnly != want {
		t.Errorf("formatting f:\ngot  %q\nwant %q", fOnly, want)
	}

	if blank := format(protocol.Range{Start: protocol.Position{Line: 3}, End: protocol.Position{Line: 3}}); blank != src {
		t.Errorf("a selection without changes should change nothing, got %q", blank)
	}
}

func onType(t *testing.T, src, ch string, pos protocol.Position) string {
	t.Helper()
	ls := newFormattingServer(t, "main.zirr", src)
	edits, err := ls.textDocumentOnTypeFormatting(&glsp.Context{}, &protocol.DocumentOnTypeFormattingParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: "file:///main.zirr"},
			Position:     pos,
		},
		Ch: ch,
	})
	if err != nil {
		t.Fatal(err)
	}
	return applyEdits(t, src, edits)
}

func TestOnTypeFormattingClosingBraceFormatsItsBlock(t *testing.T) {
	src := "fn f() {\n      const x = 1+2\n}\n\nfn g() {\n      const y = \"}\"+\"{\"\n}\n"
	got := onType(t, src, "}", protocol.Position{Line: 6, Character: 1})
	if want := "fn f() {\n      const x = 1+2\n}\n\nfn g() {\n\tconst y = \"}\" + \"{\"\n}\n"; got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestOnTypeFormattingNewlineFormatsTheEndedLine(t *testing.T) {
	for _, tt := range []struct {
		name, src, want string
		pos             protocol.Position
	}{
		{
			name: "blank cursor line before closing brace",
			src:  "fn f() {\n      const a = 0+0\n      const x = 1+2\n\t\n}\n",
			pos:  protocol.Position{Line: 3, Character: 1},
			want: "fn f() {\n      const a = 0+0\n\tconst x = 1 + 2\n\t\n}\n",
		},
		{
			name: "cursor line holding the rest of a split line",
			src:  "fn f() {\n      const x = 1+2\n\tconst y = 2\n}\n",
			pos:  protocol.Position{Line: 2, Character: 1},
			want: "fn f() {\n\tconst x = 1 + 2\n\tconst y = 2\n}\n",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := onType(t, tt.src, "\n", tt.pos); got != tt.want {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
		})
	}
}
