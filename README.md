# pinax

A terminal emulator core in pure Go: parser, screen model, input encoding, recording and a renderer to pixels,
PNG, GIF and PDF. No cgo, every GOOS/GOARCH including WebAssembly, no allocations in steady state, every bound on
work and memory budgeted.

> **Status: in development.** The parser and the screen model work; scrollback, reflow, rendering, recording and
> export are to come. See [docs/concept.md](docs/concept.md) for the plan and
> [docs/deviations.md](docs/deviations.md) for differences from xterm and Ghostty.

## Development

`make test` needs only Go. `make check` also compares pinax with libghostty-vt, which `make oracle` builds in a
container; the first build takes several minutes. Everything the oracles need is in `conformance/`.

## License

MIT
