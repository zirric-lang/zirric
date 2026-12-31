package vm

import (
	goruntime "runtime"
	"strings"

	"code.knabel.dev/zirric-lang/zirric/pkg/runtime"
)

// dictGet looks a key up, reporting a key that cannot be one instead of panicking: a Dict is a Go map, and a value holding an Array or a Dict cannot be hashed.
func dictGet(dict runtime.Dict, key runtime.RuntimeValue) (value runtime.RuntimeValue, ok bool, err error) {
	defer recoverUnhashable(key, &err)
	value, ok = dict[dictKey(dict, key)]
	return value, ok, nil
}

// dictSet stores a value under a key, reporting a key that cannot be one instead of panicking.
func dictSet(dict runtime.Dict, key runtime.RuntimeValue, value runtime.RuntimeValue) (err error) {
	defer recoverUnhashable(key, &err)
	held := dictKey(dict, key)
	if _, ok := dict[held]; !ok {
		held = runtime.CopyKey(held)
	}
	dict[held] = value
	return nil
}

// dictKey finds the key a Dict already holds for a data value equal to key, since the Go map behind a Dict compares a data value by its pointer, and two equal values must be the same key.
func dictKey(dict runtime.Dict, key runtime.RuntimeValue) runtime.RuntimeValue {
	if _, ok := key.(*runtime.DataValue); !ok {
		return key
	}
	for held := range dict {
		if _, ok := held.(*runtime.DataValue); ok && valuesEqual(held, key) {
			return held
		}
	}
	return key
}

func recoverUnhashable(key runtime.RuntimeValue, err *error) {
	recovered := recover()
	if recovered == nil {
		return
	}
	if failure, ok := recovered.(goruntime.Error); ok && strings.Contains(failure.Error(), "unhashable") {
		*err = errNotADictKey(key)
		return
	}
	panic(recovered)
}
