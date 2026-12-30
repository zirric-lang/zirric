package langsrv

import (
	"slices"
	"strings"

	"github.com/tliron/glsp"
	protocol "github.com/tliron/glsp/protocol_3_16"
)

// These are how the analyzer's diagnostics start, see errUndefinedName and checkModuleDeclarations.
const (
	undefinedSummaryPrefix       = "undefined: "
	wrongModuleNameSummaryPrefix = "wrong module name: "
)

func (ls *zirricLangserver) textDocumentCodeAction(
	ctx *glsp.Context,
	params *protocol.CodeActionParams,
) (any, error) {
	defer func() {
		if r := recover(); r != nil {
			ls.logMessage(ctx, "panic in textDocumentCodeAction: %v", r)
		}
	}()

	path, ok := ls.pathForURI(params.TextDocument.URI)
	if !ok {
		return nil, nil
	}
	text, err := readFileText(ls.fs, path)
	if err != nil {
		return nil, nil
	}
	if !wantsKind(params.Context.Only, protocol.CodeActionKindQuickFix) {
		return nil, nil
	}

	// Diagnostics are recomputed rather than taken from the request, which a client may send stale or not at all.
	diags, _, err := ls.parseDiagnosticsForFile(path)
	if err != nil {
		return nil, nil
	}

	var actions []protocol.CodeAction
	for _, diag := range diags {
		if !rangesOverlap(diag.Range, params.Range) {
			continue
		}
		actions = append(actions, ls.addImportActions(params.TextDocument.URI, path, text, diag)...)
		actions = append(actions, ls.fixModuleNameActions(params.TextDocument.URI, path, text, diag)...)
	}
	return actions, nil
}

// wantsKind reports whether a request limited to only accepts kind.
func wantsKind(only []protocol.CodeActionKind, kind protocol.CodeActionKind) bool {
	if len(only) == 0 {
		return true
	}
	for _, o := range only {
		if o == kind || strings.HasPrefix(string(kind), string(o)+".") {
			return true
		}
	}
	return false
}

func rangesOverlap(a, b protocol.Range) bool {
	return !positionBefore(a.End, b.Start) && !positionBefore(b.End, a.Start)
}

func positionBefore(a, b protocol.Position) bool {
	return a.Line < b.Line || (a.Line == b.Line && a.Character < b.Character)
}

func isAnalyzerDiagnostic(diag protocol.Diagnostic, summaryPrefix string) bool {
	return diag.Source != nil && *diag.Source == analyzerDiagnosticSource && strings.HasPrefix(diag.Message, summaryPrefix)
}

// fixModuleNameActions replaces a `mod` path that does not match the file's directory with the one it implies.
func (ls *zirricLangserver) fixModuleNameActions(uri protocol.DocumentUri, path, text string, diag protocol.Diagnostic) []protocol.CodeAction {
	if !isAnalyzerDiagnostic(diag, wrongModuleNameSummaryPrefix) {
		return nil
	}
	want := ls.impliedModuleName(path)
	start, _ := diag.Range.IndexesIn(text)
	if want == "" || start < 0 || start >= len(text) {
		return nil
	}
	// The diagnostic marks the path's first segment only; the whole dotted path is replaced.
	end := start
	for end < len(text) && isIdentByte(text[end]) {
		end++
	}
	kind := protocol.CodeActionKindQuickFix
	return []protocol.CodeAction{{
		Title:       "Change to mod " + want,
		Kind:        &kind,
		Diagnostics: []protocol.Diagnostic{diag},
		IsPreferred: &protocol.True,
		Edit: &protocol.WorkspaceEdit{
			Changes: map[protocol.DocumentUri][]protocol.TextEdit{uri: {{
				Range:   rangeForOffsets(text, start, end),
				NewText: want,
			}}},
		},
	}}
}

// addImportActions offers `import <module>` for an undefined name that is the last segment of an importable module, such as `strings` in `strings.join(…)`.
func (ls *zirricLangserver) addImportActions(uri protocol.DocumentUri, path, text string, diag protocol.Diagnostic) []protocol.CodeAction {
	if !isAnalyzerDiagnostic(diag, undefinedSummaryPrefix) {
		return nil
	}
	start, end := diag.Range.IndexesIn(text)
	if start < 0 || end > len(text) || start >= end {
		return nil
	}
	name := text[start:end]

	var modules []string
	for _, candidate := range ls.importModuleNameCandidates() {
		if candidate == name || strings.HasSuffix(candidate, "."+name) {
			modules = append(modules, candidate)
		}
	}
	slices.SortStableFunc(modules, func(a, b string) int { return len(a) - len(b) })

	kind := protocol.CodeActionKindQuickFix
	var offered []string
	var actions []protocol.CodeAction
	for _, module := range modules {
		// The same module under a longer, qualified name is no second choice.
		if slices.ContainsFunc(offered, func(o string) bool { return strings.HasSuffix(module, "."+o) }) {
			continue
		}
		offered = append(offered, module)
		insert := importInsertion(text, "import "+module+"\n")
		actions = append(actions, protocol.CodeAction{
			Title:       "Add import " + module,
			Kind:        &kind,
			Diagnostics: []protocol.Diagnostic{diag},
			IsPreferred: ptr(len(actions) == 0),
			Edit: &protocol.WorkspaceEdit{
				Changes: map[protocol.DocumentUri][]protocol.TextEdit{uri: {insert}},
			},
		})
	}
	return actions
}

// importInsertion places a new import after the file's last import, or after its `mod` line when it has none.
func importInsertion(text, importLine string) protocol.TextEdit {
	lines := strings.SplitAfter(text, "\n")
	lastImport, modLine := -1, -1
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		switch {
		case strings.HasPrefix(line, "import "):
			// A member list may run over several lines: the import ends with its closing brace.
			if strings.Contains(line, "{") && !strings.Contains(line, "}") {
				for i+1 < len(lines) && !strings.Contains(lines[i], "}") {
					i++
				}
			}
			lastImport = i
		case strings.HasPrefix(line, "mod ") && modLine < 0:
			modLine = i
		}
	}

	// afterLine inserts at the end of line i, so a last line without a newline gets one first.
	afterLine := func(i int, newText string) protocol.TextEdit {
		offset := 0
		for _, l := range lines[:i+1] {
			offset += len(l)
		}
		if !strings.HasSuffix(lines[i], "\n") {
			newText = "\n" + newText
		}
		pos := positionForOffset(text, offset)
		return protocol.TextEdit{Range: protocol.Range{Start: pos, End: pos}, NewText: newText}
	}
	switch {
	case lastImport >= 0:
		return afterLine(lastImport, importLine)
	case modLine >= 0:
		return afterLine(modLine, "\n"+importLine)
	default:
		return protocol.TextEdit{NewText: importLine + "\n"}
	}
}
