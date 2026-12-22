# 0001: Oracles live in a module of their own and run in containers

- Status: accepted
- Date: 2026-12-22

## Context

The concept planned to link libghostty-vt into tests through cgo behind a build tag. That would put a C toolchain
and test-only dependencies next to the core.

## Decision

`conformance/` is a separate Go module. It holds the differential tests, the runners for vttest and esctest and any
dependency that only tests need. libghostty-vt is built in a container, and a small C driver speaks a line protocol
over standard input and output. Nothing in this repository uses cgo.

The core packages have no dependencies beyond the standard library, and their own unit and fuzz tests keep to that.

## Consequences

- `go test ./...` in the root needs nothing but Go. The oracle runs need Docker.
- The oracle version is pinned in the Dockerfile, so results are reproducible.
