package langsrv

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	protocol "github.com/tliron/glsp/protocol_3_16"
)

const renameCavefile = "mod proj\n\nimport cave\n\n@cave.Package()\ndata Proj {}\n"

// renameResult applies the edits of a willRenameFiles answer to the files they touch, returning the changed files.
func renameResult(t *testing.T, files map[string]string, from, to string) map[string]string {
	t.Helper()
	ls := newTestLangserver(t, files)
	edit, err := ls.workspaceWillRenameFiles(nil, &protocol.RenameFilesParams{Files: []protocol.FileRename{{OldURI: "file:///" + from, NewURI: "file:///" + to}}})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	if edit == nil {
		return got
	}
	for uri, edits := range edit.Changes {
		path := strings.TrimPrefix(string(uri), "file:///")
		got[path] = applyEdits(t, files[path], edits)
	}
	return got
}

func TestWillRenameFolderMovesModuleAndImports(t *testing.T) {
	files := map[string]string{
		"Cavefile":             renameCavefile,
		"util/strs.zirr":       "mod proj.util\n\nfn up(s) { s }\n",
		"util/deep/more.zirr":  "mod proj.util.deep\n\nfn more() {}\n",
		"main.zirr":            "mod proj\n\nimport util\nimport proj.util.deep\nimport u = util\n\nfn main() { util.up(deep.more()) }\n",
		"other/other.zirr":     "mod proj.other\n\nimport proj.util { up }\n",
		"unrelated/unrel.zirr": "mod proj.unrelated\n\nimport utility\n",
		"utility/utility.zirr": "mod proj.utility\n",
	}
	got := renameResult(t, files, "util", "text-helpers")
	want := map[string]string{
		"util/strs.zirr":      "mod proj.text_helpers\n\nfn up(s) { s }\n",
		"util/deep/more.zirr": "mod proj.text_helpers.deep\n\nfn more() {}\n",
		"main.zirr":           "mod proj\n\nimport util = text_helpers\nimport proj.text_helpers.deep\nimport u = text_helpers\n\nfn main() { util.up(deep.more()) }\n",
		"other/other.zirr":    "mod proj.other\n\nimport util = proj.text_helpers { up }\n",
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("(-want +got):\n%s", diff)
	}
}

func TestWillRenameFileIntoAnotherFolder(t *testing.T) {
	files := map[string]string{
		"Cavefile":       renameCavefile,
		"a/one.zirr":     "mod proj.a\n",
		"a/two.zirr":     "mod proj.a\n",
		"b/b.zirr":       "mod proj.b\n",
		"solo/solo.zirr": "mod proj.solo\n",
		"main.zirr":      "mod proj\n\nimport a\nimport solo\n",
	}
	for _, tt := range []struct {
		from, to string
		want     map[string]string
	}{
		{"a/two.zirr", "a/three.zirr", map[string]string{}},
		{"a/two.zirr", "b/two.zirr", map[string]string{"a/two.zirr": "mod proj.b\n"}},
		{"solo/solo.zirr", "lone/solo.zirr", map[string]string{"solo/solo.zirr": "mod proj.lone\n", "main.zirr": "mod proj\n\nimport a\nimport solo = lone\n"}},
		{"a/two.zirr", "not a module/two.zirr", map[string]string{}},
	} {
		t.Run(fmt.Sprintf("%s to %s", tt.from, tt.to), func(t *testing.T) {
			got := renameResult(t, files, tt.from, tt.to)
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Errorf("(-want +got):\n%s", diff)
			}
		})
	}
}
