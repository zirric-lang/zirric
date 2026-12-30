package langsrv

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"code.knabel.dev/zirric-lang/zirric/pkg/ast"
	"code.knabel.dev/zirric-lang/zirric/pkg/registry"
	"github.com/tliron/glsp"
	protocol "github.com/tliron/glsp/protocol_3_16"
)

const testDiagnosticSource = "zirric-test"

// testOutcome is the last reported result of one test.
type testOutcome struct {
	passed  bool
	message string
}

// testState holds the results of the test runs started from the editor, by each test's full name.
type testState struct {
	mu      sync.Mutex
	results map[string]testOutcome
	// failingFiles are the workspace files holding a failing test, so a client that is pushed diagnostics sees them without opening each file.
	failingFiles map[string]protocol.DocumentUri
}

func (ls *zirricLangserver) startTestRun(ctx *glsp.Context, names []string, token *protocol.ProgressToken) (any, error) {
	ls.startInBackground(ctx, commandTest, "Tests are already running.", func() {
		ls.runTests(ctx, names, token)
	})
	return nil, nil
}

func (ls *zirricLangserver) runTests(ctx *glsp.Context, names []string, token *protocol.ProgressToken) {
	progress := ls.beginProgress(ctx, token, "Running tests", true)
	var (
		run    tapRun
		output strings.Builder
	)
	exitCode, err := ls.streamZirricCommand(ctx, commandTest, append([]string{"test"}, names...), func(line string) {
		output.WriteString(line)
		output.WriteByte('\n')
		if run.read(line) {
			progress.report(run.progressMessage(), run.percentage())
		}
	})
	if err != nil {
		progress.end("Tests could not run")
		return
	}

	ls.recordTestResults(names, run.results)
	logPath := writeCommandLog(commandTest, output.String())
	summary := run.summary(exitCode)
	progress.end(summary)

	// The failures show on the next diagnostics pass, and the lenses as soon as the client asks for them again.
	_ = ls.refreshDiagnosticsScoped(ctx, scopeNone)
	if ls.clientCaps.codeLensRefresh.Load() && ctx.Call != nil {
		ctx.Call(string(protocol.ServerWorkspaceCodeLensRefresh), nil, nil)
	}

	if run.failed == 0 && exitCode == 0 {
		ls.showMessage(ctx, protocol.MessageTypeInfo, "%s", summary)
		return
	}
	ls.offerCommandLog(ctx, summary, logPath)
}

// offerCommandLog shows the summary of a failed run, with a button opening the run's full output where the client can open documents.
func (ls *zirricLangserver) offerCommandLog(ctx *glsp.Context, summary, logPath string) {
	if logPath == "" || !ls.clientCaps.showDocument.Load() || ctx.Call == nil {
		ls.showMessage(ctx, protocol.MessageTypeWarning, "%s", summary)
		return
	}
	const showOutput = "Show output"
	var choice *protocol.MessageActionItem
	ctx.Call(string(protocol.ServerWindowShowMessageRequest), protocol.ShowMessageRequestParams{
		Type:    protocol.MessageTypeWarning,
		Message: summary,
		Actions: []protocol.MessageActionItem{{Title: showOutput}},
	}, &choice)
	if choice == nil || choice.Title != showOutput {
		return
	}
	takeFocus := true
	ctx.Call(string(protocol.ServerWindowShowDocument), protocol.ShowDocumentParams{
		URI:       protocol.URI((&url.URL{Scheme: "file", Path: filepath.ToSlash(logPath)}).String()),
		TakeFocus: &takeFocus,
	}, nil)
}

// writeCommandLog keeps the output of a command's last run in one file per server and command, so it can be opened in the editor.
func writeCommandLog(command, output string) string {
	name := strings.Map(func(r rune) rune {
		if r == '.' || r == '/' || r == os.PathSeparator {
			return '-'
		}
		return r
	}, command)
	path := filepath.Join(os.TempDir(), fmt.Sprintf("zirric-lsp-%d-%s.log", os.Getpid(), name))
	if err := os.WriteFile(path, []byte(output), 0o600); err != nil {
		return ""
	}
	return path
}

// recordTestResults replaces the results of the tests names selected; an empty selection is every test.
func (ls *zirricLangserver) recordTestResults(names []string, results map[string]testOutcome) {
	selected := func(test string) bool {
		if len(names) == 0 {
			return true
		}
		for _, name := range names {
			if test == name || strings.HasPrefix(test, name+".") {
				return true
			}
		}
		return false
	}

	ls.tests.mu.Lock()
	if ls.tests.results == nil {
		ls.tests.results = make(map[string]testOutcome)
	}
	for test := range ls.tests.results {
		if selected(test) {
			delete(ls.tests.results, test)
		}
	}
	for test, outcome := range results {
		ls.tests.results[test] = outcome
	}
	var failing []string
	for test, outcome := range ls.tests.results {
		if !outcome.passed {
			failing = append(failing, test)
		}
	}
	ls.tests.mu.Unlock()

	files := make(map[string]protocol.DocumentUri)
	for _, test := range failing {
		if path, ok := ls.testFile(test); ok {
			files[path] = ls.fileURI(path)
		}
	}
	ls.tests.mu.Lock()
	ls.tests.failingFiles = files
	ls.tests.mu.Unlock()
}

// testResult reports the last result of the test named name.
func (ls *zirricLangserver) testResult(name string) (testOutcome, bool) {
	ls.tests.mu.Lock()
	defer ls.tests.mu.Unlock()
	outcome, ok := ls.tests.results[name]
	return outcome, ok
}

// moduleTestResult sums up the known results of the tests in module: failed if any failed, passed if all that ran passed.
func (ls *zirricLangserver) moduleTestResult(module string) (passed, known bool) {
	ls.tests.mu.Lock()
	defer ls.tests.mu.Unlock()
	passed = true
	for test, outcome := range ls.tests.results {
		if strings.HasPrefix(test, module+".") && !strings.Contains(test[len(module)+1:], ".") {
			known = true
			passed = passed && outcome.passed
		}
	}
	return passed, known
}

func (ls *zirricLangserver) failingTestFiles() map[string]protocol.DocumentUri {
	ls.tests.mu.Lock()
	defer ls.tests.mu.Unlock()
	files := make(map[string]protocol.DocumentUri, len(ls.tests.failingFiles))
	for path, uri := range ls.tests.failingFiles {
		files[path] = uri
	}
	return files
}

// testFile finds the workspace file declaring the test named test.
func (ls *zirricLangserver) testFile(test string) (string, bool) {
	dot := strings.LastIndexByte(test, '.')
	if dot < 0 {
		return "", false
	}
	dir := ls.workspaceDirOf(registry.LogicalURI(test[:dot]))
	if dir == "" {
		return "", false
	}
	module, _, srcToPath, err := ls.parseModuleFiles(dir)
	if err != nil {
		return "", false
	}
	for _, sf := range module.Files {
		if testFunc(module, sf, test[dot+1:]) != nil {
			path, ok := srcToPath[sf.Path]
			return path, ok
		}
	}
	return "", false
}

// testFunc is the test function named name declared in sf.
func testFunc(module *ast.ContextModule, sf *ast.SourceFile, name string) *ast.DeclFunc {
	for _, decl := range fileDecls(module, sf) {
		if fn, ok := decl.(*ast.DeclFunc); ok && fn.Name.Value == name && hasTestAttribute(fn.Attributes) {
			return fn
		}
	}
	return nil
}

// testDiagnostics marks each failing test declared in sf at its name, located anew on every pass so it follows edits made since the run.
func (ls *zirricLangserver) testDiagnostics(module *ast.ContextModule, sf *ast.SourceFile, text string) []protocol.Diagnostic {
	if sf == nil || sf.Module == nil {
		return nil
	}
	prefix := sf.Module.Path.String() + "."
	ls.tests.mu.Lock()
	failures := make(map[string]string)
	for test, outcome := range ls.tests.results {
		if !outcome.passed && strings.HasPrefix(test, prefix) {
			failures[test[len(prefix):]] = outcome.message
		}
	}
	ls.tests.mu.Unlock()

	var diagnostics []protocol.Diagnostic
	severity := protocol.DiagnosticSeverityError
	source := testDiagnosticSource
	for name, message := range failures {
		fn := testFunc(module, sf, name)
		if fn == nil || fn.Name.Token.Source == nil || fn.Name.Token.Source.File != sf.Path {
			continue
		}
		start := fn.Name.Token.Source.Offset
		summary := "test failed"
		if message != "" {
			summary += ": " + message
		}
		diagnostics = append(diagnostics, protocol.Diagnostic{
			Range:    rangeForOffsets(text, start, start+len(fn.Name.Token.Literal)),
			Severity: &severity,
			Source:   &source,
			Message:  summary,
		})
	}
	return diagnostics
}

// tapRun reads the TAP that `zirric test` prints, line by line.
type tapRun struct {
	planned, done, failed int
	results               map[string]testOutcome
	// failing is the test whose failure message the following comment lines carry.
	failing string
}

var tapResult = regexp.MustCompile(`^(not )?ok \d+ (?:- )?(\S+)(.*)$`)

// read takes one line of output and reports whether it finished a test.
func (r *tapRun) read(line string) bool {
	if r.results == nil {
		r.results = make(map[string]testOutcome)
	}
	if plan, ok := strings.CutPrefix(line, "1.."); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(plan)); err == nil {
			r.planned = n
		}
		return false
	}
	if m := tapResult.FindStringSubmatch(line); m != nil {
		r.failing = ""
		r.done++
		name, directive := m[2], strings.TrimSpace(m[3])
		if strings.HasPrefix(directive, "# SKIP") || strings.HasPrefix(directive, "# TODO") {
			return true
		}
		if m[1] != "" {
			r.failed++
			r.failing = name
			r.results[name] = testOutcome{}
		} else {
			r.results[name] = testOutcome{passed: true}
		}
		return true
	}
	if r.failing != "" {
		comment, ok := strings.CutPrefix(line, "# ")
		if !ok {
			r.failing = ""
			return false
		}
		outcome := r.results[r.failing]
		if outcome.message != "" {
			outcome.message += "\n"
		}
		outcome.message += comment
		r.results[r.failing] = outcome
	}
	return false
}

func (r *tapRun) progressMessage() string {
	message := fmt.Sprintf("%d/%d", r.done, r.planned)
	if r.failed > 0 {
		message += fmt.Sprintf(" · %d failed", r.failed)
	}
	return message
}

func (r *tapRun) percentage() int {
	if r.planned == 0 {
		return 0
	}
	return r.done * 100 / r.planned
}

func (r *tapRun) summary(exitCode int) string {
	if r.done == 0 && exitCode != 0 {
		return fmt.Sprintf("Tests did not run: zirric test exited with code %d.", exitCode)
	}
	passed := 0
	for _, outcome := range r.results {
		if outcome.passed {
			passed++
		}
	}
	summary := fmt.Sprintf("Tests: %d passed", passed)
	if r.failed > 0 {
		summary += fmt.Sprintf(", %d failed", r.failed)
	}
	if skipped := r.done - passed - r.failed; skipped > 0 {
		summary += fmt.Sprintf(", %d skipped", skipped)
	}
	return summary + "."
}

// progress reports a long-running command to the client, or nothing for a client that takes no progress.
type progress struct {
	ctx   *glsp.Context
	token any
}

var progressTokens atomic.Int64

// beginProgress uses the token the client sent with its request, or creates one where the client takes progress it did not ask for. Without percentage, the client shows the work as ongoing rather than as a share done.
func (ls *zirricLangserver) beginProgress(ctx *glsp.Context, token *protocol.ProgressToken, title string, percentage bool) *progress {
	p := &progress{ctx: ctx}
	switch {
	case token != nil:
		p.token = token.Value
	case ls.clientCaps.workDoneProgress.Load() && ctx.Call != nil:
		p.token = fmt.Sprintf("zirric-%d", progressTokens.Add(1))
		ctx.Call(string(protocol.ServerWindowWorkDoneProgressCreate), map[string]any{"token": p.token}, nil)
	default:
		return p
	}
	begin := protocol.WorkDoneProgressBegin{Kind: "begin", Title: title}
	if percentage {
		zero := protocol.UInteger(0)
		begin.Percentage = &zero
	}
	p.notify(begin)
	return p
}

// report updates the progress; a negative percentage leaves it out.
func (p *progress) report(message string, percentage int) {
	report := protocol.WorkDoneProgressReport{Kind: "report", Message: &message}
	if percentage >= 0 {
		pct := protocol.UInteger(percentage)
		report.Percentage = &pct
	}
	p.notify(report)
}

func (p *progress) end(message string) {
	p.notify(protocol.WorkDoneProgressEnd{Kind: "end", Message: &message})
}

func (p *progress) notify(value any) {
	if p.token == nil || p.ctx.Notify == nil {
		return
	}
	p.ctx.Notify(string(protocol.MethodProgress), map[string]any{"token": p.token, "value": value})
}

// backgroundRuns are the commands running in the background, by command name.
type backgroundRuns struct {
	mu      sync.Mutex
	running map[string]bool
}

// startInBackground runs a command off the request, since glsp handles one message at a time: a run inside the request would block every other request, and the client's replies to what the run asks of it, such as a progress token. A command already running is not started again.
func (ls *zirricLangserver) startInBackground(ctx *glsp.Context, command, busy string, run func()) bool {
	ls.runs.mu.Lock()
	if ls.runs.running[command] {
		ls.runs.mu.Unlock()
		ls.showMessage(ctx, protocol.MessageTypeInfo, "%s", busy)
		return false
	}
	if ls.runs.running == nil {
		ls.runs.running = make(map[string]bool)
	}
	ls.runs.running[command] = true
	ls.runs.mu.Unlock()

	go func() {
		defer func() {
			if r := recover(); r != nil {
				ls.logMessage(ctx, "panic in %s: %v", command, r)
			}
			ls.runs.mu.Lock()
			delete(ls.runs.running, command)
			ls.runs.mu.Unlock()
		}()
		run()
	}()
	return true
}

func (ls *zirricLangserver) isRunning(command string) bool {
	ls.runs.mu.Lock()
	defer ls.runs.mu.Unlock()
	return ls.runs.running[command]
}
