package parser_test

import (
	"strings"
	"testing"
)

// A `;` separates statements and nothing else (#206).
func TestASemicolonSeparatesStatements(t *testing.T) {
	valid := []string{
		"mod m; const a = 1; const b = 2",
		"fn f() { const a = 1; const b = 2; a + b }",
		"fn f() { if true { 1; } }",
		"fn f(v) { switch v { case 1: const a = 2; a\ncase _: 3 } }",
		"const xs = for x <- [1] { const y = x; y }",
	}
	for _, input := range valid {
		if errs := parseErrors(t, input); len(errs) > 0 {
			t.Errorf("%q: expected no errors, got %v", input, errs)
		}
	}

	invalid := map[string]string{
		"fn f() { ; 1 }":            "no statement before this one",
		"fn f() { 1;; 2 }":          "no statement before this one",
		"data Person { name; age }": `unexpected ";"`,
		"union U { A; B }":          `unexpected ";"`,
		"attr Foo { a; b }":         `unexpected ";"`,
	}
	for input, want := range invalid {
		errs := parseErrors(t, input)
		if len(errs) == 0 || !strings.Contains(errs[0].Summary+": "+errs[0].Details, want) {
			t.Errorf("%q: expected an error containing %q, got %v", input, want, errs)
		}
	}
}
