# 0005: `ck` wires its parts by hand, with one Factory

## Status

accepted

## Decision

`internal/app` holds one `Factory` struct of small parts: the streams, the runner of tools, the clock, the environment, and the global flags. Only `cmd/ck/main.go` builds the real parts, and it puts them in `cli.Deps`. Each command package takes the `Factory`. A test builds the `Factory` with fakes. `ck` uses no library for dependency injection.

## Why

- gh (`cmdutil.Factory`), kubectl, and flyctl wire their parts this way. It is a proven pattern for a Go CLI.
- A wiring error fails at compile time, not when a user runs `ck`.
- `ck` runs for less than a second, and shell completion runs it on each Tab press. Wiring by reflection on each run costs time for no gain.
- A library that finds the parts for you adds code generation or finds a missing part at run time. A plain struct needs neither.

## Cost

- A part that every command shares is one more field of `Deps` and one more line in `main.go`.
- No library checks the graph of parts. The compiler and the tests do.

## Where

- [../architecture.md](../architecture.md), "The Factory"
- `cmd/ck/main.go`, `internal/app/app.go`, `internal/cli/root.go`
