package langsrv

import (
	"encoding/json"
	"testing"

	"github.com/tliron/glsp"
	protocol "github.com/tliron/glsp/protocol_3_16"
)

func TestPullDiagnostics(t *testing.T) {
	ls := newTestLangserver(t, map[string]string{"main.zirr": "fn f() {\n\tundefinedThing\n}\n"})
	ls.readDiagnosticSupport(json.RawMessage(`{"capabilities":{"textDocument":{"diagnostic":{}}}}`))
	if !ls.pullDiagnostics.Load() || ls.diagnosticProviderOptions() == nil {
		t.Fatal("a client offering pull diagnostics should get them")
	}

	report, err := ls.textDocumentDiagnostic(nil, &documentDiagnosticParams{TextDocument: protocol.TextDocumentIdentifier{URI: "file:///main.zirr"}})
	if err != nil {
		t.Fatal(err)
	}
	if report.Kind != "full" || len(report.Items) == 0 {
		t.Fatalf("expected a full report naming the undefined identifier, got %+v", report)
	}

	clean, err := ls.textDocumentDiagnostic(nil, &documentDiagnosticParams{TextDocument: protocol.TextDocumentIdentifier{URI: "file:///missing.zirr"}})
	if err != nil {
		t.Fatal(err)
	}
	if raw, _ := json.Marshal(clean); string(raw) == "" || clean.Items == nil {
		t.Fatalf("items must be an array, not null: %s", raw)
	}

	// Pulling replaces pushing; a pass that still pushed would show each diagnostic twice.
	ls.docs.Open("main.zirr", 1, "fn f() {\n\tundefinedThing\n}\n")
	ls.openDocs["main.zirr"] = "file:///main.zirr"
	pushed := 0
	if err := ls.refreshDiagnosticsSync(&glsp.Context{Notify: func(method string, _ any) {
		if method == protocol.ServerTextDocumentPublishDiagnostics {
			pushed++
		}
	}}); err != nil {
		t.Fatal(err)
	}
	if pushed != 0 {
		t.Errorf("pushed %d diagnostics to a pulling client", pushed)
	}
}

func TestPushOnlyClientGetsNoDiagnosticProvider(t *testing.T) {
	ls := newTestLangserver(t, nil)
	ls.readDiagnosticSupport(json.RawMessage(`{"capabilities":{"textDocument":{"hover":{}}}}`))
	if ls.pullDiagnostics.Load() || ls.diagnosticProviderOptions() != nil {
		t.Fatal("a client without pull diagnostics must keep getting them pushed")
	}
}
