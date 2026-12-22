# pinax

A terminal emulator core in pure Go: parser, screen model, input encoding, recording and a renderer to pixels,
PNG, GIF and PDF. No cgo, every GOOS/GOARCH including WebAssembly, no allocations in steady state, every bound on
work and memory budgeted.

> **Status: in development.** The terminal model and the renderer work: parser, screen, scrollback, reflow, grapheme
> clusters, selection, search, drawing to pixels and PNG, and exact recording. Input encoding, GIF and PDF are to come. See [docs/concept.md](docs/concept.md) for the plan and
> [docs/deviations.md](docs/deviations.md) for differences from xterm and Ghostty.

![Text styles, box drawing, emoji and colours drawn by pinax](docs/screenshot.png)

```sh
ls --color=always | go run ./cmd/pinax -crlf -o listing.png
```

```go
s := screen.New(screen.Options{Cols: 80, Rows: 24})
s.Write(output)
r := render.New(render.Options{Fonts: fonts.Default()})
img := image.NewRGBA(r.Bounds(s.Size()))
r.Draw(img, s, render.View{}) // later calls draw only what has changed
```

## Recording

```go
r, err := record.New(file, screen.Options{Cols: 80, Rows: 24}, record.Options{Clock: clock})
r.Write(output)          // instead of screen.Write
digest, err := r.Digest() // a name for exactly this screen

p, err := record.Open(file, size, record.PlayOptions{})
p.Seek(90 * time.Second)
p.Screen()               // as it was then, to the last bit
```

A recording plays back to the same bytes on arm64, amd64, 386 and WebAssembly, and checks its own digests while it does.
A snapshot holds the whole terminal, even in the middle of a sequence, so a session can move to another process. The
formats are described in [docs/formats.md](docs/formats.md).

## Speed

A frame of 1920×1080 pixels full of text, at 16 pixels per em, on an Apple M5:

| | one core | all cores | WebAssembly in Node, one core |
|---|---|---|---|
| everything | 0.72 ms | 0.26 ms | 1.6 ms |
| one line changed | 0.06 ms | 0.06 ms | 0.36 ms |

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

MIT. The built-in font is JetBrains Mono under the [SIL Open Font License](fonts/OFL.txt).
