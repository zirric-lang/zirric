package dap_test

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-billy/v5/memfs"
	"github.com/go-git/go-billy/v5/osfs"
	godap "github.com/google/go-dap"

	"github.com/zirric-lang/zirric/pkg/dap"
	"github.com/zirric-lang/zirric/pkg/orchestra"
)

const program = `mod main

import fmt
import os

data Point {
	x
	y
}

fn add(a, b) {
	const sum = a + b
	return sum
}

const items = [1, 2]
var total = 0
for item <- items {
	total = add(total, item)
}
const point = Point(total, 2)
fmt.fprintln(os.stdout(), point)
fmt.fprintln(os.stdout(), point.x)
`

type client struct {
	t        *testing.T
	w        io.Writer
	messages chan godap.Message
	seq      int
	output   strings.Builder
}

func startSession(t *testing.T) (*client, string) {
	t.Helper()
	dir := writeProject(t, map[string]string{"main.zirr": program})
	return serve(t), filepath.Join(dir, "main.zirr")
}

func writeProject(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, contents := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func serve(t *testing.T) *client {
	t.Helper()
	clientReader, serverWriter := io.Pipe()
	serverReader, clientWriter := io.Pipe()
	cfg := dap.Config{Open: func(root string, program string) (*orchestra.Orchestra, error) {
		return orchestra.New(orchestra.Config{ProjectFS: osfs.New(root), RegistryFS: memfs.New(), PackageName: "main"})
	}}
	done := make(chan error, 1)
	go func() {
		done <- dap.Serve(context.Background(), serverReader, serverWriter, cfg)
		_ = serverWriter.Close()
	}()
	c := &client{t: t, w: clientWriter, messages: make(chan godap.Message, 64)}
	go func() {
		reader := bufio.NewReader(clientReader)
		for {
			msg, err := godap.ReadProtocolMessage(reader)
			if err != nil {
				close(c.messages)
				return
			}
			c.messages <- msg
		}
	}()
	t.Cleanup(func() {
		_ = clientWriter.Close()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("the session ended with %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("the session did not end")
		}
	})
	return c
}

func (c *client) request(command string, args any) {
	c.t.Helper()
	c.seq++
	body, err := json.Marshal(map[string]any{"seq": c.seq, "type": "request", "command": command, "arguments": args})
	if err != nil {
		c.t.Fatal(err)
	}
	if err := godap.WriteBaseMessage(c.w, body); err != nil {
		c.t.Fatal(err)
	}
}

// await reads messages until one satisfies match, keeping the program's output on the way.
func await[T godap.Message](c *client, match func(T) bool) T {
	c.t.Helper()
	timeout := time.After(10 * time.Second)
	for {
		select {
		case msg, ok := <-c.messages:
			if !ok {
				c.t.Fatalf("the session ended while waiting; output so far:\n%s", c.output.String())
			}
			if out, isOutput := msg.(*godap.OutputEvent); isOutput {
				c.output.WriteString(out.Body.Output)
			}
			if failed, isErr := msg.(*godap.ErrorResponse); isErr {
				c.t.Fatalf("request %s failed: %s", failed.Command, failed.Message)
			}
			if typed, ok := msg.(T); ok && (match == nil || match(typed)) {
				return typed
			}
		case <-timeout:
			var zero T
			c.t.Fatalf("timed out waiting for %T; output so far:\n%s", zero, c.output.String())
		}
	}
}

func (c *client) launch(path string, stopOnEntry bool) {
	c.t.Helper()
	c.request("initialize", map[string]any{"adapterID": "zirric"})
	await[*godap.InitializeResponse](c, nil)
	c.request("launch", map[string]any{"program": path, "stopOnEntry": stopOnEntry})
	await[*godap.LaunchResponse](c, nil)
	await[*godap.InitializedEvent](c, nil)
}

func (c *client) stoppedAt(reason string) (int, string) {
	c.t.Helper()
	stopped := await[*godap.StoppedEvent](c, nil)
	if stopped.Body.Reason != reason {
		c.t.Fatalf("expected to stop for %s, stopped for %s", reason, stopped.Body.Reason)
	}
	c.request("stackTrace", map[string]any{"threadId": stopped.Body.ThreadId})
	trace := await[*godap.StackTraceResponse](c, nil)
	if len(trace.Body.StackFrames) == 0 {
		c.t.Fatal("expected a stack")
	}
	top := trace.Body.StackFrames[0]
	return top.Line, top.Name
}

func (c *client) locals() map[string]string {
	c.t.Helper()
	c.request("scopes", map[string]any{"frameId": 1})
	scopes := await[*godap.ScopesResponse](c, nil)
	c.request("variables", map[string]any{"variablesReference": scopes.Body.Scopes[0].VariablesReference})
	vars := await[*godap.VariablesResponse](c, nil)
	found := map[string]string{}
	for _, v := range vars.Body.Variables {
		found[v.Name] = v.Value
	}
	return found
}

func TestABreakpointPausesTheProgramWithItsVariables(t *testing.T) {
	c, path := startSession(t)
	c.launch(path, false)

	// Line 11 is the function's signature, so the breakpoint moves to the first statement after it.
	c.request("setBreakpoints", map[string]any{"source": map[string]any{"path": path}, "breakpoints": []map[string]any{{"line": 11}}})
	set := await[*godap.SetBreakpointsResponse](c, nil)
	if bp := set.Body.Breakpoints[0]; !bp.Verified || bp.Line != 12 {
		t.Fatalf("expected a verified breakpoint on line 12, got %+v", bp)
	}
	c.request("configurationDone", nil)
	await[*godap.ConfigurationDoneResponse](c, nil)

	line, name := c.stoppedAt("breakpoint")
	if line != 12 || name != "add" {
		t.Fatalf("expected to pause in add on line 12, got %s on line %d", name, line)
	}
	if got := c.locals(); got["a"] != "0" || got["b"] != "1" {
		t.Errorf("expected a=0 and b=1, got %v", got)
	}

	c.request("evaluate", map[string]any{"expression": "b", "frameId": 1})
	if result := await[*godap.EvaluateResponse](c, nil); result.Body.Result != "1" {
		t.Errorf("expected b to evaluate to 1, got %q", result.Body.Result)
	}

	c.request("next", map[string]any{"threadId": 1})
	await[*godap.NextResponse](c, nil)
	if line, _ := c.stoppedAt("step"); line != 13 {
		t.Fatalf("expected the step to reach line 13, got %d", line)
	}

	c.request("stepOut", map[string]any{"threadId": 1})
	await[*godap.StepOutResponse](c, nil)
	// Out of add, the next statement is the loop body's second run, which calls add again.
	if line, _ := c.stoppedAt("step"); line != 19 {
		t.Fatalf("expected stepping out to reach line 19, got %d", line)
	}

	c.request("setBreakpoints", map[string]any{"source": map[string]any{"path": path}, "breakpoints": []map[string]any{}})
	await[*godap.SetBreakpointsResponse](c, nil)
	c.request("continue", map[string]any{"threadId": 1})
	await[*godap.ContinueResponse](c, nil)
	exited := await[*godap.ExitedEvent](c, nil)
	await[*godap.TerminatedEvent](c, nil)
	if exited.Body.ExitCode != 0 {
		t.Errorf("expected the program to succeed, got %d", exited.Body.ExitCode)
	}
	if !strings.Contains(c.output.String(), "Point(3, 2)") {
		t.Errorf("expected the program's output as output events, got %q", c.output.String())
	}
	c.request("disconnect", nil)
	await[*godap.DisconnectResponse](c, nil)
}

func TestStopOnEntryAndStructuredValues(t *testing.T) {
	c, path := startSession(t)
	c.launch(path, true)
	c.request("configurationDone", nil)
	await[*godap.ConfigurationDoneResponse](c, nil)
	if line, _ := c.stoppedAt("entry"); line != 18 {
		t.Fatalf("expected to pause before the first statement on line 18, got %d", line)
	}

	c.request("setBreakpoints", map[string]any{"source": map[string]any{"path": path}, "breakpoints": []map[string]any{{"line": 22}}})
	await[*godap.SetBreakpointsResponse](c, nil)
	c.request("continue", map[string]any{"threadId": 1})
	await[*godap.ContinueResponse](c, nil)
	if line, _ := c.stoppedAt("breakpoint"); line != 22 {
		t.Fatalf("expected to pause on line 22, got %d", line)
	}

	c.request("evaluate", map[string]any{"expression": "total", "frameId": 1})
	if result := await[*godap.EvaluateResponse](c, nil); result.Body.Result != "3" {
		t.Errorf("expected total to be 3, got %q", result.Body.Result)
	}
	c.request("evaluate", map[string]any{"expression": "items[1]", "frameId": 1})
	if result := await[*godap.EvaluateResponse](c, nil); result.Body.Result != "2" {
		t.Errorf("expected items[1] to be 2, got %q", result.Body.Result)
	}
	// A global nothing has read yet is not initialized, and the debugger does not run its initializer.
	c.request("scopes", map[string]any{"frameId": 1})
	scopes := await[*godap.ScopesResponse](c, nil)
	if len(scopes.Body.Scopes) != 2 {
		t.Fatalf("expected locals and globals, got %+v", scopes.Body.Scopes)
	}
	c.request("variables", map[string]any{"variablesReference": scopes.Body.Scopes[1].VariablesReference})
	globals := map[string]godap.Variable{}
	for _, v := range await[*godap.VariablesResponse](c, nil).Body.Variables {
		globals[v.Name] = v
	}
	if globals["point"].Value != "not initialized yet" {
		t.Errorf("expected point to be left uninitialized, got %+v", globals["point"])
	}
	items := globals["items"]
	if items.VariablesReference == 0 || items.IndexedVariables != 2 {
		t.Fatalf("expected items to expand into two elements, got %+v", items)
	}
	c.request("variables", map[string]any{"variablesReference": items.VariablesReference})
	elements := await[*godap.VariablesResponse](c, nil).Body.Variables
	if len(elements) != 2 || elements[0].Name != "[0]" || elements[1].Value != "2" {
		t.Errorf("expected the elements of items, got %+v", elements)
	}

	c.request("next", map[string]any{"threadId": 1})
	await[*godap.NextResponse](c, nil)
	if line, _ := c.stoppedAt("step"); line != 23 {
		t.Fatalf("expected the step to reach line 23, got %d", line)
	}
	c.request("evaluate", map[string]any{"expression": "point", "frameId": 1})
	point := await[*godap.EvaluateResponse](c, nil)
	c.request("variables", map[string]any{"variablesReference": point.Body.VariablesReference})
	fields := await[*godap.VariablesResponse](c, nil).Body.Variables
	if len(fields) != 2 || fields[0].Name != "x" || fields[0].Value != "3" || fields[1].Name != "y" {
		t.Errorf("expected the fields x and y in order, got %+v", fields)
	}

	c.request("disconnect", nil)
	await[*godap.DisconnectResponse](c, nil)
}

func TestAFailurePausesWhereItHappened(t *testing.T) {
	c, path := startSession(t)
	if err := os.WriteFile(path, []byte("mod main\n\nfn boom(x) {\n\treturn x / 0\n}\nboom(1)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c.launch(path, false)
	c.request("configurationDone", nil)
	await[*godap.ConfigurationDoneResponse](c, nil)
	line, name := c.stoppedAt("exception")
	if line != 4 || name != "boom" {
		t.Fatalf("expected to pause in boom on line 4, got %s on line %d", name, line)
	}
	c.request("exceptionInfo", map[string]any{"threadId": 1})
	info := await[*godap.ExceptionInfoResponse](c, nil)
	if !strings.Contains(info.Body.Description, "division by zero") {
		t.Errorf("expected the failure's description, got %q", info.Body.Description)
	}
	c.request("continue", map[string]any{"threadId": 1})
	await[*godap.ContinueResponse](c, nil)
	if exited := await[*godap.ExitedEvent](c, nil); exited.Body.ExitCode != 1 {
		t.Errorf("expected the program to fail, got %d", exited.Body.ExitCode)
	}
	c.request("disconnect", nil)
	await[*godap.DisconnectResponse](c, nil)
}

func (c *client) configureWith(path string, breakpoints ...map[string]any) []godap.Breakpoint {
	c.t.Helper()
	c.request("setBreakpoints", map[string]any{"source": map[string]any{"path": path}, "breakpoints": breakpoints})
	set := await[*godap.SetBreakpointsResponse](c, nil)
	c.request("configurationDone", nil)
	await[*godap.ConfigurationDoneResponse](c, nil)
	return set.Body.Breakpoints
}

func (c *client) finish() {
	c.t.Helper()
	await[*godap.TerminatedEvent](c, nil)
	c.request("disconnect", nil)
	await[*godap.DisconnectResponse](c, nil)
}

func TestAConditionalBreakpointPausesOnlyWhenItsConditionHolds(t *testing.T) {
	c, path := startSession(t)
	c.launch(path, false)
	c.configureWith(path, map[string]any{"line": 19, "condition": "item == 2 && total > 0"})
	if line, _ := c.stoppedAt("breakpoint"); line != 19 {
		t.Fatalf("expected to pause on line 19, got %d", line)
	}
	if got := c.locals(); got["item"] != "2" {
		t.Errorf("expected the second iteration, got %v", got)
	}
	c.request("continue", map[string]any{"threadId": 1})
	await[*godap.ContinueResponse](c, nil)
	c.finish()
}

func TestAHitCountPausesOnTheHitItNames(t *testing.T) {
	c, path := startSession(t)
	c.launch(path, false)
	c.configureWith(path, map[string]any{"line": 12, "hitCondition": "2"})
	c.stoppedAt("breakpoint")
	if got := c.locals(); got["a"] != "1" || got["b"] != "2" {
		t.Errorf("expected the second call to add, got %v", got)
	}
	c.request("continue", map[string]any{"threadId": 1})
	await[*godap.ContinueResponse](c, nil)
	c.finish()
}

func TestALogPointWritesInsteadOfPausing(t *testing.T) {
	c, path := startSession(t)
	c.launch(path, false)
	c.configureWith(path,
		map[string]any{"line": 12, "logMessage": "add({a}, {b}) with total {total}"},
		map[string]any{"line": 19, "condition": "item > 1", "logMessage": "item {item}"},
	)
	exited := await[*godap.ExitedEvent](c, nil)
	if exited.Body.ExitCode != 0 {
		t.Errorf("expected the program to succeed, got %d", exited.Body.ExitCode)
	}
	want := "add(0, 1) with total 0\nitem 2\nadd(1, 2) with total 1\nPoint(3, 2)\n"
	if got := c.output.String(); !strings.Contains(got, want) {
		t.Errorf("expected the log lines in order:\n%s\ngot:\n%s", want, got)
	}
	c.finish()
}

func TestABreakpointThatCannotBeReadIsNotPlaced(t *testing.T) {
	c, path := startSession(t)
	c.launch(path, false)
	placed := c.configureWith(path,
		map[string]any{"line": 12, "condition": "a =="},
		map[string]any{"line": 13, "hitCondition": "often"},
		map[string]any{"line": 19, "logMessage": "{item"},
	)
	for i, bp := range placed {
		if bp.Verified || bp.Message == "" {
			t.Errorf("breakpoint %d: expected it refused with a reason, got %+v", i, bp)
		}
	}
	c.finish()
}

func TestAConditionThatCannotBeDecidedPauses(t *testing.T) {
	c, path := startSession(t)
	c.launch(path, false)
	c.configureWith(path, map[string]any{"line": 12, "condition": "missing > 1"})
	c.stoppedAt("breakpoint")
	if got := c.output.String(); !strings.Contains(got, "missing is not a variable") {
		t.Errorf("expected the reason it paused, got %q", got)
	}
	c.request("setBreakpoints", map[string]any{"source": map[string]any{"path": path}, "breakpoints": []map[string]any{}})
	await[*godap.SetBreakpointsResponse](c, nil)
	c.request("continue", map[string]any{"threadId": 1})
	await[*godap.ContinueResponse](c, nil)
	c.finish()
}

var testProject = map[string]string{
	"Cavefile": "mod proj\n\nimport cave\n\n@cave.Package()\ndata Proj {}\n",
	"calc/_t/calc_t.zirr": "// Tests of calc.\nmod proj.calc._t\n\nimport tests\nimport tests.assert\n\n" +
		"@tests.Test()\nfn testAdds() -> Result {\n\tconst sum = 1 + 2\n\tconst doubled = sum * 2\n\tassert.equal(6, doubled)\n}\n",
}

func TestATestCanBeDebugged(t *testing.T) {
	dir := writeProject(t, testProject)
	testFile := filepath.Join(dir, "calc/_t/calc_t.zirr")
	c := serve(t)
	c.request("initialize", map[string]any{"adapterID": "zirric"})
	await[*godap.InitializeResponse](c, nil)
	c.request("launch", map[string]any{"test": "proj.calc._t.testAdds", "cwd": dir})
	await[*godap.LaunchResponse](c, nil)
	await[*godap.InitializedEvent](c, nil)
	c.configureWith(testFile, map[string]any{"line": 10})

	line, name := c.stoppedAt("breakpoint")
	if line != 10 || name != "testAdds" {
		t.Fatalf("expected to pause in testAdds on line 10, got %s on line %d", name, line)
	}
	if got := c.locals(); got["sum"] != "3" {
		t.Errorf("expected sum=3, got %v", got)
	}
	c.request("continue", map[string]any{"threadId": 1})
	await[*godap.ContinueResponse](c, nil)
	exited := await[*godap.ExitedEvent](c, nil)
	if exited.Body.ExitCode != 0 {
		t.Errorf("expected the test run to succeed, got %d", exited.Body.ExitCode)
	}
	if !strings.Contains(c.output.String(), "ok 1 proj.calc._t.testAdds") {
		t.Errorf("expected the test runner's report, got %q", c.output.String())
	}
	c.finish()
}

func TestATestRunsWithoutTheModulesAboveIt(t *testing.T) {
	project := map[string]string{"main.zirr": "mod proj\n\nimport fmt\nimport os\n\nfmt.fprintln(os.stdout(), \"the program ran\")\n"}
	for path, src := range testProject {
		project[path] = src
	}
	dir := writeProject(t, project)
	c := serve(t)
	c.request("initialize", map[string]any{"adapterID": "zirric"})
	await[*godap.InitializeResponse](c, nil)
	c.request("launch", map[string]any{"test": "proj.calc._t.testAdds", "cwd": dir})
	await[*godap.LaunchResponse](c, nil)
	await[*godap.InitializedEvent](c, nil)
	c.request("configurationDone", nil)
	await[*godap.ConfigurationDoneResponse](c, nil)
	await[*godap.ExitedEvent](c, nil)
	out := c.output.String()
	if !strings.Contains(out, "ok 1 proj.calc._t.testAdds") {
		t.Errorf("expected the test to run, got %q", out)
	}
	if strings.Contains(out, "the program ran") {
		t.Errorf("expected the module proj, which only shares the test's prefix, not to run, got %q", out)
	}
	c.finish()
}

func TestALaunchNeedsAProgramOrATest(t *testing.T) {
	c := serve(t)
	c.request("initialize", map[string]any{"adapterID": "zirric"})
	await[*godap.InitializeResponse](c, nil)
	for _, args := range []map[string]any{{}, {"program": "main.zirr", "test": "proj.a"}, {"test": "not a name", "cwd": t.TempDir()}} {
		c.request("launch", args)
		msg := <-c.messages
		failed, ok := msg.(*godap.ErrorResponse)
		if !ok || failed.Success {
			t.Errorf("%v: expected the launch to be refused, got %#v", args, msg)
		}
	}
	c.request("disconnect", nil)
	await[*godap.DisconnectResponse](c, nil)
}

func TestATestNamedAfterItselfIsFoundThroughItsFile(t *testing.T) {
	dir := writeProject(t, testProject)
	testFile := filepath.Join(dir, "calc/_t/calc_t.zirr")
	c := serve(t)
	c.request("initialize", map[string]any{"adapterID": "zirric"})
	await[*godap.InitializeResponse](c, nil)
	// What an editor knows at the cursor: the function's own name and its file, and no project root.
	c.request("launch", map[string]any{"test": "testAdds", "file": testFile})
	await[*godap.LaunchResponse](c, nil)
	await[*godap.InitializedEvent](c, nil)
	c.configureWith(testFile, map[string]any{"line": 10})
	if line, name := c.stoppedAt("breakpoint"); line != 10 || name != "testAdds" {
		t.Fatalf("expected to pause in testAdds on line 10, got %s on line %d", name, line)
	}
	c.request("continue", map[string]any{"threadId": 1})
	await[*godap.ContinueResponse](c, nil)
	await[*godap.ExitedEvent](c, nil)
	if !strings.Contains(c.output.String(), "ok 1 proj.calc._t.testAdds") {
		t.Errorf("expected the test to run under its full name, got %q", c.output.String())
	}
	c.finish()
}

func TestATestInAFileWithoutAModuleIsRefused(t *testing.T) {
	dir := writeProject(t, map[string]string{"loose.zirr": "fn testA() {}\n"})
	c := serve(t)
	c.request("initialize", map[string]any{"adapterID": "zirric"})
	await[*godap.InitializeResponse](c, nil)
	c.request("launch", map[string]any{"test": "testA", "file": filepath.Join(dir, "loose.zirr")})
	msg := <-c.messages
	if failed, ok := msg.(*godap.ErrorResponse); !ok || !strings.Contains(failed.Message, "declares no module") {
		t.Errorf("expected the launch refused for want of a module, got %#v", msg)
	}
	c.request("disconnect", nil)
	await[*godap.DisconnectResponse](c, nil)
}
