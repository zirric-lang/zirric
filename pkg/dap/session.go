package dap

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"code.knabel.dev/zirric-lang/zirric/pkg/compiler"
	"code.knabel.dev/zirric-lang/zirric/pkg/orchestra"
	"code.knabel.dev/zirric-lang/zirric/pkg/vm"
	"github.com/google/go-dap"
)

// Config is what a session needs from the command that serves it.
type Config struct {
	// Open opens the project rooted at root, to run program, a path relative to root, or its tests when program is empty.
	Open func(root string, program string) (*orchestra.Orchestra, error)
	// Describe renders an error for a person to read. Nil uses its message.
	Describe func(error) string
}

// LaunchArguments are the arguments of a launch request.
type LaunchArguments struct {
	// Program is the file or module directory to run. It is left out to run a test instead.
	Program string `json:"program,omitempty"`
	// Test is the full name of a test, or of a module for all of its tests, to run instead of a program.
	// It runs the tests directly, as `zirric test` does for a project without a test task of its own.
	Test string `json:"test,omitempty"`
	// File is the file a test is written in. With it, Test may be the test's own name, such as testAdds, which the file's module completes; and the project is found from the file rather than from where the adapter runs.
	File string `json:"file,omitempty"`
	// Args are what the program sees after its own path in os.args().
	Args []string `json:"args,omitempty"`
	// Cwd is the project root. Without it, the nearest directory holding a Cavefile is used, or else the program's own directory.
	Cwd         string `json:"cwd,omitempty"`
	StopOnEntry bool   `json:"stopOnEntry,omitempty"`
	NoDebug     bool   `json:"noDebug,omitempty"`
}

// Serve speaks the Debug Adapter Protocol over in and out until the client disconnects.
//
// The program's standard output and error are sent to the client as output events while it runs, and its standard input is empty, since in and out may be the process's own.
func Serve(ctx context.Context, in io.Reader, out io.Writer, cfg Config) error {
	s := newSession(out, cfg)
	s.debugger.setLog(func(text string) { s.output("console", text) })
	defer s.shutdown()
	reader := bufio.NewReader(in)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		msg, err := dap.ReadProtocolMessage(reader)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			// A message this adapter does not know is answered rather than ending the session.
			var fieldErr *dap.DecodeProtocolMessageFieldError
			if errors.As(err, &fieldErr) {
				s.send(&dap.ErrorResponse{
					Response: dap.Response{ProtocolMessage: dap.ProtocolMessage{Type: "response"}, RequestSeq: fieldErr.Seq, Command: fieldErr.FieldValue, Message: err.Error()},
				})
				continue
			}
			return err
		}
		if s.handle(ctx, msg) {
			return nil
		}
	}
}

type session struct {
	cfg Config

	writeMu sync.Mutex
	out     io.Writer
	seq     int

	debugger *debugger

	// mu guards everything below.
	mu         sync.Mutex
	bytecode   *compiler.Bytecode
	resolver   *orchestra.ModuleResolver
	machine    *vm.VM
	configured chan struct{}
	finished   chan struct{}
	// paused is where the program is held, or nil while it runs.
	paused       *stop
	frames       []vm.DebugFrame
	handles      []handle
	threads      map[*vm.VM]int
	sources      *sourceMap
	nextBreakId  int
	disconnected bool
}

func newSession(out io.Writer, cfg Config) *session {
	return &session{
		cfg:        cfg,
		out:        out,
		debugger:   newDebugger(),
		configured: make(chan struct{}),
		finished:   make(chan struct{}),
		threads:    map[*vm.VM]int{},
		sources:    newSourceMap(nil, nil),
	}
}

func (s *session) send(msg dap.Message) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	s.seq++
	switch m := msg.(type) {
	case dap.ResponseMessage:
		m.GetResponse().Seq = s.seq
		m.GetResponse().Type = "response"
	case dap.EventMessage:
		m.GetEvent().Seq = s.seq
		m.GetEvent().Type = "event"
	}
	_ = dap.WriteProtocolMessage(s.out, msg)
}

func response(req *dap.Request) dap.Response {
	return dap.Response{RequestSeq: req.Seq, Command: req.Command, Success: true}
}

func event(name string) dap.Event {
	return dap.Event{Event: name}
}

func (s *session) fail(req *dap.Request, format string, args ...any) {
	message := fmt.Sprintf(format, args...)
	s.send(&dap.ErrorResponse{
		Response: dap.Response{RequestSeq: req.Seq, Command: req.Command, Message: message},
		Body:     dap.ErrorResponseBody{Error: &dap.ErrorMessage{Format: message, ShowUser: true}},
	})
}

func (s *session) output(category string, text string) {
	s.send(&dap.OutputEvent{Event: event("output"), Body: dap.OutputEventBody{Category: category, Output: text}})
}

func (s *session) describe(err error) string {
	if s.cfg.Describe != nil {
		return s.cfg.Describe(err)
	}
	return err.Error()
}

// handle answers one message, reporting whether the session is over.
func (s *session) handle(ctx context.Context, msg dap.Message) bool {
	switch req := msg.(type) {
	case *dap.InitializeRequest:
		s.send(&dap.InitializeResponse{Response: response(&req.Request), Body: capabilities()})
	case *dap.LaunchRequest:
		s.launch(ctx, req)
	case *dap.AttachRequest:
		s.fail(&req.Request, "attaching is not supported: launch the program instead")
	case *dap.SetBreakpointsRequest:
		s.setBreakpoints(req)
	case *dap.SetFunctionBreakpointsRequest:
		s.send(&dap.SetFunctionBreakpointsResponse{Response: response(&req.Request), Body: dap.SetFunctionBreakpointsResponseBody{Breakpoints: []dap.Breakpoint{}}})
	case *dap.SetExceptionBreakpointsRequest:
		enabled := false
		for _, filter := range req.Arguments.Filters {
			enabled = enabled || filter == failureFilter
		}
		s.debugger.setStopOnFailure(enabled)
		s.send(&dap.SetExceptionBreakpointsResponse{Response: response(&req.Request)})
	case *dap.BreakpointLocationsRequest:
		s.breakpointLocations(req)
	case *dap.ConfigurationDoneRequest:
		s.mu.Lock()
		select {
		case <-s.configured:
		default:
			close(s.configured)
		}
		s.mu.Unlock()
		s.send(&dap.ConfigurationDoneResponse{Response: response(&req.Request)})
	case *dap.ThreadsRequest:
		s.send(&dap.ThreadsResponse{Response: response(&req.Request), Body: dap.ThreadsResponseBody{Threads: s.threadList()}})
	case *dap.StackTraceRequest:
		s.stackTrace(req)
	case *dap.ScopesRequest:
		s.scopes(req)
	case *dap.VariablesRequest:
		s.variables(req)
	case *dap.EvaluateRequest:
		s.evaluate(req)
	case *dap.SourceRequest:
		s.source(req)
	case *dap.ExceptionInfoRequest:
		s.exceptionInfo(req)
	case *dap.ContinueRequest:
		s.resume(&req.Request, stepNone, &dap.ContinueResponse{Response: response(&req.Request), Body: dap.ContinueResponseBody{AllThreadsContinued: true}})
	case *dap.NextRequest:
		s.resume(&req.Request, stepOver, &dap.NextResponse{Response: response(&req.Request)})
	case *dap.StepInRequest:
		s.resume(&req.Request, stepIn, &dap.StepInResponse{Response: response(&req.Request)})
	case *dap.StepOutRequest:
		s.resume(&req.Request, stepOut, &dap.StepOutResponse{Response: response(&req.Request)})
	case *dap.PauseRequest:
		s.debugger.pause()
		s.send(&dap.PauseResponse{Response: response(&req.Request)})
	case *dap.TerminateRequest:
		s.end()
		s.send(&dap.TerminateResponse{Response: response(&req.Request)})
	case *dap.DisconnectRequest:
		s.end()
		s.send(&dap.DisconnectResponse{Response: response(&req.Request)})
		return true
	case dap.RequestMessage:
		r := req.GetRequest()
		s.fail(r, "%s is not supported", r.Command)
	}
	return false
}

const failureFilter = "failure"

func capabilities() dap.Capabilities {
	return dap.Capabilities{
		SupportsConfigurationDoneRequest:   true,
		SupportsBreakpointLocationsRequest: true,
		SupportsEvaluateForHovers:          true,
		SupportsExceptionInfoRequest:       true,
		SupportsTerminateRequest:           true,
		ExceptionBreakpointFilters: []dap.ExceptionBreakpointsFilter{{
			Filter:      failureFilter,
			Label:       "Runtime failures",
			Description: "Pause where a program fails, before it ends.",
			Default:     true,
		}},
	}
}

func (s *session) launch(ctx context.Context, req *dap.LaunchRequest) {
	var args LaunchArguments
	if err := json.Unmarshal(req.Arguments, &args); err != nil {
		s.fail(&req.Request, "invalid launch arguments: %s", err)
		return
	}
	if (args.Program == "") == (args.Test == "") {
		s.fail(&req.Request, "launch needs either a program or a test to run")
		return
	}
	s.mu.Lock()
	launched := s.machine != nil
	s.mu.Unlock()
	if launched {
		s.fail(&req.Request, "a program is already running in this session")
		return
	}

	target, err := targetOf(args)
	if err != nil {
		s.fail(&req.Request, "%s", err)
		return
	}
	release, err := s.takeProcess(target.root, target.argv)
	if err != nil {
		s.fail(&req.Request, "%s", err)
		return
	}

	orch, err := s.cfg.Open(target.root, target.program)
	if err != nil {
		release()
		s.fail(&req.Request, "%s", s.describe(err))
		return
	}
	bytecode, resolver, err := target.compile(ctx, orch)
	if err != nil {
		s.output("stderr", s.describe(err)+"\n")
		release()
		s.fail(&req.Request, "%s could not be compiled", target.name)
		return
	}

	machine := vm.New(bytecode)
	if !args.NoDebug {
		machine.SetDebugger(s.debugger)
	}
	if args.StopOnEntry {
		s.debugger.stopOnEntry()
	}
	s.mu.Lock()
	s.bytecode = bytecode
	s.resolver = resolver
	s.machine = machine
	s.threads[machine] = 1
	s.sources = newSourceMap(resolver, bytecode.Debug)
	s.mu.Unlock()

	s.send(&dap.LaunchResponse{Response: response(&req.Request)})
	// Breakpoints can only be placed once the program is compiled, so the client is asked for them now.
	s.send(&dap.InitializedEvent{Event: event("initialized")})

	go s.forwardStops()
	go s.run(machine, release)
}

// process guards what a running program shares with the whole process: its working directory, standard streams and arguments.
// A session holds it from launch until its program is over, so the next one cannot take them while they are still being given back.
var process sync.Mutex

// takeProcess points the process at the program, and returns how to undo it.
func (s *session) takeProcess(root string, argv []string) (func(), error) {
	process.Lock()
	// The program reads and writes files relative to where it runs, which is the project it belongs to.
	restoreDir, err := chdir(root)
	if err != nil {
		process.Unlock()
		return nil, err
	}
	stdio, err := captureStdio(s.output)
	if err != nil {
		restoreDir()
		process.Unlock()
		return nil, err
	}
	previousArgs := os.Args
	os.Args = argv
	return sync.OnceFunc(func() {
		os.Args = previousArgs
		stdio.restore()
		restoreDir()
		process.Unlock()
	}), nil
}

// run runs the program once the client has configured it, and reports how it ended.
func (s *session) run(machine *vm.VM, release func()) {
	<-s.configured
	err := machine.Run()
	release()

	exitCode := 0
	if err != nil {
		exitCode = 1
		if !errors.Is(err, errTerminated) {
			s.output("stderr", s.describe(err)+"\n")
		}
	}
	close(s.finished)
	s.send(&dap.ExitedEvent{Event: event("exited"), Body: dap.ExitedEventBody{ExitCode: exitCode}})
	s.send(&dap.TerminatedEvent{Event: event("terminated")})
}

// forwardStops tells the client each time the program pauses, until it ends.
func (s *session) forwardStops() {
	for {
		select {
		case <-s.finished:
			return
		case st := <-s.debugger.stops:
			s.mu.Lock()
			if s.disconnected {
				s.mu.Unlock()
				s.debugger.commands <- command{terminate: true}
				continue
			}
			thread := s.threadOfLocked(st.machine)
			s.paused = &st
			s.frames = nil
			s.handles = nil
			s.mu.Unlock()

			body := dap.StoppedEventBody{Reason: st.reason, ThreadId: thread, AllThreadsStopped: true}
			if st.breakpoint != 0 {
				body.HitBreakpointIds = []int{st.breakpoint}
			}
			if st.err != nil {
				body.Description = "Paused on failure"
				body.Text = st.err.Error()
			}
			s.send(&dap.StoppedEvent{Event: event("stopped"), Body: body})
		}
	}
}

// resume lets a paused program go on, answering req first so the client hears of it before the next stop.
func (s *session) resume(req *dap.Request, step stepKind, resp dap.Message) {
	s.mu.Lock()
	paused := s.paused
	s.paused = nil
	s.frames = nil
	s.handles = nil
	s.mu.Unlock()
	s.send(resp)
	if paused != nil {
		s.debugger.commands <- command{step: step}
	}
}

// end stops the program, whether it is paused or running.
func (s *session) end() {
	s.debugger.terminate()
	s.mu.Lock()
	s.disconnected = true
	paused := s.paused
	s.paused = nil
	// A program that was never configured is let go, so that it can end.
	select {
	case <-s.configured:
	default:
		close(s.configured)
	}
	s.mu.Unlock()
	if paused != nil {
		s.debugger.commands <- command{terminate: true}
	}
}

// shutdown stops the program. It is given back the process by run once it is over, which may be after the session: a program blocked reading or waiting cannot be stopped from outside.
func (s *session) shutdown() {
	s.end()
}

func (s *session) threadOfLocked(machine *vm.VM) int {
	if id, ok := s.threads[machine]; ok {
		return id
	}
	id := len(s.threads) + 1
	s.threads[machine] = id
	return id
}

func (s *session) threadList() []dap.Thread {
	s.mu.Lock()
	defer s.mu.Unlock()
	threads := make([]dap.Thread, len(s.threads))
	for _, id := range s.threads {
		name := "main"
		if id > 1 {
			name = fmt.Sprintf("routine %d", id-1)
		}
		threads[id-1] = dap.Thread{Id: id, Name: name}
	}
	if len(threads) == 0 {
		threads = append(threads, dap.Thread{Id: 1, Name: "main"})
	}
	return threads
}

// target is what a launch runs, and where.
type target struct {
	root string
	// program is the path relative to root of the file or module directory to run, and empty for a test.
	program string
	// name is how the target is called in a message.
	name    string
	argv    []string
	compile func(ctx context.Context, orch *orchestra.Orchestra) (*compiler.Bytecode, *orchestra.ModuleResolver, error)
}

func targetOf(args LaunchArguments) (target, error) {
	if args.Test != "" {
		return testTarget(args)
	}
	root, program, err := locateProgram(args.Program, args.Cwd)
	if err != nil {
		return target{}, err
	}
	return target{
		root:    root,
		program: program,
		name:    args.Program,
		argv:    programArgv(filepath.Join(root, program), args.Args),
		compile: func(ctx context.Context, orch *orchestra.Orchestra) (*compiler.Bytecode, *orchestra.ModuleResolver, error) {
			return orch.CompileForDebugging(ctx, program)
		},
	}, nil
}

// testTarget runs the tests a name selects in the project at cwd, or else in the project the adapter was started in.
func testTarget(args LaunchArguments) (target, error) {
	name := args.Test
	if args.File != "" && !strings.Contains(name, ".") {
		module, err := moduleOf(args.File)
		if err != nil {
			return target{}, err
		}
		name = module + "." + name
	}
	source, err := orchestra.NamedTestProgram([]string{name})
	if err != nil {
		return target{}, err
	}
	root := args.Cwd
	if root == "" {
		from := args.File
		if from == "" {
			if from, err = os.Getwd(); err != nil {
				return target{}, err
			}
		}
		if from, err = filepath.Abs(from); err != nil {
			return target{}, err
		}
		root = projectRootOf(from)
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return target{}, err
	}
	return target{
		root: root,
		name: name,
		argv: append([]string{"test", name}, args.Args...),
		compile: func(ctx context.Context, orch *orchestra.Orchestra) (*compiler.Bytecode, *orchestra.ModuleResolver, error) {
			return orch.CompileSourceForDebugging(ctx, "test.zirr", source)
		},
	}, nil
}

// moduleDeclaration is a file's `mod` line, which the formatter always starts at the beginning of a line.
var moduleDeclaration = regexp.MustCompile(`(?m)^mod\s+([A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_][A-Za-z0-9_]*)*)\s*$`)

// moduleOf is the module a file declares it belongs to.
func moduleOf(file string) (string, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return "", fmt.Errorf("cannot read the module of %s: %w", file, err)
	}
	match := moduleDeclaration.FindSubmatch(data)
	if match == nil {
		return "", fmt.Errorf("%s declares no module, so a test in it cannot be named", file)
	}
	return string(match[1]), nil
}

// locateProgram finds the project root a program belongs to, and the program's path relative to it.
func locateProgram(program string, cwd string) (string, string, error) {
	abs, err := filepath.Abs(program)
	if err != nil {
		return "", "", err
	}
	if _, err := os.Stat(abs); err != nil {
		return "", "", fmt.Errorf("cannot run %s: %w", program, err)
	}
	root := cwd
	if root == "" {
		root = projectRootOf(abs)
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return "", "", err
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil || rel == ".." || filepath.IsAbs(rel) || len(rel) >= 3 && rel[:3] == ".."+string(filepath.Separator) {
		return "", "", fmt.Errorf("%s lies outside the project at %s", program, root)
	}
	return root, filepath.ToSlash(rel), nil
}

// projectRootOf is the nearest directory holding a Cavefile, or else the program's own directory.
func projectRootOf(program string) string {
	start := program
	if info, err := os.Stat(program); err != nil || !info.IsDir() {
		start = filepath.Dir(program)
	}
	for dir := start; ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, orchestra.DefaultCavefileName)); err == nil {
			return dir
		}
		if parent := filepath.Dir(dir); parent == dir {
			return start
		}
	}
}

func programArgv(program string, args []string) []string {
	return append([]string{program}, args...)
}

func chdir(dir string) (func(), error) {
	previous, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	if err := os.Chdir(dir); err != nil {
		return nil, err
	}
	return func() { _ = os.Chdir(previous) }, nil
}
