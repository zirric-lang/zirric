package vm

import (
	"code.knabel.dev/zirric-lang/zirric/pkg/debuginfo"
	"code.knabel.dev/zirric-lang/zirric/pkg/runtime"
	"code.knabel.dev/zirric-lang/zirric/pkg/token"
)

// Debugger is consulted at every op.Debug, which only a program compiled for debugging contains.
//
// Both methods run on the routine that reached them, so the routine stays where it is for as long as they block, and its frames can be read meanwhile.
type Debugger interface {
	// Break is called before a statement runs. Returning an error stops the program with it.
	Break(machine *VM) error
	// Failed is called once the program stopped with err, while its frames still show where.
	Failed(machine *VM, err error)
}

// DebugFrame is a frame as a debugger shows it.
type DebugFrame struct {
	Function string
	Source   *token.Source
	Locals   []DebugVariable
	Free     []DebugVariable
}

// DebugVariable is a named slot of a frame.
type DebugVariable struct {
	Name  string
	Value runtime.RuntimeValue
}

// SetDebugger makes every routine of the program consult d at each op.Debug.
func (vm *VM) SetDebugger(d Debugger) {
	vm.debugger = d
}

// DebugTable returns what the program knows about where its instructions came from.
func (vm *VM) DebugTable() *debuginfo.Table {
	return vm.debug
}

// Depth is how deep the running frame was called.
//
// A `for <-` body is resumed from inside its iterate call, which pushes its frame again further up; it is still the same call, so it answers with the depth it was first pushed at.
func (vm *VM) Depth() int {
	frame := vm.currentFrame()
	if frame.homeIdx >= 0 {
		return frame.homeIdx
	}
	return vm.framesIdx - 1
}

// Position is the source of the instruction the routine is about to run, or has just run.
func (vm *VM) Position() *token.Source {
	frame := vm.currentFrame()
	position, ok := vm.debug.Lookup(frame.ins, frame.ip-1)
	if !ok {
		return nil
	}
	return position.Source
}

// DebugFrames reads the live frames, innermost first, with their variables.
func (vm *VM) DebugFrames() []DebugFrame {
	frames := make([]DebugFrame, 0, vm.framesIdx)
	seen := make(map[*Frame]bool, vm.framesIdx)
	for i := vm.framesIdx - 1; i >= 0; i-- {
		frame := vm.frames[i]
		// A frame resumed by a `for <-` sits on the stack twice; it is shown where it runs now.
		if frame == nil || seen[frame] {
			continue
		}
		seen[frame] = true
		if debugFrame, ok := vm.debugFrame(frame); ok {
			frames = append(frames, debugFrame)
		}
	}
	return frames
}

// CurrentDebugFrame reads the running frame alone, which is all a breakpoint's condition looks at.
func (vm *VM) CurrentDebugFrame() (DebugFrame, bool) {
	return vm.debugFrame(vm.currentFrame())
}

func (vm *VM) debugFrame(frame *Frame) (DebugFrame, bool) {
	position, ok := vm.debug.Lookup(frame.ins, frame.ip-1)
	if !ok {
		return DebugFrame{}, false
	}
	names := vm.debug.NamesOf(frame.ins)
	debugFrame := DebugFrame{Function: nameOfFrame(frame, position), Source: position.Source}
	debugFrame.Locals = namedSlots(names.Locals, frame.locals)
	if frame.closure != nil {
		debugFrame.Free = namedSlots(names.Free, frame.closure.Free)
	}
	return debugFrame, true
}

// PeekGlobal returns a global's value without initializing it: running its initializer would run the program while it is meant to be paused.
func (vm *VM) PeekGlobal(id int) (runtime.RuntimeValue, bool) {
	if id < 0 || id >= len(vm.globals) || vm.globals[id] == nil {
		return nil, false
	}
	return vm.globals[id].Peek()
}

// namedSlots pairs the slots that have a name and a value; a slot the compiler took for itself has no name.
func namedSlots(names []string, values []runtime.RuntimeValue) []DebugVariable {
	var variables []DebugVariable
	for i, name := range names {
		if name == "" || i >= len(values) || values[i] == nil {
			continue
		}
		value := values[i]
		if cell, ok := value.(*runtime.UpvalueCell); ok {
			if cell.Value == nil {
				continue
			}
			value = cell.Value
		}
		variables = append(variables, DebugVariable{Name: name, Value: value})
	}
	return variables
}
