---
title: TUI
description: Interactive terminal programs, where an update returns values and effects are data.
---

# Module `tui`

```zirric
import tui
```

|            |                                                                                                                                                                                                                                                                                                                                                                                                  |
| ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| **Module** | `tui`                                                                                                                                                                                                                                                                                                                                                                                            |
| **Source** | [`tui/module-docs.zirr`](https://code.knabel.dev/zirric-lang/zirric/src/branch/main/tui/module-docs.zirr), [`tui/replay.zirr`](https://code.knabel.dev/zirric-lang/zirric/src/branch/main/tui/replay.zirr), [`tui/run.zirr`](https://code.knabel.dev/zirric-lang/zirric/src/branch/main/tui/run.zirr), [`tui/tui.zirr`](https://code.knabel.dev/zirric-lang/zirric/src/branch/main/tui/tui.zirr) |

> An update never does anything. It says what happens next.

A program has three parts: a model, an `update` that answers one message with the next model, and a `view` that renders the model to a string. This is [the Elm architecture](https://guide.elm-lang.org/architecture/), by way of Charm's [Bubble Tea](https://github.com/charmbracelet/bubbletea), and the loop that drives it is written in plain Zirric on top of the routines and channels of [`co`](/stdlib/co).

What differs is the governing rule: **effects are values.** An update returns a [`Next`](#next) holding the new model and a list of [`Effect`](#effect) values, and the loop performs them. Two things follow. Every step of a program is comparable with `==`. And every program can be replayed in a test without a terminal, a timer or a routine — which is what [`replay`](#replay) does.

```zirric
fn update(count: Int, msg) -> tui.Next {
	switch msg {
	case is terminal.Key:
		return switch msg.name {
		case "up":
			tui.keep(count + 1)
		case "down":
			tui.keep(count - 1)
		case "q":
			tui.Next(count, [tui.Quit()])
		case _:
			tui.keep(count)
		}
	}
	return tui.keep(count)
}
```

A model is any value, and is often a `union`: a program that is loading, ready or failed is most honestly modelled as three members, and `update` then begins with a `switch` over the model. A message is any value too, from one of three sources — the terminal sends [`terminal.Event`](../terminal/index.md#event) members, a timer sends [`Ticked`](#ticked), and [`Call`](#call) and [`Stream`](#stream) send whatever their tasks produce.

`update` and `view` never wait. All waiting happens in the loop and in the routines effects start, which is why one routine at a time is enough: the model has a single owner. This is a convention rather than a check — an update that reads a file still works, but it holds up the frame and cannot be replayed.

A frame is drawn after every message, and line diffing is the only saving: frames are not coalesced. There is nothing to coalesce, because every message source is an unbuffered channel, so the loop's inbox never holds a backlog.

**When input ends** — a pipe, a file, a heredoc — the loop stops selecting on input, sends `InputEnded()` once, and then keeps going until no routine the program started is still running. So the rule for most programs is _finish your work, then stop_: a picker fed from an empty pipe still reads its file, shows it, lets its last spinner tick lapse, and returns. A program that re-arms an [`After`](#after) forever keeps running, exactly as it would at a terminal whose user never quits, and one for which that is wrong handles `InputEnded()`.

There is no component type and no component attribute. By convention a component is a module with a `data` type for its state, a `new`, an `update`, a `view`, and a function per effect it starts. A parent keeps the component's state in its own model, forwards messages to its `update` and places its `view`, so a reader follows every message by reading the parent's `update`.

[`tui.style`](/stdlib/tui/style) writes the escape sequences, [`tui.layout`](/stdlib/tui/layout) measures and arranges the strings, and [`terminal`](/stdlib/terminal) is the capability underneath. [`run`](#run) fits each frame to the terminal's `Palette` on the way out, so a view never has to ask what the screen can show.

## Dependencies

- [`arrays`](../arrays/index.md)
  - [`ranges`](../ranges/index.md)
- [`co`](../co/index.md)
  - [`time`](../time/index.md)
- [`fmt`](../fmt/index.md)
  - [`bytes`](../bytes/index.md)
    - [`ranges`](../ranges/index.md)
  - [`io`](../io/index.md)
- [`strings`](../strings/index.md)
  - [`ranges`](../ranges/index.md)
- [`terminal`](../terminal/index.md)
  - [`arrays`](../arrays/index.md)
  - [`co`](../co/index.md)
  - [`strings`](../strings/index.md)
- [`tui.layout`](../tui/layout/index.md)
  - [`arrays`](../arrays/index.md)
  - [`strings`](../strings/index.md)
- [`tui.style`](../tui/style/index.md)
  - [`strings`](../strings/index.md)
  - [`terminal`](../terminal/index.md)

---

## Contents

- **Unions** — [`Effect`](#effect)
- **Data** — [`After`](#after), [`Call`](#call), [`InputEnded`](#inputended), [`Next`](#next), [`Print`](#print), [`Program`](#program), [`Quit`](#quit), [`Stream`](#stream), [`Ticked`](#ticked), [`Trace`](#trace)
- **Functions** — [`keep`](#keep), [`replay`](#replay), [`run`](#run)

---

## Unions

### `Effect` {#effect}

<small>`tui/tui.zirr:35`</small>

```zirric
union Effect {
	Quit
	After
	Call
	Stream
	Print
}
```

Something the loop does on a program's behalf.
An update never acts; it returns these, and the loop performs them. That is what makes every step comparable and every program replayable.

#### Cases

| Case     | Interpretation                                                                                                                                                     |
| -------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `Quit`   | Draw the final frame, stop every routine the program started, give the terminal back, and return `Ok(model)` from [`run`](#run).                                   |
| `After`  | Deliver `Ticked(tag)` once delay has passed on the program's timer. It fires once: something that repeats, such as a spinner, asks again when it handles the tick. |
| `Call`   | Run task in a routine and deliver what it returns as a message. For work with one answer.                                                                          |
| `Stream` | Run body in a routine, as [`co.produce`](../co/index.md#produce) does, and deliver every value it sends as a message. For work with many answers.                  |
| `Print`  | Write text above an inline program, where it scrolls away with the terminal's history. It is dropped in full screen, where there is no history to write into.      |

---

## Data

### `After` {#after}

<small>`tui/tui.zirr:41`</small>

```zirric
data After {
	delay: Duration
	tag
}
```

Deliver `Ticked(tag)` once delay has passed on the program's timer.
It fires once: something that repeats, such as a spinner, asks again when it handles the tick.

#### Fields

| Field   | Description                                                                 |
| ------- | --------------------------------------------------------------------------- |
| `delay` | How long to wait.                                                           |
| `tag`   | What the [`Ticked`](#ticked) carries, so two timers tell their ticks apart. |

---

### `Call` {#call}

<small>`tui/tui.zirr:49`</small>

```zirric
data Call {
	task: fn() -> Any
}
```

Run task in a routine and deliver what it returns as a message. For work with one answer.

#### Fields

| Field  | Description                                                             |
| ------ | ----------------------------------------------------------------------- |
| `task` | The work, which should answer with a message of the program's own type. |

---

### `InputEnded` {#inputended}

<small>`tui/tui.zirr:76`</small>

```zirric
data InputEnded
```

Standard input has ended, for example because it was a pipe. Sent once, and most programs ignore it.
The program decides what it means: one with nothing left to do may return `Quit()`, and a viewer may keep showing its last frame. Either way the loop ends once no routine the program started is still running.

---

### `Next` {#next}

<small>`tui/tui.zirr:21`</small>

```zirric
data Next {
	model
	effects: [Effect]
}
```

What an update answers with: the next model, and what the loop is to do.
Zirric has no tuples and needs none — an answer is one value with two fields, which is what lets a test compare a whole step with `==`.

#### Fields

| Field     | Description                                                 |
| --------- | ----------------------------------------------------------- |
| `model`   | The model the program carries on with.                      |
| `effects` | What the loop performs before waiting for the next message. |

---

### `Print` {#print}

<small>`tui/tui.zirr:62`</small>

```zirric
data Print {
	text: String
}
```

Write text above an inline program, where it scrolls away with the terminal's history.
It is dropped in full screen, where there is no history to write into.

#### Fields

| Field  | Description        |
| ------ | ------------------ |
| `text` | The text to write. |

---

### `Program` {#program}

<small>`tui/tui.zirr:8`</small>

```zirric
data Program {
	start: Next
	update: fn(Any, Any) -> Next
	view: fn(Any) -> String
	modes: [terminal.Mode]
}
```

An interactive terminal program: where it starts, how it answers a message, and how it renders.
A program is one value, so it is built in a function, handed a capability, and passed to [`run`](#run) or [`replay`](#replay) unchanged.

#### Fields

| Field    | Description                                                                |
| -------- | -------------------------------------------------------------------------- |
| `start`  | The initial model, and the effects to perform before the first message.    |
| `update` | Receives the current model and one message, and returns what happens next. |
| `view`   | Renders a model as text, lines separated by `"\n"`.                        |
| `modes`  | Asks the terminal for full screen, mouse tracking or bracketed paste.      |

---

### `Quit` {#quit}

<small>`tui/tui.zirr:37`</small>

```zirric
data Quit
```

Draw the final frame, stop every routine the program started, give the terminal back, and return `Ok(model)` from [`run`](#run).

---

### `Stream` {#stream}

<small>`tui/tui.zirr:55`</small>

```zirric
data Stream {
	body: fn(co.Channel) -> Any
}
```

Run body in a routine, as [`co.produce`](../co/index.md#produce) does, and deliver every value it sends as a message. For work with many answers.

#### Fields

| Field  | Description                                    |
| ------ | ---------------------------------------------- |
| `body` | The work, which receives a channel of its own. |

---

### `Ticked` {#ticked}

<small>`tui/tui.zirr:69`</small>

```zirric
data Ticked {
	tag
}
```

An [`After`](#after) has fired.

#### Fields

| Field | Description                            |
| ----- | -------------------------------------- |
| `tag` | The tag the [`After`](#after) carried. |

---

### `Trace` {#trace}

<small>`tui/replay.zirr:7`</small>

```zirric
data Trace {
	model
	frames: [String]
	effects: [Effect]
	quit: Bool
}
```

What a replay recorded.

#### Fields

| Field     | Description                                         |
| --------- | --------------------------------------------------- |
| `model`   | The model after the last message.                   |
| `frames`  | The frame drawn after every step, in order.         |
| `effects` | Every effect the program produced, `start`'s first. |
| `quit`    | Whether a [`Quit`](#quit) was among them.           |

---

## Functions

### `keep` {#keep}

<small>`tui/tui.zirr:29`</small>

```zirric
fn keep(model) -> Next
```

`Next(model, [])`: the common case of an update with nothing to do.

---

### `replay` {#replay}

<small>`tui/replay.zirr:20`</small>

```zirric
fn replay(program: Program, size: terminal.Size, messages: [Any]) -> Trace
```

Runs the same steps [`run`](#run) would, in the same order — `start`, then `Resize(size)`, then each message — and records what the program answered.
It performs no effect: it starts no routine and needs no timer, so a replay is a pure function of its arguments. A [`Call`](#call) is recorded rather than called, an [`After`](#after) recorded rather than waited for, a [`Stream`](#stream) recorded rather than run. Messages after a [`Quit`](#quit) are ignored.

---

### `run` {#run}

<small>`tui/run.zirr:13`</small>

```zirric
fn run(program: Program, term: terminal.Terminal!, timer: co.Timer) -> Result
```

Runs program on term until it quits or its input ends, and returns `Ok` of the last model.
term is the Result `os.terminal()` answers with, the way [`fs.withFile`](../fs/index.md#withfile) takes the result of [`fs.open`](../fs/index.md#open), so an entry point needs no switch of its own: an `Err` is returned unchanged.
