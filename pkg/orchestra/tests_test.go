package orchestra

import "testing"

func TestNamedTestProgram(t *testing.T) {
	got, err := NamedTestProgram([]string{"example.strings._t", "example.strings._t.testJoins"})
	if err != nil {
		t.Fatal(err)
	}
	want := "import runner = tests.runner\n\nrunner.runNamed([\"example.strings._t\", \"example.strings._t.testJoins\"])\n"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}

	for _, bad := range []string{"", "a..b", `a"b`, `a\(b)`, ".a", "a."} {
		if _, err := NamedTestProgram([]string{bad}); err == nil {
			t.Errorf("expected %q to be refused", bad)
		}
	}
}
