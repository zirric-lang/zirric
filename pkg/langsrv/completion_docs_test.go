package langsrv

import (
	"testing"

	protocol "github.com/tliron/glsp/protocol_3_16"
)

func completionDocs(t *testing.T, ls *zirricLangserver, path string, pos protocol.Position) map[string]string {
	t.Helper()
	items, err := ls.completionItemsForFile(path, pos)
	if err != nil {
		t.Fatal(err)
	}
	docs := make(map[string]string)
	for _, item := range items {
		if mc, ok := item.Documentation.(protocol.MarkupContent); ok {
			docs[item.Label] = mc.Value
		} else {
			docs[item.Label] = ""
		}
	}
	return docs
}

func TestCompletionCarriesDocs(t *testing.T) {
	tests := []struct {
		name  string
		files map[string]string
		path  string
		pos   protocol.Position
		label string
		want  string
	}{
		{
			name:  "global function",
			files: map[string]string{"main.zirr": "// Says hello.\nfn greet() {}\n\nconst x = \n"},
			path:  "main.zirr",
			pos:   protocol.Position{Line: 3, Character: 10},
			label: "greet",
			want:  "Says hello.",
		},
		{
			name:  "undocumented function",
			files: map[string]string{"main.zirr": "fn greet() {}\n\nconst x = \n"},
			path:  "main.zirr",
			pos:   protocol.Position{Line: 2, Character: 10},
			label: "greet",
			want:  "",
		},
		{
			name: "imported module member",
			files: map[string]string{
				"flow/types.zirr": "mod flow\n\n// Helps out.\nfn helper() {}\n",
				"main.zirr":       "mod main\n\nimport flow\n\nconst x = flow.\n",
			},
			path:  "main.zirr",
			pos:   protocol.Position{Line: 4, Character: 15},
			label: "helper",
			want:  "Helps out.",
		},
		{
			name:  "data field",
			files: map[string]string{"main.zirr": "data Point {\n\t// The horizontal part.\n\tx\n}\n\nfn f(p: Point) {\n\tp.\n}\n"},
			path:  "main.zirr",
			pos:   protocol.Position{Line: 6, Character: 3},
			label: "x",
			want:  "The horizontal part.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ls := newTestLangserver(t, tt.files)
			docs := completionDocs(t, ls, tt.path, tt.pos)
			got, ok := docs[tt.label]
			if !ok {
				t.Fatalf("no %q among %d items", tt.label, len(docs))
			}
			if got != tt.want {
				t.Errorf("docs of %q = %q, want %q", tt.label, got, tt.want)
			}
		})
	}
}
