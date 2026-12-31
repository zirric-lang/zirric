---
title: Compiler
description: High-level overview of the Zirric bytecode compiler and virtual machine.
---

# Compiler

This document describes the bytecode compiler and virtual machine at a high level for language tooling and implementation work. It is intentionally brief and the Go implementation is the source of truth.

## Pipeline overview

1. **Parsing**: source is tokenized and parsed into an AST.
2. **Analysis**: an analyzer resolves symbols, validates static references, and assigns IDs.
3. **Compilation**: the compiler emits bytecode instructions and a constant pool.
4. **Execution**: the VM evaluates bytecode with a stack-based model.

## Bytecode model

- **Constant pool**: literals and compiled functions live in a constant pool referenced by index.
- **Instruction stream**: opcodes are encoded in big endian with optional operands.
- **Stack**: most instructions pop operands and push results.
- **Control flow**: conditional and unconditional jumps alter the instruction pointer.

## Functions and closures

Functions compile to bytecode chunks with metadata such as arity. Closures capture their environment using upvalue cells — heap-allocated boxes that allow mutable `var` bindings to be shared between the enclosing scope and all capturing closures. The `MakeClosure` opcode builds a closure from a compiled function and its captured values, while `WrapLocal` converts a local into an upvalue cell. Closures are invoked through the `Call` opcode in the VM.

## Iteration

`for element <- value` compiles to a call into the value's `@Iterable` implementation. `MakeIterYield` builds a closure over the loop body — it carries the binding's local slot and the body's instruction range — and `CallIterate` invokes the iterable with the value and that closure. A `return` inside the loop body has to escape both the closure and the iterable that called it, so the VM raises it as a signal and unwinds to the frame the loop belongs to — a custom iterable behaves like a built-in one.

An `Array` and a `String` take a shorter way, since their elements are known without calling anything. `cursororjump` puts a cursor over the value in a hidden local, or jumps to the `@Iterable` loop for any other value, and each `cursornext` stores the next element in the binding or leaves the loop. A `String` cursor decodes one character per step, the way `chars()` decodes them, rather than decoding the whole string first. The body is compiled once for each way; from the fourth nested `for` expression on, only the `@Iterable` way is compiled, so nesting does not double the code at every level.

A `for` expression collects its values in a builder held in a hidden local: `arraybuilder` makes it, `appendlocal` adds the value on top of the stack, and `finisharray` pushes the `Array` it collected. Over a cursor, `reservelocal` first makes room for as many values as the cursor walks.

## Module members

`strings.toLower` would read the module value of `strings` and look `toLower` up in it by name. When the name before the dot is an import and the member is a function, a type, an attribute or an extern the module exports, the compiler knows the constant that member is, and emits `moduleconst` instead: it initializes the module the way reading its global would, running its top-level code the first time, and pushes the constant. A variable or constant is read the same way from its global slot with `moduleglobal`, and so is a member import of either.

The module value itself holds a copy of each member, taken when the module is built, except for variables: for those it keeps the slot and reads it on every lookup, so a module passed around as a value sees a variable change too.

## Extern arguments

An extern function is lent its arguments where they lie on the stack rather than given a copy. They stay below the stack pointer for the length of the call, so a function the extern calls back cannot overwrite them, and the slice ends at them, so an `append` copies. An extern must therefore not keep the slice once it returns.

## Type hints and type matching

Type hints (`: T`, `-> T`) are parsed into `TypeExpr` AST nodes and stored on declarations and parameters. The `IsType` opcode performs runtime type checking against data types, extern types, union membership, and attribute constraints. `switch` statements compile type patterns (`case is T:`) using `IsType`.

## Guarded member access

All four begin with an `asoption` or `asresult` over the target. A value already in the union it names is left alone; anything else is asked for one through the `toOption` or `toResult` of its attribute, which the VM calls reentrantly the same way an extern function calls back into Zirric. What is on the stack afterwards is therefore always a `Some`, `None`, `Ok` or `Err`, so the instructions that follow only have to tell those apart, and the `getfield "value"` that ends each of them is the unwrapping step nobody writes.

`?.` then emits a `jumpistype` against `None` that leaves the value where it is, so the jump carries the `None` itself to the end of the chain; every `?.` in one chain jumps to the same place, where a `wrapoption` turns the value the chain did produce into an `Option`. Because the chain is compiled as one unit, a call cannot be part of it — the call's arguments are already on the stack when the short-circuit would jump past it — which is why the compiler rejects that shape instead.

`!.` emits a `returnistype` against `Err`, which returns the error from the running frame. Nothing has to be unwound or jumped over, since the frame is discarded along with whatever else is on its stack.

`??` and `!!` are the same shape as each other: one `jumpistype` over the normalized left operand — `None` for `??`, `Err` for `!!` — and a `pop` in front of the right operand, which is only ever reached on the missing path.

## String interpolation

An interpolated literal pushes each of its parts — a literal run as an ordinary string constant, an embedded expression compiled where it stands — and joins them with one `interpolate`. The instruction pops them all at once and renders each the way `fmt.sprint` does, preferring the value's `@Printable` and falling back to the trivial conversion of a builtin type. A value that is already a `String` is taken as it is, since `String`'s own `@Printable` hands back the same string.

Nothing about an embedded expression is special to the compiler: `?.`, `!.` and a closure inside `\( … )` emit exactly what they emit outside one. Only `interpolate` knows the parts belong to the same literal.

## Core opcodes

| Mnemonic        | Widths | Description                                     | Comments                                  |
| --------------- | ------ | ----------------------------------------------- | ----------------------------------------- |
| `const`         | 2      | Push constant from constant pool                |                                           |
| `constvoid`     | 0      | Push `void`                                     |                                           |
| `consttrue`     | 0      | Push boolean `true`                             |                                           |
| `constfalse`    | 0      | Push boolean `false`                            |                                           |
| `pop`           | 0      | Discard top of stack                            |                                           |
| `array`         | 0      | Build array from preceding values               | length on stack                           |
| `dict`          | 0      | Build dictionary from preceding key/value pairs | length on stack                           |
| `module`        | 2      | Push module value                               |                                           |
| `getindex`      | 0      | Index into array or dict                        | key/index and collection on stack         |
| `getfield`      | 2      | Access field by name                            |                                           |
| `setfield`      | 2      | Set field by name                               |                                           |
| `setindex`      | 0      | Set value at index/key                          | value, key, collection on stack           |
| `len`           | 0      | Push length of collection                       |                                           |
| `asserttype`    | 2      | Assert top value has given type ID              |                                           |
| `istype`        | 2      | Check if value is of type; push Bool            | union membership supported                |
| `asoption`      | 2,2    | Read the top value as an Option                 | Option union, @AnyOption attribute        |
| `asresult`      | 2,2    | Read the top value as a Result                  | Result union, @AnyResult attribute        |
| `jumpistype`    | 2,2    | Jump if top value is of type, leaving it        | address, type constant                    |
| `returnistype`  | 2      | Return top value if it is of type               | type constant                             |
| `wrapoption`    | 2,2    | Wrap top value in `Some` unless already Option  | Option union, `Some` data type            |
| `jump`          | 2      | Unconditional jump to address                   |                                           |
| `jumptrue`      | 2      | Jump if top value is truthy                     |                                           |
| `jumpfalse`     | 2      | Jump if top value is `false`                    |                                           |
| `negate`        | 0      | Numeric negation                                |                                           |
| `invert`        | 0      | Boolean NOT                                     |                                           |
| `add`           | 0      | Add two numbers                                 |                                           |
| `sub`           | 0      | Subtract two numbers                            |                                           |
| `mul`           | 0      | Multiply two numbers                            |                                           |
| `div`           | 0      | Divide two numbers                              |                                           |
| `mod`           | 0      | Remainder of integer division                   |                                           |
| `eq`            | 0      | Compare for equality                            |                                           |
| `neq`           | 0      | Compare for inequality                          |                                           |
| `gt`            | 0      | Compare greater-than                            |                                           |
| `gte`           | 0      | Compare greater-than-or-equal                   |                                           |
| `lt`            | 0      | Compare less-than                               |                                           |
| `lte`           | 0      | Compare less-than-or-equal                      |                                           |
| `interpolate`   | 2,2    | Join the parts of an interpolated string        | part count, @Printable attribute          |
| `makeattribute` | 2      | Create attribute instance                       |                                           |
| `call`          | 0      | Call function or closure                        | arg count on stack                        |
| `makeiteryield` | 2,2,2  | Build the yield closure of a `for <-` loop      | binding local, body start, body end       |
| `calliterate`   | 2      | Drive `@Iterable` with a value and that closure | arg count, always 2                       |
| `cursororjump`  | 2,2,2  | Walk an Array or String with a cursor           | address otherwise, collection, cursor     |
| `cursornext`    | 2,2,2  | Store the next element, or leave the loop       | address when done, cursor, binding        |
| `arraybuilder`  | 0      | Push a collector for a `for` expression         |                                           |
| `reservelocal`  | 2      | Make room for a cursor's elements               | collector local; cursor on stack          |
| `appendlocal`   | 2      | Add the top value to a collector                | collector local                           |
| `finisharray`   | 2      | Push the Array a collector collected            | collector local                           |
| `return`        | 0      | Return from function                            |                                           |
| `getglobal`     | 2      | Push global variable                            |                                           |
| `moduleconst`   | 2,2    | Push a constant an imported module exports      | module global, const id                   |
| `moduleglobal`  | 2,2    | Push a variable an imported module exports      | module global, member global              |
| `setglobal`     | 2      | Set global variable                             |                                           |
| `getlocal`      | 1      | Push local variable                             |                                           |
| `setlocal`      | 1      | Set local variable                              |                                           |
| `makeclosure`   | 2, 1   | Create closure from compiled function           | const ID + free count                     |
| `getfree`       | 1      | Push captured value (const capture)             |                                           |
| `getfreecell`   | 1      | Read captured var via upvalue cell              |                                           |
| `setfreecell`   | 1      | Write captured var via upvalue cell             |                                           |
| `getlocalcell`  | 1      | Read local var through upvalue cell             |                                           |
| `setlocalcell`  | 1      | Write local var through upvalue cell            |                                           |
| `wraplocal`     | 1      | Wrap local in upvalue cell                      | emitted for captured vars                 |
| `debug`         | 0      | Place a debugger may pause at                   | before every statement, debug builds only |
| `nomatch`       | 1      | Fail a switch expression no case matched        | local holding the value; only without `_` |
