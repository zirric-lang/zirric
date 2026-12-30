// Package dap serves the Debug Adapter Protocol for Zirric programs.
//
// A program is compiled for debugging, which puts an op.Debug before every statement. The VM consults the debugger at each of them, and the debugger decides whether to pause there: for a breakpoint on that line, at the end of a step, or because a pause was asked for. While it is paused, the routine that reached the op.Debug stays blocked inside it, so its frames can be read as they are.
package dap

import (
	"errors"
	"fmt"
	"sync"

	"code.knabel.dev/zirric-lang/zirric/pkg/runtime"
	"code.knabel.dev/zirric-lang/zirric/pkg/token"
	"code.knabel.dev/zirric-lang/zirric/pkg/vm"
)

// errTerminated stops the program when the client ends the session.
var errTerminated = errors.New("terminated by the debugger")

type stepKind int

const (
	stepNone stepKind = iota
	stepIn
	stepOver
	stepOut
)

// stop is a moment the program paused at.
type stop struct {
	machine *vm.VM
	// reason is the DAP stop reason: entry, breakpoint, step, pause or exception.
	reason     string
	breakpoint int
	// err is what the program failed with, for an exception.
	err error
}

// breakpoint is a line the program may pause at, and what decides whether it does.
type breakpoint struct {
	id int
	// condition must be true for the breakpoint to count as reached.
	condition expr
	// hit decides from how often it was reached whether it pauses.
	hit  *hitCondition
	hits int
	// log, for a log point, is written instead of pausing.
	log *logMessage
}

// command tells a paused program how to go on.
type command struct {
	step      stepKind
	terminate bool
}

// debugger decides where a program pauses, and holds it there until told how to go on.
type debugger struct {
	mu sync.Mutex
	// breakpoints maps a file, as positions name it, to the breakpoint on each of its lines.
	breakpoints map[string]map[int]*breakpoint
	// log writes what a log point says, and why a condition could not be decided.
	log  func(text string)
	step stepKind
	// stepMachine is the routine a step was asked for, and nil for a step into whichever routine comes first.
	stepMachine *vm.VM
	stepDepth   int
	stepFrom    token.Source
	entry       bool
	pauseAsked  bool
	terminated  bool
	// stopOnFailure pauses a failing program before it ends, while its frames still show where.
	stopOnFailure bool

	stops    chan stop
	commands chan command
}

func newDebugger() *debugger {
	return &debugger{
		breakpoints:   map[string]map[int]*breakpoint{},
		log:           func(string) {},
		stopOnFailure: true,
		stops:         make(chan stop),
		commands:      make(chan command),
	}
}

// Break implements vm.Debugger.
func (d *debugger) Break(machine *vm.VM) error {
	d.mu.Lock()
	if d.terminated {
		d.mu.Unlock()
		return errTerminated
	}
	reason, breakpoint, logged := d.reasonLocked(machine)
	log := d.log
	d.mu.Unlock()
	if logged != "" {
		log(logged)
	}
	if reason == "" {
		return nil
	}
	return d.hold(stop{machine: machine, reason: reason, breakpoint: breakpoint})
}

// Failed implements vm.Debugger.
func (d *debugger) Failed(machine *vm.VM, err error) {
	d.mu.Lock()
	skip := d.terminated || !d.stopOnFailure || errors.Is(err, errTerminated)
	d.mu.Unlock()
	if skip {
		return
	}
	_ = d.hold(stop{machine: machine, reason: "exception", err: err})
}

// hold pauses the routine until the client says how to go on.
func (d *debugger) hold(s stop) error {
	d.stops <- s
	cmd := <-d.commands
	d.mu.Lock()
	defer d.mu.Unlock()
	if cmd.terminate || d.terminated {
		d.terminated = true
		return errTerminated
	}
	d.step = cmd.step
	d.stepMachine = s.machine
	d.stepDepth = s.machine.Depth()
	d.stepFrom = token.Source{}
	if source := s.machine.Position(); source != nil {
		d.stepFrom = *source
	}
	return nil
}

// reasonLocked is why the program pauses here, or "" when it runs on, and what a log point reached here says.
func (d *debugger) reasonLocked(machine *vm.VM) (string, int, string) {
	if d.entry {
		d.entry = false
		return "entry", 0, ""
	}
	if d.pauseAsked {
		d.pauseAsked = false
		return "pause", 0, ""
	}
	source := machine.Position()
	logged := ""
	if source != nil {
		if bp, ok := d.breakpoints[source.File][source.Line]; ok {
			pause, text := bp.reached(machine)
			if pause {
				return "breakpoint", bp.id, text
			}
			logged = text
		}
	}
	if d.step == stepNone || machine != d.stepMachine {
		return "", 0, logged
	}
	depth := machine.Depth()
	// A line holding several statements is one step, so a step goes on until it reaches another line or another call.
	sameLine := depth == d.stepDepth && source != nil && source.File == d.stepFrom.File && source.Line == d.stepFrom.Line
	switch d.step {
	case stepIn:
		if !sameLine {
			return "step", 0, logged
		}
	case stepOver:
		if depth <= d.stepDepth && !sameLine {
			return "step", 0, logged
		}
	case stepOut:
		if depth < d.stepDepth {
			return "step", 0, logged
		}
	}
	return "", 0, logged
}

// reached decides whether reaching the breakpoint pauses the program, and what to write about it.
//
// A condition that cannot be decided pauses, since a breakpoint that silently never fires is worse than one that fires once too often.
func (bp *breakpoint) reached(machine *vm.VM) (bool, string) {
	if bp.condition == nil && bp.hit == nil && bp.log == nil {
		return true, ""
	}
	frame, _ := machine.CurrentDebugFrame()
	env := frameScope(machine, frame)
	if bp.condition != nil {
		value, err := bp.condition.eval(env)
		if err == nil {
			if _, isBool := value.(runtime.Bool); !isBool {
				err = fmt.Errorf("a condition must be a Bool, got %s", runtime.TypeName(value))
			}
		}
		if err != nil {
			return true, fmt.Sprintf("Paused because the breakpoint's condition could not be decided: %s\n", err)
		}
		if value == runtime.Bool(false) {
			return false, ""
		}
	}
	bp.hits++
	if !bp.hit.matches(bp.hits) {
		return false, ""
	}
	if bp.log != nil {
		return false, bp.log.render(env) + "\n"
	}
	return true, ""
}

// setBreakpoints replaces the breakpoints of file with one per line.
func (d *debugger) setBreakpoints(file string, lines map[int]*breakpoint) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(lines) == 0 {
		delete(d.breakpoints, file)
		return
	}
	d.breakpoints[file] = lines
}

func (d *debugger) setLog(log func(string)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.log = log
}

func (d *debugger) stopOnEntry() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.entry = true
}

func (d *debugger) setStopOnFailure(enabled bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.stopOnFailure = enabled
}

// pause asks the program to pause at the next statement any routine reaches.
func (d *debugger) pause() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.pauseAsked = true
}

// terminate stops the program at the next statement it reaches.
func (d *debugger) terminate() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.terminated = true
}
