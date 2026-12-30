package langsrv

import (
	"strings"
	"testing"

	protocol "github.com/tliron/glsp/protocol_3_16"
)

func TestTypeDefinition(t *testing.T) {
	geo := "mod geo\n\ndata Point {\n\tx: Int\n}\n\nfn origin() -> Point { Point(0) }\n"
	tests := []struct {
		name     string
		files    map[string]string
		path     string
		pos      protocol.Position
		wantNil  bool
		wantURI  string // suffix
		wantLine uint32
		wantChar uint32
	}{
		{
			name:  "constant with a type hint",
			files: map[string]string{"main.zirr": "data Point { x }\nconst p: Point = Point(1)\n"},
			path:  "main.zirr", pos: protocol.Position{Line: 1, Character: 6},
			wantURI: "main.zirr", wantLine: 0, wantChar: 5,
		},
		{
			name:  "constant constructed without a hint",
			files: map[string]string{"main.zirr": "data Point { x }\nconst p = Point(1)\nconst q = p\n"},
			path:  "main.zirr", pos: protocol.Position{Line: 2, Character: 10},
			wantURI: "main.zirr", wantLine: 0, wantChar: 5,
		},
		{
			name:  "optional parameter names its element",
			files: map[string]string{"main.zirr": "data Point { x }\nfn f(p: Point?) { p }\n"},
			path:  "main.zirr", pos: protocol.Position{Line: 1, Character: 18},
			wantURI: "main.zirr", wantLine: 0, wantChar: 5,
		},
		{
			name:  "function return type",
			files: map[string]string{"main.zirr": "data Point { x }\nfn origin() -> Point { Point(0) }\n"},
			path:  "main.zirr", pos: protocol.Position{Line: 1, Character: 4},
			wantURI: "main.zirr", wantLine: 0, wantChar: 5,
		},
		{
			name:  "field through a member access",
			files: map[string]string{"main.zirr": "data Name { v }\ndata Person {\n\tname: Name\n}\nfn f(p: Person) { p.name }\n"},
			path:  "main.zirr", pos: protocol.Position{Line: 4, Character: 21},
			wantURI: "main.zirr", wantLine: 0, wantChar: 5,
		},
		{
			name: "imported member resolves in its own module",
			files: map[string]string{
				"geo/geo.zirr": geo,
				"main.zirr":    "mod main\n\nimport geo\n\nconst x = geo.origin()\n",
			},
			path: "main.zirr", pos: protocol.Position{Line: 4, Character: 16},
			wantURI: "geo/geo.zirr", wantLine: 2, wantChar: 5,
		},
		{
			name: "qualified type hint",
			files: map[string]string{
				"geo/geo.zirr": geo,
				"main.zirr":    "mod main\n\nimport geo\n\nfn f(p: geo.Point) { p }\n",
			},
			path: "main.zirr", pos: protocol.Position{Line: 4, Character: 21},
			wantURI: "geo/geo.zirr", wantLine: 2, wantChar: 5,
		},
		{
			name:  "prelude type",
			files: map[string]string{"main.zirr": "mod main\n\nfn f(o: Option) { o }\n"},
			path:  "main.zirr", pos: protocol.Position{Line: 2, Character: 18},
			wantURI: "prelude/option.zirr", wantLine: 14, wantChar: 6,
		},
		{
			name:  "value without a known type",
			files: map[string]string{"main.zirr": "fn f(p) { p }\n"},
			path:  "main.zirr", pos: protocol.Position{Line: 0, Character: 10},
			wantNil: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ls := newTestLangserver(t, tt.files)
			result, err := ls.textDocumentTypeDefinition(nil, &protocol.TypeDefinitionParams{
				TextDocumentPositionParams: protocol.TextDocumentPositionParams{
					TextDocument: protocol.TextDocumentIdentifier{URI: protocol.DocumentUri("file:///" + tt.path)},
					Position:     tt.pos,
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			loc, _ := result.(*protocol.Location)
			if tt.wantNil {
				if loc != nil {
					t.Fatalf("want nothing, got %+v", loc)
				}
				return
			}
			if loc == nil {
				t.Fatalf("want a location, got %v", result)
			}
			if !strings.HasSuffix(string(loc.URI), tt.wantURI) || loc.Range.Start.Line != tt.wantLine || loc.Range.Start.Character != tt.wantChar {
				t.Errorf("got %s %d:%d, want …%s %d:%d", loc.URI, loc.Range.Start.Line, loc.Range.Start.Character, tt.wantURI, tt.wantLine, tt.wantChar)
			}
		})
	}
}
