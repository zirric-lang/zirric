package langsrv

import (
	"encoding/json"
	"testing"

	"github.com/google/go-cmp/cmp"
	protocol "github.com/tliron/glsp/protocol_3_16"
)

type lensSummary struct {
	Line, Char uint32
	Title      string
	Command    string
	Arguments  []any
}

func summarizeLenses(lenses []protocol.CodeLens) []lensSummary {
	var out []lensSummary
	for _, l := range lenses {
		out = append(out, lensSummary{l.Range.Start.Line, l.Range.Start.Character, l.Command.Title, l.Command.Command, l.Command.Arguments})
	}
	return out
}

func codeLensesFor(t *testing.T, ls *zirricLangserver, uri string) []lensSummary {
	t.Helper()
	lenses, err := ls.textDocumentCodeLens(nil, &protocol.CodeLensParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: protocol.DocumentUri(uri)},
	})
	if err != nil {
		t.Fatal(err)
	}
	return summarizeLenses(lenses)
}

func TestCodeLensTests(t *testing.T) {
	ls := newTestLangserver(t, map[string]string{
		"Cavefile": "mod proj\n\nimport cave\n\n@cave.Package()\ndata Proj {}\n",
		"strs/_t/strs_t.zirr": "mod proj.strs._t\n\nimport tests\nimport tests { Test }\n\n" +
			"@tests.Test()\nfn testA() {}\n\nfn helper() {}\n\n@Test()\nfn testB() {}\n",
		"plain.zirr": "mod proj.plain\n\nfn helper() {}\n",
	})

	got := codeLensesFor(t, ls, "file:///strs/_t/strs_t.zirr")
	want := []lensSummary{
		{0, 0, "▶ Run tests", commandTest, []any{[]any{"proj.strs._t"}}},
		{6, 3, "▶ Run test", commandTest, []any{[]any{"proj.strs._t.testA"}}},
		{11, 3, "▶ Run test", commandTest, []any{[]any{"proj.strs._t.testB"}}},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("lenses (-want +got):\n%s", diff)
	}

	if got := codeLensesFor(t, ls, "file:///plain.zirr"); len(got) != 0 {
		t.Errorf("expected no lenses without tests, got %+v", got)
	}
}

func TestCodeLensTestsYieldToTestTask(t *testing.T) {
	ls := newTestLangserver(t, map[string]string{
		"Cavefile":   "mod proj\n\nimport tasks\n\n@tasks.Name(\"test\")\n@tasks.Exec(\"t.zirr\")\ndata TestTask {}\n",
		"t.zirr":     "mod proj.t\n",
		"a_t/a.zirr": "mod proj.a_t\n\nimport tests\n\n@tests.Test()\nfn testA() {}\n",
	})
	if got := codeLensesFor(t, ls, "file:///a_t/a.zirr"); len(got) != 0 {
		t.Errorf("expected no test lenses with a test task declared, got %+v", got)
	}
}

func TestCodeLensTasks(t *testing.T) {
	ls := newTestLangserver(t, map[string]string{
		"Cavefile":   "mod proj\n\nimport tasks\n\n@tasks.Name(\"greet\")\n@tasks.Exec(\"greet.zirr\")\ndata GreetTask {}\n\ndata NotATask {}\n",
		"greet.zirr": "mod proj.greet\n",
	})
	got := codeLensesFor(t, ls, "file:///Cavefile")
	want := []lensSummary{{6, 5, "▶ Run task greet", commandTaskPrefix + "greet", nil}}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("lenses (-want +got):\n%s", diff)
	}
}

func TestStringArrayArgument(t *testing.T) {
	got, err := stringArrayArgument(commandTest, []any{[]any{"a.b", "c"}})
	if err != nil || !cmp.Equal(got, []string{"a.b", "c"}) {
		t.Errorf("got %v, %v", got, err)
	}
	if got, err := stringArrayArgument(commandTest, nil); err != nil || got != nil {
		t.Errorf("no arguments: got %v, %v", got, err)
	}
	if _, err := stringArrayArgument(commandTest, []any{"a"}); err == nil {
		t.Error("expected an error for a non-array argument")
	}
	if _, err := stringArrayArgument(commandTest, []any{[]any{1}}); err == nil {
		t.Error("expected an error for a non-string element")
	}
}

func TestCodeLensDebugTestsWhenTheClientOptsIn(t *testing.T) {
	ls := newTestLangserver(t, map[string]string{
		"Cavefile":            "mod proj\n\nimport cave\n\n@cave.Package()\ndata Proj {}\n",
		"strs/_t/strs_t.zirr": "mod proj.strs._t\n\nimport tests\n\n@tests.Test()\nfn testA() {}\n",
	})
	ls.readDiagnosticSupport(json.RawMessage(`{"capabilities":{},"initializationOptions":{"debugLenses":true}}`))

	launch := func(name string) []any {
		return []any{map[string]any{"test": name, "cwd": ls.rootPath}}
	}
	got := codeLensesFor(t, ls, "file:///strs/_t/strs_t.zirr")
	want := []lensSummary{
		{0, 0, "▶ Run tests", commandTest, []any{[]any{"proj.strs._t"}}},
		{0, 0, "⚙ Debug tests", commandDebugTest, launch("proj.strs._t")},
		{5, 3, "▶ Run test", commandTest, []any{[]any{"proj.strs._t.testA"}}},
		{5, 3, "⚙ Debug test", commandDebugTest, launch("proj.strs._t.testA")},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("lenses (-want +got):\n%s", diff)
	}

	// The editor handles the command, which it would forward to the server instead if the server advertised it.
	for _, name := range ls.executeCommandNames() {
		if name == commandDebugTest {
			t.Errorf("%s must not be advertised", commandDebugTest)
		}
	}
	if _, err := ls.workspaceExecuteCommand(nil, &protocol.ExecuteCommandParams{Command: commandDebugTest}); err == nil {
		t.Error("expected the server to refuse a debug command forwarded to it")
	}
}
