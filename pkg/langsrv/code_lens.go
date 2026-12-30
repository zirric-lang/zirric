package langsrv

import (
	"slices"

	"code.knabel.dev/zirric-lang/zirric/pkg/ast"
	"code.knabel.dev/zirric-lang/zirric/pkg/registry"
	"code.knabel.dev/zirric-lang/zirric/pkg/token"
	"github.com/tliron/glsp"
	protocol "github.com/tliron/glsp/protocol_3_16"
)

// textDocumentCodeLens offers "Run test" over each @tests.Test function, "Run tests" over the `mod` line of a file holding any, and "Run task" over each task a Cavefile declares.
func (ls *zirricLangserver) textDocumentCodeLens(
	ctx *glsp.Context,
	params *protocol.CodeLensParams,
) ([]protocol.CodeLens, error) {
	defer func() {
		if r := recover(); r != nil {
			ls.logMessage(ctx, "panic in textDocumentCodeLens: %v", r)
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
	module, _, _, err := ls.parseModuleFilesForPath(path)
	if err != nil {
		return nil, nil
	}
	sf := findSourceFile(module, string(registry.JoinModuleURI("", path)))
	if sf == nil {
		return nil, nil
	}

	decls := fileDecls(module, sf)
	if ls.isCavefilePath(path) {
		return ls.taskLenses(decls, text), nil
	}
	if ls.declaresTestTask() {
		// A declared test task receives `zirric test`'s arguments itself, so names could not narrow its run.
		return nil, nil
	}
	return ls.testLenses(sf, decls, text), nil
}

func (ls *zirricLangserver) declaresTestTask() bool {
	if ls.orch == nil {
		return false
	}
	_, ok := ls.orch.FindTask("test")
	return ok
}

// fileDecls lists the declarations written in sf, in source order.
func fileDecls(module *ast.ContextModule, sf *ast.SourceFile) []ast.Decl {
	seen := make(map[int]bool)
	var decls []ast.Decl
	for _, table := range []*ast.DeclTable{sf.Decls, module.Decls} {
		if table == nil {
			continue
		}
		for _, sym := range table.Symbols {
			if sym == nil || sym.Decl == nil {
				continue
			}
			tok := sym.Decl.DeclName().Token
			if tok.Source == nil || tok.Source.File != sf.Path || seen[tok.Source.Offset] {
				continue
			}
			seen[tok.Source.Offset] = true
			decls = append(decls, sym.Decl)
		}
	}
	slices.SortFunc(decls, func(a, b ast.Decl) int {
		return a.DeclName().Token.Source.Offset - b.DeclName().Token.Source.Offset
	})
	return decls
}

func (ls *zirricLangserver) taskLenses(decls []ast.Decl, text string) []protocol.CodeLens {
	if ls.orch == nil {
		return nil
	}
	taskByDecl := make(map[string]string)
	for _, task := range ls.orch.Cavefile().Tasks {
		taskByDecl[task.DeclName] = task.Name
	}
	var lenses []protocol.CodeLens
	for _, decl := range decls {
		data, ok := decl.(*ast.DeclData)
		if !ok {
			continue
		}
		name, ok := taskByDecl[data.Name.Value]
		if !ok {
			continue
		}
		lenses = append(lenses, lensAt(text, data.Name.Token, protocol.Command{
			Title:   "▶ Run task " + name,
			Command: commandTaskPrefix + name,
		}))
	}
	return lenses
}

func (ls *zirricLangserver) testLenses(sf *ast.SourceFile, decls []ast.Decl, text string) []protocol.CodeLens {
	if sf.Module == nil {
		return nil
	}
	moduleName := sf.Module.Path.String()
	var lenses []protocol.CodeLens
	for _, decl := range decls {
		fn, ok := decl.(*ast.DeclFunc)
		if !ok || !hasTestAttribute(fn.Attributes) {
			continue
		}
		name := moduleName + "." + fn.Name.Value
		outcome, known := ls.testResult(name)
		lenses = append(lenses, lensAt(text, fn.Name.Token, protocol.Command{
			Title:     resultMark(outcome.passed, known) + " Run test",
			Command:   commandTest,
			Arguments: []any{[]any{name}},
		}))
		lenses = append(lenses, ls.debugLens(text, fn.Name.Token, "Debug test", name)...)
	}
	if len(lenses) == 0 {
		return nil
	}
	passed, known := ls.moduleTestResult(moduleName)
	moduleLens := lensAt(text, sf.Module.Token, protocol.Command{
		Title:     resultMark(passed, known) + " Run tests",
		Command:   commandTest,
		Arguments: []any{[]any{moduleName}},
	})
	moduleLenses := append([]protocol.CodeLens{moduleLens}, ls.debugLens(text, sf.Module.Token, "Debug tests", moduleName)...)
	return append(moduleLenses, lenses...)
}

// debugLens offers to debug the tests name selects, for a client that opted in to handling commandDebugTest.
func (ls *zirricLangserver) debugLens(text string, tok token.Token, title string, name string) []protocol.CodeLens {
	if !ls.clientCaps.debugLenses.Load() {
		return nil
	}
	return []protocol.CodeLens{lensAt(text, tok, protocol.Command{
		Title:     "⚙ " + title,
		Command:   commandDebugTest,
		Arguments: []any{map[string]any{"test": name, "cwd": ls.rootPath}},
	})}
}

// hasTestAttribute recognizes `@tests.Test()` and an imported `@Test()`, matched by name.
func hasTestAttribute(attrs ast.AttributeChain) bool {
	for _, attr := range attrs {
		if attr == nil || len(attr.Reference) == 0 {
			continue
		}
		ref := attr.Reference
		if ref.Name().Value != "Test" {
			continue
		}
		if len(ref) == 1 || ref[len(ref)-2].Value == "tests" {
			return true
		}
	}
	return false
}

func lensAt(text string, tok token.Token, command protocol.Command) protocol.CodeLens {
	start := 0
	if tok.Source != nil {
		start = tok.Source.Offset
	}
	return protocol.CodeLens{
		Range:   rangeForOffsets(text, start, start+len(tok.Literal)),
		Command: &command,
	}
}

// resultMark prefixes a test lens with the last result it ran to, or the play sign before any run.
func resultMark(passed, known bool) string {
	switch {
	case !known:
		return "▶"
	case passed:
		return "✓"
	default:
		return "✗"
	}
}
