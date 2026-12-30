package langsrv

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	protocol "github.com/tliron/glsp/protocol_3_16"
)

func TestSelectionRange(t *testing.T) {
	src := "data Point { x }\n\n@Default(1)\nfn add(a: Int, b) -> Int {\n\tconst s = \"hi (\"\n\tif a > 1 {\n\t\treturn foo(a + b, [1, 2])\n\t}\n\tPoint(a).x\n}\n"
	fnDecl := "@Default(1)\nfn add(a: Int, b) -> Int {\n\tconst s = \"hi (\"\n\tif a > 1 {\n\t\treturn foo(a + b, [1, 2])\n\t}\n\tPoint(a).x\n}"
	fnLit := "(a: Int, b) -> Int {\n\tconst s = \"hi (\"\n\tif a > 1 {\n\t\treturn foo(a + b, [1, 2])\n\t}\n\tPoint(a).x\n}"
	tests := []struct {
		name string
		pos  protocol.Position
		want []string
	}{
		{
			name: "argument in a nested call",
			pos:  protocol.Position{Line: 6, Character: 18},
			want: []string{"b", "a + b", "foo(a + b, [1, 2])", "return foo(a + b, [1, 2])", "if a > 1 {\n\t\treturn foo(a + b, [1, 2])\n\t}", fnLit, fnDecl, src},
		},
		{
			name: "string holding a bracket",
			pos:  protocol.Position{Line: 4, Character: 13},
			want: []string{"hi", "\"hi (\"", "const s = \"hi (\"", fnLit, fnDecl, src},
		},
		{
			name: "attribute",
			pos:  protocol.Position{Line: 2, Character: 3},
			want: []string{"Default", "@Default(1)", fnDecl, src},
		},
	}
	ls := newTestLangserver(t, map[string]string{"main.zirr": src})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, err := ls.textDocumentSelectionRange(nil, &protocol.SelectionRangeParams{
				TextDocument: protocol.TextDocumentIdentifier{URI: "file:///main.zirr"},
				Positions:    []protocol.Position{tt.pos},
			})
			if err != nil || len(res) != 1 {
				t.Fatalf("got %v, %v", res, err)
			}
			var got []string
			for r := &res[0]; r != nil; r = r.Parent {
				s, e := r.Range.IndexesIn(src)
				got = append(got, src[s:e])
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("(-want +got):\n%s", diff)
			}
		})
	}
}

func TestSelectionRangeWithParseErrors(t *testing.T) {
	src := "fn f( {\n"
	ls := newTestLangserver(t, map[string]string{"main.zirr": src})
	res, err := ls.textDocumentSelectionRange(nil, &protocol.SelectionRangeParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: "file:///main.zirr"},
		Positions:    []protocol.Position{{Line: 0, Character: 3}},
	})
	if err != nil || len(res) != 1 {
		t.Fatalf("got %v, %v", res, err)
	}
	r := res[0]
	for r.Parent != nil {
		r = *r.Parent
	}
	if s, e := r.Range.IndexesIn(src); src[s:e] != src {
		t.Errorf("outermost range should be the whole file, got %q", src[s:e])
	}
}
