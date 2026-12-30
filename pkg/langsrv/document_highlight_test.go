package langsrv

import (
	"testing"

	"github.com/go-git/go-billy/v5/memfs"
	protocol "github.com/tliron/glsp/protocol_3_16"
)

func newTestLangserver(t *testing.T, files map[string]string) *zirricLangserver {
	t.Helper()
	base := memfs.New()
	for path, src := range files {
		writeFile(t, base, path, src)
	}
	ls := &zirricLangserver{
		docs:     newDocumentStore(),
		diagURIs: make(map[protocol.DocumentUri]struct{}),
		openDocs: make(map[string]protocol.DocumentUri),
	}
	ls.setFilesystem(base, "/")
	return ls
}

func TestDocumentHighlight(t *testing.T) {
	type hl struct {
		line, char uint32
		kind       protocol.DocumentHighlightKind
	}
	read, write := protocol.DocumentHighlightKindRead, protocol.DocumentHighlightKindWrite
	tests := []struct {
		name  string
		files map[string]string
		uri   string
		pos   protocol.Position
		want  []hl
	}{
		{
			name:  "top-level function from a call",
			files: map[string]string{"main.zirr": "fn greet(name) {}\nfn main() { greet(1) }\nfn run() { greet(2) }"},
			uri:   "file:///main.zirr",
			pos:   protocol.Position{Line: 1, Character: 13},
			want:  []hl{{0, 3, write}, {1, 12, read}, {2, 11, read}},
		},
		{
			name:  "parameter stays inside its function",
			files: map[string]string{"main.zirr": "fn a(x) { x }\nfn b(x) { x }"},
			uri:   "file:///main.zirr",
			pos:   protocol.Position{Line: 1, Character: 10},
			want:  []hl{{1, 5, write}, {1, 10, read}},
		},
		{
			name: "imported member only in the requesting file",
			files: map[string]string{
				"flow/types.zirr": "mod flow\nfn helper() {}\n",
				"main.zirr":       "mod main\nimport flow\nconst x = flow.helper()\nconst y = flow.helper()\n",
			},
			uri:  "file:///main.zirr",
			pos:  protocol.Position{Line: 2, Character: 16},
			want: []hl{{2, 15, read}, {3, 15, read}},
		},
		{
			name:  "nothing on whitespace",
			files: map[string]string{"main.zirr": "fn greet() {}"},
			uri:   "file:///main.zirr",
			pos:   protocol.Position{Line: 0, Character: 2},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ls := newTestLangserver(t, tt.files)
			got, err := ls.textDocumentDocumentHighlight(nil, &protocol.DocumentHighlightParams{
				TextDocumentPositionParams: protocol.TextDocumentPositionParams{
					TextDocument: protocol.TextDocumentIdentifier{URI: protocol.DocumentUri(tt.uri)},
					Position:     tt.pos,
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("got %d highlights %+v, want %d", len(got), got, len(tt.want))
			}
			for i, w := range tt.want {
				g := got[i]
				if g.Range.Start.Line != w.line || g.Range.Start.Character != w.char || g.Kind == nil || *g.Kind != w.kind {
					t.Errorf("highlight %d = %+v kind %v, want %d:%d kind %v", i, g.Range.Start, *g.Kind, w.line, w.char, w.kind)
				}
			}
		})
	}
}
