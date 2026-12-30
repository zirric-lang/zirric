package runtime

import (
	"fmt"
	"os"
	"strings"
	"sync"
	gotime "time"

	"github.com/muesli/cancelreader"
	"golang.org/x/term"
)

// The window's size is polled rather than taken from SIGWINCH, which does not exist on every host Zirric builds for.
const terminalSizeInterval = 200 * gotime.Millisecond

// An escape sequence arrives byte by byte, so a lone ESC is only known to be one once nothing follows it.
const terminalFlushDelay = 50 * gotime.Millisecond

// hostTerminal owns the real terminal between `enter` and `leave`.
// Input is decoded on a goroutine of its own and delivered into a channel, so a routine waiting for a key is parked where `cancel` can reach it (ZE-025).
type hostTerminal struct {
	in  *os.File
	out *os.File

	mu       sync.Mutex
	decoder  termDecoder
	entered  bool
	previous *term.State
	reader   cancelreader.CancelReader
	events   *Channel
	stop     chan struct{}
	flush    *gotime.Timer
	restore  string
	width    int
	height   int
	types    map[string]*DataType
}

// Every terminal currently entered, so that a program which ends without leaving one does not hand the shell back in raw mode.
// A Zirric `panic` unwinds past `tui.run` without running anything of its own, and `os.exit` does not return at all, so the restoring cannot live in Zirric.
var (
	enteredMu   sync.Mutex
	enteredList []*hostTerminal
)

// RestoreTerminals gives every entered terminal back. It is called before a program's last output, and is harmless when there is none.
func RestoreTerminals() {
	enteredMu.Lock()
	open := enteredList
	enteredList = nil
	enteredMu.Unlock()
	for _, host := range open {
		host.leave()
	}
}

func rememberEntered(host *hostTerminal) {
	enteredMu.Lock()
	defer enteredMu.Unlock()
	enteredList = append(enteredList, host)
}

func forgetEntered(host *hostTerminal) {
	enteredMu.Lock()
	defer enteredMu.Unlock()
	for i, entry := range enteredList {
		if entry == host {
			enteredList = append(enteredList[:i], enteredList[i+1:]...)
			return
		}
	}
}

// MakeHostTerminal builds the terminal.Terminal the host provides, or an Err when standard input or output is not a terminal.
func MakeHostTerminal(caller VMCaller) (RuntimeValue, error) {
	if caller == nil {
		return nil, fmt.Errorf("os.terminal can only be built while a VM is running")
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return ResultErr(caller, String("standard input is not a terminal"))
	}
	if !term.IsTerminal(int(os.Stdout.Fd())) {
		return ResultErr(caller, String("standard output is not a terminal"))
	}
	host := &hostTerminal{in: os.Stdin, out: os.Stdout}
	value, err := host.capability(caller)
	if err != nil {
		return nil, err
	}
	return ResultOk(caller, value)
}

func (t *hostTerminal) capability(caller VMCaller) (RuntimeValue, error) {
	fields := map[string]RuntimeValue{
		"enter": MakeNativeFunc("enter", 1, func(c VMCaller, args []RuntimeValue) (RuntimeValue, error) {
			modes, ok := args[0].(Array)
			if !ok {
				return nil, fmt.Errorf("terminal.enter expects an array of modes, got %s", TypeName(args[0]))
			}
			return t.enter(c, modes)
		}),
		"leave": MakeNativeFunc("leave", 0, func(c VMCaller, _ []RuntimeValue) (RuntimeValue, error) {
			t.leave()
			return Void{}, nil
		}),
		"size": MakeNativeFunc("size", 0, func(c VMCaller, _ []RuntimeValue) (RuntimeValue, error) {
			width, height := t.currentSize()
			return MakeDataValueNamed(c, "terminal", "Size", map[string]RuntimeValue{
				"width":  Int(width),
				"height": Int(height),
			})
		}),
		"next": MakeNativeFunc("next", 0, func(c VMCaller, _ []RuntimeValue) (RuntimeValue, error) {
			return t.next(c)
		}),
		"write": MakeHostFunc("write", 1, func(c VMCaller, args []RuntimeValue) (RuntimeValue, error) {
			text, ok := args[0].(String)
			if !ok {
				return nil, fmt.Errorf("terminal.write expects a String, got %s", TypeName(args[0]))
			}
			if _, err := t.out.WriteString(string(text)); err != nil {
				return nil, fmt.Errorf("terminal.write: %w", err)
			}
			return Void{}, nil
		}),
		"palette": MakeNativeFunc("palette", 0, func(c VMCaller, _ []RuntimeValue) (RuntimeValue, error) {
			return MakeDataValueNamed(c, "terminal", hostPalette(), map[string]RuntimeValue{})
		}),
	}
	return MakeDataValueNamed(caller, "terminal", "Terminal", fields)
}

// hostPalette reads the conventions a terminal announces its color support with, in the order they override one another.
// `TERM=dumb` understands no escape sequences at all, while `NO_COLOR` declines color and nothing else. This is a best guess: detection goes wrong over some SSH sessions and in multiplexers, and no common variable names a depth.
func hostPalette() string {
	term := os.Getenv("TERM")
	switch {
	case term == "dumb":
		return palettePlain
	case os.Getenv("NO_COLOR") != "":
		return paletteMonochrome
	}
	switch os.Getenv("COLORTERM") {
	case "truecolor", "24bit":
		return paletteTrueColor
	}
	if strings.Contains(term, "256color") {
		return paletteAnsi256
	}
	return paletteAnsi16
}

func (t *hostTerminal) enter(caller VMCaller, modes Array) (RuntimeValue, error) {
	t.mu.Lock()
	if t.entered {
		t.mu.Unlock()
		return ResultOk(caller, Void{})
	}
	t.mu.Unlock()

	// Resolved while a VM is running and holding the run lock, so that the reader goroutine can build events without calling back into it.
	types, err := t.eventTypes(caller)
	if err != nil {
		return nil, err
	}

	previous, err := term.MakeRaw(int(t.in.Fd()))
	if err != nil {
		return ResultErr(caller, String("could not put the terminal in raw mode: "+err.Error()))
	}

	setUp, restore := terminalModeSequences(modes)
	if _, err := t.out.WriteString(setUp); err != nil {
		_ = term.Restore(int(t.in.Fd()), previous)
		return ResultErr(caller, String("could not set the terminal up: "+err.Error()))
	}

	reader, err := cancelreader.NewReader(t.in)
	if err != nil {
		_, _ = t.out.WriteString(restore)
		_ = term.Restore(int(t.in.Fd()), previous)
		return ResultErr(caller, String("could not read from the terminal: "+err.Error()))
	}

	sched := caller.Routines()
	width, height := t.currentSize()
	stop := make(chan struct{})

	t.mu.Lock()
	t.entered = true
	t.previous = previous
	t.reader = reader
	t.restore = restore
	t.types = types
	t.events = sched.NewChannel(64)
	t.stop = stop
	t.width = width
	t.height = height
	t.mu.Unlock()

	rememberEntered(t)
	// Armed for as long as the terminal is entered: a key can arrive at any moment, so a program waiting for one is not deadlocked.
	sched.ArmExternal()
	go t.readLoop(reader, stop)
	go t.sizeLoop(stop)
	return ResultOk(caller, Void{})
}

func (t *hostTerminal) eventTypes(caller VMCaller) (map[string]*DataType, error) {
	types := map[string]*DataType{}
	for _, name := range []string{"Key", "Paste", "Mouse", "Resize"} {
		member, err := caller.ResolveModuleMember("terminal", name)
		if err != nil {
			return nil, err
		}
		dataType, ok := member.(*DataType)
		if !ok {
			return nil, fmt.Errorf("terminal.%s is %s, not a data type", name, TypeName(member))
		}
		types[name] = dataType
	}
	return types, nil
}

func (t *hostTerminal) leave() {
	t.mu.Lock()
	if !t.entered {
		t.mu.Unlock()
		return
	}
	t.entered = false
	reader := t.reader
	previous := t.previous
	restore := t.restore
	stop := t.stop
	flush := t.flush
	events := t.events
	t.reader = nil
	t.previous = nil
	t.stop = nil
	t.flush = nil
	sched := events.sched
	t.mu.Unlock()

	if flush != nil {
		flush.Stop()
	}
	close(stop)
	reader.Cancel()
	_ = reader.Close()
	_, _ = t.out.WriteString(restore)
	_ = term.Restore(int(t.in.Fd()), previous)
	_ = events.Close()
	sched.DisarmExternal()
	forgetEntered(t)
}

func (t *hostTerminal) next(caller VMCaller) (RuntimeValue, error) {
	t.mu.Lock()
	events := t.events
	entered := t.entered
	t.mu.Unlock()
	if events == nil || !entered {
		return OptionNone(caller)
	}
	value, open, err := events.Receive(caller.Routines().Current())
	if err != nil {
		return nil, err
	}
	if !open {
		return OptionNone(caller)
	}
	return OptionSome(caller, value)
}

func (t *hostTerminal) currentSize() (int, int) {
	width, height, err := term.GetSize(int(t.out.Fd()))
	if err != nil || width <= 0 || height <= 0 {
		return 80, 24
	}
	return width, height
}

func (t *hostTerminal) readLoop(reader cancelreader.CancelReader, stop chan struct{}) {
	buf := make([]byte, 512)
	for {
		count, err := reader.Read(buf)
		if count > 0 {
			t.feed(buf[:count], false)
		}
		if err != nil {
			// Whatever is left cannot become a longer sequence now, so it is read as the keys it is.
			t.feed(nil, true)
			t.endInput()
			return
		}
		select {
		case <-stop:
			return
		default:
		}
	}
}

func (t *hostTerminal) sizeLoop(stop chan struct{}) {
	ticker := gotime.NewTicker(terminalSizeInterval)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			width, height := t.currentSize()
			t.mu.Lock()
			changed := t.entered && (width != t.width || height != t.height)
			t.width = width
			t.height = height
			events := t.events
			resize := t.types["Resize"]
			t.mu.Unlock()
			if !changed {
				continue
			}
			value, err := MakeDataValueFields(resize, map[string]RuntimeValue{
				"width":  Int(width),
				"height": Int(height),
			})
			if err == nil {
				events.Deliver(value)
			}
		}
	}
}

func (t *hostTerminal) feed(data []byte, flush bool) {
	t.mu.Lock()
	if !t.entered {
		t.mu.Unlock()
		return
	}
	t.decoder.buf = append(t.decoder.buf, data...)
	decoded := t.decoder.decode(flush)
	incomplete := len(t.decoder.buf) > 0
	events := t.events
	types := t.types
	t.mu.Unlock()

	for _, event := range decoded {
		if value, err := terminalEventValue(types, event); err == nil {
			events.Deliver(value)
		}
	}
	t.armFlush(incomplete)
}

// armFlush waits a moment for the rest of an escape sequence, and reads what is pending as itself when none arrives.
func (t *hostTerminal) armFlush(incomplete bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.flush != nil {
		t.flush.Stop()
		t.flush = nil
	}
	if !incomplete || !t.entered {
		return
	}
	t.flush = gotime.AfterFunc(terminalFlushDelay, func() { t.feed(nil, true) })
}

func (t *hostTerminal) endInput() {
	t.mu.Lock()
	events := t.events
	t.mu.Unlock()
	if events != nil {
		_ = events.Close()
	}
}

func terminalEventValue(types map[string]*DataType, event termEvent) (RuntimeValue, error) {
	switch event.kind {
	case termKey:
		return MakeDataValueFields(types["Key"], map[string]RuntimeValue{
			"name": String(event.name),
			"text": String(event.text),
		})
	case termPaste:
		return MakeDataValueFields(types["Paste"], map[string]RuntimeValue{
			"text": String(event.text),
		})
	case termMouse:
		return MakeDataValueFields(types["Mouse"], map[string]RuntimeValue{
			"button": String(event.button),
			"x":      Int(event.x),
			"y":      Int(event.y),
		})
	case termResize:
		return MakeDataValueFields(types["Resize"], map[string]RuntimeValue{
			"width":  Int(event.width),
			"height": Int(event.height),
		})
	}
	return nil, fmt.Errorf("unknown terminal event")
}

// terminalModeSequences returns what to write when taking the terminal over and what to write to give it back.
// Raw mode and a hidden cursor are always on; the modes a program asks for are added around them.
func terminalModeSequences(modes Array) (string, string) {
	var setUp, restore strings.Builder
	fullScreen := false
	for _, mode := range modes {
		switch TypeName(mode) {
		case "FullScreen":
			fullScreen = true
		case "MouseTracking":
			setUp.WriteString("\x1b[?1000h\x1b[?1002h\x1b[?1006h")
			restore.WriteString("\x1b[?1006l\x1b[?1002l\x1b[?1000l")
		case "BracketedPaste":
			setUp.WriteString("\x1b[?2004h")
			restore.WriteString("\x1b[?2004l")
		}
	}
	prologue := "\x1b[?25l"
	epilogue := "\x1b[?25h"
	if fullScreen {
		prologue = "\x1b[?1049h" + prologue
		epilogue = epilogue + "\x1b[?1049l"
	}
	return prologue + setUp.String(), restore.String() + epilogue
}
