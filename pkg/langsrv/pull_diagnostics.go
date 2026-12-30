package langsrv

import (
	"encoding/json"
	"sync/atomic"

	"github.com/tliron/glsp"
	protocol "github.com/tliron/glsp/protocol_3_16"
)

const (
	methodTextDocumentDiagnostic     = "textDocument/diagnostic"
	methodWorkspaceDiagnosticRefresh = "workspace/diagnostic/refresh"
)

type documentDiagnosticParams struct {
	TextDocument protocol.TextDocumentIdentifier `json:"textDocument"`
}

type fullDocumentDiagnosticReport struct {
	Kind  string                `json:"kind"`
	Items []protocol.Diagnostic `json:"items"`
}

// clientCapabilities are the requests a client takes, beyond the ones every client must.
type clientCapabilities struct {
	workDoneProgress atomic.Bool
	showDocument     atomic.Bool
	codeLensRefresh  atomic.Bool
	// debugLenses is the client's opt-in to lenses that debug tests, for a client that handles commandDebugTest itself.
	debugLenses atomic.Bool
}

// readDiagnosticSupport reads the client capabilities glsp's 3.16 types drop or the server needs later. A client offering pull diagnostics gets them instead of pushed ones; serving both would show every diagnostic twice.
func (ls *zirricLangserver) readDiagnosticSupport(raw json.RawMessage) {
	var params struct {
		Capabilities struct {
			TextDocument struct {
				Diagnostic json.RawMessage `json:"diagnostic"`
			} `json:"textDocument"`
			Workspace struct {
				Diagnostics struct {
					RefreshSupport bool `json:"refreshSupport"`
				} `json:"diagnostics"`
				CodeLens struct {
					RefreshSupport bool `json:"refreshSupport"`
				} `json:"codeLens"`
			} `json:"workspace"`
			Window struct {
				WorkDoneProgress bool `json:"workDoneProgress"`
				ShowDocument     struct {
					Support bool `json:"support"`
				} `json:"showDocument"`
			} `json:"window"`
		} `json:"capabilities"`
		InitializationOptions struct {
			DebugLenses bool `json:"debugLenses"`
		} `json:"initializationOptions"`
	}
	if err := json.Unmarshal(raw, &params); err != nil {
		return
	}
	ls.clientCaps.workDoneProgress.Store(params.Capabilities.Window.WorkDoneProgress)
	ls.clientCaps.showDocument.Store(params.Capabilities.Window.ShowDocument.Support)
	ls.clientCaps.codeLensRefresh.Store(params.Capabilities.Workspace.CodeLens.RefreshSupport)
	ls.clientCaps.debugLenses.Store(params.InitializationOptions.DebugLenses)
	pull := len(params.Capabilities.TextDocument.Diagnostic) > 0 && string(params.Capabilities.TextDocument.Diagnostic) != "null"
	ls.pullDiagnostics.Store(pull)
	ls.diagnosticRefresh.Store(pull && params.Capabilities.Workspace.Diagnostics.RefreshSupport)
}

// diagnosticProviderOptions is nil for a client that only takes pushed diagnostics.
func (ls *zirricLangserver) diagnosticProviderOptions() any {
	if !ls.pullDiagnostics.Load() {
		return nil
	}
	// A change to one module can raise diagnostics in the modules importing it.
	return map[string]any{"interFileDependencies": true, "workspaceDiagnostics": false}
}

func (ls *zirricLangserver) textDocumentDiagnostic(ctx *glsp.Context, params *documentDiagnosticParams) (report *fullDocumentDiagnosticReport, err error) {
	report = &fullDocumentDiagnosticReport{Kind: "full", Items: []protocol.Diagnostic{}}
	defer func() {
		if r := recover(); r != nil {
			ls.logMessage(ctx, "panic in textDocumentDiagnostic: %v", r)
		}
	}()
	path, ok := ls.pathForURI(params.TextDocument.URI)
	if !ok {
		return report, nil
	}
	// Analysis mutates the shared AST, so it takes turns with any diagnostics pass.
	ls.diagRunMu.Lock()
	defer ls.diagRunMu.Unlock()
	diagnostics, _, err := ls.parseDiagnosticsForFile(path)
	if err != nil {
		ls.logMessage(ctx, "diagnostics error for %q: %v", path, err)
		diagnostics = []protocol.Diagnostic{diagnosticForError(err)}
	}
	if diagnostics != nil {
		report.Items = diagnostics
	}
	return report, nil
}

// requestDiagnosticRefresh asks the client to pull again, since an edit to one file can change another's diagnostics.
func (ls *zirricLangserver) requestDiagnosticRefresh(ctx *glsp.Context) {
	if !ls.diagnosticRefresh.Load() || ctx.Call == nil {
		return
	}
	// glsp handles one message at a time, so waiting for the reply inside this handler would block reading it.
	go ctx.Call(methodWorkspaceDiagnosticRefresh, nil, nil)
}
