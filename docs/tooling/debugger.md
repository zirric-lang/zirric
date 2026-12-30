---
title: Debugger
description: zirric dap — breakpoints, stepping and variables for any Debug Adapter Protocol client.
---

# Debugger

The debugger is built into the `zirric` binary as a [Debug Adapter Protocol](https://microsoft.github.io/debug-adapter-protocol/) server. An editor that speaks the protocol launches a program through it, and can then pause it, step through it and look at its variables.

```bash
zirric dap                        # stdio, the default
zirric dap --listen 127.0.0.1:4711  # TCP, one session after another
```

## How a program is debugged

A program launched through `zirric dap` is compiled in debug mode: the compiler puts a `debug` instruction before every statement. Each of them is a place the program can pause at. When the virtual machine reaches one, it asks the debugger whether to pause there, which it does for a breakpoint on that line, at the end of a step, or when a pause was asked for. `zirric run` compiles without these instructions, so a program that is not being debugged does not pay for them.

Statements are the unit of everything the debugger does:

- **Breakpoints** sit on the first line of a statement. A breakpoint on a line where no statement starts, such as a function's signature or a closing brace, moves to the next line that has one.
- **Step over** runs to the next statement in the same function or a caller. A line holding several statements is one step.
- **Step into** runs to the next statement anywhere, which is the first statement of a function the current one calls.
- **Step out** runs until the current function has returned.

The initializer of a module-level `const` or `var` is a statement too. It runs the first time the value is read, so stepping into a line that reads one for the first time goes to its declaration.

## Launch configuration

| Argument      | Meaning                                                                                                                                                                                                                                                                         |
| ------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `program`     | The file or module directory to run.                                                                                                                                                                                                                                            |
| `test`        | Instead of a program, the full name of a test, or of a module for all of its tests, as `zirric test` takes them.                                                                                                                                                                |
| `file`        | The file a test is written in. With it, `test` may be the test's own name, such as `testAdds`, and its file's module completes it; the project is then found from the file. Editors that only know the function under the cursor send this.                                     |
| `args`        | What the program sees after its own path in `os.args()`.                                                                                                                                                                                                                        |
| `cwd`         | The project root. Without it, the nearest directory above the program that holds a `Cavefile` is used, or else the program's own directory. For a test, it is the nearest directory holding a `Cavefile` above `file`, or else above the directory `zirric dap` was started in. |
| `stopOnEntry` | Pause before the first statement.                                                                                                                                                                                                                                               |
| `noDebug`     | Run without pausing anywhere.                                                                                                                                                                                                                                                   |

The program runs in the project root, and its standard output and error are shown in the editor's debug console. Its standard input is empty, since the adapter may be talking to the editor over its own. A terminal program built on `terminal` or `tui` therefore cannot be debugged interactively.

Only one program runs at a time: `--listen` serves its sessions one after another.

A launch takes either `program` or `test`. A test is run the way `zirric test` runs it in a project that declares no `test` task of its own, even in one that does: a task can do anything, and only the tests themselves can be compiled for debugging.

## What it provides

| Feature                               | Notes                                                                                                                                                                |
| ------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Line breakpoints                      | Moved to the next statement, and reported unverified for a file that is not part of the program.                                                                     |
| Conditions, hit counts and log points | See [Conditional breakpoints and log points](#conditional-breakpoints-and-log-points).                                                                               |
| Breakpoint locations                  | The lines of a file where a statement starts                                                                                                                         |
| Stepping                              | Over, into and out, and pausing a running program at its next statement                                                                                              |
| Pausing on failure                    | A program that fails pauses where it failed, with its frames intact, before it ends. The "Runtime failures" filter turns this off.                                   |
| Call stack                            | Every live frame, named after its function or, for a file's top level, after its file                                                                                |
| Variables                             | A frame's parameters, locals and captured variables, and the module-level variables and constants of its file. Arrays, dictionaries, data values and modules expand. |
| Evaluate                              | An [expression](#expressions) against the selected frame, as in `point.x` or `items[count - 1]`. Evaluating never runs any code.                                     |
| Sources without a file                | The standard library is embedded in the binary; its files are sent to the editor when a frame inside it is opened                                                    |
| Routines                              | Each routine is a thread. Routines take turns, so pausing one pauses the program.                                                                                    |

A module-level variable that nothing has read yet shows as not initialized: reading it would run its initializer while the program is meant to be paused.

## Conditional breakpoints and log points

A breakpoint can carry any of three things that decide what happens when it is reached:

- A **condition**, an [expression](#expressions) that must be `true` for the breakpoint to count as reached, such as `item > 1 && total != 0`. A condition that cannot be decided, because a name is not a variable of the frame or the result is not a `Bool`, pauses anyway and says why in the debug console: a breakpoint that never fires is harder to notice than one that fires once too often.
- A **hit count**, which pauses only on some of the times the breakpoint is reached, counting only the times its condition held. `3` or `== 3` pauses on the third time, `> 3`, `>= 3`, `< 3` and `<= 3` compare with how often it was reached, and `% 3` pauses every third time.
- A **log message**, which turns the breakpoint into a log point: it writes a line to the debug console instead of pausing. `{expression}` is filled in with the expression's value, as in `add({a}, {b})`, and `{{` and `}}` stand for a brace. A placeholder that cannot be evaluated is written as the reason in angle brackets.

A condition, hit count or log message that cannot be read is reported when the breakpoint is set, and the breakpoint is not placed. Two breakpoints that land on the same statement are one, unless either has a condition, hit count or log message, in which case the second is refused.

### Expressions

Conditions, log messages and evaluation share a small part of Zirric that can be read without running anything:

- the frame's parameters, locals and captured variables, and the module-level values of its file
- `.field` and `[index]` on them, for data values, modules, arrays and dictionaries
- `Int`, `Float`, `String` and `Bool` literals
- `+`, `-`, `*`, `/` and `%`, the comparisons `==`, `!=`, `<`, `<=`, `>` and `>=`, and `!`, `&&` and `||`, which bind as they do in Zirric, with parentheses

`==` compares exactly as a program does. `&&` and `||` stop early, so `ok || items[9] == 1` does not fail when `ok` holds. Calls are left out, since a call would run the program while it is paused.

## Debugging a test from its code lens

The language server can put "⚙ Debug test" beside each "▶ Run test" [code lens](/tooling/language-server#code-lenses), and "⚙ Debug tests" beside "▶ Run tests". Only the editor can start a debug session, so these lenses carry the command `zirric.debugTest`, which the editor handles itself: its one argument is the `test` and `cwd` of a [launch configuration](#launch-configuration), ready to be launched. An editor that does not know the command would show lenses that do nothing, so the server offers them only to one that asks for them with the initialization option `debugLenses`.

## Editor setup

### hang

[hang](https://hang-editor.github.io/hang) has `zirric dap` built in and uses it once `zirric` is on your `PATH`:

- `:debug-start` (`space G l`) debugs the file shown.
- `:debug-test` (`space G T`) debugs the test under the cursor.
- The "⚙ Debug test" and "⚙ Debug tests" lenses debug a test, or all of a module's tests, since hang asks the language server for them.

Breakpoints, stepping, the stack, variables, watches and evaluating the selection are under `space G`; see hang's [Debugging](https://hang-editor.github.io/hang/debugging).

### Visual Studio Code

VS Code only starts a debugger that an extension registers, and there is no Zirric extension yet. An extension needs no more than a `debuggers` contribution of type `zirric` whose adapter runs `zirric dap`, taking the [launch configuration](#launch-configuration) above. For the debug lenses, it also passes `debugLenses: true` in its language client's `initializationOptions`, and registers `zirric.debugTest` as a command that calls `vscode.debug.startDebugging` with the argument it is given.

### Neovim

With [nvim-dap](https://github.com/mfussenegger/nvim-dap):

```lua
local dap = require("dap")
dap.adapters.zirric = {
	type = "executable",
	command = "zirric",
	args = { "dap" },
}
dap.configurations.zirric = {
	{
		type = "zirric",
		request = "launch",
		name = "Debug this file",
		program = "${file}",
	},
}
```

To debug tests from their code lenses, ask the language server for the lenses and launch the configuration they carry:

```lua
require("lspconfig").zirric.setup({
	-- …the setup from Editor Configuration, and:
	init_options = { debugLenses = true },
})

vim.lsp.commands["zirric.debugTest"] = function(command)
	local launch = command.arguments[1]
	require("dap").run({
		type = "zirric",
		request = "launch",
		name = "Debug " .. launch.test,
		test = launch.test,
		cwd = launch.cwd,
	})
end
```

### Helix

Helix cannot hand a code lens command to its debugger, so it gets no debug lenses; a test is debugged with `:debug-start` and a template whose `args` are `{ test = "{0}" }`.

```toml
# languages.toml
[language.debugger]
name = "zirric"
transport = "stdio"
command = "zirric"
args = ["dap"]

[[language.debugger.templates]]
name = "launch"
request = "launch"
completion = [{ name = "program", completion = "filename" }]
args = { program = "{0}" }
```

Add the `[language.debugger]` table to the `[[language]]` entry for Zirric from [Editor Configuration](/tooling/editor-configuration#helix).
