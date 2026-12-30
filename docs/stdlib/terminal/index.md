---
title: Terminal
description: A terminal as a capability, and its input as a union of events.
---

# Module `terminal`

```zirric
import terminal
```

|            |                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| ---------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Module** | `terminal`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  |
| **Source** | [`terminal/keys.zirr`](https://code.knabel.dev/zirric-lang/zirric/src/branch/main/terminal/keys.zirr), [`terminal/module-docs.zirr`](https://code.knabel.dev/zirric-lang/zirric/src/branch/main/terminal/module-docs.zirr), [`terminal/operations.zirr`](https://code.knabel.dev/zirric-lang/zirric/src/branch/main/terminal/operations.zirr), [`terminal/scripted.zirr`](https://code.knabel.dev/zirric-lang/zirric/src/branch/main/terminal/scripted.zirr), [`terminal/terminal.zirr`](https://code.knabel.dev/zirric-lang/zirric/src/branch/main/terminal/terminal.zirr) |

> Three things only the host can do, and nothing more.

Raw mode, key decoding and the size of the window need the operating system, so they enter a program the way every other host facility does: `os.terminal()` hands out the real one, and nothing else touches it. A [`Terminal`](#terminal) is then an ordinary value holding functions, like [`fs.FileSystem`](../fs/index.md#filesystem) and [`co.Timer`](../co/index.md#timer) are, so [`scripted`](#scripted) can stand in for it in a test.

Input arrives already decoded. An arrow key reaches the host as the three bytes `ESC [ A`, split across reads at its whim; what a program receives is `Key("up", "")`. A key is identified by one canonical `name`, which is what `switch` matches, and `text` is what it would insert — so a text input appends `key.text` and never needs to know the name of every printable key.

| Kind      | Names                                                                                                               |
| --------- | ------------------------------------------------------------------------------------------------------------------- |
| Printable | the character itself: `"a"`, `"A"`, `"7"`, `"?"`; the space bar is `"space"`                                        |
| Editing   | `"enter"`, `"tab"`, `"backspace"`, `"delete"`, `"esc"`, `"insert"`                                                  |
| Movement  | `"up"`, `"down"`, `"left"`, `"right"`, `"home"`, `"end"`, `"pgup"`, `"pgdown"`                                      |
| Function  | `"f1"` … `"f12"`                                                                                                    |
| Modified  | modifiers in the fixed order `ctrl+`, `alt+`, `shift+`: `"ctrl+c"`, `"alt+enter"`, `"shift+tab"`, `"ctrl+alt+left"` |

An uppercase letter is `"A"`, not `"shift+a"`, because that is what the user typed. `ctrl+c` is a key like any other: raw mode turns it into input, and a program decides what it means.

[`palette`](#palette-fn) says what styling reaches the screen, as one of [`Plain`](#plain), [`Monochrome`](#monochrome), [`Ansi16`](#ansi16), [`Ansi256`](#ansi256) or [`TrueColor`](#truecolor). It is a union rather than a `Bool` because the answer has two independent parts: how many colors the terminal shows, and whether it wants color at all — `NO_COLOR` declines color without declining bold. The host guesses in one order: `TERM=dumb`, then `NO_COLOR`, then `COLORTERM`, then a `TERM` mentioning `256color`, and sixteen colors otherwise. The terminal only reports it; [`write`](#write) passes every byte through unchanged, and [`tui.run`](/stdlib/tui) is what decides what to write.

Following [ZE-025](/proposals/ZE-025-routines-and-channels), the module decides where a routine gives way, not the value behind it. [`next`](#next) and [`write`](#write) are switch points whatever terminal they are given, so a scripted terminal interleaves at the same points the real one does.

This module is the vocabulary. Running an interactive program on top of it is what [`tui`](/stdlib/tui) is for.

## Dependencies

- [`arrays`](../arrays/index.md)
  - [`ranges`](../ranges/index.md)
- [`co`](../co/index.md)
  - [`time`](../time/index.md)
- [`strings`](../strings/index.md)
  - [`ranges`](../ranges/index.md)

---

## Contents

- **Unions** — [`Event`](#event), [`Mode`](#mode), [`Palette`](#palette-union)
- **Data** — [`Ansi16`](#ansi16), [`Ansi256`](#ansi256), [`BracketedPaste`](#bracketedpaste), [`FullScreen`](#fullscreen), [`Key`](#key-data), [`Monochrome`](#monochrome), [`Mouse`](#mouse), [`MouseTracking`](#mousetracking), [`Paste`](#paste), [`Plain`](#plain), [`Resize`](#resize), [`Script`](#script), [`Size`](#size-data), [`Terminal`](#terminal), [`TrueColor`](#truecolor)
- **Attributes** — [`HasTerminal`](#hasterminal)
- **Functions** — [`enter`](#enter), [`events`](#events), [`key`](#key-fn), [`leave`](#leave), [`next`](#next), [`palette`](#palette-fn), [`scripted`](#scripted), [`size`](#size-fn), [`typed`](#typed), [`write`](#write)

---

## Unions

### `Event` {#event}

<small>`terminal/terminal.zirr:10`</small>

```zirric
union Event {
	Key
	Paste
	Mouse
	Resize
}
```

What a terminal reports. A program receives these as messages and tells them apart with `case is`.

#### Cases

| Case     | Interpretation                                                                                 |
| -------- | ---------------------------------------------------------------------------------------------- |
| `Key`    | A key was pressed.                                                                             |
| `Paste`  | Text arrived in one piece, which only happens while [`BracketedPaste`](#bracketedpaste) is on. |
| `Mouse`  | A mouse button was used, which only happens while [`MouseTracking`](#mousetracking) is on.     |
| `Resize` | The window changed size. Every program also receives one of these as its first message.        |

---

### `Mode` {#mode}

<small>`terminal/terminal.zirr:53`</small>

```zirric
union Mode {
	FullScreen
	MouseTracking
	BracketedPaste
}
```

Something a program asks the terminal for, for as long as it runs.

#### Cases

| Case             | Interpretation                                                                       |
| ---------------- | ------------------------------------------------------------------------------------ |
| `FullScreen`     | Draw on the alternate screen, leaving what was on the screen before untouched.       |
| `MouseTracking`  | Report mouse buttons and motion as [`Mouse`](#mouse) events.                         |
| `BracketedPaste` | Report a paste as one [`Paste`](#paste) event rather than as the keys it is made of. |

---

### `Palette` {#palette-union}

<small>`terminal/terminal.zirr:64`</small>

```zirric
union Palette {
	Plain
	Monochrome
	Ansi16
	Ansi256
	TrueColor
}
```

What styling reaches the screen, from least to most.
It is a union rather than a `Bool` because the answer has two independent parts: how many colors the terminal shows, and whether it wants color at all. `NO_COLOR` declines color without declining bold.

#### Cases

| Case         | Interpretation                                                     |
| ------------ | ------------------------------------------------------------------ |
| `Plain`      | No escape sequences at all, which is what `TERM=dumb` understands. |
| `Monochrome` | Text attributes, no colors.                                        |
| `Ansi16`     | The sixteen colors a terminal chooses itself.                      |
| `Ansi256`    | The 256 colors, of which 16 to 255 have fixed values.              |
| `TrueColor`  | Exact 24-bit color.                                                |

---

## Data

### `Ansi16` {#ansi16}

<small>`terminal/terminal.zirr:70`</small>

```zirric
data Ansi16
```

The sixteen colors a terminal chooses itself.

---

### `Ansi256` {#ansi256}

<small>`terminal/terminal.zirr:72`</small>

```zirric
data Ansi256
```

The 256 colors, of which 16 to 255 have fixed values.

---

### `BracketedPaste` {#bracketedpaste}

<small>`terminal/terminal.zirr:59`</small>

```zirric
data BracketedPaste
```

Report a paste as one [`Paste`](#paste) event rather than as the keys it is made of.

---

### `FullScreen` {#fullscreen}

<small>`terminal/terminal.zirr:55`</small>

```zirric
data FullScreen
```

Draw on the alternate screen, leaving what was on the screen before untouched.

---

### `Key` {#key-data}

<small>`terminal/terminal.zirr:12`</small>

```zirric
data Key {
	name: String
	text: String
}
```

A key was pressed.

#### Fields

| Field  | Description                                                                |
| ------ | -------------------------------------------------------------------------- |
| `name` | The one canonical name for the key, which is what a `switch` matches.      |
| `text` | What the key inserts, and the empty String for a key that inserts nothing. |

---

### `Monochrome` {#monochrome}

<small>`terminal/terminal.zirr:68`</small>

```zirric
data Monochrome
```

Text attributes, no colors.

---

### `Mouse` {#mouse}

<small>`terminal/terminal.zirr:26`</small>

```zirric
data Mouse {
	button: String
	x: Int
	y: Int
}
```

A mouse button was used, which only happens while [`MouseTracking`](#mousetracking) is on.

#### Fields

| Field    | Description                                                                                         |
| -------- | --------------------------------------------------------------------------------------------------- |
| `button` | The button: `"left"`, `"middle"`, `"right"`, `"wheelup"`, `"wheeldown"`, `"release"` or `"motion"`. |
| `x`      | The column, counted from zero.                                                                      |
| `y`      | The row, counted from zero.                                                                         |

---

### `MouseTracking` {#mousetracking}

<small>`terminal/terminal.zirr:57`</small>

```zirric
data MouseTracking
```

Report mouse buttons and motion as [`Mouse`](#mouse) events.

---

### `Paste` {#paste}

<small>`terminal/terminal.zirr:20`</small>

```zirric
data Paste {
	text: String
}
```

Text arrived in one piece, which only happens while [`BracketedPaste`](#bracketedpaste) is on.

#### Fields

| Field  | Description                                |
| ------ | ------------------------------------------ |
| `text` | The pasted text, escape sequences removed. |

---

### `Plain` {#plain}

<small>`terminal/terminal.zirr:66`</small>

```zirric
data Plain
```

No escape sequences at all, which is what `TERM=dumb` understands.

---

### `Resize` {#resize}

<small>`terminal/terminal.zirr:36`</small>

```zirric
data Resize {
	width: Int
	height: Int
}
```

The window changed size. Every program also receives one of these as its first message.

#### Fields

| Field    | Description              |
| -------- | ------------------------ |
| `width`  | The new width in cells.  |
| `height` | The new height in cells. |

---

### `Script` {#script}

<small>`terminal/scripted.zirr:33`</small>

```zirric
data Script {
	terminal: Terminal
	output: fn() -> String
}
```

A scripted terminal together with what has been written to it.

#### Fields

| Field      | Description                                               |
| ---------- | --------------------------------------------------------- |
| `terminal` | The terminal to hand to [`tui.run`](../tui/index.md#run). |
| `output`   | Everything written to the terminal so far, in one String. |

---

### `Size` {#size-data}

<small>`terminal/terminal.zirr:45`</small>

```zirric
data Size {
	width: Int
	height: Int
}
```

How many cells a terminal has.

#### Fields

| Field    | Description          |
| -------- | -------------------- |
| `width`  | The width in cells.  |
| `height` | The height in cells. |

---

### `Terminal` {#terminal}

<small>`terminal/terminal.zirr:79`</small>

```zirric
data Terminal {
	enter: fn([Mode]) -> Result
	leave: fn() -> Void
	size: fn() -> Size
	next: fn() -> Event?
	write: fn(String) -> Void
	palette: fn() -> Palette
}
```

The capability to own a terminal: to put it in raw mode, read decoded events from it, and write to it.
Each field has a matching module function taking the terminal first, which is the way to call it: [`next`](#next) and [`write`](#write) are switch points there, whatever terminal they are given.

#### Fields

| Field     | Description                                                                                                         |
| --------- | ------------------------------------------------------------------------------------------------------------------- |
| `enter`   | Takes the terminal over with the given modes, always in raw mode and with the cursor hidden.                        |
| `leave`   | Gives the terminal back as it was found.                                                                            |
| `size`    | The terminal's size right now.                                                                                      |
| `next`    | The next event, or `None()` once input has ended.                                                                   |
| `write`   | Writes text as one piece.                                                                                           |
| `palette` | What styling reaches the screen. The terminal only reports it; what is written is never changed on the way through. |

---

### `TrueColor` {#truecolor}

<small>`terminal/terminal.zirr:74`</small>

```zirric
data TrueColor
```

Exact 24-bit color.

---

## Attributes

### `HasTerminal` {#hasterminal}

<small>`terminal/terminal.zirr:4`</small>

```zirric
attr HasTerminal {
	terminal(self: @HasTerminal) -> Terminal
}
```

Provides a terminal, so that code can require one instead of reaching for os directly.

#### Fields

| Field      | Description                               |
| ---------- | ----------------------------------------- |
| `terminal` | Returns the terminal this value provides. |

---

## Functions

### `enter` {#enter}

<small>`terminal/operations.zirr:9`</small>

```zirric
fn enter(t: Terminal, modes: [Mode]) -> Result
```

Takes the terminal over with the given modes. Raw mode and a hidden cursor are always on.

---

### `events` {#events}

<small>`terminal/operations.zirr:43`</small>

```zirric
fn events(s: co.Scope, t: Terminal) -> co.Channel
```

Every event, in a channel that closes when input ends.

---

### `key` {#key-fn}

<small>`terminal/keys.zirr:7`</small>

```zirric
fn key(name: String) -> Key
```

The [`Key`](#key-data) a terminal sends for a canonical name, which is how a test writes a keystroke.
`key("a")` is `Key("a", "a")` and `key("down")` is `Key("down", "")`.

---

### `leave` {#leave}

<small>`terminal/operations.zirr:14`</small>

```zirric
fn leave(t: Terminal)
```

Gives the terminal back as it was found. Calling it on a terminal that was never entered does nothing.

---

### `next` {#next}

<small>`terminal/operations.zirr:30`</small>

```zirric
fn next(t: Terminal) -> Event?
```

The next event, or `None()` once input has ended. A switch point.

---

### `palette` {#palette-fn}

<small>`terminal/operations.zirr:25`</small>

```zirric
fn palette(t: Terminal) -> Palette
```

What styling reaches the screen. The terminal only reports; what is written to it passes through unchanged.

---

### `scripted` {#scripted}

<small>`terminal/scripted.zirr:8`</small>

```zirric
fn scripted(size: Size, events: [Event]) -> Script
```

A terminal of a fixed size that hands out the given events, then ends its input, and records everything written to it.
Its palette is `TrueColor()`, so what it records keeps the styles a view painted, exactly as painted.
This is the terminal [`tui.run`](../tui/index.md#run) is tested against; a program's own logic is tested with [`tui.replay`](../tui/index.md#replay), which needs no terminal at all.

---

### `size` {#size-fn}

<small>`terminal/operations.zirr:20`</small>

```zirric
fn size(t: Terminal) -> Size
```

The terminal's size right now.

---

### `typed` {#typed}

<small>`terminal/keys.zirr:12`</small>

```zirric
fn typed(text: String) -> [Key]
```

One [`Key`](#key-data) per character of text, so a test reads like the keystrokes it stands for.

---

### `write` {#write}

<small>`terminal/operations.zirr:36`</small>

```zirric
fn write(t: Terminal, text: String)
```

Writes text as one piece, so a frame reaches the screen whole. A switch point.
