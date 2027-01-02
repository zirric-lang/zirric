//go:build js && wasm

// Command zirric-wasm runs Zirric in a browser. Started with arguments, as web/zirric-worker.js starts it, it is the zirric command: `zirric lsp`, `zirric dap`, `zirric run main.zirr`, with the files web/memfs.js keeps. Started without, it exposes zirric.run(source) to JavaScript, for the playground page.
package main

import (
	"context"
	"os"
	"syscall/js"

	"github.com/go-git/go-billy/v5/memfs"
	billyutil "github.com/go-git/go-billy/v5/util"
	"github.com/zirric-lang/zirric/cmd/zirric/cmds"
	"github.com/zirric-lang/zirric/pkg/orchestra"
	"github.com/zirric-lang/zirric/pkg/toolchain"
)

func main() {
	if len(os.Args) > 1 {
		if err := cmds.Execute(); err != nil {
			os.Exit(1)
		}
		return
	}
	js.Global().Set("zirric", js.ValueOf(map[string]any{
		"version": toolchain.Version(),
		"run":     js.FuncOf(run),
	}))
	select {}
}

// run returns a Promise, since a program may block on co routines, and a JavaScript callback must not block the event loop Go's scheduler depends on.
func run(_ js.Value, args []js.Value) any {
	source := ""
	if len(args) > 0 {
		source = args[0].String()
	}
	return js.Global().Get("Promise").New(js.FuncOf(func(_ js.Value, settle []js.Value) any {
		resolve := settle[0]
		go func() {
			if err := runSource(source); err != nil {
				resolve.Invoke(err.Error())
				return
			}
			resolve.Invoke(js.Null())
		}()
		return nil
	}))
}

// runSource runs source as a loose script, like `zirric run main.zirr` in a folder without a Cavefile, so positions in errors match the editor's lines.
func runSource(source string) error {
	project := memfs.New()
	if err := billyutil.WriteFile(project, "main.zirr", []byte(source), 0o644); err != nil {
		return err
	}
	orch, err := orchestra.New(orchestra.Config{
		ProjectFS:   project,
		RegistryFS:  memfs.New(),
		PackageName: "playground",
	})
	if err != nil {
		return err
	}
	return orch.RunFile(context.Background(), "main.zirr")
}
