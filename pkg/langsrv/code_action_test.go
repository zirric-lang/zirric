package langsrv

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	protocol "github.com/tliron/glsp/protocol_3_16"
)

func TestImportInsertion(t *testing.T) {
	tests := []struct {
		name, text, want string
	}{
		{"after the last import", "mod a\n\nimport b\nimport c\n\nfn f() {}\n", "mod a\n\nimport b\nimport c\nimport x\n\nfn f() {}\n"},
		{"after a multi-line member list", "mod a\n\nimport b {\n\tc,\n}\n\nfn f() {}\n", "mod a\n\nimport b {\n\tc,\n}\nimport x\n\nfn f() {}\n"},
		{"after the mod line", "mod a\n\nfn f() {}\n", "mod a\n\nimport x\n\nfn f() {}\n"},
		{"mod line without newline", "mod a", "mod a\n\nimport x\n"},
		{"at the top", "fn f() {}\n", "import x\n\nfn f() {}\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			edit := importInsertion(tt.text, "import x\n")
			got, err := applyContentChanges(tt.text, []protocol.TextDocumentContentChangeEvent{{Range: &edit.Range, Text: edit.NewText}})
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCodeActionAddImport(t *testing.T) {
	src := "mod proj\n\nconst x = strings.join([\"a\"], \",\")\n"
	ls := newTestLangserver(t, map[string]string{
		"Cavefile":  "mod proj\n\nimport cave\n\n@cave.Package()\ndata Proj {}\n",
		"main.zirr": src,
	})
	uri := protocol.DocumentUri("file:///main.zirr")
	result, err := ls.textDocumentCodeAction(nil, &protocol.CodeActionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri},
		Range:        protocol.Range{Start: protocol.Position{Line: 2, Character: 12}, End: protocol.Position{Line: 2, Character: 12}},
	})
	if err != nil {
		t.Fatal(err)
	}
	actions, _ := result.([]protocol.CodeAction)
	var titles []string
	for _, a := range actions {
		titles = append(titles, a.Title)
	}
	if diff := cmp.Diff([]string{"Add import strings"}, titles); diff != "" {
		t.Fatalf("titles (-want +got):\n%s", diff)
	}
	a := actions[0]
	if a.IsPreferred == nil || !*a.IsPreferred || len(a.Diagnostics) != 1 {
		t.Errorf("want a preferred action tied to its diagnostic, got %+v", a)
	}
	edit := a.Edit.Changes[uri][0]
	got, err := applyContentChanges(src, []protocol.TextDocumentContentChangeEvent{{Range: &edit.Range, Text: edit.NewText}})
	if err != nil {
		t.Fatal(err)
	}
	if want := "mod proj\n\nimport strings\n\nconst x = strings.join([\"a\"], \",\")\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestCodeActionHonorsOnly(t *testing.T) {
	ls := newTestLangserver(t, map[string]string{"main.zirr": "const x = strings.join([], \",\")\n"})
	result, err := ls.textDocumentCodeAction(nil, &protocol.CodeActionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: "file:///main.zirr"},
		Range:        protocol.Range{End: protocol.Position{Line: 1}},
		Context:      protocol.CodeActionContext{Only: []protocol.CodeActionKind{protocol.CodeActionKindRefactor}},
	})
	if err != nil || result != nil {
		t.Errorf("want no actions for refactor-only requests, got %v, %v", result, err)
	}
}

func TestCodeActionFixModuleName(t *testing.T) {
	src := "mod sub.wrong\n\nfn f() {}\n"
	ls := newTestLangserver(t, map[string]string{
		"Cavefile":   "mod proj\n\nimport cave\n\n@cave.Package()\ndata Proj {}\n",
		"sub/a.zirr": src,
	})
	uri := protocol.DocumentUri("file:///sub/a.zirr")
	result, err := ls.textDocumentCodeAction(nil, &protocol.CodeActionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri},
		Range:        protocol.Range{Start: protocol.Position{Line: 0, Character: 5}, End: protocol.Position{Line: 0, Character: 5}},
	})
	if err != nil {
		t.Fatal(err)
	}
	actions, _ := result.([]protocol.CodeAction)
	if len(actions) != 1 || actions[0].Title != "Change to mod proj.sub" {
		t.Fatalf("got %+v", actions)
	}
	edit := actions[0].Edit.Changes[uri][0]
	got, err := applyContentChanges(src, []protocol.TextDocumentContentChangeEvent{{Range: &edit.Range, Text: edit.NewText}})
	if err != nil {
		t.Fatal(err)
	}
	if want := "mod proj.sub\n\nfn f() {}\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
