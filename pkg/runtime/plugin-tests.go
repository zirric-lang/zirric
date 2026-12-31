package runtime

import (
	"fmt"

	"github.com/zirric-lang/zirric/pkg/ast"
)

var _ ExternPlugin = &TestsRunnerPlugin{}

// TestsRunnerPlugin lets the test runner call a test so that a runtime error fails that test instead of ending the run.
type TestsRunnerPlugin struct{}

func (*TestsRunnerPlugin) Module() string { return "tests.runner" }

// Bind implements ExternPlugin.
func (*TestsRunnerPlugin) Bind(ctx BindContext, module *ast.SymbolTable, decl *ast.Symbol) RuntimeValue {
	switch decl.Name {
	case "_attempt":
		return MakeExternFunc(decl, testsAttempt)
	}
	return nil
}

// unwindingCaller is a caller that can step back over a call that failed. A caller without it, such as a test double, lets the error through as before.
type unwindingCaller interface {
	TryCallFunction(fn RuntimeValue, args ...RuntimeValue) (RuntimeValue, error)
}

func testsAttempt(caller VMCaller, args []RuntimeValue) (RuntimeValue, error) {
	unwinding, ok := caller.(unwindingCaller)
	if !ok {
		value, err := caller.CallFunction(args[0])
		if err != nil {
			return nil, err
		}
		return ResultOk(caller, value)
	}
	value, err := unwinding.TryCallFunction(args[0])
	if err != nil {
		return ResultErr(caller, String(fmt.Sprint(err)))
	}
	return ResultOk(caller, value)
}
