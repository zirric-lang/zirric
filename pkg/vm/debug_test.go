package vm_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"code.knabel.dev/zirric-lang/zirric/pkg/compiler"
	"code.knabel.dev/zirric-lang/zirric/pkg/op"
	"code.knabel.dev/zirric-lang/zirric/pkg/vm"
)

// recordingDebugger notes every place the program offered to pause at.
type recordingDebugger struct {
	lines  []int
	depths []int
	frames [][]vm.DebugFrame
	failed error
	stopAt int
	// offset is how many lines precede the program under test.
	offset int
}

var errStopped = errors.New("stopped by the debugger")

func (d *recordingDebugger) Break(machine *vm.VM) error {
	source := machine.Position()
	if source == nil {
		return fmt.Errorf("op.Debug without a position")
	}
	line := source.Line - d.offset
	d.lines = append(d.lines, line)
	d.depths = append(d.depths, machine.Depth())
	d.frames = append(d.frames, machine.DebugFrames())
	if d.stopAt > 0 && line == d.stopAt {
		return errStopped
	}
	return nil
}

func (d *recordingDebugger) Failed(machine *vm.VM, err error) {
	d.failed = err
}

func compileForDebugging(t *testing.T, input string) *compiler.Bytecode {
	t.Helper()
	module, program := prepareSourceFileParsing(t, input)
	comp := compiler.New(newTestModuleResolver(module))
	comp.EnableDebugging()
	if err := comp.Compile(program); err != nil {
		t.Fatalf("compile: %s", err)
	}
	return comp.Bytecode()
}

// debugRun runs input with the preamble loops need, numbering lines from the start of input.
func debugRun(t *testing.T, input string, debugger *recordingDebugger) error {
	t.Helper()
	debugger.offset = strings.Count(iterablePreamble, "\n")
	machine := vm.New(compileForDebugging(t, iterablePreamble+input))
	machine.SetDebugger(debugger)
	return machine.Run()
}

func containsDebug(ins op.Instructions) bool {
	for i := 0; i < len(ins); {
		def, err := op.LookupDefinition(ins[i])
		if err != nil {
			return false
		}
		if op.Opcode(ins[i]) == op.Debug {
			return true
		}
		_, read := op.ReadOperands(def, ins[i+1:])
		i += 1 + read
	}
	return false
}

func TestOnlyADebuggingBuildContainsDebugInstructions(t *testing.T) {
	input := "fn f(a) {\n\treturn a\n}\nf(1)\n"
	module, program := prepareSourceFileParsing(t, input)
	comp := compiler.New(newTestModuleResolver(module))
	if err := comp.Compile(program); err != nil {
		t.Fatalf("compile: %s", err)
	}
	for _, constant := range comp.Bytecode().Constants {
		if fn, ok := constant.(interface{ Inspect() string }); ok && strings.Contains(fn.Inspect(), "debug") {
			t.Fatalf("unexpected debug instruction in %s", fn.Inspect())
		}
	}
	if containsDebug(comp.Bytecode().Instructions) {
		t.Fatal("a release build contains op.Debug")
	}
}

func TestEveryStatementOffersAPlaceToPause(t *testing.T) {
	debugger := &recordingDebugger{}
	err := debugRun(t, `fn add(a, b) {
	const sum = a + b
	return sum
}
fn run() {
	var total = 0
	for i <- [1, 2] {
		total = add(total, i)
	}
	if total > 2 {
		total = 0
	} else {
		total = 1
	}
}
run()
`, debugger)
	if err != nil {
		t.Fatalf("run: %s", err)
	}
	want := []int{16, 6, 7, 8, 2, 3, 8, 2, 3, 10, 11}
	if !slices.Equal(debugger.lines, want) {
		t.Errorf("expected pauses at lines %v, got %v", want, debugger.lines)
	}
}

func TestATailStatementOffersAPlaceToPause(t *testing.T) {
	debugger := &recordingDebugger{}
	err := debugRun(t, `fn pick(x) {
	if x {
		"yes"
	} else {
		"no"
	}
}
fn last(x) {
	x + 1
}
pick(true)
last(1)
`, debugger)
	if err != nil {
		t.Fatalf("run: %s", err)
	}
	want := []int{11, 2, 3, 12, 9}
	if !slices.Equal(debugger.lines, want) {
		t.Errorf("expected pauses at lines %v, got %v", want, debugger.lines)
	}
}

func TestAForExpressionOffersAPlaceToPause(t *testing.T) {
	debugger := &recordingDebugger{}
	err := debugRun(t, `fn run() {
	const doubled = for x <- [1, 2] {
		const twice = x * 2
		twice
	}
	return doubled
}
run()
`, debugger)
	if err != nil {
		t.Fatalf("run: %s", err)
	}
	want := []int{8, 2, 3, 4, 3, 4, 6}
	if !slices.Equal(debugger.lines, want) {
		t.Errorf("expected pauses at lines %v, got %v", want, debugger.lines)
	}
}

func TestAPausedFrameShowsItsVariables(t *testing.T) {
	debugger := &recordingDebugger{}
	err := debugRun(t, `fn outer(a) {
	var count = a
	const inner = fn(b) {
		count = count + b
		return count
	}
	return inner(2)
}
outer(1)
`, debugger)
	if err != nil {
		t.Fatalf("run: %s", err)
	}
	at := slices.Index(debugger.lines, 5)
	if at < 0 {
		t.Fatalf("expected a pause at line 5, got %v", debugger.lines)
	}
	frames := debugger.frames[at]
	if len(frames) < 2 {
		t.Fatalf("expected the closure and its caller, got %+v", frames)
	}
	if got := variables(frames[0].Locals); got != "b=2" {
		t.Errorf("expected the closure's parameter, got %s", got)
	}
	if got := variables(frames[0].Free); got != "count=3" {
		t.Errorf("expected the captured variable, got %s", got)
	}
	if frames[1].Function != "outer" {
		t.Errorf("expected the caller to be outer, got %q", frames[1].Function)
	}
	if got := variables(frames[1].Locals); !strings.Contains(got, "a=1") || !strings.Contains(got, "count=3") {
		t.Errorf("expected the caller's locals, got %s", got)
	}
	if debugger.depths[at] <= debugger.depths[0] {
		t.Errorf("expected the closure to run deeper than the top level, got %v", debugger.depths)
	}
}

func TestADebuggerCanStopTheProgram(t *testing.T) {
	debugger := &recordingDebugger{stopAt: 2}
	err := debugRun(t, "var x = 1\nx = 2\nx = 3\n", debugger)
	if !errors.Is(err, errStopped) {
		t.Fatalf("expected the debugger's error, got %v", err)
	}
	if slices.Contains(debugger.lines, 3) {
		t.Errorf("expected nothing to run after the stop, got %v", debugger.lines)
	}
}

func TestADebuggerLearnsOfAFailure(t *testing.T) {
	debugger := &recordingDebugger{}
	err := debugRun(t, "fn boom(x) {\n\treturn x[0]\n}\nboom(5)\n", debugger)
	if err == nil {
		t.Fatal("expected a failure")
	}
	if debugger.failed == nil {
		t.Fatal("expected the debugger to learn of the failure")
	}
}

func variables(vars []vm.DebugVariable) string {
	parts := make([]string, 0, len(vars))
	for _, v := range vars {
		parts = append(parts, v.Name+"="+v.Value.Inspect())
	}
	slices.Sort(parts)
	return strings.Join(parts, ",")
}
