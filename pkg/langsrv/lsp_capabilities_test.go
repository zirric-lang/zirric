package langsrv

import (
	"encoding/json"
	"testing"

	"github.com/tliron/glsp"
	protocol "github.com/tliron/glsp/protocol_3_16"
)

// TestAdvertisedCapabilitiesAreHandled guards against advertising a capability on initialize while no handler is registered for its method, which a client only notices as requests that fail.
func TestAdvertisedCapabilitiesAreHandled(t *testing.T) {
	// Initializing through the handler matters: before it, glsp accepts every method as valid.
	// A client pulling diagnostics sees every capability this server can advertise.
	result, _, _, err := serverHandler.Handle(&glsp.Context{Method: protocol.MethodInitialize, Params: json.RawMessage(`{"rootUri":"file://` + t.TempDir() + `","capabilities":{"textDocument":{"diagnostic":{}}}}`), Notify: func(string, any) {}})
	if err != nil {
		t.Fatal(err)
	}
	defer serverHandler.base.SetInitialized(false)
	defer serverHandler.onInitialize(json.RawMessage(`{}`))
	raw, err := json.Marshal(result.(initializeResult).Capabilities)
	if err != nil {
		t.Fatal(err)
	}
	var advertised map[string]any
	if err := json.Unmarshal(raw, &advertised); err != nil {
		t.Fatal(err)
	}

	methods := map[string][]string{
		"completionProvider":               {protocol.MethodTextDocumentCompletion},
		"hoverProvider":                    {protocol.MethodTextDocumentHover},
		"definitionProvider":               {protocol.MethodTextDocumentDefinition},
		"typeDefinitionProvider":           {protocol.MethodTextDocumentTypeDefinition},
		"implementationProvider":           {protocol.MethodTextDocumentImplementation},
		"selectionRangeProvider":           {protocol.MethodTextDocumentSelectionRange},
		"documentLinkProvider":             {protocol.MethodTextDocumentDocumentLink},
		"callHierarchyProvider":            {protocol.MethodTextDocumentPrepareCallHierarchy, protocol.MethodCallHierarchyIncomingCalls, protocol.MethodCallHierarchyOutgoingCalls},
		"documentSymbolProvider":           {protocol.MethodTextDocumentDocumentSymbol},
		"documentFormattingProvider":       {protocol.MethodTextDocumentFormatting},
		"documentRangeFormattingProvider":  {protocol.MethodTextDocumentRangeFormatting},
		"documentOnTypeFormattingProvider": {protocol.MethodTextDocumentOnTypeFormatting},
		"workspace":                        {protocol.MethodWorkspaceWillRenameFiles},
		"workspaceSymbolProvider":          {protocol.MethodWorkspaceSymbol},
		"referencesProvider":               {protocol.MethodTextDocumentReferences},
		"documentHighlightProvider":        {protocol.MethodTextDocumentDocumentHighlight},
		"codeLensProvider":                 {protocol.MethodTextDocumentCodeLens},
		"codeActionProvider":               {protocol.MethodTextDocumentCodeAction},
		"renameProvider":                   {protocol.MethodTextDocumentRename, protocol.MethodTextDocumentPrepareRename},
		"signatureHelpProvider":            {protocol.MethodTextDocumentSignatureHelp},
		"executeCommandProvider":           {protocol.MethodWorkspaceExecuteCommand},
		"inlayHintProvider":                {methodTextDocumentInlayHint},
		"semanticTokensProvider":           {protocol.MethodTextDocumentSemanticTokensFull, protocol.MethodTextDocumentSemanticTokensRange},
		"typeHierarchyProvider":            {methodTextDocumentPrepareTypeHierarchy, methodTypeHierarchySupertypes, methodTypeHierarchySubtypes},
		"diagnosticProvider":               {methodTextDocumentDiagnostic},
	}
	if _, ok := advertised["diagnosticProvider"]; !ok {
		t.Error("a client pulling diagnostics was not offered them")
	}
	for capability := range advertised {
		if capability == "textDocumentSync" {
			continue
		}
		ms, known := methods[capability]
		if !known {
			t.Errorf("capability %s is advertised but this test does not know its methods", capability)
			continue
		}
		for _, method := range ms {
			// An empty object as params decodes for every method; a method without a handler reports itself as invalid.
			_, validMethod, _, _ := serverHandler.Handle(&glsp.Context{Method: method, Params: json.RawMessage(`{}`), Notify: func(string, any) {}})
			if !validMethod {
				t.Errorf("capability %s is advertised but %s has no handler", capability, method)
			}
		}
	}
}
