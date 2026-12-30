package langsrv

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	protocol "github.com/tliron/glsp/protocol_3_16"
)

func documentLinks(t *testing.T, ls *zirricLangserver, path string) []string {
	t.Helper()
	links, err := ls.textDocumentDocumentLink(nil, &protocol.DocumentLinkParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: protocol.DocumentUri("file:///" + path)},
	})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, l := range links {
		target := string(*l.Target)
		if i := strings.Index(target, "zirric-lsp-sources-"); i >= 0 {
			target = "<stdlib>" + target[strings.Index(target[i:], "/")+i:]
		}
		got = append(got, fmt.Sprintf("%d:%d-%d %s", l.Range.Start.Line, l.Range.Start.Character, l.Range.End.Character, target))
	}
	return got
}

func TestDocumentLinksForImports(t *testing.T) {
	ls := newTestLangserver(t, map[string]string{
		"flow/b.zirr":          "mod flow\n",
		"flow/a.zirr":          "mod flow\n",
		"geo/geo.zirr":         "mod geo\n",
		"geo/module-docs.zirr": "// Geometry.\nmod geo\n",
		"main.zirr":            "mod main\n\nimport flow\nimport geo { Point }\nimport fmt\nimport missing\n",
	})
	want := []string{
		"2:7-11 file:///flow/a.zirr",
		"3:7-10 file:///geo/module-docs.zirr",
		"4:7-10 <stdlib>/fmt/module-docs.zirr",
	}
	if diff := cmp.Diff(want, documentLinks(t, ls, "main.zirr")); diff != "" {
		t.Errorf("(-want +got):\n%s", diff)
	}
}

func TestDocumentLinksForAttributeURLs(t *testing.T) {
	ls := newTestLangserver(t, map[string]string{
		"Cavefile": "mod proj\n\nimport cave\n\n@cave.Package()\n@cave.Git(\"https://example.com/proj\")\n@cave.Description(\"not a link\")\ndata Proj {}\n",
	})
	want := []string{
		"2:7-11 <stdlib>/cave/module-docs.zirr",
		"5:11-35 https://example.com/proj",
	}
	if diff := cmp.Diff(want, documentLinks(t, ls, "Cavefile")); diff != "" {
		t.Errorf("(-want +got):\n%s", diff)
	}
}
