# pinax

A terminal emulator core in pure Go: parser, screen model, input encoding, recording and a renderer to pixels,
PNG, GIF and PDF. No cgo, every GOOS/GOARCH including WebAssembly, no allocations in steady state, every bound on
work and memory budgeted.

> **Status: in development.** The terminal model works: parser, screen, scrollback, reflow, grapheme clusters, selection
> and search. Rendering, recording and export are to come. See [docs/concept.md](docs/concept.md) for the plan and
> [docs/deviations.md](docs/deviations.md) for differences from xterm and Ghostty.

## Correctness

| compared with | result |
|---|---|
| libghostty-vt 1.4.0, random output | no differences beyond [the documented ones](docs/deviations.md) |
| libghostty-vt 1.4.0, recordings of vim, less, htop, nano, mc, tmux and vttest | equal at 20 points of each, and with changes of the size at random points |
| libghostty-vt 1.4.0, width of every character of Unicode 18, alone and in clusters | equal |
| xterm 398, 80 probes | equal but for 5 documented cases |
| esctest2 | 525 of 640 pass, 43 are known bugs of xterm, 72 fail ([why](docs/deviations.md#esctest2)) |

## Development

`make test` needs only Go. `make check` also compares pinax with libghostty-vt, which `make oracle` builds in a
container; the first build takes several minutes. Everything the oracles need is in `conformance/`.

## License

MIT
