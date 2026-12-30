package langsrv

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	protocol "github.com/tliron/glsp/protocol_3_16"
)

func implementationsAt(t *testing.T, ls *zirricLangserver, path string, pos protocol.Position) []string {
	t.Helper()
	result, err := ls.textDocumentImplementation(nil, &protocol.ImplementationParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: protocol.DocumentUri("file:///" + path)},
			Position:     pos,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	locs, _ := result.([]protocol.Location)
	var got []string
	for _, l := range locs {
		got = append(got, fmt.Sprintf("%s:%d:%d", strings.TrimPrefix(string(l.URI), "file:///"), l.Range.Start.Line, l.Range.Start.Character))
	}
	return got
}

func TestImplementationUnionMembers(t *testing.T) {
	ls := newTestLangserver(t, map[string]string{
		"main.zirr": "data Circle { r }\n\nunion Shape {\n\tCircle\n\tdata Square { side }\n}\n\nfn f(s: Shape) { s }\n",
	})
	want := []string{"main.zirr:0:5", "main.zirr:4:6"}
	for _, pos := range []protocol.Position{{Line: 2, Character: 7}, {Line: 7, Character: 9}} {
		if diff := cmp.Diff(want, implementationsAt(t, ls, "main.zirr", pos)); diff != "" {
			t.Errorf("at %v (-want +got):\n%s", pos, diff)
		}
	}
}

func TestImplementationPreludeUnion(t *testing.T) {
	ls := newTestLangserver(t, map[string]string{"main.zirr": "mod main\n\nfn f(o: Option) { o }\n"})
	got := implementationsAt(t, ls, "main.zirr", protocol.Position{Line: 2, Character: 9})
	if len(got) != 2 || !strings.Contains(got[0], "prelude/option.zirr") {
		t.Errorf("want Some and None in the prelude, got %v", got)
	}
}

func TestImplementationAttributeApplications(t *testing.T) {
	ls := newTestLangserver(t, map[string]string{
		"marks/marks.zirr": "mod marks\n\nattr Marked {}\n\n@Marked()\nfn inside() {}\n",
		"main.zirr":        "mod main\n\nimport marks\n\n@marks.Marked()\ndata Qualified {}\n\nfn plain() {}\n",
		"user/user.zirr":   "mod user\n\nimport marks { Marked }\n\ndata Fields {\n\t@Marked()\n\tx\n}\n",
		"other/other.zirr": "mod other\n\nattr Marked {}\n\n@Marked()\nfn unrelated() {}\n",
	})
	want := []string{"main.zirr:5:5", "marks/marks.zirr:5:3", "user/user.zirr:6:1"}
	for _, at := range []struct {
		path string
		pos  protocol.Position
	}{
		{"marks/marks.zirr", protocol.Position{Line: 2, Character: 6}},
		{"main.zirr", protocol.Position{Line: 4, Character: 8}},
		{"user/user.zirr", protocol.Position{Line: 5, Character: 3}},
	} {
		if diff := cmp.Diff(want, implementationsAt(t, ls, at.path, at.pos)); diff != "" {
			t.Errorf("from %s %v (-want +got):\n%s", at.path, at.pos, diff)
		}
	}
}

func TestImplementationNothingForFunctions(t *testing.T) {
	ls := newTestLangserver(t, map[string]string{"main.zirr": "fn f() {}\n"})
	if got := implementationsAt(t, ls, "main.zirr", protocol.Position{Line: 0, Character: 3}); got != nil {
		t.Errorf("got %v", got)
	}
}
