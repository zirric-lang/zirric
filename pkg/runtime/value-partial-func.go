package runtime

import (
	"fmt"
)

var _ CallableRuntimeValue = &PartialFunc{}

// PartialFunc is a callable whose leading arguments are already supplied, as fun.curry leaves behind once its own argument arrives.
// It is not a callable in its own right: the call opcode splices Bound in beneath the arguments the caller pushed and dispatches to Fn, so a partially applied closure, extern function or data type is called exactly as that value is called directly. That is what lets curry take a constructor, which reports an arity but cannot be called from Zirric with an argument count only known at runtime.
type PartialFunc struct {
	Fn    CallableRuntimeValue
	Bound []RuntimeValue
}

// MakePartialFunc binds args as fn's leading arguments, giving fn back when there is nothing to bind.
// Binding onto a PartialFunc flattens into a single value rather than nesting, so Arity stays a subtraction and the call opcode splices once.
func MakePartialFunc(fn CallableRuntimeValue, args []RuntimeValue) CallableRuntimeValue {
	if len(args) == 0 {
		return fn
	}
	if partial, ok := fn.(*PartialFunc); ok {
		bound := make([]RuntimeValue, 0, len(partial.Bound)+len(args))
		bound = append(bound, partial.Bound...)
		bound = append(bound, args...)
		return &PartialFunc{Fn: partial.Fn, Bound: bound}
	}
	bound := make([]RuntimeValue, len(args))
	copy(bound, args)
	return &PartialFunc{Fn: fn, Bound: bound}
}

// Arity implements CallableRuntimeValue: what is left to supply, not what the underlying callable takes.
func (pf *PartialFunc) Arity() int {
	return pf.Fn.Arity() - len(pf.Bound)
}

// Inspect implements CallableRuntimeValue.
func (pf *PartialFunc) Inspect() string {
	return fmt.Sprintf("fn %s(#%d of #%d)", CallableName(pf.Fn), pf.Arity(), pf.Fn.Arity())
}

// Lookup implements CallableRuntimeValue.
func (pf *PartialFunc) Lookup(name string) RuntimeValue {
	switch name {
	case "arity":
		return Int(pf.Arity())
	case "name":
		return String(CallableName(pf.Fn))
	}
	return nil
}

// TypeConstantId implements CallableRuntimeValue.
// A partially applied value is of type Func, whatever was applied: what remains of it is a function to call.
func (pf *PartialFunc) TypeConstantId() TypeId {
	return BuiltinTypeIds["Func"]
}

// CallableName is the name a callable reports, or how it inspects when it reports none, as a data type does and as an anonymous native function does.
func CallableName(fn CallableRuntimeValue) string {
	if named, ok := fn.Lookup("name").(String); ok && named != "" {
		return string(named)
	}
	switch fn := fn.(type) {
	case *DataType:
		return fn.Symbol.Decl.DeclName().String()
	case *AttributeType:
		return fn.Symbol.Decl.DeclName().String()
	}
	return fn.Inspect()
}
