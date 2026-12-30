package langsrv

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	protocol "github.com/tliron/glsp/protocol_3_16"
)

func describeTypeItems(items []typeHierarchyItem) []string {
	var out []string
	for _, item := range items {
		out = append(out, fmt.Sprintf("%s %s:%d", item.Name, strings.TrimPrefix(string(item.URI), "file:///"), item.SelectionRange.Start.Line))
	}
	return out
}

func prepareTypeItem(t *testing.T, ls *zirricLangserver, path string, pos protocol.Position) typeHierarchyItem {
	t.Helper()
	items, err := ls.textDocumentPrepareTypeHierarchy(nil, &typeHierarchyPrepareParams{protocol.TextDocumentPositionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: protocol.DocumentUri("file:///" + path)},
		Position:     pos,
	}})
	if err != nil || len(items) != 1 {
		t.Fatalf("prepare at %s %v: %v, %v", path, pos, items, err)
	}
	return items[0]
}

func TestTypeHierarchy(t *testing.T) {
	ls := newTestLangserver(t, map[string]string{
		"shapes/shapes.zirr": "mod shapes\n\ndata Circle { r }\n\nunion Shape {\n\tCircle\n\tdata Square { side }\n}\n\nunion Round {\n\tCircle\n}\n",
		"main.zirr":          "mod main\n\nimport shapes\n\nunion Drawable {\n\tshapes.Shape\n\tshapes.Circle\n}\n\nfn f(s: shapes.Shape) { s }\n",
	})

	circle := prepareTypeItem(t, ls, "shapes/shapes.zirr", protocol.Position{Line: 2, Character: 6})
	supers, err := ls.typeHierarchySupertypes(nil, &typeHierarchyItemParams{Item: circle})
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff([]string{"Drawable main.zirr:4", "Shape shapes/shapes.zirr:4", "Round shapes/shapes.zirr:9"}, describeTypeItems(supers)); diff != "" {
		t.Errorf("supertypes of Circle (-want +got):\n%s", diff)
	}

	shape := prepareTypeItem(t, ls, "main.zirr", protocol.Position{Line: 9, Character: 17})
	subs, err := ls.typeHierarchySubtypes(nil, &typeHierarchyItemParams{Item: shape})
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff([]string{"Circle shapes/shapes.zirr:2", "Square shapes/shapes.zirr:6"}, describeTypeItems(subs)); diff != "" {
		t.Errorf("subtypes of Shape (-want +got):\n%s", diff)
	}
}

func TestTypeHierarchyPreludeUnion(t *testing.T) {
	ls := newTestLangserver(t, map[string]string{"main.zirr": "mod main\n\nfn f(o: Option) { o }\n"})
	option := prepareTypeItem(t, ls, "main.zirr", protocol.Position{Line: 2, Character: 9})
	subs, err := ls.typeHierarchySubtypes(nil, &typeHierarchyItemParams{Item: option})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, s := range subs {
		names = append(names, s.Name)
	}
	if diff := cmp.Diff([]string{"Some", "None"}, names); diff != "" {
		t.Errorf("subtypes of Option (-want +got):\n%s", diff)
	}
}
