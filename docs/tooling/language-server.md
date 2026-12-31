---
title: Language Server
description: zirric lsp — diagnostics, navigation, completion, and formatting for any LSP client.
---

# Language Server

The language server is built into the `zirric` binary. There is nothing extra to install: if you have the compiler, you have the server.

```bash
zirric lsp                       # stdio, the default
```

It understands `.zirr` files and `Cavefile`s, and it reads the project's `Cavefile` to resolve dependencies — so completion and go-to-definition reach into the packages you actually depend on, not just the file in front of you.

## Transports

Most editors speak stdio and need no more than `zirric lsp stdio`. The others exist for clients that cannot spawn a process.

| Command                                | Transport                        |
| -------------------------------------- | -------------------------------- |
| `zirric lsp` / `zirric lsp stdio`      | stdin and stdout                 |
| `zirric lsp socket --listen HOST:PORT` | Socket, default `127.0.0.1:7998` |
| `zirric lsp tcp`                       | TCP, default `127.0.0.1:7998`    |
| `zirric lsp ipc`                       | Node.js IPC channel              |

## What it provides

| Feature                    | Notes                                                                                                                                                         |
| -------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Diagnostics                | Parse, analysis, and compile errors, refreshed on open, change, and save; pulled (`textDocument/diagnostic`) by clients that ask for them, pushed to the rest |
| Hover                      | Declaration signature and doc comment                                                                                                                         |
| Completion                 | Triggered by typing, and by `@` for attributes and `.` for members, each item with its doc comment                                                            |
| Go to definition           | Across modules, including into dependencies                                                                                                                   |
| Go to type definition      | From a value to its type: its type hint, a function\'s return type, or the data it is constructed from                                                        |
| Go to implementation       | From a union to its members, from an attribute to every declaration that applies it                                                                           |
| Document links             | An `import` opens its module; a web address in an attribute, such as `@cave.Git(…)`, opens in the browser                                                     |
| Call hierarchy             | Incoming and outgoing calls of a function, across modules                                                                                                     |
| Type hierarchy             | The unions a type is a member of, and the members of a union                                                                                                  |
| Find references            | Within the project                                                                                                                                            |
| Highlight                  | Every use of the symbol under the cursor in the file                                                                                                          |
| Selection range            | Grow and shrink a selection through the enclosing expressions, statements and declarations                                                                    |
| Rename                     | With a prepare step, so the client can reject an invalid target                                                                                               |
| Document symbols           | Outline of one file                                                                                                                                           |
| Workspace symbols          | Search declarations across the project                                                                                                                        |
| Signature help             | Triggered by `(` and `,`                                                                                                                                      |
| Inlay hints                | The parameter or field each positional argument fills, and the return type a hintless `const` or `var` gets from the function it calls                        |
| Semantic tokens            | Colors names by what they are: types, unions, functions, attributes, parameters, fields and modules, marking declarations, constants and the prelude          |
| Formatting                 | `textDocument/formatting`, the same layout `zirric fmt` writes                                                                                                |
| Range formatting           | `textDocument/rangeFormatting`: formats only the selected lines, leaving changes elsewhere in the file alone                                                  |
| Formatting while typing    | `textDocument/onTypeFormatting`: typing `}` formats the block it closes, and a newline formats the line it ended                                              |
| Renaming files and folders | `workspace/willRenameFiles`: a moved file\'s `mod` follows its new folder, and a moved module takes its `mod` lines and every import of it along              |
| Quick fixes                | Add a missing `import`, correct a `mod` path that does not match its folder                                                                                   |
| Code lenses                | Run a test, a test module, or a `Cavefile` task from where it is written                                                                                      |

Documents sync incrementally, so the server sees your edits as you type rather than only on save.

## Diagnostics

Diagnostics are the same ones the compiler reports, at the same positions — the editor and `zirric run` never disagree about whether a program is valid. That includes the [static checks](/proposals/ZE-022-static-checks): undefined names, wrong arity, unsupported operators, unknown fields and members, and values that do not match a declared type hint. Two warnings report a value that is certainly lost: a function declaring a result whose body ends in a `for` loop or a declaration, and a `for` inside a `for` expression that only assigns and so adds an empty `Array` on every pass.

A client that announces pull diagnostics (`textDocument/diagnostic`) asks for them itself, and the server then stops pushing them, so nothing shows up twice. After an edit, the server asks such a client to pull again (`workspace/diagnostic/refresh`), since a change to one module can raise or clear diagnostics in the modules that import it. Every other client keeps getting them pushed as before.

Errors in an imported module surface too. A project module that does not compile is reported rather than silently dropped.

## Formatting on save

The server implements `textDocument/formatting`, so format-on-save works in any LSP client without configuring a separate formatter binary. The result is byte-for-byte what `zirric fmt` writes, including the project's `@cave.FormattingExcludes`. See the [Code Formatter](/tooling/code-formatter) for the layout itself.

`textDocument/rangeFormatting` formats a selection. It formats the whole file, then applies only the changed lines that fall inside the selection, so the rest of the file stays as it is. `textDocument/onTypeFormatting` works the same way while you type: `}` formats the block it closes, and a newline formats the line just ended, leaving the indentation of the new line to the editor.

## Commands

The server advertises a few workspace commands, which clients surface in a command palette:

| Command              | Effect                                                                                                  |
| -------------------- | ------------------------------------------------------------------------------------------------------- |
| `zirric.install`     | Install the dependencies the `Cavefile` declares, in the background, reporting each package as progress |
| `zirric.tasks`       | List the tasks the `Cavefile` declares                                                                  |
| `zirric.task.<name>` | Run that task in the background — one command per declared task                                         |
| `zirric.test`        | Run the tests its argument names, or every test, in the background; see [Test results](#test-results)   |

Because each task gets its own command, a client's palette lists them by name instead of asking you which task to run.

## Code lenses

Above each `@tests.Test()` function the server offers "▶ Run test", and above the `mod` line of a file holding tests "▶ Run tests" for the whole module; both run [`zirric test`](/tooling/zirric-cli#tasks) with the names they select. A project that declares its own `test` task gets no test lenses, since that task decides for itself what its arguments mean. In the `Cavefile`, each task carries "▶ Run task". Tests and tasks run in the background, in a separate `zirric` process, so the editor stays responsive. Their output arrives as log messages, and a task reports its latest output line as progress, then whether it completed. A task that fails offers its full output, as a failed test run does. A command already running is not started a second time.

A client that can start a debugger, as [hang](https://hang-editor.github.io/hang) does, asks for "⚙ Debug test" and "⚙ Debug tests" beside them with the initialization option `{ "debugLenses": true }`. Their command, `zirric.debugTest`, is the client's to handle and is not advertised, since the server cannot start a debug session; see [Debugger](/tooling/debugger#debugging-a-test-from-its-code-lens).

## Test results

`zirric.test` starts the run and answers right away, so the editor stays responsive while the tests run. What the run finds reaches the editor through plain LSP, without any editor-specific support:

- **Progress**: "Running tests", counting up as each test finishes ("7/13 · 1 failed"), for a client that shows progress.
- **Failures where they are**: each failing test is marked at its function's name with the assertion's message, even in files that are not open. The mark stays until a run passes that test, and follows the function through edits in between.
- **Lenses**: "Run test" and "Run tests" show ✓ or ✗ for the last result, for a client that refreshes code lenses.
- **A summary**: "Tests: 12 passed, 1 failed." Where the run failed and the client can open documents, a "Show output" button opens the run's full output.

A run covering some tests replaces only their results. While one run is going, another is refused.

## Setting it up

Editor-by-editor configuration lives in [Editor Configuration](/tooling/editor-configuration). Any client works: point it at `zirric lsp stdio` and associate it with `.zirr` and `Cavefile`.
