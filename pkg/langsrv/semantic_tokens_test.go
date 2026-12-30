package langsrv

import (
	"fmt"
	"strings"
	"testing"

	protocol "github.com/tliron/glsp/protocol_3_16"
)

// decodeSemanticTokens turns the relative encoding back into "text type [modifiers]" lines.
func decodeSemanticTokens(t *testing.T, src string, data []protocol.UInteger) []string {
	t.Helper()
	if len(data)%5 != 0 {
		t.Fatalf("data length %d is no multiple of 5", len(data))
	}
	lines := strings.Split(src, "\n")
	var out []string
	var line, char protocol.UInteger
	for i := 0; i < len(data); i += 5 {
		if data[i] > 0 {
			line += data[i]
			char = data[i+1]
		} else {
			char += data[i+1]
		}
		word := lines[line][char : char+data[i+2]]
		desc := word + " " + semanticTokenTypes[data[i+3]]
		for bit, name := range semanticTokenModifiers {
			if data[i+4]&(1<<bit) != 0 {
				desc += " " + name
			}
		}
		out = append(out, desc)
	}
	return out
}

func TestSemanticTokens(t *testing.T) {
	src := "mod main\n\nimport geo\n\n@Default(1)\ndata Person {\n\tname: String\n}\n\nfn greet(p: Person, n) -> geo.Point {\n\tconst v = p.name\n\tgeo.origin(n, v)\n}\n"
	ls := newTestLangserver(t, map[string]string{
		"geo/geo.zirr": "mod geo\n\ndata Point { x }\n\nfn origin(a, b) -> Point { Point(a) }\n",
		"main.zirr":    src,
	})
	result, err := ls.textDocumentSemanticTokensFull(nil, &protocol.SemanticTokensParams{TextDocument: protocol.TextDocumentIdentifier{URI: "file:///main.zirr"}})
	if err != nil {
		t.Fatal(err)
	}
	got := decodeSemanticTokens(t, src, result.Data)
	for _, want := range []string{
		"main namespace declaration",
		"geo namespace declaration",
		"Default decorator",
		"Person struct declaration",
		"name property declaration",
		"String class defaultLibrary",
		"greet function declaration",
		"p parameter declaration",
		"Person struct",
		"geo namespace",
		"Point struct",
		"v variable declaration readonly",
		"name property",
		"origin function",
		"n parameter",
	} {
		if !containsLine(got, want) {
			t.Errorf("missing %q in\n%s", want, strings.Join(got, "\n"))
		}
	}

	ranged, err := ls.textDocumentSemanticTokensRange(nil, &protocol.SemanticTokensRangeParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: "file:///main.zirr"},
		Range:        protocol.Range{Start: protocol.Position{Line: 11}, End: protocol.Position{Line: 12}},
	})
	if err != nil {
		t.Fatal(err)
	}
	gotRange := decodeSemanticTokens(t, src, ranged.(*protocol.SemanticTokens).Data)
	if want := []string{"geo namespace", "origin function", "n parameter", "v variable readonly"}; fmt.Sprint(gotRange) != fmt.Sprint(want) {
		t.Errorf("range: got %v, want %v", gotRange, want)
	}
}

func containsLine(lines []string, want string) bool {
	for _, l := range lines {
		if l == want {
			return true
		}
	}
	return false
}
