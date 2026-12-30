---
title: TUI.Style
description: Colors and text attributes as values.
---

# Module `tui.style`

```zirric
import tui.style
```

|            |                                                                                                                                                                                                                                  |
| ---------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Module** | `tui.style`                                                                                                                                                                                                                      |
| **Source** | [`tui/style/module-docs.zirr`](https://code.knabel.dev/zirric-lang/zirric/src/branch/main/tui/style/module-docs.zirr), [`tui/style/style.zirr`](https://code.knabel.dev/zirric-lang/zirric/src/branch/main/tui/style/style.zirr) |

> A style names only what it sets.

A style is an array of [`Look`](#look) values, not a `data` type with a field per attribute. Positional construction of eight booleans and two colors would be unreadable; an array names only what it sets, can be reused as a `const`, and is extended like any other array.

```zirric
const title = [style.Bold(), style.Fg(style.cyan)]
const emphasis = append(title, style.Underline())
```

[`paint`](#paint) applies them and resets at each line end, so a style never leaks into what follows. It never asks what the terminal can show: a view is the same string in a test and on a screen.

[`fit`](#fit) is what asks. It rewrites every style sequence to what a [`terminal.Palette`](../../terminal/index.md#palette-union) can show, and [`tui.run`](../../tui/index.md#run) calls it once per frame:

| Palette        | Colors                                                                                | Attributes |
| -------------- | ------------------------------------------------------------------------------------- | ---------- |
| `Plain()`      | removed                                                                               | removed    |
| `Monochrome()` | removed                                                                               | kept       |
| `Ansi16()`     | [`Rgb`](#rgb) and [`Ansi`](#ansi) above 15 become the nearest of `Ansi(0)`–`Ansi(15)` | kept       |
| `Ansi256()`    | [`Rgb`](#rgb) becomes the nearest of `Ansi(16)`–`Ansi(255)`                           | kept       |
| `TrueColor()`  | unchanged                                                                             | kept       |

"Nearest" is by distance in RGB against xterm's default values. `Ansi256` maps only into indexes 16 to 255: 0 to 15 follow the user's theme, so what they really look like is unknown and the mapping would guess wrong. `Ansi16` writes the legacy color codes rather than `38;5;<index>`, because a terminal with sixteen colors is the one that may not understand the extended form. Any escape sequence that is not a style is left alone.

[`plain`](#plain) is `fit(text, terminal.Plain())`, and exists for tests, which compare text far more often than they compare styles. Because [`fit`](#fit) is pure, each palette is tested with `assert.equal` on strings and no terminal at all.

The nine named colors are the terminal's own, so they follow the user's theme. [`Rgb`](#rgb) is exact, and ignores it.

## Dependencies

- [`strings`](../../strings/index.md)
  - [`ranges`](../../ranges/index.md)
- [`terminal`](../../terminal/index.md)
  - [`arrays`](../../arrays/index.md)
    - [`ranges`](../../ranges/index.md)
  - [`co`](../../co/index.md)
    - [`time`](../../time/index.md)
  - [`strings`](../../strings/index.md)

---

## Contents

- **Unions** — [`Color`](#color), [`Look`](#look)
- **Data** — [`Ansi`](#ansi), [`Bg`](#bg), [`Bold`](#bold), [`Faint`](#faint), [`Fg`](#fg), [`Italic`](#italic), [`Reverse`](#reverse), [`Rgb`](#rgb), [`Underline`](#underline)
- **Functions** — [`fit`](#fit), [`paint`](#paint), [`plain`](#plain)
- **Constants** — [`black`](#black), [`blue`](#blue), [`cyan`](#cyan), [`gray`](#gray), [`green`](#green), [`magenta`](#magenta), [`red`](#red), [`white`](#white), [`yellow`](#yellow)

---

## Unions

### `Color` {#color}

<small>`tui/style/style.zirr:7`</small>

```zirric
union Color {
	Ansi
	Rgb
}
```

A color, either one of the terminal's own or an exact one.

#### Cases

| Case   | Interpretation                                                                     |
| ------ | ---------------------------------------------------------------------------------- |
| `Ansi` | One of the terminal's 256 colors, which is the one the user chose for their theme. |
| `Rgb`  | An exact color, which ignores the user's theme.                                    |

---

### `Look` {#look}

<small>`tui/style/style.zirr:45`</small>

```zirric
union Look {
	Fg
	Bg
	Bold
	Faint
	Italic
	Underline
	Reverse
}
```

One thing a style sets. A style is an array of these, so it names only what it sets and combines with `+`.

#### Cases

| Case        | Interpretation                                  |
| ----------- | ----------------------------------------------- |
| `Fg`        | The text's color.                               |
| `Bg`        | The color behind the text.                      |
| `Bold`      | Heavier text.                                   |
| `Faint`     | Lighter text.                                   |
| `Italic`    | Slanted text, which not every terminal renders. |
| `Underline` | Underlined text.                                |
| `Reverse`   | Text and background swapped.                    |

---

## Data

### `Ansi` {#ansi}

<small>`tui/style/style.zirr:9`</small>

```zirric
data Ansi {
	index: Int
}
```

One of the terminal's 256 colors, which is the one the user chose for their theme.

#### Fields

| Field   | Description               |
| ------- | ------------------------- |
| `index` | The index, from 0 to 255. |

---

### `Bg` {#bg}

<small>`tui/style/style.zirr:53`</small>

```zirric
data Bg {
	color: Color
}
```

The color behind the text.

#### Fields

| Field   | Description |
| ------- | ----------- |
| `color` | The color.  |

---

### `Bold` {#bold}

<small>`tui/style/style.zirr:59`</small>

```zirric
data Bold
```

Heavier text.

---

### `Faint` {#faint}

<small>`tui/style/style.zirr:61`</small>

```zirric
data Faint
```

Lighter text.

---

### `Fg` {#fg}

<small>`tui/style/style.zirr:47`</small>

```zirric
data Fg {
	color: Color
}
```

The text's color.

#### Fields

| Field   | Description |
| ------- | ----------- |
| `color` | The color.  |

---

### `Italic` {#italic}

<small>`tui/style/style.zirr:63`</small>

```zirric
data Italic
```

Slanted text, which not every terminal renders.

---

### `Reverse` {#reverse}

<small>`tui/style/style.zirr:67`</small>

```zirric
data Reverse
```

Text and background swapped.

---

### `Rgb` {#rgb}

<small>`tui/style/style.zirr:15`</small>

```zirric
data Rgb {
	red: Int
	green: Int
	blue: Int
}
```

An exact color, which ignores the user's theme.

#### Fields

| Field   | Description                    |
| ------- | ------------------------------ |
| `red`   | The red part, from 0 to 255.   |
| `green` | The green part, from 0 to 255. |
| `blue`  | The blue part, from 0 to 255.  |

---

### `Underline` {#underline}

<small>`tui/style/style.zirr:65`</small>

```zirric
data Underline
```

Underlined text.

---

## Functions

### `fit` {#fit}

<small>`tui/style/style.zirr:83`</small>

```zirric
extern fn fit(text: String, palette: terminal.Palette) -> String
```

text with every style sequence rewritten to what palette can show, and every other escape sequence left alone.
Colors a palette cannot show become the nearest it can, by distance in RGB against xterm's default values. `Ansi256` maps only into indexes 16 to 255: 0 to 15 follow the user's theme, so what they really look like is unknown. `Ansi16` writes the legacy color codes, because a terminal with sixteen colors is the one that may not understand `38;5;<index>`.

---

### `paint` {#paint}

<small>`tui/style/style.zirr:72`</small>

```zirric
fn paint(text: String, looks: [Look]) -> String
```

text with every look applied, reset at each line end so a style never leaks into what follows.
It does not ask whether the terminal renders color: a view is the same string in a test and on a screen, and [`tui.run`](../../tui/index.md#run) is what decides whether the styling reaches the terminal at all.

---

### `plain` {#plain}

<small>`tui/style/style.zirr:87`</small>

```zirric
fn plain(text: String) -> String
```

text with every style sequence removed, which is `fit(text, terminal.Plain())`.
It exists for tests, which compare text far more often than they compare styles.

---

## Constants

### `black` {#black}

<small>`tui/style/style.zirr:26`</small>

```zirric
const black
```

The terminal's own black.

---

### `blue` {#blue}

<small>`tui/style/style.zirr:34`</small>

```zirric
const blue
```

The terminal's own blue.

---

### `cyan` {#cyan}

<small>`tui/style/style.zirr:38`</small>

```zirric
const cyan
```

The terminal's own cyan.

---

### `gray` {#gray}

<small>`tui/style/style.zirr:42`</small>

```zirric
const gray
```

The terminal's own bright black, which most themes render as a gray.

---

### `green` {#green}

<small>`tui/style/style.zirr:30`</small>

```zirric
const green
```

The terminal's own green.

---

### `magenta` {#magenta}

<small>`tui/style/style.zirr:36`</small>

```zirric
const magenta
```

The terminal's own magenta.

---

### `red` {#red}

<small>`tui/style/style.zirr:28`</small>

```zirric
const red
```

The terminal's own red.

---

### `white` {#white}

<small>`tui/style/style.zirr:40`</small>

```zirric
const white
```

The terminal's own white.

---

### `yellow` {#yellow}

<small>`tui/style/style.zirr:32`</small>

```zirric
const yellow
```

The terminal's own yellow.
