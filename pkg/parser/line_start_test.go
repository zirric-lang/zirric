package parser_test

import (
	"testing"
)

func TestBracketsAtTheStartOfALineBeginAnExpression(t *testing.T) {
	cases := []struct {
		name, input string
		statements  int
	}{
		{"a list after an index", "first = xs[0]\n[\"x\", first]", 2},
		{"a list after a call", "f(1)\n[2]", 2},
		{"a group after a name", "x\n(1 + 2)", 2},
		{"a list after a line comment", "x // note\n[1]", 2},
		{"a subscript on the same line", "xs [0]", 1},
		{"a call on the same line", "f (1)", 1},
		{"a call whose arguments span lines", "f(\n\t1,\n\t2,\n)", 1},
		{"a member on the next line", "xs\n\t.count", 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srcFile := prepareSourceFileParsing(t, c.input)
			if len(srcFile.Statements) != c.statements {
				t.Fatalf("expected %d statements, got %d: %#v", c.statements, len(srcFile.Statements), srcFile.Statements)
			}
		})
	}
}
