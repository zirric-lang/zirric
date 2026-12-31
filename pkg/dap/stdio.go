package dap

import (
	"strings"
	"sync"

	"github.com/zirric-lang/zirric/pkg/runtime"
)

// capturedStdio stands in for the program's standard streams while it runs.
//
// The client may be talking over the process's own streams, so the program must neither write into nor read from them: what it writes to os.stdout() and os.stderr() becomes output events, and what it reads from os.stdin() is empty.
// The runtime's streams are swapped rather than the process's, which needs no pipes, and so works where there are none, as in the browser.
type capturedStdio struct {
	restoreStreams func()
	once           sync.Once
}

func captureStdio(emit func(category string, text string)) (*capturedStdio, error) {
	restore := runtime.SetStreams(emitter{"stdout", emit}, emitter{"stderr", emit}, strings.NewReader(""))
	return &capturedStdio{restoreStreams: restore}, nil
}

// restore gives the program back the process's own streams.
func (c *capturedStdio) restore() {
	if c == nil {
		return
	}
	c.once.Do(c.restoreStreams)
}

// emitter turns what the program writes into output events of its category.
type emitter struct {
	category string
	emit     func(category string, text string)
}

func (e emitter) Write(p []byte) (int, error) {
	e.emit(e.category, string(p))
	return len(p), nil
}
