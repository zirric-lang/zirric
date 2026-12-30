package dap

import (
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"

	"code.knabel.dev/zirric-lang/zirric/pkg/runtime"
	"code.knabel.dev/zirric-lang/zirric/pkg/vm"
	"github.com/google/go-dap"
)

type handleKind int

const (
	localsHandle handleKind = iota
	globalsHandle
	valueHandle
)

// handle is what a variablesReference stands for. Handles live only as long as the pause they were handed out in.
type handle struct {
	kind  handleKind
	frame int
	value runtime.RuntimeValue
}

func (s *session) addHandleLocked(h handle) int {
	s.handles = append(s.handles, h)
	return len(s.handles)
}

func (s *session) setBreakpoints(req *dap.SetBreakpointsRequest) {
	s.mu.Lock()
	defer s.mu.Unlock()
	requested := req.Arguments.Breakpoints
	if len(requested) == 0 {
		for _, line := range req.Arguments.Lines {
			requested = append(requested, dap.SourceBreakpoint{Line: line})
		}
	}
	files := s.sources.filesOf(req.Arguments.Source)
	placed := map[int]*breakpoint{}
	breakpoints := make([]dap.Breakpoint, 0, len(requested))
	for _, requestedBp := range requested {
		result := dap.Breakpoint{Line: requestedBp.Line, Source: &req.Arguments.Source}
		bp, err := parseBreakpoint(requestedBp)
		line, onStatement := s.sources.breakpointLine(files, requestedBp.Line)
		switch {
		case len(files) == 0:
			result.Message = "This file is not part of the program."
		case err != nil:
			result.Message = strings.ToUpper(err.Error()[:1]) + err.Error()[1:]
		case !onStatement:
			result.Message = "No statement starts on or after this line."
		case placed[line] != nil && !sameDecision(placed[line], bp):
			result.Message = fmt.Sprintf("Another breakpoint already decides whether line %d pauses.", line)
			result.Line = line
		default:
			if existing := placed[line]; existing != nil {
				bp = existing
			} else {
				s.nextBreakId++
				bp.id = s.nextBreakId
				placed[line] = bp
			}
			result.Id = bp.id
			result.Line = line
			result.Verified = true
		}
		breakpoints = append(breakpoints, result)
	}
	for _, file := range files {
		s.debugger.setBreakpoints(file, placed)
	}
	s.send(&dap.SetBreakpointsResponse{Response: response(&req.Request), Body: dap.SetBreakpointsResponseBody{Breakpoints: breakpoints}})
}

// parseBreakpoint reads what decides whether a breakpoint pauses. Each part is checked here, so a mistake is reported when the breakpoint is set rather than when it is reached.
func parseBreakpoint(requested dap.SourceBreakpoint) (*breakpoint, error) {
	bp := &breakpoint{}
	if source := strings.TrimSpace(requested.Condition); source != "" {
		condition, err := parseExpr(source)
		if err != nil {
			return nil, fmt.Errorf("invalid condition: %s", err)
		}
		bp.condition = condition
	}
	hit, err := parseHitCondition(requested.HitCondition)
	if err != nil {
		return nil, fmt.Errorf("invalid hit count: %s", err)
	}
	bp.hit = hit
	log, err := parseLogMessage(requested.LogMessage)
	if err != nil {
		return nil, fmt.Errorf("invalid log message: %s", err)
	}
	bp.log = log
	return bp, nil
}

// sameDecision reports whether two breakpoints that land on one line would pause alike, so they can be one.
func sameDecision(a, b *breakpoint) bool {
	return a.condition == nil && b.condition == nil && a.hit == nil && b.hit == nil && a.log == nil && b.log == nil
}

func (s *session) breakpointLocations(req *dap.BreakpointLocationsRequest) {
	s.mu.Lock()
	files := s.sources.filesOf(req.Arguments.Source)
	last := req.Arguments.EndLine
	if last < req.Arguments.Line {
		last = req.Arguments.Line
	}
	lines := s.sources.linesBetween(files, req.Arguments.Line, last)
	s.mu.Unlock()
	locations := make([]dap.BreakpointLocation, 0, len(lines))
	for _, line := range lines {
		locations = append(locations, dap.BreakpointLocation{Line: line})
	}
	s.send(&dap.BreakpointLocationsResponse{Response: response(&req.Request), Body: dap.BreakpointLocationsResponseBody{Breakpoints: locations}})
}

// pausedFramesLocked reads the frames of the paused thread once per pause.
func (s *session) pausedFramesLocked(thread int) ([]vm.DebugFrame, bool) {
	if s.paused == nil || s.threads[s.paused.machine] != thread {
		return nil, false
	}
	if s.frames == nil {
		s.frames = s.paused.machine.DebugFrames()
	}
	return s.frames, true
}

func (s *session) stackTrace(req *dap.StackTraceRequest) {
	s.mu.Lock()
	frames, ok := s.pausedFramesLocked(req.Arguments.ThreadId)
	stackFrames := make([]dap.StackFrame, 0, len(frames))
	for i, frame := range frames {
		stackFrame := dap.StackFrame{Id: i + 1, Name: frameName(frame)}
		if frame.Source != nil {
			stackFrame.Source = s.sources.describe(frame.Source.File)
			stackFrame.Line = frame.Source.Line
			stackFrame.Column = frame.Source.Column
		}
		stackFrames = append(stackFrames, stackFrame)
	}
	s.mu.Unlock()
	if !ok {
		s.fail(&req.Request, "thread %d is not paused", req.Arguments.ThreadId)
		return
	}
	total := len(stackFrames)
	if start := req.Arguments.StartFrame; start > 0 {
		stackFrames = stackFrames[min(start, len(stackFrames)):]
	}
	if levels := req.Arguments.Levels; levels > 0 && levels < len(stackFrames) {
		stackFrames = stackFrames[:levels]
	}
	s.send(&dap.StackTraceResponse{Response: response(&req.Request), Body: dap.StackTraceResponseBody{StackFrames: stackFrames, TotalFrames: total}})
}

// frameName names a frame by its function, or by its file when it is a file's top level.
func frameName(frame vm.DebugFrame) string {
	if frame.Function != "" {
		return frame.Function
	}
	if frame.Source != nil && frame.Source.File != "" {
		return path.Base(frame.Source.File)
	}
	return "<top level>"
}

func (s *session) scopes(req *dap.ScopesRequest) {
	s.mu.Lock()
	index := req.Arguments.FrameId - 1
	if index < 0 || index >= len(s.frames) || s.paused == nil {
		s.mu.Unlock()
		s.fail(&req.Request, "frame %d is not part of the paused stack", req.Arguments.FrameId)
		return
	}
	frame := s.frames[index]
	scopes := []dap.Scope{{
		Name:               "Locals",
		PresentationHint:   "locals",
		VariablesReference: s.addHandleLocked(handle{kind: localsHandle, frame: index}),
		NamedVariables:     len(frame.Locals) + len(frame.Free),
	}}
	if frame.Source != nil && len(s.bytecode.Debug.GlobalsOf(frame.Source.File)) > 0 {
		scopes = append(scopes, dap.Scope{
			Name:               "Globals",
			VariablesReference: s.addHandleLocked(handle{kind: globalsHandle, frame: index}),
			Expensive:          false,
		})
	}
	s.mu.Unlock()
	s.send(&dap.ScopesResponse{Response: response(&req.Request), Body: dap.ScopesResponseBody{Scopes: scopes}})
}

// namedValue is a variable before it is shown.
type namedValue struct {
	name  string
	value runtime.RuntimeValue
	// note stands in for a value there is none of yet.
	note string
}

func (s *session) variables(req *dap.VariablesRequest) {
	s.mu.Lock()
	ref := req.Arguments.VariablesReference
	if ref <= 0 || ref > len(s.handles) || s.paused == nil {
		s.mu.Unlock()
		s.fail(&req.Request, "the variables %d are no longer available", ref)
		return
	}
	h := s.handles[ref-1]
	var values []namedValue
	switch h.kind {
	case localsHandle:
		values = frameVariables(s.frames[h.frame])
	case globalsHandle:
		values = s.globalVariablesLocked(s.frames[h.frame])
	case valueHandle:
		values = children(h.value)
	}
	if start := req.Arguments.Start; start > 0 {
		values = values[min(start, len(values)):]
	}
	if count := req.Arguments.Count; count > 0 && count < len(values) {
		values = values[:count]
	}
	variables := make([]dap.Variable, 0, len(values))
	for _, v := range values {
		variables = append(variables, s.variableLocked(v))
	}
	s.mu.Unlock()
	s.send(&dap.VariablesResponse{Response: response(&req.Request), Body: dap.VariablesResponseBody{Variables: variables}})
}

func (s *session) variableLocked(v namedValue) dap.Variable {
	if v.value == nil {
		return dap.Variable{Name: v.name, Value: v.note}
	}
	variable := dap.Variable{Name: v.name, Value: v.value.Inspect(), Type: runtime.TypeName(v.value)}
	if hasChildren(v.value) {
		variable.VariablesReference = s.addHandleLocked(handle{kind: valueHandle, value: v.value})
		switch value := v.value.(type) {
		case runtime.Array:
			variable.IndexedVariables = len(value)
		case runtime.Dict:
			variable.NamedVariables = len(value)
		}
	}
	return variable
}

func frameVariables(frame vm.DebugFrame) []namedValue {
	values := make([]namedValue, 0, len(frame.Locals)+len(frame.Free))
	seen := map[string]bool{}
	for _, group := range [][]vm.DebugVariable{frame.Locals, frame.Free} {
		for _, v := range group {
			if seen[v.Name] {
				continue
			}
			seen[v.Name] = true
			values = append(values, namedValue{name: v.Name, value: v.Value})
		}
	}
	sort.SliceStable(values, func(i, j int) bool { return values[i].name < values[j].name })
	return values
}

func (s *session) globalVariablesLocked(frame vm.DebugFrame) []namedValue {
	if frame.Source == nil {
		return nil
	}
	globals := s.bytecode.Debug.GlobalsOf(frame.Source.File)
	values := make([]namedValue, 0, len(globals))
	for _, global := range globals {
		value, ok := s.paused.machine.PeekGlobal(global.Id)
		if !ok || value == nil {
			// Reading it would run its initializer, which is the program running while it is paused.
			values = append(values, namedValue{name: global.Name, note: "not initialized yet"})
			continue
		}
		values = append(values, namedValue{name: global.Name, value: value})
	}
	return values
}

func hasChildren(value runtime.RuntimeValue) bool {
	switch value := value.(type) {
	case runtime.Array:
		return len(value) > 0
	case runtime.Dict:
		return len(value) > 0
	case *runtime.DataValue:
		return len(value.Fields) > 0
	case *runtime.ModuleValue:
		return len(value.MemberNames()) > 0
	}
	return false
}

// children are the parts of a value a client can expand it into.
func children(value runtime.RuntimeValue) []namedValue {
	switch value := value.(type) {
	case runtime.Array:
		values := make([]namedValue, 0, len(value))
		for i, element := range value {
			values = append(values, namedValue{name: fmt.Sprintf("[%d]", i), value: element})
		}
		return values
	case runtime.Dict:
		values := make([]namedValue, 0, len(value))
		for key, element := range value {
			values = append(values, namedValue{name: key.Inspect(), value: element})
		}
		sort.Slice(values, func(i, j int) bool { return values[i].name < values[j].name })
		return values
	case *runtime.DataValue:
		names := make([]string, 0, len(value.Fields))
		for name := range value.Fields {
			names = append(names, name)
		}
		// Fields are listed in the order they were declared in.
		sort.Slice(names, func(i, j int) bool { return value.Fields[names[i]] < value.Fields[names[j]] })
		values := make([]namedValue, 0, len(names))
		for _, name := range names {
			if index := value.Fields[name]; index < len(value.Values) {
				values = append(values, namedValue{name: name, value: value.Values[index]})
			}
		}
		return values
	case *runtime.ModuleValue:
		names := value.MemberNames()
		values := make([]namedValue, 0, len(names))
		for _, name := range names {
			if member := value.Lookup(name); member != nil {
				values = append(values, namedValue{name: name, value: member})
			}
		}
		return values
	}
	return nil
}

func (s *session) evaluate(req *dap.EvaluateRequest) {
	s.mu.Lock()
	value, err := s.evaluateLocked(req.Arguments.Expression, req.Arguments.FrameId)
	var variable dap.Variable
	if err == nil {
		variable = s.variableLocked(namedValue{name: req.Arguments.Expression, value: value})
	}
	s.mu.Unlock()
	if err != nil {
		s.fail(&req.Request, "%s", err)
		return
	}
	s.send(&dap.EvaluateResponse{Response: response(&req.Request), Body: dap.EvaluateResponseBody{
		Result:             variable.Value,
		Type:               variable.Type,
		VariablesReference: variable.VariablesReference,
		NamedVariables:     variable.NamedVariables,
		IndexedVariables:   variable.IndexedVariables,
	}})
}

// evaluateLocked evaluates an expression against a paused frame. Nothing is run, so evaluating never changes the program.
func (s *session) evaluateLocked(expression string, frameId int) (runtime.RuntimeValue, error) {
	if s.paused == nil {
		return nil, errors.New("the program is not paused")
	}
	frames, _ := s.pausedFramesLocked(s.threads[s.paused.machine])
	index := frameId - 1
	if frameId == 0 {
		index = 0
	}
	if index < 0 || index >= len(frames) {
		return nil, fmt.Errorf("frame %d is not part of the paused stack", frameId)
	}
	e, err := parseExpr(expression)
	if err != nil {
		return nil, err
	}
	return e.eval(frameScope(s.paused.machine, frames[index]))
}

func isIdentifier(name string) bool {
	if name == "" {
		return false
	}
	for i, r := range name {
		letter := r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
		if !letter && (i == 0 || r < '0' || r > '9') {
			return false
		}
	}
	return true
}

func (s *session) source(req *dap.SourceRequest) {
	ref := req.Arguments.SourceReference
	if ref == 0 && req.Arguments.Source != nil {
		ref = req.Arguments.Source.SourceReference
	}
	s.mu.Lock()
	content, err := s.sources.content(ref)
	s.mu.Unlock()
	if err != nil {
		s.fail(&req.Request, "%s", err)
		return
	}
	s.send(&dap.SourceResponse{Response: response(&req.Request), Body: dap.SourceResponseBody{Content: content, MimeType: "text/x-zirric"}})
}

func (s *session) exceptionInfo(req *dap.ExceptionInfoRequest) {
	s.mu.Lock()
	paused := s.paused
	s.mu.Unlock()
	if paused == nil || paused.err == nil {
		s.fail(&req.Request, "the program is not paused on a failure")
		return
	}
	body := dap.ExceptionInfoResponseBody{ExceptionId: "failure", Description: paused.err.Error(), BreakMode: "unhandled"}
	var runtimeErr *vm.RuntimeError
	if errors.As(paused.err, &runtimeErr) {
		message := paused.err.Error()
		if runtimeErr.Reason != nil {
			message = runtimeErr.Reason.Error()
		}
		body.Details = &dap.ExceptionDetails{Message: message, StackTrace: runtimeErr.StackTrace()}
	}
	s.send(&dap.ExceptionInfoResponse{Response: response(&req.Request), Body: body})
}
