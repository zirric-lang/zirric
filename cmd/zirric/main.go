package main

import (
	"os"

	"github.com/zirric-lang/zirric/cmd/zirric/cmds"
)

func main() {
	if err := cmds.Execute(); err != nil {
		os.Exit(1)
	}
}
