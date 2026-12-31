package vm_test

import (
	"testing"

	"github.com/zirric-lang/zirric/pkg/compiler"
	"github.com/zirric-lang/zirric/pkg/runtime"
	"github.com/zirric-lang/zirric/pkg/vm"
)

func compileFunction(t *testing.T, input string, name string) (*compiler.Bytecode, runtime.RuntimeValue) {
	t.Helper()
	module, program := prepareSourceFileParsing(t, input)
	resolver := newTestModuleResolver(module)

	comp := compiler.New(resolver)
	if err := comp.Compile(program); err != nil {
		t.Fatalf("compile: %v", err)
	}
	bytecode := comp.Bytecode()

	sym, ok := module.Symbols.Symbols[name]
	if !ok || sym.ConstantId == nil {
		t.Fatalf("symbol %q not found or missing a ConstantId", name)
	}
	return bytecode, bytecode.Constants[*sym.ConstantId]
}

func TestCallFunctionWithArguments(t *testing.T) {
	bytecode, fn := compileFunction(t, "fn add(a, b) { return a + b }", "add")
	machine := vm.New(bytecode)
	if err := machine.Run(); err != nil {
		t.Fatalf("run: %v", err)
	}

	result, err := machine.CallFunction(fn, runtime.Int(2), runtime.Int(3))
	if err != nil {
		t.Fatalf("call function: %v", err)
	}
	testExpectedValue(t, 5, result)
}

func TestCallFunctionZeroArguments(t *testing.T) {
	bytecode, fn := compileFunction(t, "fn greet() { return \"hi\" }", "greet")
	machine := vm.New(bytecode)
	if err := machine.Run(); err != nil {
		t.Fatalf("run: %v", err)
	}

	result, err := machine.CallFunction(fn)
	if err != nil {
		t.Fatalf("call function: %v", err)
	}
	testExpectedValue(t, "hi", result)
}

func TestCallFunctionWrongArgumentCount(t *testing.T) {
	bytecode, fn := compileFunction(t, "fn add(a, b) { return a + b }", "add")
	machine := vm.New(bytecode)
	if err := machine.Run(); err != nil {
		t.Fatalf("run: %v", err)
	}

	if _, err := machine.CallFunction(fn, runtime.Int(1)); err == nil {
		t.Fatal("expected an error for a wrong argument count, got nil")
	}
}

// A partially applied value reaches an extern function's callback as any other function does, so what curry built has to be callable from Go too.
func TestCallFunctionWithPartiallyAppliedFunction(t *testing.T) {
	bytecode, fn := compileFunction(t, "fn add(a, b) { return a + b }", "add")
	machine := vm.New(bytecode)
	if err := machine.Run(); err != nil {
		t.Fatalf("run: %v", err)
	}

	callable, ok := fn.(runtime.CallableRuntimeValue)
	if !ok {
		t.Fatalf("expected a callable, got %T", fn)
	}
	partial := runtime.MakePartialFunc(callable, []runtime.RuntimeValue{runtime.Int(2)})

	result, err := machine.CallFunction(partial, runtime.Int(3))
	if err != nil {
		t.Fatalf("call function: %v", err)
	}
	testExpectedValue(t, 5, result)
}

// An extern's arguments are lent from the stack: calling back into Zirric must not overwrite them, and appending to them must not write past them.
func TestExternArgumentsSurviveACallBack(t *testing.T) {
	bytecode, drive := compileFunction(t, `fn drive(ext, f) { return ext(f, 10, 20) + 1 }
fn busy(n) { return [n, n + 1, n + 2, [n, n, n][1] * 2][3] + busy2(n) }
fn busy2(n) { return [1, 2, 3, 4, 5, 6, 7, 8][7] * n }`, "drive")
	machine := vm.New(bytecode)
	if err := machine.Run(); err != nil {
		t.Fatalf("run: %v", err)
	}
	busy := bytecode.Constants[0]
	for _, c := range bytecode.Constants {
		if fn, ok := c.(*runtime.CompiledFunction); ok && fn.Symbol != nil && fn.Symbol.Name == "busy" {
			busy = fn
		}
	}

	native := runtime.MakeNativeFunc("native", 3, func(caller runtime.VMCaller, args []runtime.RuntimeValue) (runtime.RuntimeValue, error) {
		if cap(args) != len(args) {
			t.Errorf("args can grow into the stack: len %d, cap %d", len(args), cap(args))
		}
		called, err := caller.CallFunction(args[0], runtime.Int(5))
		if err != nil {
			return nil, err
		}
		a, b := args[1].(runtime.Int), args[2].(runtime.Int)
		return called.(runtime.Int) + a + b, nil
	})
	result, err := machine.CallFunction(drive, native, busy)
	if err != nil {
		t.Fatalf("call function: %v", err)
	}
	// busy(5) is 10 + 40, then 10 + 20 from the arguments read after it ran, then drive adds 1.
	testExpectedValue(t, 81, result)
}

// A failed call leaves its frames behind, which only matters to a caller that carries on; TryCallFunction is that caller's way back to where it started.
func TestTryCallFunctionCarriesOnAfterAFailedCall(t *testing.T) {
	bytecode, fn := compileFunction(t, "fn pick(xs, i) { return xs[i] }", "pick")
	machine := vm.New(bytecode)
	if err := machine.Run(); err != nil {
		t.Fatalf("run: %v", err)
	}
	xs := runtime.Array{runtime.Int(7)}

	if _, err := machine.TryCallFunction(fn, xs, runtime.Int(3)); err == nil {
		t.Fatal("expected an error for an index out of bounds, got nil")
	}
	for i := 0; i < 3; i++ {
		result, err := machine.TryCallFunction(fn, xs, runtime.Int(0))
		if err != nil {
			t.Fatalf("call %d after the failed one: %v", i, err)
		}
		testExpectedValue(t, 7, result)
	}
}
