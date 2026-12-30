package cmds

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-git/go-billy/v5/osfs"
	"github.com/spf13/cobra"

	"code.knabel.dev/zirric-lang/zirric/pkg/dap"
	"code.knabel.dev/zirric-lang/zirric/pkg/diag"
	"code.knabel.dev/zirric-lang/zirric/pkg/orchestra"
)

func init() {
	rootCmd.AddCommand(dapCmd)
	dapCmd.Flags().StringVarP(&dapListenAddress, "listen", "l", "", "Address and port to accept debug sessions on, one after another, instead of serving one over stdio")
}

var dapListenAddress string

var dapCmd = &cobra.Command{
	Use:     "dap",
	GroupID: commandGroupIntegrations,
	Short:   "Debug Adapter",
	Long: `Runs the debug adapter for the use inside an editor.

It speaks the Debug Adapter Protocol over stdio, or over TCP with --listen. A program launched through it is compiled for debugging, so it can pause before any statement.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := context.Background()
		if dapListenAddress == "" {
			return dap.Serve(ctx, os.Stdin, os.Stdout, dapConfig())
		}
		listener, err := net.Listen("tcp", dapListenAddress)
		if err != nil {
			return err
		}
		defer func() { _ = listener.Close() }()
		fmt.Fprintf(os.Stderr, "Debug adapter listening on %s\n", listener.Addr())
		for {
			conn, err := listener.Accept()
			if err != nil {
				return err
			}
			// One session at a time: a session runs its program in this process, which has one working directory and one set of standard streams.
			if err := dap.Serve(ctx, conn, conn, dapConfig()); err != nil {
				fmt.Fprintln(os.Stderr, "Debug session ended:", err)
			}
			_ = conn.Close()
		}
	},
}

func dapConfig() dap.Config {
	return dap.Config{
		Open: func(root string, program string) (*orchestra.Orchestra, error) {
			// A test run is named after its project, as `zirric test` names it after the directory it runs in.
			name := filepath.Base(root)
			if program != "" {
				name = strings.TrimSuffix(filepath.Base(program), filepath.Ext(program))
			}
			return newOrchestra(osfs.New(root), name)
		},
		Describe: func(err error) string {
			return diag.Render(err, readSourceForDiagnostic)
		},
	}
}
