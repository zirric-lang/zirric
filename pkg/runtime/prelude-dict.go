package runtime

import "strings"

var _ RuntimeValue = Dict{}

type Dict map[RuntimeValue]RuntimeValue

// Inspect implements RuntimeValue.
func (a Dict) Inspect() string {
	if len(a) == 0 {
		return "[:]"
	}
	var b strings.Builder
	b.WriteByte('[')
	first := true
	for k, v := range a {
		if !first {
			b.WriteString(", ")
		}
		first = false
		b.WriteString(k.Inspect())
		b.WriteString(": ")
		b.WriteString(v.Inspect())
	}
	b.WriteByte(']')
	return b.String()
}

// Lookup implements RuntimeValue.
func (a Dict) Lookup(name string) RuntimeValue {
	switch name {
	case "keys":
		return MakeNativeFunc("keys", 0, func(_ VMCaller, args []RuntimeValue) (RuntimeValue, error) {
			keys := make(Array, 0, len(a))
			for k := range a {
				keys = append(keys, CopyKey(k))
			}
			return keys, nil
		})
	}
	return nil
}

// TypeConstantId implements RuntimeValue.
func (a Dict) TypeConstantId() TypeId {
	return typeIdDict
}

// CopyKey copies a data key with everything it holds, so that a Dict and the program never share one: a data key is found by its fields, and a field changed under a Dict would leave it holding two equal keys.
func CopyKey(key RuntimeValue) RuntimeValue {
	switch key := key.(type) {
	case *DataValue:
		copied := *key
		copied.Values = make([]RuntimeValue, len(key.Values))
		for i, value := range key.Values {
			copied.Values[i] = CopyKey(value)
		}
		return &copied
	case Array:
		copied := make(Array, len(key))
		for i, value := range key {
			copied[i] = CopyKey(value)
		}
		return copied
	case Dict:
		copied := make(Dict, len(key))
		for k, value := range key {
			copied[k] = CopyKey(value)
		}
		return copied
	}
	return key
}
