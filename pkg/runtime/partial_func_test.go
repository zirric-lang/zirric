package runtime

import (
	"testing"
)

func nativeOfArity(arity int) *ExternFunc {
	return MakeNativeFunc("add", arity, func(_ VMCaller, args []RuntimeValue) (RuntimeValue, error) {
		return Int(len(args)), nil
	})
}

func TestMakePartialFunc(t *testing.T) {
	t.Run("arity is what is left to supply", func(t *testing.T) {
		partial := MakePartialFunc(nativeOfArity(3), []RuntimeValue{Int(1)})
		if partial.Arity() != 2 {
			t.Errorf("arity: got %d, want 2", partial.Arity())
		}
	})

	t.Run("binding nothing gives the callable back", func(t *testing.T) {
		fn := nativeOfArity(2)
		if partial := MakePartialFunc(fn, nil); partial != fn {
			t.Errorf("got %s, want the callable itself", partial.Inspect())
		}
	})

	t.Run("binding onto a partial flattens rather than nests", func(t *testing.T) {
		fn := nativeOfArity(3)
		once := MakePartialFunc(fn, []RuntimeValue{Int(1)})
		twice, ok := MakePartialFunc(once, []RuntimeValue{Int(2)}).(*PartialFunc)
		if !ok {
			t.Fatalf("expected a *PartialFunc")
		}
		if twice.Fn != fn {
			t.Errorf("Fn: got %s, want the original callable", twice.Fn.Inspect())
		}
		if len(twice.Bound) != 2 {
			t.Errorf("bound: got %d, want 2", len(twice.Bound))
		}
		if twice.Arity() != 1 {
			t.Errorf("arity: got %d, want 1", twice.Arity())
		}
	})

	t.Run("the arguments are copied, so the caller's slice cannot change them", func(t *testing.T) {
		args := []RuntimeValue{Int(1)}
		partial := MakePartialFunc(nativeOfArity(2), args).(*PartialFunc)
		args[0] = Int(99)
		if partial.Bound[0] != Int(1) {
			t.Errorf("bound: got %v, want 1", partial.Bound[0])
		}
	})
}

func TestPartialFuncLookup(t *testing.T) {
	partial := MakePartialFunc(nativeOfArity(3), []RuntimeValue{Int(1)})

	if got := partial.Lookup("arity"); got != Int(2) {
		t.Errorf("arity: got %v, want 2", got)
	}
	if got := partial.Lookup("name"); got != String("add") {
		t.Errorf("name: got %v, want \"add\"", got)
	}
	if got := partial.Lookup("nope"); got != nil {
		t.Errorf("unknown member: got %v, want nil", got)
	}
}

func TestPartialFuncIsAFunc(t *testing.T) {
	partial := MakePartialFunc(nativeOfArity(2), []RuntimeValue{Int(1)})
	if partial.TypeConstantId() != BuiltinTypeIds["Func"] {
		t.Errorf("type: got %d, want Func", partial.TypeConstantId())
	}
	if name := TypeName(partial); name != "Func" {
		t.Errorf("TypeName: got %q, want \"Func\"", name)
	}
}

func TestCallableName(t *testing.T) {
	t.Run("a function reports its own name", func(t *testing.T) {
		if got := CallableName(nativeOfArity(1)); got != "add" {
			t.Errorf("got %q, want \"add\"", got)
		}
	})

	t.Run("what reports no name falls back to how it inspects", func(t *testing.T) {
		if got := CallableName(MakeNativeFunc("", 1, nil)); got != "extern (#1)" {
			t.Errorf("got %q, want \"extern (#1)\"", got)
		}
	})
}
