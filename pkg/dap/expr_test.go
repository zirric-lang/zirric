package dap

import (
	"fmt"
	"strings"
	"testing"

	"code.knabel.dev/zirric-lang/zirric/pkg/runtime"
)

func testScope(name string) (runtime.RuntimeValue, error) {
	values := map[string]runtime.RuntimeValue{
		"count": runtime.Int(3),
		"ratio": runtime.Float(0.5),
		"name":  runtime.String("zirric"),
		"ok":    runtime.Bool(true),
		"items": runtime.Array{runtime.Int(10), runtime.Int(20)},
		"ages":  runtime.Dict{runtime.String("ada"): runtime.Int(36)},
	}
	if value, found := values[name]; found {
		return value, nil
	}
	return nil, fmt.Errorf("%s is not a variable of this frame", name)
}

func TestExpressionsEvaluateLikeZirric(t *testing.T) {
	for _, tt := range []struct {
		source string
		want   string
	}{
		{"count", "3"},
		{"count + 2 * 3", "9"},
		{"(count + 2) * 3", "15"},
		{"count % 2 == 1", "true"},
		{"count > 2 && name == \"zirric\"", "true"},
		{"!ok || count < 0", "false"},
		{"-count", "-3"},
		{"count >= ratio", "true"},
		{"count / 2", "1"},
		{"ratio * 4 == 2.0", "true"},
		{"items[1]", "20"},
		{"items[count - 2] != 10", "true"},
		{"ages[\"ada\"]", "36"},
		{"name + \"!\"", `"zirric!"`},
		// || stops before what it does not need, so a guard keeps a failing right side from being read.
		{"ok || missing", "true"},
	} {
		e, err := parseExpr(tt.source)
		if err != nil {
			t.Errorf("%s: %s", tt.source, err)
			continue
		}
		value, err := e.eval(testScope)
		if err != nil {
			t.Errorf("%s: %s", tt.source, err)
			continue
		}
		if got := value.Inspect(); got != tt.want {
			t.Errorf("%s: expected %s, got %s", tt.source, tt.want, got)
		}
	}
}

func TestExpressionsRefuseWhatTheyCannotRead(t *testing.T) {
	for _, source := range []string{"", "count +", "f(1)", "count ==", "(count", "items[", "a.1", "count = 2"} {
		if _, err := parseExpr(source); err == nil {
			t.Errorf("%q: expected a parse error", source)
		}
	}
	for source, want := range map[string]string{
		"missing":     "missing is not a variable",
		"items[5]":    "out of bounds",
		"count / 0":   "division by zero",
		"!count":      "needs a Bool",
		"name < 3":    "cannot combine a String",
		"count && ok": "needs a Bool",
	} {
		e, err := parseExpr(source)
		if err != nil {
			t.Errorf("%s: %s", source, err)
			continue
		}
		if _, err := e.eval(testScope); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: expected an error containing %q, got %v", source, want, err)
		}
	}
}

func TestHitConditions(t *testing.T) {
	for _, tt := range []struct {
		source string
		hits   []int
	}{
		{"3", []int{3}},
		{"== 3", []int{3}},
		{">3", []int{4, 5, 6}},
		{">= 3", []int{3, 4, 5, 6}},
		{"<3", []int{1, 2}},
		{"<= 2", []int{1, 2}},
		{"% 2", []int{2, 4, 6}},
	} {
		h, err := parseHitCondition(tt.source)
		if err != nil {
			t.Fatalf("%s: %s", tt.source, err)
		}
		var got []int
		for hits := 1; hits <= 6; hits++ {
			if h.matches(hits) {
				got = append(got, hits)
			}
		}
		if fmt.Sprint(got) != fmt.Sprint(tt.hits) {
			t.Errorf("%s: expected %v, got %v", tt.source, tt.hits, got)
		}
	}
	for _, source := range []string{"x", "> -1", "% 0", ">"} {
		if _, err := parseHitCondition(source); err == nil {
			t.Errorf("%q: expected an error", source)
		}
	}
}

func TestLogMessagesFillInTheirPlaceholders(t *testing.T) {
	msg, err := parseLogMessage(`{name} counted {count + 1} of {items}, {{literally}}; {missing}`)
	if err != nil {
		t.Fatal(err)
	}
	want := "zirric counted 4 of [10, 20], {literally}; <missing is not a variable of this frame>"
	if got := msg.render(testScope); got != want {
		t.Errorf("expected %q, got %q", want, got)
	}
	for _, source := range []string{"{count", "{count +}"} {
		if _, err := parseLogMessage(source); err == nil {
			t.Errorf("%q: expected an error", source)
		}
	}
}
