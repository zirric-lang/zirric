package langsrv

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"code.knabel.dev/zirric-lang/zirric/pkg/cavefile"
	"code.knabel.dev/zirric-lang/zirric/pkg/orchestra"
	"code.knabel.dev/zirric-lang/zirric/pkg/pkgmanager"
	"github.com/go-git/go-billy/v5/osfs"
	"github.com/tliron/glsp"
	protocol "github.com/tliron/glsp/protocol_3_16"
)

const (
	commandTasks   = "zirric.tasks"
	commandInstall = "zirric.install"
	// commandTest runs `zirric test` with its first argument, an array of test or module names, which narrows the run to them.
	commandTest = "zirric.test"
	// commandTaskPrefix identifies a specific Cavefile task to run: the full command is commandTaskPrefix+task.Name (e.g. "zirric.task.greet"), so a client's command palette can list/invoke each task individually instead of going through one generic "run a task" command with a name argument.
	commandTaskPrefix = "zirric.task."
	// commandDebugTest debugs a test or module of tests. Only the editor can start a debug session, so the command is the editor's to handle and is never advertised: a client forwards an advertised command to the server instead. Its argument is the launch configuration's test and cwd, ready for `zirric dap`.
	commandDebugTest = "zirric.debugTest"
)

// executeCommandNames returns the commands to advertise as ExecuteCommandProvider.Commands: the two static ones, plus one commandTaskPrefix+name entry per Cavefile-declared task, if any are known yet.
func (ls *zirricLangserver) executeCommandNames() []string {
	names := []string{commandTasks, commandInstall, commandTest}
	if ls.orch != nil {
		for _, task := range ls.orch.Cavefile().Tasks {
			names = append(names, commandTaskPrefix+task.Name)
		}
	}
	return names
}

// zirricExecutablePath is a var (not a direct os.Executable() call) so tests can point it at a real built zirric binary instead of the go-test binary.
var zirricExecutablePath = os.Executable

func (ls *zirricLangserver) workspaceExecuteCommand(ctx *glsp.Context, params *protocol.ExecuteCommandParams) (any, error) {
	switch {
	case params.Command == commandTasks:
		return ls.listTasksCommand(ctx)
	case params.Command == commandInstall:
		return ls.installDependenciesCommand(ctx, params.WorkDoneToken)
	case params.Command == commandTest:
		names, err := stringArrayArgument(commandTest, params.Arguments)
		if err != nil {
			return nil, err
		}
		return ls.startTestRun(ctx, names, params.WorkDoneToken)
	case params.Command == commandDebugTest:
		return nil, fmt.Errorf("%s starts a debug session, which only the editor can do: register it in the editor to launch `zirric dap` with its argument", commandDebugTest)
	case strings.HasPrefix(params.Command, commandTaskPrefix):
		name := strings.TrimPrefix(params.Command, commandTaskPrefix)
		if name == "" {
			return nil, fmt.Errorf("unknown command %q", params.Command)
		}
		return ls.runTaskCommand(ctx, name, params.Arguments, params.WorkDoneToken)
	default:
		return nil, fmt.Errorf("unknown command %q", params.Command)
	}
}

// listTasksCommand also sends a window/showMessage summary, since a generic LSP client (e.g. Helix) doesn't render an executeCommand's raw JSON result to the user anywhere on its own.
func (ls *zirricLangserver) listTasksCommand(ctx *glsp.Context) (any, error) {
	if ls.orch == nil {
		ls.showMessage(ctx, protocol.MessageTypeInfo, "No workspace root; no tasks available.")
		return []cavefile.Task{}, nil
	}
	tasks := ls.orch.Cavefile().Tasks
	if len(tasks) == 0 {
		ls.showMessage(ctx, protocol.MessageTypeInfo, "No tasks declared in Cavefile.")
		return tasks, nil
	}
	names := make([]string, len(tasks))
	for i, task := range tasks {
		names[i] = task.Name
	}
	ls.showMessage(ctx, protocol.MessageTypeInfo, "Tasks: %s", strings.Join(names, ", "))
	return tasks, nil
}

// installDependenciesCommand starts installing the Cavefile's dependencies in the background and answers right away, since fetching them can take long enough to stall every other request.
func (ls *zirricLangserver) installDependenciesCommand(ctx *glsp.Context, token *protocol.ProgressToken) (any, error) {
	if ls.rootPath == "" {
		return nil, fmt.Errorf("zirric.install: no workspace root")
	}
	ls.startInBackground(ctx, commandInstall, "Dependencies are already being installed.", func() {
		progress := ls.beginProgress(ctx, token, "Installing dependencies", false)
		installed, err := ls.installDependencies(ctx, progress)

		// Refresh so newly-installed imports light up immediately, regardless of install success.
		ls.resetModuleCache(scopeEverything)
		_ = ls.refreshDiagnostics(ctx)

		if err != nil {
			progress.end("Installing dependencies failed")
			ls.showMessage(ctx, protocol.MessageTypeError, "zirric.install: %v", err)
			return
		}
		summary := fmt.Sprintf("Installed %d package(s).", installed)
		progress.end(summary)
		ls.showMessage(ctx, protocol.MessageTypeInfo, "%s", summary)
	})
	return nil, nil
}

// installDependencies builds a separate, writable Orchestra over the real on-disk project filesystem (not the unsaved-edits overlay), since ls.orch/ls.resolver are always read-only. Safe to run in-process: unlike task execution, installing never runs user Zirric code through the VM.
func (ls *zirricLangserver) installDependencies(ctx *glsp.Context, progress *progress) (int, error) {
	registryFS, err := orchestra.DefaultRegistryFS()
	if err != nil {
		return 0, err
	}
	orch, err := orchestra.New(orchestra.Config{
		ProjectFS:   osfs.New(ls.rootPath),
		RegistryFS:  registryFS,
		PackageName: filepath.Base(ls.rootPath),
	})
	if err != nil {
		return 0, err
	}
	resolver, err := orch.NewResolver(orchestra.WithInstallProgress(func(evt pkgmanager.InstallEvent) {
		ls.logMessage(ctx, "installed %s (%s)", evt.Dependency.Name, evt.Package.Source())
		progress.report("Installed "+evt.Dependency.Name, -1)
	}))
	if err != nil {
		return 0, err
	}
	installed, err := resolver.EnsureInstalled(context.Background())
	return len(installed), err
}

// runTaskCommand starts the task in the background and answers right away; its progress, outcome and output reach the client as the task runs.
func (ls *zirricLangserver) runTaskCommand(ctx *glsp.Context, name string, args []any, token *protocol.ProgressToken) (any, error) {
	command := commandTaskPrefix + name
	execArgs, err := stringArrayArgument(command, args)
	if err != nil {
		return nil, err
	}
	ls.startInBackground(ctx, command, fmt.Sprintf("Task %q is already running.", name), func() {
		ls.runTask(ctx, name, append([]string{"task", name}, execArgs...), token)
	})
	return nil, nil
}

// maxProgressLine keeps a task's latest output line short enough for a status bar.
const maxProgressLine = 80

func (ls *zirricLangserver) runTask(ctx *glsp.Context, name string, cmdArgs []string, token *protocol.ProgressToken) {
	command := commandTaskPrefix + name
	label := fmt.Sprintf("Task %q", name)
	progress := ls.beginProgress(ctx, token, "Running task "+name, false)
	var output strings.Builder
	exitCode, err := ls.streamZirricCommand(ctx, command, cmdArgs, func(line string) {
		output.WriteString(line)
		output.WriteByte('\n')
		if line = strings.TrimSpace(line); line != "" {
			if len(line) > maxProgressLine {
				line = line[:maxProgressLine-1] + "…"
			}
			progress.report(line, -1)
		}
	})
	if err != nil {
		progress.end(label + " could not run")
		return
	}
	if exitCode == 0 {
		progress.end(label + " completed")
		ls.showMessage(ctx, protocol.MessageTypeInfo, "%s completed.", label)
		return
	}
	summary := fmt.Sprintf("%s exited with code %d.", label, exitCode)
	progress.end(summary)
	ls.offerCommandLog(ctx, summary, writeCommandLog(command, output.String()))
}

// stringArrayArgument reads a command's optional first argument, an array of strings.
func stringArrayArgument(command string, args []any) ([]string, error) {
	if len(args) == 0 {
		return nil, nil
	}
	raw, ok := args[0].([]any)
	if !ok {
		return nil, fmt.Errorf("%s: first argument must be an array of strings", command)
	}
	strs := make([]string, 0, len(raw))
	for _, a := range raw {
		s, ok := a.(string)
		if !ok {
			return nil, fmt.Errorf("%s: arguments must be strings", command)
		}
		strs = append(strs, s)
	}
	return strs, nil
}

// streamZirricCommand runs zirric with cmdArgs in the workspace root, logging each line of its output and handing it to onLine, if set, in the order it arrived. It is the one deliberate exception to "the LSP never executes user code", and only ever fires from an explicit command. It shells out to zirric rather than running in-process, since the VM's os plugin hardcodes real stdio and calls os.Exit, which would corrupt the LSP's JSON-RPC stream or kill it outright.
func (ls *zirricLangserver) streamZirricCommand(ctx *glsp.Context, command string, cmdArgs []string, onLine func(string)) (int, error) {
	if ls.rootPath == "" {
		return 0, fmt.Errorf("%s: no workspace root", command)
	}

	self, err := zirricExecutablePath()
	if err != nil {
		return 0, fmt.Errorf("%s: could not locate zirric executable: %w", command, err)
	}

	cmd := exec.Command(self, cmdArgs...)
	cmd.Dir = ls.rootPath

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return 0, fmt.Errorf("%s: %w", command, err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return 0, fmt.Errorf("%s: %w", command, err)
	}

	if err := cmd.Start(); err != nil {
		return 0, fmt.Errorf("%s: failed to start: %w", command, err)
	}

	var lineMu sync.Mutex
	relay := func(r io.Reader) {
		scanner := bufio.NewScanner(r)
		scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for scanner.Scan() {
			ls.logMessage(ctx, "[%s] %s", command, scanner.Text())
			if onLine != nil {
				lineMu.Lock()
				onLine(scanner.Text())
				lineMu.Unlock()
			}
		}
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); relay(stdout) }()
	go func() { defer wg.Done(); relay(stderr) }()
	wg.Wait()

	if err := cmd.Wait(); err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			ls.showMessage(ctx, protocol.MessageTypeError, "%s: failed: %v", command, err)
			return 0, fmt.Errorf("%s: failed: %w", command, err)
		}
		return exitErr.ExitCode(), nil
	}
	return 0, nil
}
