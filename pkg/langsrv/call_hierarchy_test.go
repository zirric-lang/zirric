package langsrv

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	protocol "github.com/tliron/glsp/protocol_3_16"
)

func callItemAt(t *testing.T, ls *zirricLangserver, path string, pos protocol.Position) protocol.CallHierarchyItem {
	t.Helper()
	items, err := ls.textDocumentPrepareCallHierarchy(nil, &protocol.CallHierarchyPrepareParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: protocol.DocumentUri("file:///" + path)},
			Position:     pos,
		},
	})
	if err != nil || len(items) != 1 {
		t.Fatalf("prepare at %s %v: %v, %v", path, pos, items, err)
	}
	return items[0]
}

func describeRanges(rs []protocol.Range) string {
	var parts []string
	for _, r := range rs {
		parts = append(parts, fmt.Sprintf("%d:%d", r.Start.Line, r.Start.Character))
	}
	return strings.Join(parts, ",")
}

func TestCallHierarchy(t *testing.T) {
	ls := newTestLangserver(t, map[string]string{
		"util/util.zirr": "mod util\n\nfn helper() {}\n",
		"main.zirr":      "mod main\n\nimport util\n\nfn leaf() {}\n\nfn middle() {\n\tleaf()\n\tleaf()\n\tutil.helper()\n\tconst f = leaf\n}\n\nfn top() {\n\tmiddle()\n}\n\nconst early = leaf()\n",
	})

	leaf := callItemAt(t, ls, "main.zirr", protocol.Position{Line: 4, Character: 4})
	if leaf.Name != "leaf" || leaf.Kind != protocol.SymbolKindFunction {
		t.Fatalf("unexpected item %+v", leaf)
	}

	incoming, err := ls.callHierarchyIncomingCalls(nil, &protocol.CallHierarchyIncomingCallsParams{Item: leaf})
	if err != nil {
		t.Fatal(err)
	}
	gotIn := map[string]string{}
	for _, c := range incoming {
		gotIn[c.From.Name] = describeRanges(c.FromRanges)
	}
	// `const f = leaf` passes leaf without calling it, so it is no call site.
	if diff := cmp.Diff(map[string]string{"middle": "7:1,8:1", "early": "17:14"}, gotIn); diff != "" {
		t.Errorf("incoming (-want +got):\n%s", diff)
	}

	middle := callItemAt(t, ls, "main.zirr", protocol.Position{Line: 14, Character: 2})
	outgoing, err := ls.callHierarchyOutgoingCalls(nil, &protocol.CallHierarchyOutgoingCallsParams{Item: middle})
	if err != nil {
		t.Fatal(err)
	}
	gotOut := map[string]string{}
	for _, c := range outgoing {
		gotOut[c.To.Name+" "+strings.TrimPrefix(string(c.To.URI), "file:///")] = describeRanges(c.FromRanges)
	}
	if diff := cmp.Diff(map[string]string{"leaf main.zirr": "7:1,8:1", "helper util/util.zirr": "9:6"}, gotOut); diff != "" {
		t.Errorf("outgoing (-want +got):\n%s", diff)
	}
}

func TestPrepareCallHierarchyOnlyForFunctions(t *testing.T) {
	ls := newTestLangserver(t, map[string]string{"main.zirr": "data Point { x }\n"})
	items, err := ls.textDocumentPrepareCallHierarchy(nil, &protocol.CallHierarchyPrepareParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: "file:///main.zirr"},
			Position:     protocol.Position{Line: 0, Character: 6},
		},
	})
	if err != nil || items != nil {
		t.Errorf("got %v, %v", items, err)
	}
}
