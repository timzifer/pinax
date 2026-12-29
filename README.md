# pinax

[![CI](https://github.com/timzifer/pinax/actions/workflows/ci.yml/badge.svg)](https://github.com/timzifer/pinax/actions/workflows/ci.yml)
[![Conformance](https://github.com/timzifer/pinax/actions/workflows/conformance.yml/badge.svg)](https://github.com/timzifer/pinax/actions/workflows/conformance.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/timzifer/pinax.svg)](https://pkg.go.dev/github.com/timzifer/pinax)
[![Release](https://img.shields.io/github/v/release/timzifer/pinax?sort=semver)](https://github.com/timzifer/pinax/releases)
[![Go version](https://img.shields.io/github/go-mod/go-version/timzifer/pinax)](go.mod)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

A terminal emulator core in pure Go: parser, screen model, input encoding, recording and a renderer to pixels,
PNG, GIF and PDF. No cgo, every GOOS/GOARCH including WebAssembly, every bound on work and memory budgeted.
Zero-allocation parsing and steady-state screen updates with warmed caches ([what that covers](#allocations)).

> **Status: early.** The API may still change before v1. The terminal model and the
> renderer work: parser, screen, scrollback, reflow, grapheme clusters, selection, search, images, drawing to pixels and PNG,
> exact recording, input, the policy, blocks of commands, GIF and PDF. See [docs/concept.md](docs/concept.md) for the plan and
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

With `render.Options{Ligatures: true}`, characters such as `->` and `!=` are joined as the font does it.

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

## Export

```go
err = export.GIF(w, player, renderer, export.GIFOptions{Speed: 2})
err = pdf.Write(w, player.Screen(), pdf.Options{Render: render.Options{Fonts: fonts.Default()}})
```

Each picture of the GIF holds only what has changed, and only one is in memory at a time. The PDF has real text to
search and copy, links, and an outline of the commands; emoji, and characters that no font has, are pictures.
`export/pdf` is a module of its own, so that nothing else depends on a PDF library.

## Commands

```go
b, ok := blocks.LastDone(s) // b.Line, b.Exit, blocks.Text(s, b.Output)

t := expect.New(pty, screen.Options{Cols: 80, Rows: 24})
output, exit, err := t.Run(ctx, "go test ./...")
```

This needs a shell that marks its prompts with OSC 133: fish does by itself, bash and zsh with a
[few lines](conformance/shells). `expect` also drives full-screen programs, with `Type`, `Press` and `WaitText`.

## Screen readers

```go
tree := access.Tree(s, access.Options{}) // commands with prompt, input, output, links and images
access.Read(s, tree.Children[0].Range)

var r access.Reader
for _, n := range r.Next(s) { // when the terminal has been quiet for a moment
	speak(n) // new text, a changed line, a command that has ended with its exit code
}
```

The host brings this to VoiceOver, UI Automation, AT-SPI or the browser. `examples/viewer` does so with HTML. See
[ADR 0008](docs/adr/0008-accessibility.md).

## Tests of terminal programs

`tuitest` types, clicks, and compares the screen with golden files: a text for the review, with all styles, and a
picture. It needs no terminal, display or browser. Bubble Tea models run in it as they are:

```go
func TestForm(t *testing.T) {
	term := bubble.Run(t, newForm(), bubble.Options{Options: tuitest.Options{Cols: 60, Rows: 20}})
	term.WaitText("Name:")
	term.Type("Ada\n")
	term.ClickText("Save")
	term.Golden("saved") // waits until the screen is as in testdata/saved.txt and saved.png
}
```

`PINAX_UPDATE=1 go test ./...` writes the golden files. Any other program runs in a PTY, such as one of
`github.com/creack/pty`, with `tuitest.New(t, pty, tuitest.Options{})`. If a test fails, it shows the lines that differ
and keeps a recording to watch in the viewer. `tuitest/bubble` is a module of its own, so that nothing else depends on
Bubble Tea.

## Another width

```go
var v screen.Viewer // one for each person who looks on
r.Draw(img, v.Show(s, 50, 30, 0), render.View{})
```

A phone reads a session of 200 columns in 50. The program does not notice. To see it in the browser, where all of pinax
runs as WebAssembly (2.7 MB compressed, with fonts):

```sh
go run ./examples/viewer [session.pinax]
```

## Input

```go
b = input.AppendKey(b, input.KeyEvent{Key: input.ArrowUp, Mods: input.Ctrl}, input.StateOf(s))
b = mouse.Append(b, input.MouseEvent{Button: input.Left, Col: 4, Row: 2}, input.StateOf(s))
b = input.AppendPaste(b, clipboard, input.StateOf(s)) // ask first if input.PasteRuns
```

The program chooses the encoding: classic keys, xterm's modifyOtherKeys, all of the kitty keyboard protocol, and the
mouse in every common mode and format. Keys have the names of the browser's `KeyboardEvent.code`.

## Images

```go
p := policy.Default()
p[policy.Image] = policy.Allow
s := screen.New(screen.Options{Cols: 80, Rows: 24, Policy: p, CellWidth: w, CellHeight: h}) // of r.Cell()
```

Programs then can show PNG, RGB and RGBA images with the
[kitty graphics protocol](https://sw.kovidgoyal.net/kitty/graphics-protocol/), also with Unicode placeholders, as in tmux.
Images scroll and reflow with the text, and are in pictures, GIF, PDF, snapshots and recordings. Animations and relative
placements are missing.

An image can also come from a file that the program names. As the name can come from anyone, pinax never opens it. A host
can, and `imagefile` does so only in chosen directories:

```go
p[policy.ImageFile] = policy.Allow
opt.ImageFile = imagefile.Dirs{Temporary: []string{os.TempDir()}}.Read
```

The content becomes part of a recording.

## Hostile output

What a program prints can come from anyone, so everything that reaches beyond the screen passes a
[policy](policy/policy.go). By default:

| | |
|---|---|
| questions about the terminal | answered in fixed forms that hold nothing the program has sent |
| title, screen contents, clipboard | never sent to the program |
| writing the clipboard | only if the host agrees |
| links | `http`, `https` and `mailto`, with visible characters only |
| titles, notifications, directory | without control characters and marks that turn text around |
| images | only if the host turns them on, and from files only if it reads them itself |
| files, printing, remote control, moving the window | not implemented |

Replies come as effects, and the host decides whether to send them. It should not wait for the program to read them
while it holds back the program's output: a program that asks without reading could block both.

`TestAttacks` holds more than 30 known attacks, and `FuzzReplies` checks the first two rows for any output.

## Speed

A frame of 1920×1080 pixels full of text, at 16 pixels per em, on an Apple M5:

| | one core | all cores | WebAssembly in Node, one core |
|---|---|---|---|
| everything | 0.72 ms | 0.26 ms | 1.6 ms |
| one line changed | 0.06 ms | 0.06 ms | 0.36 ms |

Built with `GOEXPERIMENT=simd`, drawing and parsing use the vector unit on amd64 (with AVX2), arm64 and WebAssembly. The
pixels stay the same. Less time than without it, on one core of a Xeon at 2.1 GHz, amd64 and WebAssembly in Node:

| | amd64 | WebAssembly |
|---|---|---|
| everything, 1920×1080, 16 pixels per em | −19 % | −28 % |
| everything, 3840×2160, 32 pixels per em | −33 % | −24 % |
| parsing plain text | −26 % | |
| parsing 4 KB of clipboard | −17 % | |

The flag belongs to the program that is built, not to a library, and Go does not promise that `simd/archsimd` stays as it
is. The loops are in [`vec`](vec/vec.go), which imports nothing from pinax; see [ADR 0006](docs/adr/0006-simd.md).

## Allocations

Zero-allocation parsing and steady-state screen updates with warmed caches. Warm means that the parser's buffer has
grown to the longest string, the screen's tables know the styles, clusters and links in use, and the scrollback has used up
its budget. Until then, these structures grow.

| 64 KiB of output, warm | benchmark | B/op | allocs/op |
|---|---|---|---|
| parser alone: text, UTF-8, SGR, cursor, OSC | `BenchmarkParse` | 0 | 0 |
| screen, scrolling: text, SGR, wide and combining characters, clusters | `BenchmarkSteady` | 0 | 0 |
| hyperlinks, titles and their stack, the bell, directory, notifications, writing the clipboard, marks of commands | `BenchmarkSteady` | 0 | 0 |
| screen, in place: cursor, erase, insert, delete, margins, alternate screen | `BenchmarkSteady` | 0 | 0 |

`make bench-allocs` measures this again, with a fixed number of rounds. `TestNoAllocs` and `TestSteady` fail at a single
allocation in 100 writes of the same kinds of output.

Not covered, as these allocate on a warm screen too: a style, cluster or link that is new, replies to queries, the
command line in a mark (`cmdline_url` in OSC 133), a full reset, a change of the size, and output with so many distinct
styles, clusters or links that a table is full and has to be cleaned up. What `Options.Effect` does is up to the host. `BenchmarkWrite` starts with an almost empty scrollback, so its B/op includes
the growth of the scrollback.

## Correctness

| compared with | result |
|---|---|
| libghostty-vt 1.4.0, random output | equal but for [documented cases](docs/deviations.md), in 5.8 million inputs |
| libghostty-vt 1.4.0, random keys, mouse events and pasted text in random modes | equal but for documented cases |
| libghostty-vt 1.4.0, recordings of vim, less, htop, nano, mc, tmux, vttest and a Bubble Tea program | equal at 20 points of each, and with changes of the size at random points |
| libghostty-vt 1.4.0, 18 real programs such as lazygit, superfile, glow, gum, fzf and gdu, in use | equal but for documented cases |
| libghostty-vt 1.4.0, width of every character of Unicode 18, alone and in clusters | equal |
| xterm 398, 80 probes | equal but for 5 documented cases |
| esctest2 | 525 of 640 pass, 43 are known bugs of xterm, 72 fail ([why](docs/deviations.md#esctest2)) |

## Development

`make test` needs only Go. `make check` also compares pinax with libghostty-vt, which `make oracle` builds in a
container; the first build takes several minutes. Everything the oracles need is in `conformance/`.
See [CONTRIBUTING.md](CONTRIBUTING.md), and [SECURITY.md](SECURITY.md) for vulnerabilities.

## License

MIT. The built-in font is JetBrains Mono under the [SIL Open Font License](fonts/OFL.txt).
The tables in `uni` are made from the Unicode Character Database, under the [Unicode License](uni/LICENSE-UNICODE.txt).
