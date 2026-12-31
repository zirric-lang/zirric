package runtime

import (
	"fmt"
	"slices"
	"unicode/utf8"
)

// Cursor walks an Array or a String for a `for <-` loop. It lives in one of the loop's hidden locals, so a step neither boxes an Int index nor, for a String, decodes the whole string into an Array first.
type Cursor interface {
	RuntimeValue
	// Next returns the element at the cursor and steps past it, or reports that there is none left.
	Next() (RuntimeValue, bool)
	// Len is how many elements the cursor walks in all.
	Len() int
}

// MakeCursor returns a cursor over v, or false for a value a loop has to walk through its @Iterable.
func MakeCursor(v RuntimeValue) (Cursor, bool) {
	switch v := v.(type) {
	case Array:
		return &ArrayCursor{Array: v}, true
	case String:
		return &StringCursor{String: v}, true
	}
	return nil, false
}

type ArrayCursor struct {
	Array Array
	Index int
}

func (c *ArrayCursor) TypeConstantId() TypeId     { return typeIdArray }
func (c *ArrayCursor) Lookup(string) RuntimeValue { return nil }
func (c *ArrayCursor) Inspect() string {
	return fmt.Sprintf("<at %d of %s>", c.Index, c.Array.Inspect())
}
func (c *ArrayCursor) Len() int { return len(c.Array) }

func (c *ArrayCursor) Next() (RuntimeValue, bool) {
	if c.Index >= len(c.Array) {
		return nil, false
	}
	v := c.Array[c.Index]
	c.Index++
	return v, true
}

// StringCursor yields the Chars of a String, decoded as String.chars() decodes them: a byte that begins no valid UTF-8 sequence is U+FFFD.
type StringCursor struct {
	String String
	Offset int
}

func (c *StringCursor) TypeConstantId() TypeId     { return typeIdString }
func (c *StringCursor) Lookup(string) RuntimeValue { return nil }
func (c *StringCursor) Inspect() string {
	return fmt.Sprintf("<at byte %d of %q>", c.Offset, string(c.String))
}
func (c *StringCursor) Len() int { return utf8.RuneCountInString(string(c.String)) }

func (c *StringCursor) Next() (RuntimeValue, bool) {
	if c.Offset >= len(c.String) {
		return nil, false
	}
	r, size := utf8.DecodeRuneInString(string(c.String[c.Offset:]))
	c.Offset += size
	return Char(r), true
}

// ArrayBuilder collects the values of a `for` expression. It lives in one of the expression's hidden locals by pointer, so appending does not box the growing Array back into a value each time.
type ArrayBuilder struct {
	Items Array
}

func (b *ArrayBuilder) TypeConstantId() TypeId     { return typeIdArray }
func (b *ArrayBuilder) Lookup(string) RuntimeValue { return nil }
func (b *ArrayBuilder) Inspect() string            { return b.Items.Inspect() }

// Reserve makes room for n more values, as many as a loop over n elements usually collects.
func (b *ArrayBuilder) Reserve(n int) {
	b.Items = slices.Grow(b.Items, n)
}

// Finish returns what was collected, without spare capacity: an append to the result must not write into memory another value shares.
// A result much smaller than what was reserved, as of a loop that skips most elements, is copied, so the reservation is not kept alive by it.
func (b *ArrayBuilder) Finish() Array {
	if len(b.Items) == 0 {
		return Array{}
	}
	if cap(b.Items) > 2*len(b.Items) {
		return slices.Clip(slices.Clone(b.Items))
	}
	return slices.Clip(b.Items)
}
