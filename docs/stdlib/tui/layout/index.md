---
title: TUI.Layout
description: Measuring and arranging blocks of text.
---

# Module `tui.layout`

```zirric
import tui.layout
```

|            |                                                                                                                                                                                                                                        |
| ---------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Module** | `tui.layout`                                                                                                                                                                                                                           |
| **Source** | [`tui/layout/layout.zirr`](https://code.knabel.dev/zirric-lang/zirric/src/branch/main/tui/layout/layout.zirr), [`tui/layout/module-docs.zirr`](https://code.knabel.dev/zirric-lang/zirric/src/branch/main/tui/layout/module-docs.zirr) |

> Not a layout engine. Strings, joined and filled.

A view returns a `String`, so arranging one is arranging strings: [`pad`](#pad) fills a line up to a width, [`truncate`](#truncate) cuts it, [`row`](#row) puts blocks side by side, [`column`](#column) puts them one below the other, and [`box`](#box) draws a border around one.

Everything here measures in terminal cells, which is what [`width`](#width) counts: an escape sequence counts zero, most characters one, and a wide character — CJK, most emoji — two. Neither `len`, which counts bytes, nor [`strings.count`](../../strings/index.md#count), which counts code points, is the width of text on a screen, so this module is coupled to [`tui.style`](../../tui/style/index.md): it skips exactly the sequences `paint` emits, and [`tui.run`](../../tui/index.md#run) cuts its lines by the same measure.

It solves no constraints and knows nothing about the terminal. A view tree, were there to be one, would sit beside this rather than replace it.

## Dependencies

- [`arrays`](../../arrays/index.md)
  - [`ranges`](../../ranges/index.md)
- [`strings`](../../strings/index.md)
  - [`ranges`](../../ranges/index.md)

---

## Contents

- **Unions** — [`Align`](#align)
- **Data** — [`Center`](#center), [`End`](#end), [`Start`](#start)
- **Functions** — [`box`](#box), [`column`](#column), [`height`](#height), [`pad`](#pad), [`row`](#row), [`truncate`](#truncate), [`width`](#width)

---

## Unions

### `Align` {#align}

<small>`tui/layout/layout.zirr:7`</small>

```zirric
union Align {
	Start
	Center
	End
}
```

Where text sits in the space it is given.

#### Cases

| Case     | Interpretation                                     |
| -------- | -------------------------------------------------- |
| `Start`  | At the start of the line.                          |
| `Center` | In the middle, with any odd cell going to the end. |
| `End`    | At the end of the line.                            |

---

## Data

### `Center` {#center}

<small>`tui/layout/layout.zirr:11`</small>

```zirric
data Center
```

In the middle, with any odd cell going to the end.

---

### `End` {#end}

<small>`tui/layout/layout.zirr:13`</small>

```zirric
data End
```

At the end of the line.

---

### `Start` {#start}

<small>`tui/layout/layout.zirr:9`</small>

```zirric
data Start
```

At the start of the line.

---

## Functions

### `box` {#box}

<small>`tui/layout/layout.zirr:88`</small>

```zirric
fn box(text: String) -> String
```

A rounded border around text, every line filled up to the widest.

---

### `column` {#column}

<small>`tui/layout/layout.zirr:83`</small>

```zirric
fn column(blocks: [String]) -> String
```

blocks one below the other.

---

### `height` {#height}

<small>`tui/layout/layout.zirr:36`</small>

```zirric
fn height(text: String) -> Int
```

The number of lines in text.

---

### `pad` {#pad}

<small>`tui/layout/layout.zirr:41`</small>

```zirric
fn pad(text: String, width: Int, align: Align) -> String
```

text with every line filled up to width, placed according to align. A line already that wide is left alone.

---

### `row` {#row}

<small>`tui/layout/layout.zirr:52`</small>

```zirric
fn row(blocks: [String], gap: Int) -> String
```

blocks side by side, separated by gap spaces and aligned at the top.
Every block but the last holds its width, so a short line in one does not shift the next.

---

### `truncate` {#truncate}

<small>`tui/layout/layout.zirr:46`</small>

```zirric
fn truncate(text: String, width: Int) -> String
```

text with every line cut to width, a cut line ending in `"…"`.

---

### `width` {#width}

<small>`tui/layout/layout.zirr:24`</small>

```zirric
fn width(text: String) -> Int
```

The cells the widest line of text occupies.
