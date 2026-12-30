package langsrv

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/tliron/glsp"
	protocol "github.com/tliron/glsp/protocol_3_16"
)

// tapOutput is what `zirric test` printed for one passing, one failing and one skipped test.
const tapOutput = `TAP version 14
1..3
not ok 1 - tproj.strs._t.testBroken
# expected a, got b
# while comparing
ok 2 tproj.strs._t.testUp
ok 3 tproj.strs._t.testLater # SKIP not yet

# PASS	FAIL	SKIP	TODO
# 1	1	1	0

# FAILED!
`

func TestTAPRun(t *testing.T) {
	var run tapRun
	var progress []string
	for _, line := range strings.Split(tapOutput, "\n") {
		if run.read(line) {
			progress = append(progress, run.progressMessage())
		}
	}
	want := map[string]testOutcome{
		"tproj.strs._t.testBroken": {message: "expected a, got b\nwhile comparing"},
		"tproj.strs._t.testUp":     {passed: true},
	}
	if diff := cmp.Diff(want, run.results, cmp.AllowUnexported(testOutcome{})); diff != "" {
		t.Errorf("results (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{"1/3 · 1 failed", "2/3 · 1 failed", "3/3 · 1 failed"}, progress); diff != "" {
		t.Errorf("progress (-want +got):\n%s", diff)
	}
	if got, want := run.summary(1), "Tests: 1 passed, 1 failed, 1 skipped."; got != want {
		t.Errorf("summary %q, want %q", got, want)
	}
	if got := (&tapRun{}).summary(1); !strings.Contains(got, "did not run") {
		t.Errorf("a run without results should say it did not run, got %q", got)
	}
}

const testFileSource = "mod proj.strs._t\n\nimport tests\n\n@tests.Test()\nfn testUp() {}\n\n@tests.Test()\nfn testBroken() {}\n"

func TestTestResultsShowAsDiagnosticsAndLenses(t *testing.T) {
	ls := newTestLangserver(t, map[string]string{
		"Cavefile":            renameCavefile,
		"strs/_t/strs_t.zirr": testFileSource,
		"strs/strs.zirr":      "mod proj.strs\n",
	})
	ls.recordTestResults(nil, map[string]testOutcome{
		"proj.strs._t.testUp":     {passed: true},
		"proj.strs._t.testBroken": {message: "expected a, got b"},
	})

	diagnostics, _, err := ls.parseDiagnosticsForFile("strs/_t/strs_t.zirr")
	if err != nil {
		t.Fatal(err)
	}
	var tests []string
	for _, d := range diagnostics {
		if d.Source != nil && *d.Source == testDiagnosticSource {
			tests = append(tests, d.Message+" @"+itoa(int(d.Range.Start.Line))+":"+itoa(int(d.Range.Start.Character)))
		}
	}
	if diff := cmp.Diff([]string{"test failed: expected a, got b @8:3"}, tests); diff != "" {
		t.Errorf("test diagnostics (-want +got):\n%s", diff)
	}
	if files := ls.failingTestFiles(); len(files) != 1 || files["strs/_t/strs_t.zirr"] == "" {
		t.Errorf("failing files %v", files)
	}

	var titles []string
	for _, l := range codeLensesFor(t, ls, "file:///strs/_t/strs_t.zirr") {
		titles = append(titles, l.Title)
	}
	if diff := cmp.Diff([]string{"✗ Run tests", "✓ Run test", "✗ Run test"}, titles); diff != "" {
		t.Errorf("lens titles (-want +got):\n%s", diff)
	}

	// Running just the broken test again replaces only its result.
	ls.recordTestResults([]string{"proj.strs._t.testBroken"}, map[string]testOutcome{"proj.strs._t.testBroken": {passed: true}})
	titles = nil
	for _, l := range codeLensesFor(t, ls, "file:///strs/_t/strs_t.zirr") {
		titles = append(titles, l.Title)
	}
	if diff := cmp.Diff([]string{"✓ Run tests", "✓ Run test", "✓ Run test"}, titles); diff != "" {
		t.Errorf("lens titles after a fix (-want +got):\n%s", diff)
	}
	if files := ls.failingTestFiles(); len(files) != 0 {
		t.Errorf("no file should be failing any more, got %v", files)
	}
}

func itoa(i int) string {
	b, _ := json.Marshal(i)
	return string(b)
}

// clientRecorder stands in for a client taking progress, code lens refreshes and documents.
type clientRecorder struct {
	mu            sync.Mutex
	progress      []string
	diagnosed     map[string][]string
	messages      []string
	requests      []string
	showDocuments []string
}

func (c *clientRecorder) context() *glsp.Context {
	return &glsp.Context{
		Notify: func(method string, params any) {
			c.mu.Lock()
			defer c.mu.Unlock()
			switch method {
			case string(protocol.MethodProgress):
				value := params.(map[string]any)["value"]
				switch v := value.(type) {
				case protocol.WorkDoneProgressBegin:
					c.progress = append(c.progress, "begin "+v.Title)
				case protocol.WorkDoneProgressReport:
					c.progress = append(c.progress, "report "+*v.Message)
				case protocol.WorkDoneProgressEnd:
					c.progress = append(c.progress, "end "+*v.Message)
				}
			case protocol.ServerTextDocumentPublishDiagnostics:
				p := params.(*protocol.PublishDiagnosticsParams)
				var messages []string
				for _, d := range p.Diagnostics {
					messages = append(messages, d.Message)
				}
				if c.diagnosed == nil {
					c.diagnosed = map[string][]string{}
				}
				c.diagnosed[filepath.Base(string(p.URI))] = messages
			case protocol.ServerWindowShowMessage:
				c.messages = append(c.messages, params.(*protocol.ShowMessageParams).Message)
			}
		},
		Call: func(method string, params any, result any) {
			c.mu.Lock()
			defer c.mu.Unlock()
			c.requests = append(c.requests, method)
			switch method {
			case string(protocol.ServerWindowShowMessageRequest):
				c.messages = append(c.messages, params.(protocol.ShowMessageRequestParams).Message)
				*(result.(**protocol.MessageActionItem)) = &protocol.MessageActionItem{Title: "Show output"}
			case string(protocol.ServerWindowShowDocument):
				c.showDocuments = append(c.showDocuments, string(params.(protocol.ShowDocumentParams).URI))
			}
		},
	}
}

func TestTestRunReportsToTheEditor(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the zirric binary; skipped in -short mode")
	}
	binary := buildTestZirricBinary(t)
	prev := zirricExecutablePath
	zirricExecutablePath = func() (string, error) { return binary, nil }
	defer func() { zirricExecutablePath = prev }()

	root := t.TempDir()
	write := func(path, text string) {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, path)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, path), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("Cavefile", "mod tproj\n\nimport cave\n\n@cave.Package()\ndata Tproj {}\n")
	write("strs/strs.zirr", "mod tproj.strs\n\nfn up(s) { s }\n")
	write("strs/_t/strs_t.zirr", "mod tproj.strs._t\n\nimport tests\nimport tests.assert\nimport strs\n\n@tests.Test()\nfn testUp() {\n\tassert.equal(strs.up(\"a\"), \"a\")\n}\n\n@tests.Test()\nfn testBroken() {\n\tassert.equal(strs.up(\"a\"), \"b\")\n}\n")

	ls := &zirricLangserver{docs: newDocumentStore(), diagURIs: make(map[protocol.DocumentUri]struct{}), openDocs: make(map[string]protocol.DocumentUri)}
	ls.setRoot(root)
	ls.readDiagnosticSupport(json.RawMessage(`{"capabilities":{"window":{"workDoneProgress":true,"showDocument":{"support":true}},"workspace":{"codeLens":{"refreshSupport":true}}}}`))
	client := &clientRecorder{}
	ctx := client.context()

	if _, err := ls.workspaceExecuteCommand(ctx, &protocol.ExecuteCommandParams{Command: commandTest}); err != nil {
		t.Fatal(err)
	}
	waitForCommand(t, ls, commandTest)
	// The diagnostics pass a finished run starts runs in the background too.
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		client.mu.Lock()
		_, done := client.diagnosed["strs_t.zirr"]
		client.mu.Unlock()
		if done {
			break
		}
	}

	client.mu.Lock()
	defer client.mu.Unlock()
	if len(client.progress) < 3 || client.progress[0] != "begin Running tests" || client.progress[len(client.progress)-1] != "end Tests: 1 passed, 1 failed." {
		t.Errorf("progress %v", client.progress)
	}
	if diff := cmp.Diff([]string{"test failed: expected a, got b"}, client.diagnosed["strs_t.zirr"]); diff != "" {
		t.Errorf("pushed diagnostics for the unopened test file (-want +got):\n%s\nall: %v", diff, client.diagnosed)
	}
	if diff := cmp.Diff([]string{"Tests: 1 passed, 1 failed."}, client.messages); diff != "" {
		t.Errorf("messages (-want +got):\n%s", diff)
	}
	if !containsLine(client.requests, string(protocol.ServerWindowWorkDoneProgressCreate)) || !containsLine(client.requests, string(protocol.ServerWorkspaceCodeLensRefresh)) {
		t.Errorf("requests %v", client.requests)
	}
	if len(client.showDocuments) != 1 {
		t.Fatalf("expected the output to open, got %v", client.showDocuments)
	}
	log, err := os.ReadFile(strings.TrimPrefix(client.showDocuments[0], "file://"))
	if err != nil || !strings.Contains(string(log), "not ok 1 - tproj.strs._t.testBroken") {
		t.Errorf("output log %q, %v", log, err)
	}
}

// waitForCommand waits for a command started in the background to finish.
func waitForCommand(t *testing.T, ls *zirricLangserver, command string) {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		if !ls.isRunning(command) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("%s did not finish", command)
}
