package analyzer_test

import (
	"strings"
	"testing"

	"github.com/zirric-lang/zirric/pkg/analyzer"
)

// warningsOf analyzes body and returns only its warnings, failing the test on any error so that a warning is never confused with a broken fixture.
func warningsOf(t *testing.T, body string) []analyzer.AnalysisError {
	t.Helper()
	errs := analyzer.AnalysisErrors(analyzeSource(t, "extern type Void {}\n"+body))
	if failing := errs.Failing(); len(failing) > 0 {
		t.Fatalf("expected the fixture to analyze cleanly, got: %v", failing)
	}
	return errs.Warnings()
}

func expectWarning(t *testing.T, body string, wantSummary string, wantDetails string) {
	t.Helper()
	warnings := warningsOf(t, body)
	if len(warnings) != 1 {
		t.Fatalf("expected exactly one warning, got %d: %v", len(warnings), warnings)
	}
	if warnings[0].Summary != wantSummary {
		t.Errorf("expected summary %q, got %q", wantSummary, warnings[0].Summary)
	}
	if !strings.Contains(warnings[0].Details, wantDetails) {
		t.Errorf("expected details containing %q, got %q", wantDetails, warnings[0].Details)
	}
	if warnings[0].Token.Source == nil || warnings[0].Token.Source.Line <= 0 {
		t.Errorf("the warning carries no position: %s", warnings[0].Error())
	}
}

func expectNoWarning(t *testing.T, body string) {
	t.Helper()
	if warnings := warningsOf(t, body); len(warnings) > 0 {
		t.Errorf("expected no warnings, got: %v", warnings)
	}
}

func TestAForLoopEndingAFunctionWithAResultIsReported(t *testing.T) {
	expectWarning(t, "fn doubled(xs) -> Int {\n\tfor x <- xs { x * 2 }\n}", "missing return value", "doubled declares -> Int, but its body ends in a for loop")
}

func TestADeclarationEndingAFunctionWithAResultIsReported(t *testing.T) {
	expectWarning(t, "fn one() -> Int {\n\tconst a = 1\n}", "missing return value", "ends in a const declaration")
	expectWarning(t, "fn one() -> Int {\n\tvar a = 1\n}", "missing return value", "ends in a var declaration")
}

func TestAClosureEndingInAForLoopIsReported(t *testing.T) {
	expectWarning(t, "const f = fn(xs) -> Int {\n\tfor x <- xs { x }\n}", "missing return value", "ends in a for loop")
}

func TestAFunctionReturningWhatItsLoopCollectsIsNotReported(t *testing.T) {
	expectNoWarning(t, "fn doubled(xs) -> Int {\n\treturn for x <- xs { x * 2 }\n}")
	expectNoWarning(t, "fn total(xs) -> Int {\n\tvar sum = 0\n\tfor x <- xs { sum += x }\n\tsum\n}")
}

func TestAFunctionThatDeclaresNoResultMayEndInALoop(t *testing.T) {
	expectNoWarning(t, "fn each(xs) {\n\tfor x <- xs { x }\n}")
	expectNoWarning(t, "fn each(xs) -> Void {\n\tfor x <- xs { x }\n}")
	expectNoWarning(t, "fn each(xs) -> Any {\n\tfor x <- xs { x }\n}")
}

func TestANestedForThatOnlyAssignsIsReported(t *testing.T) {
	expectWarning(t, "fn widths(xs) {\n\treturn for x <- xs {\n\t\tvar w = x\n\t\tfor y <- xs {\n\t\t\tw = w + y\n\t\t}\n\t\tw\n\t}\n}", "empty array added", "that Array is always empty")
}

func TestANestedForThatProducesValuesIsNotReported(t *testing.T) {
	expectNoWarning(t, "fn pairs(xs) {\n\treturn for x <- xs {\n\t\tfor y <- xs { x + y }\n\t}\n}")
}
