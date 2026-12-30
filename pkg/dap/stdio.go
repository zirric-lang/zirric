package dap

import (
	"os"
	"sync"
)

// capturedStdio stands in for the process's standard streams while a program runs.
//
// The client may be talking over those very streams, so the program must neither write into nor read from them: what it writes becomes output events, and what it reads is empty.
type capturedStdio struct {
	stdin, stdout, stderr *os.File
	writers               []*os.File
	readers               sync.WaitGroup
	once                  sync.Once
}

func captureStdio(emit func(category string, text string)) (*capturedStdio, error) {
	c := &capturedStdio{stdin: os.Stdin, stdout: os.Stdout, stderr: os.Stderr}
	devNull, err := os.Open(os.DevNull)
	if err != nil {
		return nil, err
	}
	outReader, outWriter, err := os.Pipe()
	if err != nil {
		_ = devNull.Close()
		return nil, err
	}
	errReader, errWriter, err := os.Pipe()
	if err != nil {
		_ = devNull.Close()
		_ = outReader.Close()
		_ = outWriter.Close()
		return nil, err
	}
	c.writers = []*os.File{outWriter, errWriter}
	c.forward(outReader, "stdout", emit)
	c.forward(errReader, "stderr", emit)
	os.Stdin = devNull
	os.Stdout = outWriter
	os.Stderr = errWriter
	return c, nil
}

func (c *capturedStdio) forward(reader *os.File, category string, emit func(string, string)) {
	c.readers.Add(1)
	go func() {
		defer c.readers.Done()
		defer func() { _ = reader.Close() }()
		buf := make([]byte, 4096)
		for {
			n, err := reader.Read(buf)
			if n > 0 {
				emit(category, string(buf[:n]))
			}
			if err != nil {
				return
			}
		}
	}()
}

// restore puts the process's own streams back, once everything the program wrote has been sent on.
func (c *capturedStdio) restore() {
	if c == nil {
		return
	}
	c.once.Do(func() {
		devNull := os.Stdin
		os.Stdin, os.Stdout, os.Stderr = c.stdin, c.stdout, c.stderr
		for _, w := range c.writers {
			_ = w.Close()
		}
		c.readers.Wait()
		if devNull != c.stdin {
			_ = devNull.Close()
		}
	})
}
