package cmds

import (
	"context"

	"github.com/spf13/cobra"

	"code.knabel.dev/zirric-lang/zirric/pkg/orchestra"
)

func init() {
	rootCmd.AddCommand(testCmd)
}

var testCmd = &cobra.Command{
	Use:     "test [names...]",
	GroupID: commandGroupProject,
	Short:   "Run the project's tests",
	Long: "Run the project's tests.\n\n" +
		"A project that declares a `test` task runs that instead, arguments and all.\n" +
		"Otherwise every @tests.Test function in a module whose name ends in _t is run,\n" +
		"or, given names, only the tests they select: a test's full name such as\n" +
		"example.strings._t.testJoins, or a module's name for all of its tests.",
	Args: cobra.ArbitraryArgs,
	// A declared task owns its own flags, and they must reach it rather than be parsed away here.
	DisableFlagParsing: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		projectFS, err := cwdFS()
		if err != nil {
			return err
		}
		orch, err := newOrchestra(projectFS, currentDirPackageName())
		if err != nil {
			return err
		}

		ran, err := runTaskInstead(cmd, cmd.Name(), args)
		if ran {
			return err
		}
		program := orchestra.DefaultTestProgram
		if len(args) > 0 {
			if program, err = orchestra.NamedTestProgram(args); err != nil {
				return err
			}
		}
		return orch.RunSource(context.Background(), "test.zirr", program)
	},
}
