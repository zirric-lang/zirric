---
title: "ZE-026 - Terminal User Interfaces"
description: "A terminal capability in os, and a tui module family built on the Elm architecture and co, where updates return values and effects are data."
---

# Terminal User Interfaces

::: callout tip Implemented
This proposal has been accepted and implemented. You can use this feature since Zirric [v0.2.0](/changelog/v0.2.0).
:::

## Introduction

This proposal adds two things:

- **`terminal`** describes a terminal as a capability value, and its input as a union of events.
- **`tui`** runs interactive terminal programs in the style of the Elm architecture. A program has three parts:
  - a model;
  - an `update` function that returns the next model;
  - a `view` function that renders the model to a string.

`os.terminal()` hands out the real terminal. Nothing else touches it. The loop is written in plain Zirric on top of the routines and channels of [ZE-025](https://zirric.knabel.dev/proposals/ZE-025-routines-and-channels/).

The design follows [Bubble Tea](https://github.com/charmbracelet/bubbletea) where Bubble Tea is right, and departs from it where Zirric has a better tool. The largest departure is the governing rule: **effects are values.**

An update never does anything. It returns a `tui.Next` holding the new model and a list of `tui.Effect` values, and the loop performs them. This has two consequences:

- Every step of a program is comparable with `==`.
- Every program can be replayed in a test without a terminal, a timer or a routine.

No language changes are proposed.

## Motivation

Since ZE-025, a program can wait on standard input and a timer at the same time. Its spinner example shows how far that gets: it reads single bytes and prints a new line per frame. Three host facilities are still missing, and without them a real interactive program is impossible, not just inconvenient:

1. **No raw mode.** Input arrives only after enter, echoed by the terminal. A key press cannot be a command.
2. **No key decoding.** An arrow key arrives as the three bytes `ESC [ A`, split across reads at the host's whim. Every program would parse escape sequences on its own, and get it wrong in a different way.
3. **No size.** There is no way to ask how wide the terminal is, or to hear that it changed, so nothing can be laid out or truncated.

These three need the host, and so belong in `os`. Beyond them, every TUI would write the same `co.select` loop by hand:

- read keys in a routine;
- run jobs in routines;
- arm timers;
- redraw without flicker;
- restore the terminal on the way out.

Worse, a text input written for one program's loop cannot be dropped into another's. Components only compose over a loop they share.

With this proposal, a counter is a complete program:

```zirric
mod code.example.counter

import fmt
import os
import terminal { Key }
import tui

// Handles one message. Only keys matter here; everything else keeps the model.
fn update(count: Int, msg) -> tui.Next {
	switch msg {
	case is Key:
		return switch msg.name {
		case "up":
			tui.keep(count + 1)
		case "down":
			tui.keep(count - 1)
		case "q":
			tui.Next(count, [tui.Quit()])
		case "ctrl+c":
			tui.Next(count, [tui.Quit()])
		case _:
			tui.keep(count)
		}
	}
	return tui.keep(count)
}

fn view(count: Int) -> String {
	return "Count: " + fmt.sprint(count) + "\n↑/↓ to change, q to quit"
}

const app = tui.Program(tui.keep(0), update, view, [])
tui.run(app, os.terminal(), os.timer())
```

And its test needs no terminal:

```zirric
@tests.Test()
fn testUpTwiceThenQuit() -> Result {
	const trace = tui.replay(counter.app, terminal.Size(40, 5), [
		terminal.key("up"),
		terminal.key("up"),
		terminal.key("q")
	])
	return assert.all([
		assert.equal(2, trace.model),
		assert.isTrue(trace.quit)
	])
}
```

## Proposed Solution

| Module                                          | Where               | Kind                   | Contents                                                                                                                         |
| ----------------------------------------------- | ------------------- | ---------------------- | -------------------------------------------------------------------------------------------------------------------------------- |
| `terminal`                                      | stdlib              | vocabulary, capability | `Terminal` value, `Event` union (`Key`, `Paste`, `Mouse`, `Resize`), `Size`, `Mode`, `Palette`, `HasTerminal`, a scripted double |
| `os`                                            | stdlib              | host                   | new: `terminal() -> Result`                                                                                                      |
| `tui`                                           | stdlib              | loop                   | `Program`, `Next`, `Effect` union, `Ticked`, `InputEnded`, `run`, `replay`, `Trace`                                              |
| `tui.style`                                     | stdlib              | pure                   | colors and text attributes as values; `paint`, `fit`, `plain`                                                                    |
| `tui.layout`                                    | stdlib              | pure                   | measuring and arranging blocks of text                                                                                           |
| `code.knabel.dev.zirric_lang.widgets.spinner`   | first-party package | component              | reference component that uses effects                                                                                            |
| `code.knabel.dev.zirric_lang.widgets.textinput` | first-party package | component              | reference component that does not                                                                                                |

This proposal replaces the draft `term`, `ui` and `colors` packages. Where each piece lives, and why, is argued under Alternatives Considered.

### A program is data

```zirric
data Program {
	start: Next
	update: fn(Any, Any) -> Next
	view: fn(Any) -> String
	modes: [terminal.Mode]
}
```

| Field    | Meaning                                                                    |
| -------- | -------------------------------------------------------------------------- |
| `start`  | The initial model, and the effects to perform before the first message.    |
| `update` | Receives the current model and one message, and returns what happens next. |
| `view`   | Renders a model as text.                                                   |
| `modes`  | Asks the terminal for full screen, mouse tracking or bracketed paste.      |

A model is any value. It is usually a `data` type, and often a `union`: a program that is loading, ready or failed is most honestly modelled as three members. `update` then begins with a `switch` over the model.

A message is any value, from one of three sources:

- the terminal sends `terminal.Event` members;
- timers send `tui.Ticked`;
- `Call` and `Stream` effects send whatever their tasks produce;
- the loop sends `tui.InputEnded()` once, when standard input ends.

`update` tells them apart with `switch` and `case is`, as it would any other union.

**`update` and `view` never wait.** They are ordinary functions without switch points: all waiting happens in the loop and in the routines effects start. This is a convention, not a check. An update that reads a file still works, but it holds up the frame, and it cannot be replayed.

### Next is the whole answer

```zirric
data Next {
	model
	effects: [Effect]
}

// Next(model, []): the common case of an update with nothing to do.
fn keep(model) -> Next
```

Zirric has no tuples and no multiple returns, and needs neither: an update's answer is one value with two fields. Because `==` compares type and fields, `tui.Next(0, [tui.Quit()]) == tui.Next(0, [tui.Quit()])` holds, so a test can compare a whole step at once.

### Effects are values

```zirric
union Effect {
	data Quit
	data After { delay: time.Duration, tag }
	data Call { task: fn() -> Any }
	data Stream { body: fn(co.Channel) -> Any }
	data Print { text: String }
}

data Ticked { tag }

// Sent once when standard input ends, for example when it was a pipe.
data InputEnded
```

| Effect              | What the loop does                                                                                                           |
| ------------------- | ---------------------------------------------------------------------------------------------------------------------------- |
| `Quit()`            | Draws the final frame, cancels every routine the program started, restores the terminal, and returns `Ok(model)` from `run`. |
| `After(delay, tag)` | Delivers `Ticked(tag)` once `delay` has passed on the program's `co.Timer`.                                                  |
| `Call(task)`        | Runs `task` in a routine and delivers its return value as a message.                                                         |
| `Stream(body)`      | Runs `body` in a routine, as `co.produce` does, and delivers every value it sends as a message.                              |
| `Print(text)`       | Writes `text` above an inline program, where it scrolls away with the terminal's history.                                    |

`After` fires once. Something that repeats, such as a spinner, schedules the next `After` when it handles the current `Ticked`. A component that stops caring simply stops asking. There are no subscriptions to register, or to forget to cancel.

`Call` is for work with one answer: reading a file, asking a server. The task should return a message of the program's own type, so `update` knows what arrived:

```zirric
data Loaded { result: Result }

const load = tui.Call(fn() { return Loaded(fs.readString(fsys, path)) })
```

`Stream` is for work with many answers, such as following a log or reporting progress. Its body receives a channel of its own, and every value sent into it becomes a message:

```zirric
data Progress { done: Int }

const copying = tui.Stream(fn(ch) {
	var done = 0
	for path <- paths {
		backUp(fsys, path)
		done = done + 1
		co.send(ch, Progress(done))
	}
})
```

`Call` is a `Stream` that sends once, and both are kept. A `Call`'s task is `fn() -> Any`, so a test gets its answer with one call, `effect.task()`, as the tests in A Complete Program do. Collecting a `Stream` takes a `co.scope` (see Replay). Folding `Call` into `Stream` would push every one-shot task's test through a scope, to save one union member and one `case`.

The capabilities a task needs (`fsys` here) are captured from where the program was built. The program never calls `os`; the entry point does, and a test passes `fs.memory()` instead.

### The terminal is a capability

```zirric
union Event {
	data Key { name: String, text: String }
	data Paste { text: String }
	data Mouse { button: String, x: Int, y: Int }
	data Resize { width: Int, height: Int }
}

data Size { width: Int, height: Int }

union Mode {
	data FullScreen
	data MouseTracking
	data BracketedPaste
}

// What styling reaches the screen, from least to most.
union Palette {
	data Plain       // no escape sequences at all
	data Monochrome  // text attributes, no colors
	data Ansi16
	data Ansi256
	data TrueColor
}

data Terminal {
	enter: fn([Mode]) -> Result
	leave: fn() -> Void
	size: fn() -> Size
	next: fn() -> Event?
	write: fn(String) -> Void
	palette: fn() -> Palette
}
```

`Terminal` follows `fs.FileSystem` and `co.Timer`:

- the primitives go in the fields;
- conveniences go in module functions;
- the real one comes only from `os`;
- a double ships in the library.

`os.terminal()` returns a `Result`, because standard input or output may not be a terminal at all (a pipe, a CI log). That is an expected failure, not a bug.

The real terminal reads input on its own host stream, like `os.stdin()`, and decodes it into events, including `Resize` when the window changes.

`palette` reports what styling reaches the screen. It is a union rather than a `Bool`, because the answer has two independent parts:

- **Depth.** A terminal shows 16 colors, 256, or 24-bit color. `style.Color` can express all three, and a color the terminal cannot show should become the nearest one it can, not render wrong.
- **Attributes without color.** `NO_COLOR` asks programs not to add color. Bold, underline and reverse video are still welcome, and a TUI needs them for its cursor and focus markers. A terminal that understands no escape sequences at all (`TERM=dumb`) is a different case.

The real terminal answers from the host, in this order:

| Host says                             | Palette                                                          |
| ------------------------------------- | ---------------------------------------------------------------- |
| `TERM=dumb`                           | `Plain()`                                                        |
| `FORCE_COLOR=0`                       | `Monochrome()`                                                   |
| `FORCE_COLOR=1`                       | `Ansi16()`                                                       |
| `FORCE_COLOR=2`                       | `Ansi256()`                                                      |
| `FORCE_COLOR=3`                       | `TrueColor()`                                                    |
| `CLICOLOR_FORCE` set and not empty    | at least `Ansi16()`; the rows below `NO_COLOR` decide above that |
| `NO_COLOR` set and not empty          | `Monochrome()`                                                   |
| `COLORTERM` is `truecolor` or `24bit` | `TrueColor()`                                                    |
| `TERM` mentions `256color`            | `Ansi256()`                                                      |
| otherwise                             | `Ansi16()`                                                       |

Detection from `TERM` and `COLORTERM` is a best guess, and it goes wrong over some SSH sessions and in multiplexers. So a user can override it:

- **`FORCE_COLOR`** follows the convention of `supports-color` and `chalk`, whose four levels map onto `Palette` directly. `0` declines color, not escape sequences, so it gives `Monochrome()`. Values other than `0` to `3` are ignored.
- **`CLICOLOR_FORCE`**, the BSD and Go spelling, only means "force on", with no depth. It guarantees at least `Ansi16()`, and lets detection pick a deeper palette.

Both overrides rank above `NO_COLOR`. `NO_COLOR` is usually set once for a whole session, while a forced palette is usually set for one invocation, and the more specific setting wins. Both rank below `TERM=dumb`, which is about whether the terminal understands escape sequences at all, not about color.

The terminal only reports; it never changes what is written to it. `write` passes every byte through, and `run` decides what to write (see Drawing).

Following ZE-025, **the module decides where a routine gives way, not the value behind it.** `terminal.next(t)` and `terminal.write(t, text)` are switch points whatever terminal `t` is, just as `io.read` is for any reader. A scripted terminal in a test therefore interleaves at the same points as the real one.

A key is identified by one canonical `name`, which is what `switch` matches:

| Kind      | Names                                                                                                               |
| --------- | ------------------------------------------------------------------------------------------------------------------- |
| Printable | the character itself: `"a"`, `"A"`, `"7"`, `"?"`; the space bar is `"space"`                                        |
| Editing   | `"enter"`, `"tab"`, `"backspace"`, `"delete"`, `"esc"`, `"insert"`                                                  |
| Movement  | `"up"`, `"down"`, `"left"`, `"right"`, `"home"`, `"end"`, `"pgup"`, `"pgdown"`                                      |
| Function  | `"f1"` … `"f12"`                                                                                                    |
| Modified  | modifiers in the fixed order `ctrl+`, `alt+`, `shift+`: `"ctrl+c"`, `"alt+enter"`, `"shift+tab"`, `"ctrl+alt+left"` |

`text` is what the key would insert, and `""` for anything that inserts nothing. A text input appends `key.text` and never needs to know the name of every printable key. An uppercase letter is `"A"`, not `"shift+a"`, because that is what the user typed.

### Rendering is a string

`view` returns a `String`: lines separated by `"\n"`, possibly carrying the escape sequences `tui.style` produces. Strings already compose with `+`, `strings`, `fmt` and `for` expressions, and a test can compare them. `tui.layout` measures and arranges strings, and `tui.style.plain` strips styling so a test can compare the text alone.

```zirric
const title = [style.Bold(), style.Fg(style.cyan)]

fn header(text: String, width: Int) -> String {
	return layout.pad(style.paint(text, title), width, layout.Center())
}
```

A style is an array of `style.Look` values, not a `data` type with a field per attribute. Positional construction of eight booleans and two colors would be unreadable. An array names only what it sets, can be reused as a `const`, and is extended one look at a time with `append`: `append(title, style.Underline())`.

### Components are modules

There is no component attribute and no component type. By convention, a component is a module with a `data` type for its state and these functions:

| Function         | Signature                                                       | Required        |
| ---------------- | --------------------------------------------------------------- | --------------- |
| `new`            | `(…) -> T`                                                      | yes             |
| `update`         | `(T, Any) -> T`, or `(T, Any) -> tui.Next` when it has effects  | yes             |
| `view`           | `(T) -> String`                                                 | yes             |
| starting effects | `(T) -> tui.Effect`, named for what they start (`spinner.tick`) | when it has any |

A parent stores the component's state in its own model, forwards messages to its `update` and places its `view`. Nothing is registered, and a reader can follow every message by reading the parent's `update`.

## Detailed Design

### The loop

`tui.run(program, term, timer)` owns the terminal for the duration of the program:

```zirric
fn run(program: Program, term: terminal.Terminal!, timer: co.Timer) -> Result
```

`term` is the `Result` that `os.terminal()` returns, the way `fs.withFile` takes the result of `fs.open`, so the entry point needs no `switch` of its own. An `Err` is returned unchanged.

1. Enter the terminal with `program.modes`. Raw mode and a hidden cursor are always on. An `Err` from `enter` is returned.
2. Open a `co.scope`, which owns every routine the program starts. Start the input routine with `terminal.events`.
3. Take `program.start` as the current step and perform its effects.
4. Deliver `terminal.Resize` with the current size as the first message. Every program learns its size the same way it learns it later.
5. Until the program ends, repeat:
   1. Call `update(model, message)`. Its result must be a `Next`; anything else is a bug in the program, and the loop panics with a message naming `update`.
   2. Draw `view(model)`.
   3. Perform the step's effects in order. `After`, `Call` and `Stream` each spawn a routine into the scope that sends its messages into the loop's inbox.
   4. Wait with `co.select([input, inbox])` for the next message. Once input has ended, wait on the inbox alone.
6. Cancel the scope, draw the final frame, leave the terminal, and return `Ok(model)`.

The program ends when a `Quit` is performed, or when input has ended and no routine the program started is still running (see When input ends).

**Input comes first.** `select` takes the first ready channel in list order, so a key waiting alongside a task result is handled first. The user is never kept waiting behind work they may be about to cancel. Within the inbox, messages arrive in the order their routines sent them.

**The loop needs nothing beyond `co`.** In outline, leaving out drawing and `Print`:

```zirric
// Sent by every routine the loop starts, after its last message. Never reaches update.
data _Finished

fn _loop(s: co.Scope, program: Program, t: terminal.Terminal, timer: co.Timer) -> Result {
	const inbox = co.channel(0)
	var sources = [terminal.events(s, t), inbox]
	var model = program.start.model
	var running = 0

	// Starts a routine the loop keeps count of. One routine runs at a time, so a plain var is safe.
	const start = fn(body) {
		running = running + 1
		co.spawn(s, fn() {
			body()
			running = running - 1
			co.send(inbox, _Finished())
			return Ok(void)
		})
	}

	// One step: update, draw, perform. True once the program has quit.
	const handle = fn(message) {
		const next = _step(program, model, message)
		model = next.model
		_draw(t, program.view(model))
		return _perform(s, start, inbox, timer, next.effects)
	}

	const size = terminal.size(t)
	var quitting = _perform(s, start, inbox, timer, program.start.effects)
	if !quitting {
		quitting = handle(terminal.Resize(size.width, size.height))
	}
	for !quitting {
		const selected = co.select(sources)
		switch selected {
		case is co.Closed:
			// Only input closes. A closed channel is always ready, so stop selecting on it.
			sources = [inbox]
			quitting = handle(InputEnded()) || running == 0
		case is co.Received:
			quitting = if selected.value is _Finished {
				len(sources) == 1 && running == 0
			} else {
				handle(selected.value)
			}
		}
	}
	co.cancel(s)
	return Ok(model)
}

fn _perform(s: co.Scope, start: Func, inbox: co.Channel, timer: co.Timer, effects: [Effect]) -> Bool {
	var quitting = false
	for effect <- effects {
		switch effect {
		case is Quit:
			quitting = true
		case is After:
			start(fn() {
				co.sleep(timer, effect.delay)
				co.send(inbox, Ticked(effect.tag))
			})
		case is Call:
			start(fn() { co.send(inbox, effect.task()) })
		case is Stream:
			start(fn() {
				for message <- co.produce(s, effect.body) {
					co.send(inbox, message)
				}
			})
		}
	}
	return quitting
}
```

A routine counts itself out before it sends `_Finished`. So when the loop receives that marker, `running` is already up to date, and no answer can still be on its way.

Each closure captures its own `effect`, a property ZE-025 pins with regression tests.

Because ZE-025 runs one routine at a time, `update` and `view` never race with a task: the model is only ever touched by the loop's own routine. Tasks run whenever the loop waits. A task that reads a file or talks to a server gives way at every switch point, so the spinner keeps turning. A task that computes for a long time without one stalls the screen, as it would stall any other routine. Such a task should be split into steps, or become a `Stream` that reports as it goes.

### When input ends

Standard input ends when it was a pipe, a file or a heredoc: a smoke test, a CI run, `prog < script`. The loop then does three things:

1. **It stops selecting on input.** `select` treats a closed channel as always ready. Left in the list, a closed input would outrank an inbox with an answer waiting, and that answer would be dropped. Found in the implementation: a program whose start effect was a `Call` returned without the `Call`'s answer when its scripted input was empty.
2. **It delivers `InputEnded()` once.** The program decides what that means. A program with nothing left to do may `Quit()` at once; a viewer may keep showing its last frame; most programs ignore the message.
3. **It keeps running until the program's work is done.** Once input has ended, the program ends as soon as no routine it started is still running, even without a `Quit`. Answers that are still on their way are delivered, and then `run` returns.

The rule for most programs is therefore **finish your work, then stop**. The todo picker, given an empty pipe, still reads its file. It shows the list, lets its last spinner tick lapse, and prints the first item. The counter, given `up up` with no `q`, returns `Ok(2)`.

A program that re-arms an `After` forever, or follows a `Stream` that never ends, keeps running after input ends. That is what it would do at a terminal whose user never quits. A program for which that is wrong handles `InputEnded()`.

If every routine is blocked and nothing can wake the loop, ZE-025's deadlock detection panics with the blocked routines named, and the host restores the terminal as for any panic.

### Quitting and cancelling

`Quit` cancels the program's scope. By ZE-025's rules:

- The input routine and pending `After`s stop at once.
- A byte already on its way stays in the host stream.
- A `Call` in the middle of a write finishes the write.

Quitting therefore never waits on a server, and never leaves a half-issued write behind.

Effects listed after a `Quit` in the same step are still performed, but routines they start are cancelled immediately. A program that needs a task to finish before it exits waits for its result message, and only then returns `Quit()`.

`run` leaves the terminal whenever the program ends, and on every `Err`. A `panic` cannot be caught in Zirric, so the host restores the terminal before it prints a panic and exits. This is a requirement on the implementation of `os.terminal()`, not something Zirric code does.

`ctrl+c` is delivered as `terminal.key("ctrl+c")`, like any other key, and does not quit on its own. Raw mode turns it into input, and a program decides what it means: cancel a dialog, clear a field. `run` does not guess.

### Replay

```zirric
data Trace {
	model
	frames: [String]
	effects: [Effect]
	quit: Bool
}

fn replay(program: Program, size: terminal.Size, messages: [Any]) -> Trace
```

`replay` runs the same steps as `run`, in the same order: `start`, then `Resize(size)`, then each message. It records three things:

- the frame drawn after every step;
- every effect produced;
- whether a `Quit` was among them.

Messages after a `Quit` are ignored.

**Replay never performs an effect.** It starts no routine and needs no timer, so a replay is a pure function of its arguments.

- A `Call` is recorded, not called. A test that wants its result calls `effect.task()` itself, with whatever doubles it built the program with, and passes the result on as a message.
- An `After` is recorded, not waited for. A test that wants a tick passes a `tui.Ticked` it made.
- A `Stream` is recorded, not run. A test that wants its messages collects them with the tools ZE-025 already gives it:

```zirric
const messages = co.scope(fn(s) {
	return for message <- co.produce(s, effect.body) { message }
})
```

`terminal.key(name)` builds the `Key` a terminal would send for a name:

- `terminal.key("a") == terminal.Key("a", "a")`
- `terminal.key("down") == terminal.Key("down", "")`

`terminal.typed(text)` builds one key per character, so a test reads like the keystrokes it stands for.

### Running for real in a test

`replay` covers a program's logic. To test `run` itself, or a program end to end, `terminal.scripted` provides a terminal of a fixed size that hands out the given events and records what is written to it:

```zirric
@tests.Test()
fn testCounterEndToEnd() -> Result {
	const script = terminal.scripted(terminal.Size(40, 5), [terminal.key("up"), terminal.key("q")])
	return assert.equal(Ok(1), tui.run(counter.app, Ok(script.terminal), co.neverTimer()))
}
```

The same double covers the piped case. With no events, input ends at once, and the picker still finishes loading. `immediateTimer` lets the spinner's pending tick lapse, so the program ends on its own:

```zirric
@tests.Test()
fn testEmptyPipeStillLoads() -> Result {
	const fsys = fs.memory()
	fs.writeString(fsys, "todo.txt", "milk\neggs\n")
	const script = terminal.scripted(terminal.Size(40, 10), [])
	const finished = tui.run(todos.program(fsys, "todo.txt"), Ok(script.terminal), co.immediateTimer())
	return assert.equal(Ok(todos.Ready(["milk", "eggs"], 0)), finished)
}
```

The scripted terminal's events interleave with task results wherever the scheduler reaches them. A test of this kind should not depend on a key arriving before or after a `Call`'s answer. Ordering is exactly what `replay` puts in the test's hands.

### Drawing

The loop draws line by line, and a line equal to the one already on screen is not rewritten. Lines are cut, never wrapped, at the terminal's width as `tui.layout.width` measures it. The loop therefore always knows how many rows a frame occupies.

| Mode             | Where the frame goes                                       | On exit                                            |
| ---------------- | ---------------------------------------------------------- | -------------------------------------------------- |
| inline (default) | from the cursor down, growing and shrinking with the frame | the final frame stays; the shell prompt follows it |
| `FullScreen()`   | the alternate screen, cut at the terminal's height         | the previous screen is restored                    |

`Print` writes above an inline frame. It is dropped in full-screen mode, where there is no history to write into.

`run` passes each frame through `tui.style.fit` with `terminal.palette(t)` before drawing it. A program on a 256-color terminal gets its `Rgb` colors mapped to the nearest index, and a program under `NO_COLOR` keeps its bold cursor but loses its colors. The decision is made once per frame, in one visible place. `view` never has to ask, and `write` never has to guess.

Every frame is written with a single `terminal.write`, so it reaches the screen whole. `view` runs once per message, and line diffing is the only saving; frames are not coalesced.

There is nothing to coalesce. Every message source is an unbuffered channel: the input and every `Stream` come from `co.produce`, the inbox is `co.channel(0)`, and `Call` and `After` send once. So the inbox holds at most one value per running routine, never a backlog.

The realistic bursts are small:

- three spinners ticking draw three frames instead of one;
- a held key repeats about 30 times a second;
- a paste is already one `Paste` event, not one event per key.

Measured in the implementation over 20 000 messages, the loop costs about 13 µs per message. Drawing is about 5% of that: a fully changed line costs about 0.6 µs more than an unchanged one. Coalescing would have to skip `view` as well as the write to pay for itself.

### Width

`tui.layout.width` counts terminal cells:

- escape sequences count zero;
- most characters count one;
- wide characters (CJK, most emoji) count two.

This needs the host's Unicode tables, so it is an `extern` with a Zirric-facing function over it, like `strings.count`. Neither `len` (bytes) nor `strings.count` (code points) is the width of text on a screen.

### Composition with the language

| Feature                     | Interaction                                                                                                                       |
| --------------------------- | --------------------------------------------------------------------------------------------------------------------------------- |
| `data`, `union`             | Models, messages and effects are ordinary values. Unions make phases explicit.                                                    |
| `switch` / `is`             | The only dispatch mechanism. `case is Key:` narrows, so `msg.name` is checked.                                                    |
| `==`                        | Steps, effects (except `Call` and `Stream`) and keys compare by value; tests rely on it.                                          |
| `co`                        | The loop is a scope; effects are routines; input and results are channels. No new rules.                                          |
| attributes                  | None required. `HasTerminal` exists for code that wants the capability from an environment.                                       |
| `for` expressions           | Build lists of lines; `continue` filters; collect a `Stream` in tests.                                                            |
| `?.` / `!.`                 | Unaffected. Tasks can use `!.` inside a function returning a result.                                                              |
| static checks               | Hints on `Program` document intent. The checker does not look inside function-typed hints yet, so they cannot raise false alarms. |
| formatter, LSP, tree-sitter | No changes.                                                                                                                       |

`Call` and `Stream` hold functions, and functions compare by identity. Tests check them with `is tui.Call` or `is tui.Stream`, and by running them.

### Deliberately not

- **No parallelism.** Inherited from ZE-025, and relied on: the model has one owner.
- **No layout engine.** `tui.layout` joins and pads strings; it does not solve constraints.
- **No focus manager, key-binding registry or command palette.** They are components or patterns, and belong in packages.
- **No global quit key.** `ctrl+c` is a key.
- **No frame coalescing.** See Drawing.
- **No subscriptions.** Repetition is an `After` scheduled again. A long-lived source is a `Stream`.
- **No view tree.** `view` returns a string.
- **No components in the standard library.** See Alternatives Considered.

## Changes to the Standard Library

All additions. Nothing existing changes.

### `os`

```zirric
// Returns the terminal attached to standard input and output, or an Err when either is not a terminal.
extern fn terminal() -> Result
```

### `terminal`

Vocabulary and capability, as above, plus:

```zirric
// Provides the terminal, for code that takes its capabilities from an environment.
attr HasTerminal {
	terminal(self: @HasTerminal) -> Terminal
}

fn enter(t: Terminal, modes: [Mode]) -> Result
fn leave(t: Terminal) -> Void
fn size(t: Terminal) -> Size
// What styling reaches the screen.
fn palette(t: Terminal) -> Palette
// The next event, or None() once input has ended. A switch point.
fn next(t: Terminal) -> Event?
// Writes text as one piece. A switch point.
fn write(t: Terminal, text: String) -> Void
// Every event, in a channel that closes when input ends.
fn events(s: co.Scope, t: Terminal) -> co.Channel

// The Key a terminal sends for a canonical name.
fn key(name: String) -> Key
// One Key per character of text.
fn typed(text: String) -> [Key]

// A terminal of a fixed size that hands out the given events, then ends its input,
// and records everything written to it. Its palette is TrueColor(), so its output keeps styles as painted.
fn scripted(size: Size, events: [Event]) -> Script

data Script {
	terminal: Terminal
	output: fn() -> String
}
```

### `tui`

`Program`, `Next`, `Effect` with `Quit`, `After`, `Call`, `Stream` and `Print`, `Ticked`, `InputEnded`, `Trace`, and:

```zirric
fn keep(model) -> Next
fn run(program: Program, term: terminal.Terminal!, timer: co.Timer) -> Result
fn replay(program: Program, size: terminal.Size, messages: [Any]) -> Trace
```

### `tui.style`

```zirric
union Color {
	data Ansi { index: Int }                        // 0–255
	data Rgb { red: Int, green: Int, blue: Int }    // 0–255 each
}

const black = Ansi(0)
const red = Ansi(1)
const green = Ansi(2)
const yellow = Ansi(3)
const blue = Ansi(4)
const magenta = Ansi(5)
const cyan = Ansi(6)
const white = Ansi(7)
const gray = Ansi(8)

union Look {
	data Fg { color: Color }
	data Bg { color: Color }
	data Bold
	data Faint
	data Italic
	data Underline
	data Reverse
}

// text with every look applied, reset at each line end so styles never leak.
fn paint(text: String, looks: [Look]) -> String
// text with every style sequence rewritten to what palette can show.
fn fit(text: String, palette: terminal.Palette) -> String
// text with every style sequence removed: fit(text, terminal.Plain()).
fn plain(text: String) -> String
```

`fit` rewrites every SGR sequence (`ESC [ … m`) in `text`, which covers everything `paint` emits:

| Palette        | Colors (`Fg`, `Bg`)                                                  | Attributes |
| -------------- | -------------------------------------------------------------------- | ---------- |
| `Plain()`      | removed                                                              | removed    |
| `Monochrome()` | removed                                                              | kept       |
| `Ansi16()`     | `Rgb` and `Ansi` above 15 become the nearest of `Ansi(0)`–`Ansi(15)` | kept       |
| `Ansi256()`    | `Rgb` becomes the nearest of `Ansi(16)`–`Ansi(255)`                  | kept       |
| `TrueColor()`  | unchanged                                                            | kept       |

"Nearest" is by distance in RGB, using the xterm default values for each index. `Ansi256` maps only into indexes 16–255: they have fixed values, while 0–15 follow the user's theme, so their real color is unknown. A view should not carry other escape sequences, and `fit` leaves any it finds alone.

`run` decides what styling is emitted, from `terminal.palette`. `paint` does not, so a view is the same string in a test and on a screen. `replay` keeps styles as painted. `fit` is a pure function, so each palette is tested with `assert.equal` on strings, without a terminal. `plain` exists for tests, which compare text far more often than they compare styles.

`tui.style` imports `terminal` for `Palette`. `terminal` imports nothing from `tui`.

### `tui.layout`

```zirric
union Align {
	data Start
	data Center
	data End
}

fn width(text: String) -> Int                    // cells of the widest line
fn height(text: String) -> Int                   // number of lines
fn pad(text: String, width: Int, align: Align) -> String
fn truncate(text: String, width: Int) -> String  // cut with "…"
fn row(blocks: [String], gap: Int) -> String     // side by side, top-aligned
fn column(blocks: [String]) -> String            // one below the other
fn box(text: String) -> String                   // a rounded border around text
```

## The Components Package

Components ship in a first-party package outside the standard library, `code.knabel.dev.zirric_lang.widgets`. This proposal specifies only its first two components. Their job is to show that the convention holds, both with effects and without. Further components (lists, viewports, tables, progress bars) are the package's business, and need no proposal.

### `code.knabel.dev.zirric_lang.widgets.spinner`

```zirric
data Spinner {
	frames: [String]
	index: Int
	interval: time.Duration
	tag
}

fn new(tag) -> Spinner
fn tick(s: Spinner) -> tui.Effect {
	return tui.After(s.interval, s.tag)
}
fn update(s: Spinner, msg) -> tui.Next {
	if msg is tui.Ticked && msg.tag == s.tag {
		const moved = Spinner(s.frames, (s.index + 1) % len(s.frames), s.interval, s.tag)
		return tui.Next(moved, [tick(moved)])
	}
	return tui.keep(s)
}
fn view(s: Spinner) -> String {
	return s.frames[s.index]
}
```

The `tag` is how two spinners in one program tell their ticks apart. It is any value the parent chooses, compared with `==`.

### `code.knabel.dev.zirric_lang.widgets.textinput`

```zirric
data TextInput {
	value: String
	cursor: Int
	placeholder: String
	focused: Bool
}

fn new(placeholder: String) -> TextInput
fn focus(input: TextInput) -> TextInput
fn blur(input: TextInput) -> TextInput
fn update(input: TextInput, msg) -> TextInput   // no effects, so no Next
fn view(input: TextInput) -> String
```

## A Complete Program

A todo picker. It reads a file while a spinner turns, lets the user move through the lines, and prints the chosen one.

```zirric
mod code.example.todos

import fmt
import fs
import os
import strings
import terminal { Key }
import tui
import tui.layout
import tui.style
import code.knabel.dev.zirric_lang.widgets.spinner

// The message the load task sends back.
data Loaded {
	result: Result
}

// Where the program is. Each phase holds only what it needs.
union Phase {
	data Loading { busy: spinner.Spinner }
	data Ready { items: [String], cursor: Int }
	data Failed { reason }
}

// Builds the program. The filesystem comes in, so tests can pass fs.memory().
fn program(fsys: fs.FileSystem, path: String) -> tui.Program {
	const busy = spinner.new("loading")
	const load = tui.Call(fn() { return Loaded(fs.readString(fsys, path)) })
	return tui.Program(tui.Next(Loading(busy), [load, spinner.tick(busy)]), update, view, [])
}

fn update(model: Phase, msg) -> tui.Next {
	if msg == terminal.key("ctrl+c") {
		return tui.Next(model, [tui.Quit()])
	}
	switch model {
	case is Loading:
		return whileLoading(model, msg)
	case is Ready:
		return whileReady(model, msg)
	}
	switch msg {
	case is Key:
		return tui.Next(model, [tui.Quit()])
	}
	return tui.keep(model)
}

fn whileLoading(model: Loading, msg) -> tui.Next {
	switch msg {
	case is Loaded:
		return tui.keep(fromFile(msg.result))
	case is tui.Ticked:
		const next = spinner.update(model.busy, msg)
		return tui.Next(Loading(next.model), next.effects)
	}
	return tui.keep(model)
}

fn fromFile(result: Result) -> Phase {
	switch result {
	case is Err:
		return Failed(result.reason)
	}
	const items = for line <- strings.split(result.value, "\n") {
		if line == "" { continue } else { line }
	}
	return Ready(items, 0)
}

fn whileReady(model: Ready, msg) -> tui.Next {
	switch msg {
	case is Key:
		return switch msg.name {
		case "up":
			tui.keep(move(model, -1))
		case "down":
			tui.keep(move(model, 1))
		case "enter":
			tui.Next(model, [tui.Quit()])
		case "q":
			tui.Next(model, [tui.Quit()])
		case _:
			tui.keep(model)
		}
	}
	return tui.keep(model)
}

fn move(ready: Ready, by: Int) -> Ready {
	const wanted = ready.cursor + by
	const last = len(ready.items) - 1
	const cursor = if wanted < 0 { 0 } else if wanted > last { last } else { wanted }
	return Ready(ready.items, cursor)
}

fn view(model: Phase) -> String {
	return switch model {
	case is Loading:
		spinner.view(model.busy) + " Reading todos…"
	case is Ready:
		viewReady(model)
	case _:
		style.paint("Could not read todos: " + fmt.sprint(model.reason), [style.Fg(style.red)])
	}
}

fn viewReady(ready: Ready) -> String {
	var lines = []
	var index = 0
	for item <- ready.items {
		const line = if index == ready.cursor {
			style.paint("> " + item, [style.Bold(), style.Fg(style.cyan)])
		} else {
			"  " + item
		}
		lines = append(lines, line)
		index = index + 1
	}
	return layout.column(lines)
}

// Entry point: the only place that reaches for os.
const finished = tui.run(program(os.fs(), "todo.txt"), os.terminal(), os.timer())
switch finished {
case is Err:
	fmt.fprintln(finished.reason, os.stderr())
	os.exit(1)
case is Ok:
	const last = finished.value
	if last is Ready {
		fmt.fprintln(last.items[last.cursor], os.stdout())
	}
}
```

And its tests:

```zirric
mod code.example.todos._t

import fs
import terminal
import tests
import tests.assert
import tui
import tui.style
import code.example.todos

const size = terminal.Size(40, 10)

@tests.Test()
fn testStartsLoadingAndTicking() -> Result {
	const trace = tui.replay(todos.program(fs.memory(), "todo.txt"), size, [])
	return assert.all([
		assert.isTrue(trace.model is todos.Loading),
		assert.isTrue(trace.effects[0] is tui.Call),
		assert.isTrue(trace.effects[1] is tui.After)
	])
}

@tests.Test()
fn testPicksSecondItem() -> Result {
	const fsys = fs.memory()
	fs.writeString(fsys, "todo.txt", "milk\neggs\n")
	const program = todos.program(fsys, "todo.txt")
	// replay performs no effects: run the load here and hand its message in
	const load = tui.replay(program, size, []).effects[0]
	const trace = tui.replay(program, size, [load.task(), terminal.key("down"), terminal.key("enter")])
	return assert.all([
		assert.equal(todos.Ready(["milk", "eggs"], 1), trace.model),
		assert.isTrue(trace.quit),
		assert.equal("  milk\n> eggs", style.plain(trace.frames[len(trace.frames) - 1]))
	])
}

@tests.Test()
fn testMissingFileFails() -> Result {
	const program = todos.program(fs.memory(), "todo.txt")
	const load = tui.replay(program, size, []).effects[0]
	const trace = tui.replay(program, size, [load.task()])
	return assert.isTrue(trace.model is todos.Failed)
}
```

## Compatibility

Purely additive. No syntax, keyword, operator or checker rule changes, and no work for the formatter, language server or tree-sitter grammar. The draft `term`, `ui` and `colors` packages are superseded; nothing in the standard library depends on them.

## Dependencies on Other Proposals

| Proposal                                                                     | Dependency                                                                                                                                                                                                                                                         |
| ---------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| [ZE-008](https://zirric.knabel.dev/proposals/ZE-008-error-handling/)         | `os.terminal()` and `run` report expected failures as `Result`s.                                                                                                                                                                                                   |
| [ZE-010](https://zirric.knabel.dev/proposals/ZE-010-iterable/)               | Tests collect a `Stream` with a `for` expression over a channel.                                                                                                                                                                                                   |
| [ZE-017](https://zirric.knabel.dev/proposals/ZE-017-type-hints/)             | `update` dispatches with `case is`; `Program`'s fields carry function type hints.                                                                                                                                                                                  |
| [ZE-018](https://zirric.knabel.dev/proposals/ZE-018-io-fmt-os/)              | `os` is the only module that reaches the host; `terminal()` joins it.                                                                                                                                                                                              |
| [ZE-022](https://zirric.knabel.dev/proposals/ZE-022-static-checks/)          | Hints on `Program` must only ever report certainties.                                                                                                                                                                                                              |
| [ZE-024](https://zirric.knabel.dev/proposals/ZE-024-qualified-module-names/) | Examples use qualified module paths.                                                                                                                                                                                                                               |
| [ZE-025](https://zirric.knabel.dev/proposals/ZE-025-routines-and-channels/)  | The loop is a `co.scope`; effects are routines; `terminal.next` and `write` are switch points; timers are a `co.Timer`; deadlock detection backs up the end-of-input rule. Nothing beyond ZE-025 as implemented is needed, in particular no non-blocking `select`. |

## Alternatives Considered

### Do nothing: every program writes its own loop

Since ZE-025, a program can write its own `co.select` loop, as ZE-025's spinner example does. That is the strongest form of doing nothing, and it fails in two places:

- Raw mode, key decoding and size need the host, and by the design of ZE-018 only `os` reaches the host. At minimum, `os.terminal()` and the `terminal` module must exist.
- Hand-written loops do not compose. A text input written against one program's inbox and message types cannot be dropped into another program. The loop is the contract components are written against, just as `@io.Writer` is the contract for streams.

### Where each piece lives

The draft `term`, `ui` and `colors` packages split the domain differently. This proposal replaces them, with each piece placed by one question: what breaks if it changes?

- **`terminal` belongs in the standard library.** It is the only way to reach the host, like `fs` and `co.Timer`, and its real implementation lives in `os`.
- **`tui` belongs in the standard library.** It is small, depends only on `terminal`, `co` and `time`, and is the shared contract that makes packages composable. Two competing loops would split the ecosystem, and a loop that changes breaks every component at once. The standard library is where such a contract earns stability.
- **`tui.style` and `tui.layout` belong in the standard library, next to `tui`.** They are pure and small, and they are coupled to the loop: `layout.width` must skip exactly the escape sequences `style.paint` emits, and the loop cuts lines by that width. As a separate package (`colors`), that agreement would be an accident rather than a guarantee.
- **Components do not belong in the standard library.** They grow, churn and carry taste. The standard library is meant to be basic, and "which list widget" is not a basic question. A first-party package can move quickly, and third-party components compete on equal terms, because they all target the same `tui` contract.

### A program as an attribute on the model type

`@tui.App(update, view)` on `data Model` is closest to Bubble Tea's `Model` interface. It is rejected because a program is one value, not an open set of types, and nothing needs to discover it by reflection. By the standard library's own order, a `data` value is cheaper than an attribute. An attribute would also force the model to be a `data` type, when a `union` is often the better model.

### Commands as functions

In Bubble Tea, `tea.Cmd` is a function (`fn() -> Any`) that the runtime runs later. Making that the only kind of effect is rejected: a function cannot be compared, printed or inspected, so a test could not see that an update asked to quit. `Call` and `Stream` keep that flexibility for the two cases that need it, and ZE-025 is what now runs them.

### Letting update spawn routines itself

`update` could take a `co.Scope` and start its own routines. This is rejected because updates would stop being replayable, the model would gain a second writer, and every test would need a scope and a timer. Effects keep that power in the loop.

### Returning the model and effects separately

Effects could come from a second function `effects(model)`, or be stored in the model. This is rejected because it splits one decision across two places, and effects stored in the model must be cleared by hand after they run.

### Returning either a model or a `Next`

Letting `update` return a bare model would spare the common case its `tui.keep`. This is rejected because `update` would then return two shapes, the loop would have to guess which one it got, and a model that happens to be a `Next` would be misread. One return shape, no ambiguity.

### Lowercase helpers for effects and looks

Helpers such as `tui.quit()` and `style.bold()` beside `tui.Quit()` and `style.Bold()` are rejected. A field-less member is already constructed with a call, so the helpers would only be a second spelling of the same thing. `tui.keep` stays because it is not a spelling: it supplies the empty effect list.

### An immediate-mode or widget-tree API

ncurses and tview work with a draw call per cell or a tree of widgets. This is rejected because it hides the state in the widgets, and a test must drive a fake screen to see anything.

### A view tree or cell buffer

A tree or buffer, like Elm's `Html` or Ratatui's `Buffer`, is stronger for layout, since the renderer knows the structure. It is rejected for now: a string is what every other module already produces, and a tree brings a layout engine with it. A later proposal can add one beside strings.

### A `Style` data type with one field per attribute

This is Lip Gloss's `Style`. It is rejected because, without named construction ([ZE-003](https://zirric.knabel.dev/proposals/ZE-003-named-data-construction/), rejected), a ten-field positional constructor is unreadable. An array of `Look` values names only what it sets.

### Coalescing frames with a non-blocking receive

Draining every ready message before drawing would need a `select` that does not block, which ZE-025 leaves for later. This is rejected because the addition would buy almost nothing here: unbuffered channels leave no backlog to drain, and drawing is about 5% of a step (see Drawing).

### At the end of input, quitting or draining

Three other answers to the end of input were considered:

- **Quit at once.** This was the first implementation. It drops every answer still on its way, so a TUI fed from a pipe exits before its first `Call` returns.
- **Drain the inbox with a non-blocking receive, then quit.** This catches an answer already waiting to be sent. It still drops one that is on its way, such as a `Call` in the middle of a network read. It would also make the proposal depend on a ZE-025 addition, to fix only part of the problem.
- **Wait on the inbox alone, and rely on the program to quit.** A program that ignores the end of input, which is most programs, would wait forever once its work is done, or die of ZE-025's deadlock panic.

Delivering `InputEnded()` and ending when no routine is running covers every case. It needs nothing but a counter, and each program stays free to decide otherwise.

### Color support as a `Bool`

A first implementation gave `Terminal` a field `colors: fn() -> Bool`, and `run` stripped every frame with `plain` when it was `false`. It is simple, and it is enough for a terminal that has full color or none. It is rejected because it cannot express the two cases in between:

- A 256-color terminal receiving an `Rgb` either shows it wrong, or loses all color.
- A `NO_COLOR` user loses bold and reverse video along with color, when only color was declined.

A union costs `fit` the work of parsing style sequences rather than only deleting them. It only has to parse the sequences `paint` itself emits, a closed set owned by the same module.

### A terminal that strips color on write

The real terminal's `write` could quietly remove escape sequences when color is off, and `run` would never need to know. This is rejected because `write` would then change what it is given, depending on a setting nobody at the call site can see. A test of `run` against a terminal without color would record different bytes than it was handed, and a scripted terminal would have to copy the stripping to stay representative. The terminal reports, and `run` acts in the open.

## Future Directions

- **Handing over the terminal.** Running `$EDITOR` or a pager from a TUI means leaving raw mode and giving standard input to a child process. ZE-025 notes this needs the host stream to be quiesced. An `Exec` effect can be added to `Effect` once a process module exists, without breaking programs.
- **Rebuilding models.** Updating one field of a large `data` model means passing every other field to its constructor again. Unions of small phases keep this in check for now. If it becomes the common complaint about `tui` programs, it deserves a proposal of its own, for the language rather than for this module.

## Acknowledgements

The architecture is [The Elm Architecture](https://guide.elm-lang.org/architecture/), by way of Charm's [Bubble Tea](https://github.com/charmbracelet/bubbletea), whose split into model, update, view and commands this proposal keeps. Elm's commands are also data interpreted by a runtime, but they are opaque; here they are an ordinary union.

Other prior art:

- `tui.style` and `tui.layout` borrow their scope from [Lip Gloss](https://github.com/charmbracelet/lipgloss).
- The component convention comes from [Bubbles](https://github.com/charmbracelet/bubbles).
- `replay` comes from Bubble Tea's `teatest`.
- [Ratatui](https://ratatui.rs) and [Textual](https://textual.textualize.io) informed the view-tree alternative.
