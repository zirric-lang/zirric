package runtime

import (
	"io"
	"os"
	"sync"
)

// The streams os.stdout(), os.stderr() and os.stdin() give a program: the process's own, unless SetStreams set others.
// A debugger sets them while the program it runs is running, so the program cannot reach the streams the debugger talks over.
var (
	streamsMu sync.Mutex
	streamOut io.Writer
	streamErr io.Writer
	streamIn  io.Reader
)

// SetStreams makes os.stdout(), os.stderr() and os.stdin() lead to stdout, stderr and stdin until restore is called.
func SetStreams(stdout, stderr io.Writer, stdin io.Reader) (restore func()) {
	streamsMu.Lock()
	prevOut, prevErr, prevIn := streamOut, streamErr, streamIn
	streamOut, streamErr, streamIn = stdout, stderr, stdin
	streamsMu.Unlock()
	return func() {
		streamsMu.Lock()
		streamOut, streamErr, streamIn = prevOut, prevErr, prevIn
		streamsMu.Unlock()
	}
}

func hostStdout() io.Writer {
	streamsMu.Lock()
	defer streamsMu.Unlock()
	if streamOut != nil {
		return streamOut
	}
	return os.Stdout
}

func hostStderr() io.Writer {
	streamsMu.Lock()
	defer streamsMu.Unlock()
	if streamErr != nil {
		return streamErr
	}
	return os.Stderr
}

// setStdin is the stdin SetStreams set, or nil for the process's own.
func setStdin() io.Reader {
	streamsMu.Lock()
	defer streamsMu.Unlock()
	return streamIn
}
