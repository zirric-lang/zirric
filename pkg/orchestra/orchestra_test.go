package orchestra_test

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"code.knabel.dev/zirric-lang/zirric/pkg/ast"
	"code.knabel.dev/zirric-lang/zirric/pkg/orchestra"
	"code.knabel.dev/zirric-lang/zirric/pkg/parser"
	"code.knabel.dev/zirric-lang/zirric/pkg/pkgmanager"
	"github.com/go-git/go-billy/v5"
	"github.com/go-git/go-billy/v5/memfs"
)

//go:embed testdata/Cavefile
var cavefileContent string

func TestParseModulePreloadsPrelude(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "app/main.zirr", "mod app\nconst greeting = \"hi\"\n")

	orch := newTestOrchestra(t, projectFS, "project")
	resolver, err := orch.NewResolver()
	if err != nil {
		t.Fatalf("new resolver: %v", err)
	}

	module, err := orch.ParseModulePath(context.Background(), "app", resolver)
	if err != nil {
		t.Fatalf("parse module: %v", err)
	}

	if module.Decls.Parent == nil {
		t.Fatal("expected module decls to have a prelude parent")
	}
	sym := module.Decls.Parent.Symbols["String"]
	if sym == nil || sym.Decl == nil {
		t.Fatal("expected prelude symbol String to be present")
	}
	if _, ok := sym.Decl.(*ast.DeclExternType); !ok {
		t.Fatalf("expected String to be an extern type, got %T", sym.Decl)
	}
}

func TestRunFile(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", "mod main\n1\n")

	orch := newTestOrchestra(t, projectFS, "project")
	if err := orch.RunFile(context.Background(), "main.zirr"); err != nil {
		t.Fatalf("run file: %v", err)
	}
}

func TestIsTypeCheckAgainstCrossModuleType(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", `mod main

fn assertTrue(actual, label) {
	if !actual {
		panic(label)
	}
}

assertTrue(3 is Int, "FAIL: is Int")
assertTrue([1, 2] is Array, "FAIL: is Array")
assertTrue([1, 2] is [Int], "FAIL: is [Int]")

const described = switch 3 {
case is Int: "int"
case _: "other"
}
assertTrue(described == "int", "FAIL: switch case is Int")
`)

	orch := newTestOrchestra(t, projectFS, "project")
	if err := orch.RunFile(context.Background(), "main.zirr"); err != nil {
		t.Fatalf("run file: %v", err)
	}
}

func TestIterableAgainstRealPrelude(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", `mod main

fn assertEqual(actual, expected, label) {
	if actual != expected {
		panic(label)
	}
}

fn sumRange() {
	var sum = 0
	for x <- Range(0, 5) {
		sum = sum + x
	}
	return sum
}
assertEqual(sumRange(), 0 + 1 + 2 + 3 + 4, "FAIL: Range sum")

fn sumClosedRange() {
	var sum = 0
	for x <- ClosedRange(0, 5) {
		sum = sum + x
	}
	return sum
}
assertEqual(sumClosedRange(), 0 + 1 + 2 + 3 + 4 + 5, "FAIL: ClosedRange sum")

fn countVisits(collection) {
	var visits = 0
	for x <- collection {
		visits = visits + 1
	}
	return visits
}
assertEqual(countVisits(Range(0, 0)), 0, "FAIL: empty Range visits nothing")
assertEqual(countVisits(Range(3, 3)), 0, "FAIL: empty Range (equal bounds) visits nothing")
assertEqual(countVisits(ClosedRange(3, 3)), 1, "FAIL: single-element ClosedRange visits once")
assertEqual(countVisits(ClosedRange(5, 3)), 0, "FAIL: inverted ClosedRange visits nothing")

fn breaksEarly() {
	var sum = 0
	for x <- Range(0, 100) {
		if x == 3 {
			break
		}
		sum = sum + x
	}
	return sum
}
assertEqual(breaksEarly(), 0 + 1 + 2, "FAIL: Range break")

fn arrayViaGenericPathStillWorks() {
	var sum = 0
	for x <- [10, 20, 30] {
		sum = sum + x
	}
	return sum
}
assertEqual(arrayViaGenericPathStillWorks(), 60, "FAIL: Array fast path")

const doubled = for x <- Range(0, 3) { x * 2 }
assertEqual(doubled[0], 0, "FAIL: expr-form Range [0]")
assertEqual(doubled[1], 2, "FAIL: expr-form Range [1]")
assertEqual(doubled[2], 4, "FAIL: expr-form Range [2]")

assertEqual(Countable(Range(0, 5)).length(Range(0, 5)), 5, "FAIL: Countable.length on Range")
`)

	orch := newTestOrchestra(t, projectFS, "project")
	if err := orch.RunFile(context.Background(), "main.zirr"); err != nil {
		t.Fatalf("run file: %v", err)
	}
}

func TestDictIterableYieldsPairs(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", `mod main

fn assertEqual(actual, expected, label) {
	if actual != expected {
		panic(label)
	}
}

const pair = Pair("k", "v")
assertEqual(pair.key, "k", "FAIL: Pair.key")
assertEqual(pair.value, "v", "FAIL: Pair.value")

const d = [1: "one", 2: "two", 3: "three"]

assertEqual(len(d), 3, "FAIL: Dict length via len()")
assertEqual(len(d.keys()), 3, "FAIL: Dict.keys() length")
assertEqual(len([10, 20, 30]), 3, "FAIL: Array length via len()")
assertEqual(Countable(d).length(d), 3, "FAIL: Countable.length on Dict")

fn checkAllPairsAndCountKeySum() {
	var count = 0
	var keySum = 0
	for p <- d {
		assertEqual(d[p.key], p.value, "FAIL: Dict iterate pair mismatch")
		count = count + 1
		keySum = keySum + p.key
	}
	return count * 1000 + keySum
}
assertEqual(checkAllPairsAndCountKeySum(), 3*1000 + (1+2+3), "FAIL: Dict iterate visit count/key sum")

const collected = for p <- d { p.key }
assertEqual(len(collected), 3, "FAIL: expr-form Dict iterate collected wrong count")

fn breaksEarly() {
	var count = 0
	for p <- d {
		count = count + 1
		break
	}
	return count
}
assertEqual(breaksEarly(), 1, "FAIL: break stops Dict iteration early")

fn emptyDict() {
	var count = 0
	for p <- [:] {
		count = count + 1
	}
	return count
}
assertEqual(emptyDict(), 0, "FAIL: empty Dict visits nothing")
`)

	orch := newTestOrchestra(t, projectFS, "project")
	if err := orch.RunFile(context.Background(), "main.zirr"); err != nil {
		t.Fatalf("run file: %v", err)
	}
}

func TestStringIterableYieldsChars(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", `mod main

fn assertEqual(actual, expected, label) {
	if actual != expected {
		panic(label)
	}
}

const s = "café"

assertEqual(len(s), 5, "FAIL: String length via len() is byte count, matching Go's len(), not character count")
assertEqual(s[0] is Byte, true, "FAIL: String index yields Byte")
assertEqual(Countable(s).length(s), 5, "FAIL: Countable.length on String is byte count")

assertEqual(len(s.chars()), 4, "FAIL: String.chars() length")
assertEqual(s.chars()[0], 'c', "FAIL: String.chars()[0]")
assertEqual(s.chars()[3], 'é', "FAIL: String.chars()[3] (multi-byte character)")
assertEqual(len("".chars()), 0, "FAIL: empty String.chars()")

fn countChars(str) {
	var count = 0
	for c <- str {
		count = count + 1
	}
	return count
}
assertEqual(countChars(s), 4, "FAIL: String iterate visits one Char per character, not per byte")
assertEqual(countChars(""), 0, "FAIL: empty String visits nothing")

fn breaksEarly() {
	var count = 0
	for c <- s {
		count = count + 1
		if count == 2 {
			break
		}
	}
	return count
}
assertEqual(breaksEarly(), 2, "FAIL: break stops String iteration early")

const collected = for c <- "ab" { c }
assertEqual(len(collected), 2, "FAIL: expr-form String iterate collected wrong count")
assertEqual(collected[0], 'a', "FAIL: expr-form String iterate [0]")
assertEqual(collected[1], 'b', "FAIL: expr-form String iterate [1]")
`)

	orch := newTestOrchestra(t, projectFS, "project")
	if err := orch.RunFile(context.Background(), "main.zirr"); err != nil {
		t.Fatalf("run file: %v", err)
	}
}

func TestBinaryAndStringIndexingYieldByte(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", `mod main

import bytes

fn assertEqual(actual, expected, label) {
	if actual != expected {
		panic(label)
	}
}

const b = bytes.fromString("hi")

assertEqual(len(b), 2, "FAIL: Binary length via len()")
assertEqual(Countable(b).length(b), 2, "FAIL: Countable.length on Binary")

assertEqual(b[0] is Byte, true, "FAIL: Binary index yields Byte")
assertEqual(b[0] is Binary, false, "FAIL: a Byte is not itself a Binary")
assertEqual(b[0] is Int, false, "FAIL: a Byte is not an Int")

const s = "hi"
assertEqual(s[0] is Byte, true, "FAIL: String index yields Byte")

fn countBytes(binary) {
	var count = 0
	for x <- binary {
		assertEqual(x is Byte, true, "FAIL: Binary iterate visits Byte values")
		count = count + 1
	}
	return count
}
assertEqual(countBytes(b), 2, "FAIL: Binary iterate visits one Byte per element")
assertEqual(countBytes(bytes.fromString("")), 0, "FAIL: empty Binary visits nothing")

fn breaksEarly() {
	var count = 0
	for x <- bytes.fromString("abcdef") {
		count = count + 1
		if count == 3 {
			break
		}
	}
	return count
}
assertEqual(breaksEarly(), 3, "FAIL: break stops Binary iteration early")

const collected = for x <- bytes.fromString("ab") { x is Byte }
assertEqual(len(collected), 2, "FAIL: expr-form Binary iterate collected wrong count")
assertEqual(collected[0], true, "FAIL: expr-form Binary iterate [0]")
assertEqual(collected[1], true, "FAIL: expr-form Binary iterate [1]")
`)

	orch := newTestOrchestra(t, projectFS, "project")
	if err := orch.RunFile(context.Background(), "main.zirr"); err != nil {
		t.Fatalf("run file: %v", err)
	}
}

// TestSwitchWithBreakAndContinueInsideForLoop is a regression test: a switch statement nested directly in a (statement-form) for loop's body had no case in compileLoopBlock, so break/continue inside one of its cases fell through to the generic compileStmtBreak/compileStmtContinue stubs, which always error "break/continue used outside of loop" — even though they plainly are inside one. Mirrors the same, separately-fixed gap in expr-for's own loop-body compiler.
func TestSwitchWithBreakAndContinueInsideForLoop(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", `mod main

fn assertEqual(actual, expected, label) {
	if actual != expected {
		panic(label)
	}
}

fn run() -> Int {
	var sum = 0
	for x <- [1, 2, 3, 4, 5] {
		switch x {
		case is Int:
			if x == 2 {
				continue
			}
			if x == 4 {
				break
			}
			sum = sum + x
		case _:
			panic("unreachable")
		}
	}
	return sum
}
assertEqual(run(), 4, "FAIL: expected 1 + 3 (2 skipped via continue, loop stopped before 4 via break)")
`)

	orch := newTestOrchestra(t, projectFS, "project")
	if err := orch.RunFile(context.Background(), "main.zirr"); err != nil {
		t.Fatalf("run file: %v", err)
	}
}

// TestExprForReferencesOuterScopeVariable is a regression test: any identifier referenced inside an expr-for body but declared in its enclosing function used to crash with "free variable ... not found in free mapping". The analyzer's generic SymbolTable.resolve() promotes any cross-table lookup to a FreeScope symbol (defineFree) whenever a name isn't found in the current table — including an expr-for body's own same-frame SymbolTable, which exists purely for lexical scoping, not because expr-for is an actual closure boundary (compileExprFor never calls enterScope). The compiler's free-symbol handling only ever jumped straight to symbol.Original(), which is only safe when no real closure boundary sits in between.
func TestExprForReferencesOuterScopeVariable(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", `mod main

fn assertEqual(actual, expected, label) {
	if actual != expected {
		panic(label)
	}
}

fn run() -> [Int] {
	const multiplier = 10
	var flag = false
	for x <- [1] {
		flag = true
	}
	return for x <- [1, 2, 3] {
		if flag { x * multiplier } else { 0 }
	}
}
const r = run()
assertEqual(r[0], 10, "FAIL: r[0] should reflect the outer const and the mutated outer var")
assertEqual(r[1], 20, "FAIL: r[1] should reflect the outer const and the mutated outer var")
assertEqual(r[2], 30, "FAIL: r[2] should reflect the outer const and the mutated outer var")
`)

	orch := newTestOrchestra(t, projectFS, "project")
	if err := orch.RunFile(context.Background(), "main.zirr"); err != nil {
		t.Fatalf("run file: %v", err)
	}
}

// TestExprForInRealClosureStillCapturesGrandparentScope is a regression test guarding TestExprForReferencesOuterScopeVariable's fix against the one case it must NOT take a same-frame shortcut for: an expr-for nested inside a real closure (ExprFunc, which does call enterScope) referencing a variable from a scope further out still needs an actual runtime capture, not a direct same-frame local read (which would silently read the wrong frame's slot).
func TestExprForInRealClosureStillCapturesGrandparentScope(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", `mod main

fn assertEqual(actual, expected, label) {
	if actual != expected {
		panic(label)
	}
}

fn outer() {
	const x = 100
	return fn() {
		return for y <- [1, 2, 3] {
			x + y
		}
	}
}
const inner = outer()
const r = inner()
assertEqual(r[0], 101, "FAIL: r[0] should be the captured outer const (100) + 1")
assertEqual(r[1], 102, "FAIL: r[1] should be the captured outer const (100) + 2")
assertEqual(r[2], 103, "FAIL: r[2] should be the captured outer const (100) + 3")
`)

	orch := newTestOrchestra(t, projectFS, "project")
	if err := orch.RunFile(context.Background(), "main.zirr"); err != nil {
		t.Fatalf("run file: %v", err)
	}
}

func TestParseFileUsesPreludeAttribute(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", "mod main\n@Deprecated(\"use NewExample\")\ndata Example { name }\n")

	orch := newTestOrchestra(t, projectFS, "project")
	resolver, err := orch.NewResolver()
	if err != nil {
		t.Fatalf("new resolver: %v", err)
	}
	module, err := orch.ParseFile(context.Background(), "main.zirr", resolver)
	if err != nil {
		t.Fatalf("parse file: %v", err)
	}
	if module.Decls.Parent == nil {
		t.Fatal("expected prelude decls to be parented")
	}
	if module.Decls.Parent.Symbols["Deprecated"] == nil {
		t.Fatal("expected prelude attribute Deprecated to be present")
	}
	if module.Decls.Parent.Symbols["String"] == nil {
		t.Fatal("expected prelude type String to be present")
	}

	sym := module.Decls.Symbols["Example"]
	if sym == nil || sym.Decl == nil {
		t.Fatal("expected data Example to be declared")
	}
	decl, ok := sym.Decl.(*ast.DeclData)
	if !ok {
		t.Fatalf("expected Example to be data, got %T", sym.Decl)
	}
	if len(decl.Attributes) != 1 {
		t.Fatalf("expected 1 attribute, got %d", len(decl.Attributes))
	}
	anno := decl.Attributes[0]
	if len(anno.Reference) != 1 || anno.Reference[0].Value != "Deprecated" {
		t.Fatalf("expected @Deprecated attribute, got %v", anno.Reference)
	}
	if len(anno.Arguments) != 1 {
		t.Fatalf("expected 1 attribute argument, got %d", len(anno.Arguments))
	}
}

// TestRunFileNoDeclaredDependencies verifies that a project with no explicit dependencies (only stdlib injected automatically) can still resolve and run its own modules. This guards against a coupling bug where the project package itself was only installed when declared dependencies were missing.
func TestRunFileNoDeclaredDependencies(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", "mod main\nconst answer = \"42\"\n")

	// Deliberately no PackageName-derived dependencies beyond stdlib (injected automatically).
	orch := newTestOrchestra(t, projectFS, "main")

	if err := orch.RunFile(context.Background(), "main.zirr"); err != nil {
		t.Fatalf("run file: %v", err)
	}
}

// TestRunFileWithCrossModuleImport verifies that a file importing another module within the same project is resolved correctly. This exercises the cavereg filesystem path: the resolver must discover project sub-modules from ProjectFS (not RegistryFS) via findResolvedModule.
func TestRunFileWithCrossModuleImport(t *testing.T) {
	projectFS := memfs.New()
	// utils/ subdirectory → URI "project.utils" (directory name is the URI segment)
	writeFile(t, projectFS, "utils/greet.zirr", "mod utils\nconst greeting = \"hello\"\n")
	writeFile(t, projectFS, "main.zirr", "mod main\nimport utils = project.utils\n")

	orch := newTestOrchestra(t, projectFS, "project")
	if err := orch.RunFile(context.Background(), "main.zirr"); err != nil {
		t.Fatalf("run file: %v", err)
	}
}

// TestResolveModuleBareProjectSubmodule is a regression test: only the fully-qualified form used to resolve at the compiler/analyzer level, so a bare import (e.g. "flow") produced "unknown module" even though go-to-definition worked fine via a plain filesystem lookup.
func TestResolveModuleBareProjectSubmodule(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "utils/greet.zirr", "mod utils\nconst greeting = \"hello\"\n")

	orch := newTestOrchestra(t, projectFS, "project")
	resolver, err := orch.NewResolver()
	if err != nil {
		t.Fatalf("new resolver: %v", err)
	}

	mod, err := resolver.ResolveModule(context.Background(), "utils")
	if err != nil {
		t.Fatalf("resolve bare project submodule %q: %v", "utils", err)
	}
	if mod == nil {
		t.Fatal("expected non-nil module")
	}
	if mod.Decls.Symbols["greeting"] == nil {
		t.Fatal("expected 'greeting' to be declared in the resolved module")
	}

	qualified, err := resolver.ResolveModule(context.Background(), "project.utils")
	if err != nil {
		t.Fatalf("resolve qualified project submodule: %v", err)
	}
	if qualified != mod {
		t.Fatal("expected bare and fully-qualified imports to resolve to the same module instance")
	}
}

func newTestOrchestra(t *testing.T, projectFS billy.Filesystem, name string) *orchestra.Orchestra {
	t.Helper()
	registryFS := memfs.New()
	orch, err := orchestra.New(orchestra.Config{
		ProjectFS:   projectFS,
		RegistryFS:  registryFS,
		PackageName: name,
	})
	if err != nil {
		t.Fatalf("new orchestra: %v", err)
	}
	return orch
}

// TestMainModuleIsRegisteredAfterParse verifies that after ParseFile the resolver's MainModule returns the same pointer, which is required for the compiler's pointer-equality checks to work correctly.
func TestMainModuleIsRegisteredAfterParse(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", "mod main\nconst x = 42\n")

	orch := newTestOrchestra(t, projectFS, "main")
	resolver, err := orch.NewResolver()
	if err != nil {
		t.Fatalf("new resolver: %v", err)
	}

	module, err := orch.ParseFile(context.Background(), "main.zirr", resolver)
	if err != nil {
		t.Fatalf("parse file: %v", err)
	}

	if resolver.MainModule() == nil {
		t.Fatal("expected MainModule to be non-nil after ParseFile")
	}
	if resolver.MainModule() != module {
		t.Fatal("expected MainModule to be the same pointer as the parsed module")
	}
}

// TestRunFileWithConstBinding verifies that a file with a const binding compiles and runs correctly — exercising full main-module symbol compilation.
func TestRunFileWithLetBinding(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", "mod main\nconst greeting = \"hello\"\n")

	orch := newTestOrchestra(t, projectFS, "main")
	if err := orch.RunFile(context.Background(), "main.zirr"); err != nil {
		t.Fatalf("run file: %v", err)
	}
}

// TestREPLLoop verifies the REPL's parse→compile pattern: a single resolver is reused across multiple ParseFile+Compile calls, as the REPL does.
func TestREPLLoop(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "repl.zirr", "mod repl\n")

	orch := newTestOrchestra(t, projectFS, "repl")
	resolver, err := orch.NewResolver()
	if err != nil {
		t.Fatalf("new resolver: %v", err)
	}

	iterations := []string{
		"mod repl\n1\n",
		"mod repl\n2\n",
	}
	for i, src := range iterations {
		if err := projectFS.Remove("repl.zirr"); err != nil {
			t.Fatalf("iter %d: remove: %v", i, err)
		}
		writeFile(t, projectFS, "repl.zirr", src)

		module, err := orch.ParseFile(context.Background(), "repl.zirr", resolver)
		if err != nil {
			t.Fatalf("iter %d: parse file: %v", i, err)
		}
		if _, err := orch.Compile(module, resolver); err != nil {
			t.Fatalf("iter %d: compile: %v", i, err)
		}
	}
}

func writeFile(t *testing.T, fs billy.Filesystem, path string, contents string) {
	t.Helper()

	dir := filepath.Dir(path)
	if dir != "." {
		if err := fs.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}
	f, err := fs.Create(path)
	if err != nil {
		t.Fatalf("create %s: %v", path, err)
	}

	if _, err := f.Write([]byte(contents)); err != nil {
		_ = f.Close()
		t.Fatalf("write %s: %v", path, err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close %s: %v", path, err)
	}
}

// TestRunFileImportPrelude verifies that explicitly importing the prelude (which contains extern const declarations like void) compiles and runs without "unknown declaration *ast.DeclExternValue" errors.
func TestRunFileImportPrelude(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", "mod main\nimport prelude = prelude\n")

	orch := newTestOrchestra(t, projectFS, "main")
	if err := orch.RunFile(context.Background(), "main.zirr"); err != nil {
		t.Fatalf("run file: %v", err)
	}
}

// TestAutoImportPrelude verifies that the prelude module is automatically imported so that `prelude.X` references work without an explicit import.
func TestAutoImportPrelude(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", "mod main\n")

	orch := newTestOrchestra(t, projectFS, "main")
	resolver, err := orch.NewResolver()
	if err != nil {
		t.Fatalf("new resolver: %v", err)
	}
	module, err := orch.ParseFile(context.Background(), "main.zirr", resolver)
	if err != nil {
		t.Fatalf("parse file: %v", err)
	}

	sym, ok := module.Decls.Symbols["prelude"]
	if !ok || sym == nil {
		t.Fatal("expected synthetic prelude import in module decls")
	}
	importDecl, ok := sym.Decl.(*ast.DeclImport)
	if !ok {
		t.Fatalf("expected DeclImport, got %T", sym.Decl)
	}
	if importDecl.Alias.Value != "prelude" {
		t.Fatalf("expected alias 'prelude', got %q", importDecl.Alias.Value)
	}
}

// TestAutoImportPreludeSkipsPrelude verifies that the prelude module itself does not get a synthetic prelude import (avoiding circularity).
func TestAutoImportPreludeSkipsPrelude(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", "mod main\n")

	orch := newTestOrchestra(t, projectFS, "main")
	resolver, err := orch.NewResolver()
	if err != nil {
		t.Fatalf("new resolver: %v", err)
	}
	prelude, err := resolver.Prelude(context.Background())
	if err != nil {
		t.Fatalf("get prelude: %v", err)
	}
	if _, ok := prelude.Decls.Symbols["prelude"]; ok {
		t.Fatal("prelude module should not have a synthetic prelude import")
	}
}

// TestShortModulePath verifies that short module names like "prelude" resolve to the full stdlib URI automatically.
func TestShortModulePath(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", "mod main\nimport p = prelude\n")

	orch := newTestOrchestra(t, projectFS, "main")
	if err := orch.RunFile(context.Background(), "main.zirr"); err != nil {
		t.Fatalf("run file: %v", err)
	}
}

// TestShortModulePathFuture verifies that "future" resolves to the full stdlib path.
func TestShortModulePathFuture(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", "mod main\n")

	orch := newTestOrchestra(t, projectFS, "main")
	resolver, err := orch.NewResolver()
	if err != nil {
		t.Fatalf("new resolver: %v", err)
	}
	mod, err := resolver.ResolveModule(context.Background(), "future")
	if err != nil {
		t.Fatalf("resolve short path future: %v", err)
	}
	if mod == nil {
		t.Fatal("expected non-nil module for future")
	}
}

// TestShortModulePathNotFoundUsesOriginalName verifies that when a short module name can't be found even with the stdlib prefix, the error message uses the original short name.
func TestShortModulePathNotFoundUsesOriginalName(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", "mod main\n")

	orch := newTestOrchestra(t, projectFS, "main")
	resolver, err := orch.NewResolver()
	if err != nil {
		t.Fatalf("new resolver: %v", err)
	}
	_, err = resolver.ResolveModule(context.Background(), "nonexistent.module")
	if err == nil {
		t.Fatal("expected error for nonexistent module")
	}
	errStr := err.Error()
	if !strings.Contains(errStr, "nonexistent.module") {
		t.Fatalf("error should reference original short name, got: %s", errStr)
	}
	if strings.Contains(errStr, "code.knabel.dev.zirric_lang.zirric.nonexistent") {
		t.Fatalf("error should not use expanded name, got: %s", errStr)
	}
}

// TestBarePreludeSymbol verifies that prelude symbols like `String` are directly accessible without the `prelude.` prefix.
func TestBarePreludeSymbol(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", "mod main\nconst x = String\n")

	orch := newTestOrchestra(t, projectFS, "main")
	if err := orch.RunFile(context.Background(), "main.zirr"); err != nil {
		t.Fatalf("run file: %v", err)
	}
}

// TestBarePreludeSymbolInAttribute verifies that prelude types used inside attribute arguments (e.g. @Deprecated("reason")) compile correctly.
func TestBarePreludeSymbolInAttribute(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", "mod main\n@Deprecated(\"use NewExample\")\ndata Example { name }\n")

	orch := newTestOrchestra(t, projectFS, "main")
	if err := orch.RunFile(context.Background(), "main.zirr"); err != nil {
		t.Fatalf("run file: %v", err)
	}
}

// TestBarePreludeSymbolShadowed verifies that a user declaration can shadow a prelude symbol.
func TestBarePreludeSymbolShadowed(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", "mod main\nconst String = 42\n")

	orch := newTestOrchestra(t, projectFS, "main")
	if err := orch.RunFile(context.Background(), "main.zirr"); err != nil {
		t.Fatalf("run file: %v", err)
	}
}

// TestBarePreludeAndQualified verifies that both `String` and `prelude.String` work in the same file.
func TestBarePreludeAndQualified(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", "mod main\nconst x = String\nconst y = prelude.String\n")

	orch := newTestOrchestra(t, projectFS, "main")
	if err := orch.RunFile(context.Background(), "main.zirr"); err != nil {
		t.Fatalf("run file: %v", err)
	}
}

// TestCavefileExample verifies that the example Cavefile from examples/project/Cavefile compiles and runs without errors.
// The Cavefile uses cross-module attribute references like @cave.Package and @tasks.Name which require file-local imports to be visible during attribute resolution of promoted declarations.
func TestCavefileExample(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "Cavefile", cavefileContent)

	orch := newTestOrchestra(t, projectFS, "examples.project")
	if err := orch.RunFile(context.Background(), "Cavefile"); err != nil {
		t.Fatalf("run Cavefile: %v", err)
	}
}

// TestParseModuleWithErrors verifies that ParseModule returns a non-nil module alongside a parser.ParseErrors error when the source has syntax errors.
func TestParseModuleWithErrors(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", "mod main\nconst = \n")

	orch := newTestOrchestra(t, projectFS, "main")
	resolver, err := orch.NewResolver()
	if err != nil {
		t.Fatalf("new resolver: %v", err)
	}

	module, err := orch.ParseFile(context.Background(), "main.zirr", resolver)
	if err == nil {
		t.Fatal("expected parse error")
	}
	var parseErrs parser.ParseErrors
	if !errors.As(err, &parseErrs) {
		t.Fatalf("expected parser.ParseErrors, got %T: %v", err, err)
	}
	if len(parseErrs) == 0 {
		t.Fatal("expected at least one parse error")
	}
	if module == nil {
		t.Fatal("expected non-nil partial module alongside errors")
	} else if module.Decls.Parent == nil {
		t.Fatal("expected partial module to have prelude parent")
	}
}

// TestInvalidateModules verifies that InvalidateModules clears cached modules but preserves the prelude.
func TestInvalidateModules(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", "mod main\nconst x = 1\n")

	orch := newTestOrchestra(t, projectFS, "main")
	resolver, err := orch.NewResolver()
	if err != nil {
		t.Fatalf("new resolver: %v", err)
	}

	_, err = orch.ParseFile(context.Background(), "main.zirr", resolver)
	if err != nil {
		t.Fatalf("parse file: %v", err)
	}
	if resolver.MainModule() == nil {
		t.Fatal("expected MainModule before invalidation")
	}

	resolver.InvalidateModules()
	if resolver.MainModule() != nil {
		t.Fatal("expected MainModule to be nil after invalidation")
	}

	_, err = orch.ParseFile(context.Background(), "main.zirr", resolver)
	if err != nil {
		t.Fatalf("re-parse after invalidation: %v", err)
	}
	if resolver.MainModule() == nil {
		t.Fatal("expected MainModule after re-parse")
	}
}

// TestReadOnlyResolverMissingDependencyIsScoped is a regression test: an unresolvable Cavefile dependency used to fail Prelude()/ParseModule for the whole project, not just files that import it; resolving the missing dependency itself must surface a typed pkgmanager.DependencyNotInstalledError.
func TestReadOnlyResolverMissingDependencyIsScoped(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "Cavefile", `mod proj

import cave

@cave.Package()
data Dependencies {
  @cave.Local("../does-not-exist")
  missing
}
`)
	writeFile(t, projectFS, "main.zirr", "mod main\nconst x = 1\n")

	orch, err := orchestra.New(orchestra.Config{
		ProjectFS:   projectFS,
		RegistryFS:  memfs.New(),
		PackageName: "project",
	})
	if err != nil {
		t.Fatalf("new orchestra: %v", err)
	}
	resolver, err := orch.NewResolver(orchestra.ReadOnly())
	if err != nil {
		t.Fatalf("new resolver: %v", err)
	}

	module, err := orch.ParseFile(context.Background(), "main.zirr", resolver)
	if err != nil {
		t.Fatalf("expected main.zirr to parse despite an unrelated missing dependency, got: %v", err)
	}
	if module == nil {
		t.Fatal("expected non-nil module")
	}

	_, err = resolver.ResolveModule(context.Background(), "missing")
	var notInstalled *pkgmanager.DependencyNotInstalledError
	if !errors.As(err, &notInstalled) {
		t.Fatalf("expected *pkgmanager.DependencyNotInstalledError, got %T: %v", err, err)
	}
}

// TestReadOnlyResolver verifies that a read-only resolver can parse modules using only locally-available packages.
func TestReadOnlyResolver(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", "mod main\nconst x = 1\n")

	orch := newTestOrchestra(t, projectFS, "main")
	resolver, err := orch.NewResolver(orchestra.ReadOnly())
	if err != nil {
		t.Fatalf("new resolver: %v", err)
	}

	module, err := orch.ParseFile(context.Background(), "main.zirr", resolver)
	if err != nil {
		t.Fatalf("parse file: %v", err)
	}
	if module == nil {
		t.Fatal("expected non-nil module")
	} else if module.Decls.Parent == nil {
		t.Fatal("expected prelude parent in read-only mode")
	}
}

// TestTailIfAndSwitchImplicitlyReturnValue is a regression test: the parser only converts a function body into an implicit return when the body is a single bare expression statement (e.g. `fn f() { Ok(true) }`), not when it's an `if`/`switch` statement (e.g. `fn f() { if c { Ok(true) } else { Err() } }`) — even as the last statement of a multi-statement body, or inside a closure.
// Those used to silently return Void.
// Fixed at the compiler level (compileFuncBody/compileTailStmt in pkg/compiler), routing a trailing if/switch through the same value-producing path a trailing bare expression already used, recursively for nested branches.
func TestTailIfAndSwitchImplicitlyReturnValue(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", `mod main

fn assertEqual(actual, expected, label) {
	if actual != expected {
		panic(label)
	}
}

fn ifTail(x) -> Int {
	if x > 0 { 1 } else { -1 }
}

fn ifTailMultiStatement(x) -> Int {
	const doubled = x * 2
	if doubled > 0 { 1 } else { -1 }
}

fn switchTail(x) -> Int {
	switch x {
	case is Int:
		1
	case _:
		-1
	}
}

const closureIfTail = fn(x) -> Int {
	if x > 0 { 1 } else { -1 }
}

assertEqual(ifTail(5), 1, "FAIL: bare if-statement as function tail should return its branch value")
assertEqual(ifTail(-5), -1, "FAIL: bare if-statement as function tail should return its else value")
assertEqual(ifTailMultiStatement(5), 1, "FAIL: trailing if in a multi-statement body should still return its value")
assertEqual(switchTail(5), 1, "FAIL: bare switch-statement as function tail should return its matched case's value")
assertEqual(closureIfTail(5), 1, "FAIL: bare if-statement as a closure's tail should return its branch value")
`)

	orch := newTestOrchestra(t, projectFS, "project")
	if err := orch.RunFile(context.Background(), "main.zirr"); err != nil {
		t.Fatalf("run file: %v", err)
	}
}

// TestTailSwitchNoMatchingCaseDoesNotHaltProgram is a regression test for a bug introduced while fixing TestTailIfAndSwitchImplicitlyReturnValue: a trailing switch with no case matching the runtime value (no exhaustive `case _:` present) must still return (Void), not fall off the end of the function's instructions — which silently halted the VM's whole dispatch loop, not just that function call, leaving every statement after the call unexecuted with no error.
func TestTailSwitchNoMatchingCaseDoesNotHaltProgram(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", `mod main

union Ev {
	data A {}
	data B { x: Int }
}

fn handle(e: Ev) {
	switch e {
	case is A:
		1
	}
}

handle(A())
handle(B(1))
panic("reached end")
`)

	orch := newTestOrchestra(t, projectFS, "project")
	err := orch.RunFile(context.Background(), "main.zirr")
	if err == nil {
		t.Fatal("expected the script to run to completion and panic, got nil error")
	}
	if !strings.Contains(err.Error(), "reached end") {
		t.Fatalf("expected execution to continue past the unmatched tail switch case and reach the final panic, got: %v", err)
	}
}

// TestStmtIfWithoutElseDoesNotInfiniteLoop is a regression test for a compiler bug: compileStmtIf's no-else branch tracked the trailing unconditional Jump it emits after the if-block (to skip a would-be else) in jumpEnds, then overwrote that same slot with jumpNext (the condition-false JumpFalse) instead of adding to it — losing track of the trailing Jump entirely.
// Its operand was left at the placeholder address (math.MinInt), so whenever the condition was true, the VM jumped to a garbage/truncated address — here, one that looped backward, executing the whole test setup forever.
// Only manifests when the if-block's last statement leaves something to Pop (e.g. a bare call), since that's what the vestigial "remove trailing pop" branch this replaced was (incompletely, buggily) reacting to.
func TestStmtIfWithoutElseDoesNotInfiniteLoop(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", `mod main

fn assertEqual(actual, expected, label) {
	if actual != expected {
		panic(label)
	}
}

var calls = 0

fn sideEffect() -> Int {
	calls = calls + 1
	return calls
}

fn maybe(cond) {
	if cond {
		sideEffect()
	}
}

maybe(true)
maybe(false)
maybe(true)
assertEqual(calls, 2, "FAIL: expected exactly 2 calls, no infinite loop or skipped calls")
`)

	orch := newTestOrchestra(t, projectFS, "project")
	if err := orch.RunFile(context.Background(), "main.zirr"); err != nil {
		t.Fatalf("run file: %v", err)
	}
}

// TestMainPackageReflectionExcludesTheEntryModule is a regression test: the running script is itself a member of the project package, so materializing every module used to load the program a second time.
// Depending on how the entry file was reached that either re-entered an initialization already in progress, which surfaced as "recursive initialization of global variable", or silently executed the whole script again.
func TestMainPackageReflectionExcludesTheEntryModule(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "helper/helper.zirr", `mod helper

fn value() { 7 }
`)
	writeFile(t, projectFS, "other/other.zirr", `mod other

fn value() { 9 }
`)
	writeFile(t, projectFS, "main.zirr", `mod main

import pkgs = reflect.packages

fn assertEqual(actual, expected, label) {
	if actual != expected {
		panic(label)
	}
}

const project = pkgs.mainPackage()

var sawEntry = false
for name <- project.moduleNames {
	if name == "project" {
		sawEntry = true
	}
}
assertEqual(sawEntry, false, "FAIL: the entry module must not be listed")

// Previously this re-entered the entry module's own initialization instead of completing.
const loaded = pkgs.modulesExcept(project, [])
assertEqual(len(loaded), 2, "FAIL: expected both project modules to load")

assertEqual(len(pkgs.modulesExcept(project, ["project.other"])), 1, "FAIL: modulesExcept must skip the named module")
assertEqual(len(pkgs.modulesExcept(project, ["project.helper", "project.other"])), 0, "FAIL: modulesExcept must skip every named module")

const helpers = pkgs.modulesWhere(project, fn(name) { name == "project.helper" })
assertEqual(len(helpers), 1, "FAIL: modulesWhere must keep only matching modules")
assertEqual(len(pkgs.modulesWhere(project, fn(name) { false })), 0, "FAIL: modulesWhere must load nothing when the predicate rejects every name")
`)

	orch := newTestOrchestra(t, projectFS, "project")
	if err := orch.RunFile(context.Background(), "main.zirr"); err != nil {
		t.Fatalf("run file: %v", err)
	}
}

// TestMainPackageReflectionSkipsShadowedModules is a regression test: reflect.packages compiles every module of the project package so that each has a global slot, and a project carrying its own directory named after a loaded standard library module used to get that copy compiled too.
// For a module like prelude that declares the core types, the program then held two incompatible definitions of them, and something as ordinary as len() on a value produced by the first would fail to find @Countable via the second.
// Such a module is unreachable anyway, since the bare name resolves to the loaded one, so it is left out entirely.
func TestMainPackageReflectionSkipsShadowedModules(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "prelude/shadow.zirr", `mod prelude

const shadowMarker = 1
`)
	writeFile(t, projectFS, "greeting/greeting.zirr", `mod greeting

fn hello() { "hello" }
`)
	writeFile(t, projectFS, "main.zirr", `mod main

import pkgs = reflect.packages

fn assertEqual(actual, expected, label) {
	if actual != expected {
		panic(label)
	}
}

const project = pkgs.mainPackage()

// len() still resolves @Countable, which is what a second compiled prelude used to break.
assertEqual(len(project.moduleNames) > 0, true, "FAIL: expected the project package to declare modules")

var sawShadowedPrelude = false
var sawGreeting = false
for name <- project.moduleNames {
	if name == "project.prelude" {
		sawShadowedPrelude = true
	}
	if name == "project.greeting" {
		sawGreeting = true
	}
}
assertEqual(sawShadowedPrelude, false, "FAIL: the shadowed prelude copy must not be reported")
assertEqual(sawGreeting, true, "FAIL: an ordinary project module must still be reported")
`)

	orch := newTestOrchestra(t, projectFS, "project")
	if err := orch.RunFile(context.Background(), "main.zirr"); err != nil {
		t.Fatalf("run file: %v", err)
	}
}

// TestSequentialForLoopsMayReuseABindingName is a regression test: a statement-form `for x <- v` body shares the enclosing scope, and the binding was inserted there unconditionally, so a second loop binding the same name in the same function failed to compile with "symbol already defined".
// A loop nested inside another that binds the same name is still rejected, since there the two bindings really are live at once.
func TestSequentialForLoopsMayReuseABindingName(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", `mod main

fn assertEqual(actual, expected, label) {
	if actual != expected {
		panic(label)
	}
}

fn sums(v) {
	var first = 0
	for c <- v {
		first = first + c
	}
	var second = 0
	for c <- v {
		second = second + c * 10
	}
	var third = 0
	for c <- v {
		third = third + c * 100
	}
	return [first, second, third]
}

fn nestedDistinct(v) {
	var n = 0
	for outer <- v {
		for inner <- v {
			n = n + 1
		}
	}
	for inner <- v {
		n = n + 100
	}
	return n
}

const totals = sums([1, 2, 3])
assertEqual(totals[0], 6, "FAIL: first loop")
assertEqual(totals[1], 60, "FAIL: second loop reusing the binding name")
assertEqual(totals[2], 600, "FAIL: third loop reusing the binding name")
assertEqual(nestedDistinct([1, 2]), 204, "FAIL: nested distinct names plus sequential reuse")
`)

	orch := newTestOrchestra(t, projectFS, "project")
	if err := orch.RunFile(context.Background(), "main.zirr"); err != nil {
		t.Fatalf("run file: %v", err)
	}
}

// TestNestedForLoopsMayNotReuseABindingName guards the other half of TestSequentialForLoopsMayReuseABindingName: reuse is only safe once the earlier loop has finished, so an inner loop rebinding an enclosing loop's name must still be reported rather than silently sharing its slot.
func TestNestedForLoopsMayNotReuseABindingName(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", `mod main

fn f(v) {
	var n = 0
	for c <- v {
		for c <- v {
			n = n + 1
		}
	}
	return n
}

f([1, 2])
`)

	orch := newTestOrchestra(t, projectFS, "project")
	err := orch.RunFile(context.Background(), "main.zirr")
	if err == nil {
		t.Fatal("expected a redeclaration error for a nested loop rebinding the same name")
	}
	if !strings.Contains(err.Error(), "symbol already defined") {
		t.Fatalf("expected a redeclaration error, got: %v", err)
	}
}

// TestStmtIfWithoutElseInsideForLoopDoesNotInfiniteLoop is a regression test for the exact same bug as TestStmtIfWithoutElseDoesNotInfiniteLoop, but in a second, independent copy of the buggy code: compileStmtIf's no-else jump-patching bug was duplicated (not shared) across compileStmtIfInLoop (statement-form `for x <- v {...}` bodies) and compileExprForIfInLoop (expr-form `for x <- v {...}` bodies, i.e. `for`-comprehensions) — fixing compileStmtIf alone left both of those still broken.
// Found via the `arrays` module's `filter`, whose `for x <- v { if predicate(x) { append(...) } }` (if without else, last statement is a bare call) hit exactly this shape and hung forever.
func TestStmtIfWithoutElseInsideForLoopDoesNotInfiniteLoop(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", `mod main

fn assertEqual(actual, expected, label) {
	if actual != expected {
		panic(label)
	}
}

fn filter(v, predicate) {
	var result = []
	for x <- v {
		if predicate(x) {
			result = append(result, x)
		}
	}
	return result
}

const evens = filter([1, 2, 3, 4, 5, 6], fn(x) { x % 2 == 0 })
assertEqual(len(evens), 3, "FAIL: expected exactly 3 matches, no infinite loop or skipped elements")
assertEqual(evens[0], 2, "FAIL: first even")
assertEqual(evens[2], 6, "FAIL: last even")
`)

	orch := newTestOrchestra(t, projectFS, "project")
	if err := orch.RunFile(context.Background(), "main.zirr"); err != nil {
		t.Fatalf("run file: %v", err)
	}
}

// TestTopLevelConstCanReferenceImport is a regression test: a top-level (module-scope) `const`/`var` whose value expression references an imported module used to fail with "undefined identifier" for the import, even though the exact same reference worked fine as a bare statement or inside a function body.
// Root cause: ast.DeclTable.Insert promotes an exported top-level const/var into the module's flattened symbol table (module.Decls.Symbols) rather than leaving it in its declaring file's own table — and analyzer.resolveIdentifiers resolved every promoted decl's body using that flattened module.Symbols table, which (unlike a file's own symbol table) never includes that file's imports, since imports are never promoted.
// DeclFunc bodies were unaffected because they resolve using their own dedicated, correctly file-parented symbol table (n.Impl.Symbols) instead of whatever table the caller passed in — const and var had no equivalent, so this fix (symbolsForPromotedDecl in pkg/analyzer/resolve_identifiers.go) gives them one by matching the declaring file via source path, the same pattern compiler.sourceFileSymbols already uses elsewhere.
func TestTopLevelConstCanReferenceImport(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", `mod main

import fmt

fn assertEqual(actual, expected, label) {
	if actual != expected {
		panic(label)
	}
}

const greeting = fmt.sprint("hi")
var farewell = fmt.sprint("bye")

assertEqual(greeting, "hi", "FAIL: top-level const referencing an import")
assertEqual(farewell, "bye", "FAIL: top-level var referencing an import")
`)

	orch := newTestOrchestra(t, projectFS, "project")
	if err := orch.RunFile(context.Background(), "main.zirr"); err != nil {
		t.Fatalf("run file: %v", err)
	}
}

// TestMainPackageReportsAModuleFailingInsideAFunction is a regression test: a module whose error lay inside a function body left that body's scopes open, and the externs of reflect.packages compiled next were looked up in them, so the error reported was a missing runtime binding instead of the module's own.
func TestMainPackageReportsAModuleFailingInsideAFunction(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "demo/demo.zirr", `mod demo

fn mark(xs) {
	return for x <- xs {
		if x > 1 {
			return 0
		} else {
			x
		}
	}
}
`)
	writeFile(t, projectFS, "main.zirr", `mod main

import pkgs = reflect.packages

const project = pkgs.mainPackage()
`)

	orch := newTestOrchestra(t, projectFS, "project")
	err := orch.RunFile(context.Background(), "main.zirr")
	if err == nil {
		t.Fatal("expected the failing module to be reported")
	}
	if msg := err.Error(); !strings.Contains(msg, "module project.demo of this package does not compile") || !strings.Contains(msg, "not allowed in a for expression") {
		t.Errorf("expected the module's own error, got: %v", err)
	}
}

// TestALocalCannotBeReadInItsOwnInitializer is a regression test: the local's slot held nothing while its initializer ran, so a value built from it crashed when printed.
func TestALocalCannotBeReadInItsOwnInitializer(t *testing.T) {
	cases := map[string]string{
		"directly":       "data Box { value }\n\nfn make() {\n\tconst b = Box(b)\n\tb\n}\n",
		"as a variable":  "fn make() {\n\tvar z = z\n\tz\n}\n",
		"in an operator": "fn make() {\n\tconst x = x + 1\n\tx\n}\n",
	}
	for name, source := range cases {
		t.Run(name, func(t *testing.T) {
			projectFS := memfs.New()
			writeFile(t, projectFS, "main.zirr", "mod main\n\n"+source)
			err := newTestOrchestra(t, projectFS, "project").RunFile(context.Background(), "main.zirr")
			if err == nil || !strings.Contains(err.Error(), "used in its own initializer") {
				t.Errorf("expected the use to be refused, got: %v", err)
			}
		})
	}
}

// TestALocalClosureCallsItself is a regression test: a closure in a local's initializer captured the local's slot before the closure was stored in it, so calling the local from inside called whatever the slot held before.
func TestALocalClosureCallsItself(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", `mod main

fn assertEqual(actual, expected, label) {
	if actual != expected {
		panic(label)
	}
}

fn outer() {
	const fact = fn(y) { return if y < 2 { 1 } else { fact(y - 1) * y } }
	var count = fn(n) { if n < 1 { 0 } else { count(n - 1) + 1 } }
	const nested = fn(n) {
		const inner = fn(m) { if m < 2 { return 1 } else { return nested(m - 1) * m } }
		inner(n)
	}
	const twice = fn(n) { fact(n) * 2 }
	assertEqual(fact(5), 120, "FAIL: a const closure must call itself")
	assertEqual(count(4), 4, "FAIL: a var closure must call itself")
	assertEqual(nested(5), 120, "FAIL: a closure nested in the initializer must reach it")
	assertEqual(twice(4), 48, "FAIL: a later closure must see the finished value")
	count = fn(n) { 42 }
	assertEqual(count(9), 42, "FAIL: the var must still be assignable")
}
outer()
`)
	if err := newTestOrchestra(t, projectFS, "project").RunFile(context.Background(), "main.zirr"); err != nil {
		t.Fatal(err)
	}
}

// TestLocalFunctions is a regression test: a function declared in a function body was promoted to its module, so two functions could not each declare one of the same name, and one that captured a value and called itself called the bare function, without its captures.
func TestLocalFunctions(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", `mod main

fn assertEqual(actual, expected, label) {
	if actual != expected {
		panic(label)
	}
}

fn a() {
	fn f() { 1 }
	f()
}

fn b() {
	fn f() { 2 }
	f()
}

fn outer(k) {
	fn fact(n) { if n < 2 { k } else { fact(n - 1) * n } }
	fn isEven(n) { if n == 0 { true } else { isOdd(n - 1) } }
	fn isOdd(n) { if n == 0 { false } else { isEven(n - 1) } }
	fn evenK(n) { if n == 0 { k } else { oddK(n - 1) } }
	fn oddK(n) { if n == 0 { 0 - k } else { evenK(n - 1) } }
	var total = 0
	fn bump(n) {
		if n < 1 { return total }
		total = total + k
		return bump(n - 1)
	}
	assertEqual(fact(5), 120 * k, "FAIL: a capturing local function must call itself with its captures")
	assertEqual(isEven(4), true, "FAIL: local functions must call each other")
	assertEqual(evenK(3), 0 - k, "FAIL: capturing local functions must call each other with their captures")
	assertEqual(bump(3), 3 * k, "FAIL: a recursive local function must share the variables it captures")
	assertEqual(total, 3 * k, "FAIL: the captured variable must be updated")
}

assertEqual(a(), 1, "FAIL: a's own f")
assertEqual(b(), 2, "FAIL: b's own f")
outer(2)
`)
	if err := newTestOrchestra(t, projectFS, "project").RunFile(context.Background(), "main.zirr"); err != nil {
		t.Fatal(err)
	}
}

func TestACapturingLocalFunctionIsDeclaredBeforeItsUse(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", "mod main\n\nfn outer(k) {\n\tconst r = g()\n\tfn g() { k }\n\tr\n}\n")
	err := newTestOrchestra(t, projectFS, "project").RunFile(context.Background(), "main.zirr")
	if err == nil || !strings.Contains(err.Error(), "used before its declaration") {
		t.Errorf("expected the early use to be refused, got: %v", err)
	}
}

// TestCallingAValueThatIsNoFunctionFails is a regression test: the call left its arguments on the stack as its result instead of failing.
func TestCallingAValueThatIsNoFunctionFails(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", "mod main\n\nfn nothing() {}\nfn pick(x) { x }\nconst v = pick(nothing())\nconst r = v(1)\n")
	err := newTestOrchestra(t, projectFS, "project").RunFile(context.Background(), "main.zirr")
	if err == nil || !strings.Contains(err.Error(), "Void cannot be called") {
		t.Errorf("expected the call to fail, got: %v", err)
	}
}

func TestALocalFunctionIsNotVisibleOutsideItsFunction(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", "mod main\n\nfn a() {\n\tfn hidden() { 1 }\n\thidden()\n}\n\nfn b() { hidden() }\n")
	err := newTestOrchestra(t, projectFS, "project").RunFile(context.Background(), "main.zirr")
	if err == nil || !strings.Contains(err.Error(), "hidden") {
		t.Errorf("expected hidden to be unknown outside a, got: %v", err)
	}
}

// TestASwitchExpressionWithoutAMatchFails is a regression test for #209: with no case for its value and no _ case, a switch expression pushed nothing, and the VM panicked on the empty stack.
func TestASwitchExpressionWithoutAMatchFails(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", `mod main

fn kind(x) {
	const k = switch x {
	case is String:
		"s"
	case is Int:
		"i"
	}
	k
}

if kind(1) != "i" {
	panic("FAIL: the last case must still give its value")
}
const missing = kind(true)
`)
	err := newTestOrchestra(t, projectFS, "project").RunFile(context.Background(), "main.zirr")
	if err == nil || !strings.Contains(err.Error(), "no case matched") {
		t.Errorf("expected the unmatched switch to fail, got: %v", err)
	}
}

// TestAnArrayCannotBeADictKey is a regression test for #210: a Dict is a Go map, and an Array key crashed zirric with a Go panic instead of failing.
func TestAnArrayCannotBeADictKey(t *testing.T) {
	cases := map[string]string{
		"written":      "var d = [:]\nd[[1, 2]] = \"arr\"\n",
		"in a literal": "const d = [[1]: 2]\n",
		"read":         "const d = [\"a\": 1]\nconst v = d[[1]]\n",
	}
	for name, source := range cases {
		t.Run(name, func(t *testing.T) {
			projectFS := memfs.New()
			writeFile(t, projectFS, "main.zirr", "mod main\n\n"+source)
			err := newTestOrchestra(t, projectFS, "project").RunFile(context.Background(), "main.zirr")
			if err == nil || !strings.Contains(err.Error(), "Array cannot be a key of a Dict") {
				t.Errorf("expected the key to be refused, got: %v", err)
			}
		})
	}
}

// TestADataValueIsADictKeyByValue is a regression test for #210: a data key was found only by the very value it was stored with.
func TestADataValueIsADictKeyByValue(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", `mod main

data P { v }
data Q { v }

var d = [:]
d[P(1)] = "a"
if d[P(1)] != "a" {
	panic("FAIL: an equal data value must find the entry")
}
if d[Q(1)] != void || d[P(2)] != void {
	panic("FAIL: another type or other fields must not find it")
}
d[P(1)] = "b"
if len(d) != 1 || d[P(1)] != "b" {
	panic("FAIL: storing under an equal data value must replace the entry")
}
if [P(1): 1] != [P(1): 1] || [P(1): 1] == [P(2): 1] {
	panic("FAIL: dicts with data keys must compare by value")
}

// A Dict keeps its own copy of a data key, so changing the value it was stored with, or a key handed out by keys(), leaves the entry alone.
const k = P(1)
var held = [k: "first"]
held[P(2)] = "second"
k.v = 2
for key <- held.keys() {
	key.v = 3
}
if held[P(1)] != "first" || held[P(2)] != "second" || held[k] != "second" || len(held) != 2 {
	panic("FAIL: a changed data value must not change the entry it was stored under")
}
`)
	if err := newTestOrchestra(t, projectFS, "project").RunFile(context.Background(), "main.zirr"); err != nil {
		t.Fatal(err)
	}
}

// TestADataValueIsNotEqualToItsString is a regression test for #196: a data value used to be compared as the string it prints as.
func TestADataValueIsNotEqualToItsString(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", `mod main

data P { v }

if P(1) == "P(1)" || [P(1)] == ["P(1)"] {
	panic("FAIL: a data value must not equal its string")
}
`)
	if err := newTestOrchestra(t, projectFS, "project").RunFile(context.Background(), "main.zirr"); err != nil {
		t.Fatal(err)
	}
}

// TestARepeatedDictKeyKeepsItsLastValue is a regression test: the entries of a dict literal were stored last first, so the first of two equal keys won.
func TestARepeatedDictKeyKeepsItsLastValue(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", `mod main

data P { v }

if ["a": "x", "a": "y"]["a"] != "y" || [P(1): "x", P(1): "y"][P(1)] != "y" {
	panic("FAIL: the last of two equal keys must win")
}
`)
	if err := newTestOrchestra(t, projectFS, "project").RunFile(context.Background(), "main.zirr"); err != nil {
		t.Fatal(err)
	}
}

// TestALocalInAForExpressionBodyIsInitializedLikeAnyOther is a regression test: a for expression compiled its body's declarations on a path of its own, which knew neither self-capturing closures nor a self-read.
func TestALocalInAForExpressionBodyIsInitializedLikeAnyOther(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", `mod main

const fs = for i <- [1, 2] { const f = fn(n) { if n == 0 { 7 + i } else { f(n - 1) } }; f }
if fs[0](2) != 8 || fs[1](3) != 9 {
	panic("FAIL: a closure in a for body must call itself")
}
const gs = for i <- [1] { var c = i; const g = fn() { c = c + 10; c }; g }
gs[0]()
if gs[0]() != 21 {
	panic("FAIL: a captured var in a for body must keep its value between calls")
}
`)
	if err := newTestOrchestra(t, projectFS, "project").RunFile(context.Background(), "main.zirr"); err != nil {
		t.Fatal(err)
	}

	projectFS = memfs.New()
	writeFile(t, projectFS, "main.zirr", "mod main\n\nconst ys = for i <- [1] { const z = [z]; z }\n")
	err := newTestOrchestra(t, projectFS, "project").RunFile(context.Background(), "main.zirr")
	if err == nil || !strings.Contains(err.Error(), "used in its own initializer") {
		t.Errorf("expected the self-read to be refused, got: %v", err)
	}
}

// The locals of a for expression's body live in a table of their own, which the frame did not count, so temporaries of an outer loop were placed in the slots of an inner loop's locals.
func TestNestedForExpressionsKeepEachLoopsState(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", `mod main

fn check(actual, expected, label) {
	if "\(actual)" != expected {
		panic("FAIL: \(label): got \(actual), expected \(expected)")
	}
}

fn digits(xs) {
	return for a <- xs { for b <- xs { for c <- xs { for d <- xs { a * 1000 + b * 100 + c * 10 + d } } } }
}
check(digits([1, 2]), "[[[[1111, 1112], [1121, 1122]], [[1211, 1212], [1221, 1222]]], [[[2111, 2112], [2121, 2122]], [[2211, 2212], [2221, 2222]]]]", "in a function")

fn withLocals(xs) {
	const base = 7
	return for a <- xs {
		const s = a * 2
		for b <- xs {
			const t = b + s
			for c <- xs {
				const f = fn() { t + c + base }
				f()
			}
		}
	}
}
check(withLocals([1, 2]), "[[[11, 12], [12, 13]], [[13, 14], [14, 15]]]", "with locals and closures")

const before = 1
const global = for a <- [1, 2] { for b <- [3] { for c <- [5] { a + b + c } } }
check(global, "[[[9]], [[10]]]", "in a constant")
var mutable = for a <- [1, 2] { for b <- [3] { for c <- [5] { a * b * c } } }
check(mutable, "[[[15]], [[30]]]", "in a variable")
check(for a <- [1, 2] { for b <- [3] { for c <- [5] { a - b - c } } }, "[[[-7]], [[-6]]]", "in a statement")
`)
	if err := newTestOrchestra(t, projectFS, "project").RunFile(context.Background(), "main.zirr"); err != nil {
		t.Fatal(err)
	}
}

// Each for expression with its own loop for an Array compiles its body twice, so only the outer ones get one: nesting doubled the code at every level.
func TestDeeplyNestedForExpressionsCompileInLinearSize(t *testing.T) {
	const depth = 30
	var loops, closing strings.Builder
	for i := range depth {
		fmt.Fprintf(&loops, "for x%d <- xs { ", i)
		closing.WriteString(" }")
	}
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", `mod main

fn nested(xs) {
	return `+loops.String()+`x0 + x`+fmt.Sprint(depth-1)+closing.String()+`
}
if "\(nested([1]))" != "`+strings.Repeat("[", depth)+"2"+strings.Repeat("]", depth)+`" {
	panic("FAIL: deep nesting, got \(nested([1]))")
}

fn skipping(xs) {
	return for a <- xs { for b <- xs { for c <- xs { for d <- [1, 2, 3, 4, 5] {
		if d == 2 { continue }
		if d == 4 { break }
		a + b + c + d
	} } } }
}
if "\(skipping([0]))" != "[[[[1, 3]]]]" {
	panic("FAIL: continue and break past the Array loop's depth, got \(skipping([0]))")
}
if "\(for a <- [1] { for b <- [1] { for c <- [1] { for x <- "ab" { x } } } })" != "[[[['a', 'b']]]]" {
	panic("FAIL: a String past the Array loop's depth")
}
`)
	done := make(chan error, 1)
	go func() { done <- newTestOrchestra(t, projectFS, "project").RunFile(context.Background(), "main.zirr") }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("%d nested for expressions did not compile and run within 10s", depth)
	}
}

// An assignment in a for expression's body changes its variable and adds nothing to the result; it used to be a syntax error, or "not allowed in a for expression" inside an if.
func TestAForExpressionBodyCanAssign(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", `mod main

fn check(actual, expected, label) {
	if "\(actual)" != expected {
		panic("FAIL: \(label): got \(actual), expected \(expected)")
	}
}

data Box { value }

var seen = 0
const counts = ["a": 0]
const box = Box(0)

fn run(xs) {
	var found = false
	var total = 0
	const out = for x <- xs {
		var local = x
		local *= 10
		seen += 1
		counts["a"] = counts["a"] + x
		box.value = x
		total += x
		if x > 1 {
			found = true
		}
		switch x {
		case 2:
			total -= 1
			continue
		case _:
			local + total
		}
	}
	return [out, found, total]
}
check(run([1, 2, 3]), "[[11, 35], true, 5]", "locals, outer vars, members and indexes")
check("\(seen) \(counts) \(box.value)", "3 [\"a\": 6] 3", "globals, dict entries and fields")

fn captured(xs) {
	var count = 0
	const read = fn() { count }
	return for x <- xs { count += x; read() }
}
check(captured([1, 2, 3]), "[1, 3, 6]", "a var a closure captures")

var sum = 0
const deep = for a <- [1, 2] { for b <- [1] { for c <- [1] { for d <- [1, 2] { sum += a * d; sum } } } }
check("\(deep) \(sum)", "[[[[1, 3]]], [[[5, 9]]]] 9", "past the Array loop's depth")
`)
	if err := newTestOrchestra(t, projectFS, "project").RunFile(context.Background(), "main.zirr"); err != nil {
		t.Fatal(err)
	}

	projectFS = memfs.New()
	writeFile(t, projectFS, "main.zirr", "mod main\n\nconst c = 1\nconst ys = for x <- [1] { c = 2; x }\n")
	err := newTestOrchestra(t, projectFS, "project").RunFile(context.Background(), "main.zirr")
	if err == nil || !strings.Contains(err.Error(), "cannot assign to a constant") {
		t.Errorf("expected an assignment to a constant to be refused, got: %v", err)
	}
}

// Arrays and Strings are walked with a cursor instead of an Int index or a call into @Iterable per element; what a loop sees must not change.
func TestLoopsOverArraysAndStringsWalkTheSameElements(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "main.zirr", `mod main

import strings

fn check(actual, expected, label) {
	if "\(actual)" != expected {
		panic("FAIL: \(label): got \(actual), expected \(expected)")
	}
}

const s = "aé€😀\x00z\xff\xe2\x82!"
check(for c <- s { c } == s.chars(), "true", "a String yields what chars() does, invalid bytes included")
check(for c <- "" { c }, "[]", "an empty String")
check(for x <- [] { x }, "[]", "an empty Array")

var xs = [1, 2, 3]
check(for x <- xs { xs[2] = 30; x }, "[1, 2, 30]", "a change to an element not yet reached")

var out = ""
for c <- "hello" {
	if c == 'l' { continue }
	if c == 'o' { break }
	out = out + strings.from(c)
}
check(out, "he", "continue and break over a String")

var sum = 0
for x <- [1, 2, 3, 4] {
	if x == 2 { continue }
	if x == 4 { break }
	sum += x
}
check(sum, "4", "continue and break over an Array")

const evens = for x <- [1, 2, 3, 4, 5, 6] { if x % 2 == 0 { x } else { continue } }
const a = append(evens, 100)
const b = append(evens, 200)
check("\(evens) \(a) \(b)", "[2, 4, 6] [2, 4, 6, 100] [2, 4, 6, 200]", "appending to a result twice")

check(for c <- "ab" { for d <- "xy" { "\(c)\(d)" } }, "[[\"ax\", \"ay\"], [\"bx\", \"by\"]]", "nested Strings")
const fs = for c <- "ab" { fn() { c } }
check("\(fs[0]()) \(fs[1]())", "a b", "closures over the binding")
check(for p <- ["k": 1] { p }, "[Pair(\"k\", 1)]", "a Dict still goes through @Iterable")
check(for x <- [1, 2] { x; x * 10 }, "[1, 10, 2, 20]", "more values than elements")
`)
	if err := newTestOrchestra(t, projectFS, "project").RunFile(context.Background(), "main.zirr"); err != nil {
		t.Fatal(err)
	}
}

// A function an imported module exports is read from the constant pool rather than looked up by name, and the module's top-level code must still run before the first such read.
func TestReadingAModulesFunctionInitializesTheModuleFirst(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "lib/lib.zirr", `mod lib

var counter = 0
counter = 5

fn read() { counter }
data Box { value }
`)
	writeFile(t, projectFS, "main.zirr", `mod main

import project.lib
import other = project.lib

fn check(actual, expected, label) {
	if "\(actual)" != expected {
		panic("FAIL: \(label): got \(actual), expected \(expected)")
	}
}

check(lib.read(), "5", "the module's statements ran before its function was read")
check(other.Box(1).value, "1", "a type through an aliased import")
check(lib.counter, "5", "a variable after the statement that set it")
const read = lib.read
check(read == other.read, "true", "both imports give the same function")

data Reader { read }
fn shadowed(lib) { lib.read }
check(shadowed(Reader(3)), "3", "a parameter shadowing the import")
`)
	if err := newTestOrchestra(t, projectFS, "project").RunFile(context.Background(), "main.zirr"); err != nil {
		t.Fatal(err)
	}
}

// A variable a module exports is the variable itself wherever it is read from, not a copy taken when the module was first loaded.
func TestAModulesVariableReadsTheSameEverywhere(t *testing.T) {
	projectFS := memfs.New()
	writeFile(t, projectFS, "lib/lib.zirr", `mod lib

var counter = 0
const start = counter + 100

fn bump() { counter += 1 }
fn get() { counter }
`)
	writeFile(t, projectFS, "main.zirr", `mod main

import project.lib
import project.lib { counter, start }
import reflect

fn check(actual, expected, label) {
	if "\(actual)" != expected {
		panic("FAIL: \(label): got \(actual), expected \(expected)")
	}
}

const m = lib
check("\(lib.counter) \(counter) \(m.counter)", "0 0 0", "before any change")
lib.bump()
lib.bump()
check(lib.get(), "2", "through a function of the module")
check(lib.counter, "2", "through the import")
check(counter, "2", "through a member import")
check(m.counter, "2", "through the module as a value")
check(fn() { lib.counter }(), "2", "through the import in a closure")
check("\(lib.start) \(start)", "100 100", "a constant keeps the value it was declared with")
`)
	if err := newTestOrchestra(t, projectFS, "project").RunFile(context.Background(), "main.zirr"); err != nil {
		t.Fatal(err)
	}
}
