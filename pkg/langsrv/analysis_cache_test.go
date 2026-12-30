package langsrv

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/tliron/glsp"
	protocol "github.com/tliron/glsp/protocol_3_16"
)

func pulledMessages(t *testing.T, ls *zirricLangserver, path string) []string {
	t.Helper()
	report, err := ls.textDocumentDiagnostic(&glsp.Context{}, &documentDiagnosticParams{TextDocument: protocol.TextDocumentIdentifier{URI: protocol.DocumentUri("file:///" + path)}})
	if err != nil {
		t.Fatal(err)
	}
	var messages []string
	for _, d := range report.Items {
		messages = append(messages, d.Message)
	}
	return messages
}

func mentions(messages []string, word string) bool {
	for _, m := range messages {
		if strings.Contains(m, word) {
			return true
		}
	}
	return false
}

// Edits keep dependencies parsed and analyzed between keystrokes; the project's own modules must still be seen afresh, including through the imports of other project modules.
func TestEditsReachImportingModules(t *testing.T) {
	ls := newTestLangserver(t, map[string]string{
		"Cavefile":       renameCavefile,
		"util/util.zirr": "mod proj.util\n\nfn helper() { 1 }\n",
		// Editors create a new file on disk, empty, before its first edit.
		"fresh/fresh.zirr": "",
		"main.zirr":        "mod proj\n\nimport util\nimport strings\n\nconst a = util.helper()\nconst b = strings.join([], \"\")\n",
	})
	ls.readDiagnosticSupport(json.RawMessage(`{"capabilities":{"textDocument":{"diagnostic":{}}}}`))
	ctx := &glsp.Context{Notify: func(string, any) {}}
	open := func(path, text string) {
		if err := ls.didOpen(ctx, &protocol.DidOpenTextDocumentParams{TextDocument: protocol.TextDocumentItem{URI: protocol.DocumentUri("file:///" + path), Version: 1, Text: text}}); err != nil {
			t.Fatal(err)
		}
	}
	change := func(path, text string, version int32) {
		if err := ls.didChange(ctx, &protocol.DidChangeTextDocumentParams{
			TextDocument:   protocol.VersionedTextDocumentIdentifier{TextDocumentIdentifier: protocol.TextDocumentIdentifier{URI: protocol.DocumentUri("file:///" + path)}, Version: version},
			ContentChanges: []any{protocol.TextDocumentContentChangeEventWhole{Text: text}},
		}); err != nil {
			t.Fatal(err)
		}
	}

	open("main.zirr", "mod proj\n\nimport util\nimport strings\n\nconst a = util.helper()\nconst b = strings.join([], \"\")\n")
	if got := pulledMessages(t, ls, "main.zirr"); len(got) != 0 {
		t.Fatalf("expected a clean module first, got %v", got)
	}

	open("util/util.zirr", "mod proj.util\n\nfn helper() { 1 }\n")
	change("util/util.zirr", "mod proj.util\n\nfn renamed() { 1 }\n", 2)
	if got := pulledMessages(t, ls, "main.zirr"); !mentions(got, "helper") {
		t.Errorf("removing util.helper should be reported where it is used, got %v", got)
	}

	change("util/util.zirr", "mod proj.util\n\nfn helper() { 1 }\n", 3)
	if got := pulledMessages(t, ls, "main.zirr"); len(got) != 0 {
		t.Errorf("restoring util.helper should clear the report, got %v", got)
	}

	// A new module's content lives only in its unsaved buffer.
	change("main.zirr", "mod proj\n\nimport fresh\n\nconst c = fresh.made()\n", 2)
	if got := pulledMessages(t, ls, "main.zirr"); len(got) == 0 {
		t.Fatalf("using a function the new module does not declare yet should be reported")
	}
	open("fresh/fresh.zirr", "mod proj.fresh\n\nfn made() { 1 }\n")
	if got := pulledMessages(t, ls, "main.zirr"); len(got) != 0 {
		t.Errorf("the new module's unsaved content should be seen, got %v", got)
	}
}
