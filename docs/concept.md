# pinax: concept

- Status: draft
- Date: 2026-12-22

pinax is a terminal emulator core in pure Go: a parser, a screen model, input encoding, recording and a renderer
that draws the model to pixels, PNG, GIF and PDF. It is a library, not a terminal application. Windows, PTYs and
session holders belong to the programs that use it.

## 1. Why another one

| | less capable | more capable |
|---|---|---|
| **costly to integrate** | | libghostty-vt (Zig, cgo, a separate WebAssembly build), xterm.js (a browser and JavaScript) |
| **cheap to integrate** | charm cvt, vt10x, govt and others: pure Go, with fewer features | tuios/vt: pure Go, with reflow, sixel and kitty graphics; **pinax** |

Here "cost" means what a user pays to adopt it: cgo, a second toolchain, dependencies, allocations, memory.
"Capability" means correctness, speed and features. pinax aims at the cheap, capable corner, the way cera does for
PDF: the quality of the best native engine, with nothing but `go get`.

The baseline that earns that place:

- Pure Go, `CGO_ENABLED=0`, every GOOS/GOARCH including `js/wasm` and `wasip1`.
- Zero-allocation parsing and steady-state screen updates with warmed caches (the README says what that covers);
  every bound on work and memory is a budget the caller can set.
- Hostile input is the normal case. Damaged or malicious input changes less on the screen. It never panics, never
  grows memory past its budget and never blocks.
- Correctness is measured and published: differential fuzzing against libghostty-vt, vttest, esctest and a corpus of
  recorded sessions, with a table in the README like cera's table against MuPDF.

## 2. What sets it apart

Five features that are new in the terminal world, or new as a library, and that our existing code makes cheap.

### 2.1 Headless rendering: PNG, GIF, PDF, golden tests

The same model renders anywhere with the same pixels: in a window, in a browser, on a server without a GPU.

- PNG and animated GIF of a session with no browser. charm/vhs today drives ttyd and a headless Chromium.
- **Vector PDF with selectable, searchable text**, through cera's public editor (`cera.NewEditor`, `AddPage`,
  `Draw` with a `Canvas`: `FillRect`, `DrawText` with a `CanvasFont`, `DrawImage`, `Save`). A `CanvasFont` embeds a
  subset of a TrueType or OpenType program with a `/ToUnicode` map, so a session or its scrollback becomes a
  document set in real fonts that viewers can search and copy from. Colour emoji go in as images.
- **Golden tests for TUIs**: pixel-exact PNG comparisons in CI with no GPU and no cgo, plus a text form for review.
  In the Go TUI ecosystem (Bubble Tea and others) this is a real need.
- Thumbnails of many sessions, rendered in bands on all cores.

Base: stilus (bands, worker pool, zero allocations), the text layer from lux, cera's editor and canvas. Effort: low
to medium.

### 2.2 Deterministic recording and replay with screen digests

The model is a pure function, `(state, event) → state`, where an event is a byte chunk, a resize or a reply. There
is no clock and no randomness inside, and time enters only as an event. So:

- A recording (the event stream) replays exactly, on any platform.
- Snapshots every N KiB make replay seekable: jump to "the screen when the prompt asked for approval".
- **A screen digest**: a canonical encoding of the visible state and its hash. A program can bind it into a record,
  so that "the person saw exactly this screen" becomes checkable. No terminal offers a verifiable screen state today.
- The snapshot is also the handoff format: a session holder can restart or upgrade without losing the screen, and a
  view can move from one device to another.

Base: the Elm-style update loop in lux. Effort: low, because it falls out of a clean model.

### 2.3 A policy for control sequences

Terminals have a long record of escape-sequence vulnerabilities: reported titles, DECRQSS echoes, OSC 52 clipboard
writes, spoofed hyperlinks, notifications, file and image transfer. pinax classifies every sequence it understands
and asks a policy what to do with each class:

| class | examples | choices |
|---|---|---|
| query replies | DA, DSR, DECRQSS, XTVERSION, OSC 10/11 colour queries | answer, drop; colours and cell size are what the host gave |
| clipboard | OSC 52 read and write | allow, ask, drop |
| links | OSC 8, web and mail apart from all others | allow, drop |
| notifications | OSC 9, 777; 99 later | pass up, ask, drop |
| titles, icons | OSC 0/1/2, title reporting | set, set but never report, drop |
| images | kitty graphics, and apart from it images from files | allow, drop; off by default ([0007](adr/0007-kitty-graphics.md)) |
| transfer | iTerm2 file transfer, sixel | not implemented |

The policy is a small Go interface with a strict default. A program can supply a compiled policy module (for
example a starc module), so the rules can be reviewed and signed like any other
policy. Replies go only through an explicit reply sink, never straight back into the PTY.

Effort: medium. What is new is a structured, reviewable policy instead of scattered settings.

### 2.4 Reflow per viewer

tmux forces every client down to the smallest size. pinax keeps logical lines with wrap marks, as reflow needs
anyway, so a read-only viewer can see the same screen reflowed to its own width: a phone reads a 200-column session
in 50 columns without the program resizing. Writing viewers still share one size.

Effort: medium, mostly shared with reflow on resize.

### 2.5 Semantic blocks

Shell integration (OSC 133: prompt, command, output, exit code) and agent turn boundaries (hooks that emit marks)
make the scrollback a list of blocks:

- "the output of the last command", "wait for the next prompt", "is the program waiting for input": an expect API
  for tests and tools.
- Blocks as accessibility elements for VoiceOver, UIA and AT-SPI. Terminals are traditionally weak here. pinax offers the
  tree and what is new, and hosts bring it to the system: see [0008](adr/0008-accessibility.md).

Effort: low to medium.

### Smaller, and easy

- A SIMD fast path in the parser: scan for ESC and C0, copy printable runs in bulk. Done, with one for drawing too: see
  [ADR 0006](adr/0006-simd.md).
- A compact cell: 8 bytes for the common case, with interned attributes and an overflow table for grapheme clusters
  and hyperlinks.

## 3. Non-goals

- A terminal application. pinax ships examples and a test viewer, not a product.
- PTY handling, process control, session holding, transport. Those are the user's: a session holder, an app, a CI tool.
- Image protocols in the first version. The kitty graphics protocol came after it, see [0007](adr/0007-kitty-graphics.md).
- Nothing specific to one user. Digests and the policy are general features.

## 4. Architecture

| layer | package | source |
|---|---|---|
| parser: UTF-8, C0/C1, CSI, OSC, DCS, APC, SOS/PM, with budgets | `pinax/parse` | new; state machine after Paul Williams' DEC parser (vt100.net), as Alacritty, Ghostty and Charm use it |
| screen model: primary and alternate screens, margins (DECSTBM, DECSLRM), tabs, SGR (true colour, underline styles and colours), modes, logical lines, scrollback ring with a byte budget, damage per row | `pinax/screen` | new |
| control-sequence policy and reply sink | `pinax/policy` | new |
| input: keys (legacy, xterm modifyOtherKeys, kitty keyboard protocol), mouse (1000/1002/1003/1006), bracketed paste, focus | `pinax/input` | new |
| recording, replay, snapshots, digests | `pinax/record` | new |
| semantic blocks, expect API | `pinax/blocks`, `pinax/expect` | new |
| accessibility: a tree of commands, and news to read out | `pinax/access` | new |
| tests of terminal programs with golden files; Bubble Tea in a module of its own | `pinax/tuitest`, `pinax/tuitest/bubble` | new |
| Unicode: grapheme clusters, cell width, generated tables | `pinax/uni` | new, generated from the Unicode Character Database; `rivo/uniseg` (as lux uses it) as test oracle only |
| text: font loading, fallback chain, glyph atlas, colour emoji, optional shaping | `pinax/text` | new, after the example of lux; see section 5 |
| renderer: cells to pixels in bands, cursor, selection, damage-driven redraw | `pinax/render` | new, on stilus |
| export: PNG, GIF, PDF | `pinax/export` | new; PNG streamed by band (as cera does), PDF through cera's public editor and canvas |
| conformance: differential fuzzing, vttest/esctest runners, session corpus | `internal/conformance` | new; libghostty-vt through cgo **in tests only**, behind a build tag |

The core packages (`parse`, `screen`, `policy`, `input`, `record`, `blocks`, `uni`) depend on the standard library
only. Rendering and export add stilus and the text layer. A host-side user, such as a session holder that only
keeps state, links no font or rasterizer code.

### 4.1 The model

- Rows hold cells. A row carries a wrap flag, so logical lines survive and reflow and per-viewer reflow work on
  them.
- Attributes are interned: a cell stores an index, and the attribute table is budgeted and compacted.
- Grapheme clusters beyond one code point and hyperlinks live in side tables that are referenced from the cell.
- Damage is tracked per row and per span, so a renderer draws only changed bands. Scrolling is a shift plus newly
  exposed rows.
- Synchronized output (mode 2026) holds damage until the end of the update.
- Scrollback is a ring of rows with a byte budget. Old rows are dropped or compressed, never kept without limit.

### 4.2 Determinism

`screen.Apply(event)` is the only way to change state. There is no goroutine, no timer and no clock inside. Cursor
blinking, bell timing and similar behaviour belong to the renderer and the host. The canonical snapshot encoding is
specified, versioned and fuzzed, and the digest is a hash of it.

### 4.3 Rendering

- A glyph atlas is filled lazily. stilus rasterizes each glyph once at the cell size, with colour emoji from CBDT,
  sbix and COLR.
- Each frame copies changed cells from the atlas in bands. Background runs are filled as spans.
- Workers draw bands on all cores natively, and in one worker per band group in a browser (Web Workers,
  OffscreenCanvas). In the browser the main thread never draws.
- A GPU path (atlas texture plus a cell shader, on Metal or WebGPU) is optional and later. lux's wgpu renderer is
  the reference.

### 4.4 Performance expectations

Estimated from measured numbers:

- lux on an Apple M4: a 1920×1080 "dashboard" frame (text, gradients, shadows) takes 4.3 ms with stilus on all
  cores and 15.8 ms on one core (`lux/docs/cpu-renderer-benchmark.md`).
- cera in WebAssembly takes 2.6× its native time on V8 and 5.8× on wazero (`cera/docs/performance.md`).

A terminal frame is lighter (atlas copies and background spans), and most frames redraw a few rows. The expectation
is smooth native rendering on macOS and iOS, and good rendering in browsers with damage-driven bands off the main
thread. A full 1080p redraw on one WebAssembly core is the tight case. The first benchmark milestone checks these
numbers.

## 5. Text handling from lux

> **Decided since:** `text` was written new and not taken from lux. Way B came true as well: fonts and shaping are in
> forma, which `text` uses since [0005](adr/0005-forma.md). The rest of this section is the original plan.

lux (`internal/text`, about 5,100 lines, and `fonts`) already has what the renderer needs: a glyph atlas (bitmap
and MSDF, keyed by glyph ID after GSUB, rasterized in the background), shaping through go-text/typesetting and sfnt,
CBDT colour emoji, grapheme handling, BiDi and line breaking, IME messages (`input/ime.go`) and accessibility
bridges (`a11y`).

lux is under PolyForm Noncommercial with a commercial option, and pinax is meant to be MIT like stilus and cera.
Taking code over therefore means the owner relicenses those parts under MIT.

**Two ways:**

| | A: take it into `pinax/text` | B: extract a library of its own |
|---|---|---|
| what | copy and adapt the text layer as a public package of pinax | a separate module (working name *littera*) used by pinax, a lux successor and possibly cera |
| for | one repository to maintain; free to cut what a terminal does not need (BiDi paragraphs, rich text) | one text stack instead of three (lux, cera and pinax each have their own glyph handling today) |
| against | a second consumer would later import pinax for text, or copy it again | one more repository for one person; its API has to serve several consumers from the start |

**Proposal:** start with A, but write `pinax/text` so that it imports nothing from pinax. Extract it (B) when a
second consumer actually imports it. The move is then mechanical.

**Unify the font stack while taking it over.** lux reads and rasterizes glyphs through `golang.org/x/image`
(`font/opentype`, `sfnt`, `vector`), and cera through go-opentype/opentype and stilus. pinax first read and shaped with
go-text/typesetting, which was measured to be 9 to 23 times as fast as go-opentype
([0003](adr/0003-fonts.md)). forma has replaced it ([0005](adr/0005-forma.md)); stilus rasterizes.

## 6. Dependencies

| dependency | why | where |
|---|---|---|
| standard library | | everywhere |
| timzifer/stilus (MIT) | rasterizing, bands, compositing | `render`, `export` |
| timzifer/forma (MIT) | font programs, shaping, coloured glyphs | `text` |
| timzifer/cera (MIT) | PDF export through its editor and canvas; it brings its own dependencies (codecs, Brotli) | `export/pdf` only, a module of its own, so that other users do not depend on it |
| libghostty-vt | differential oracle | tests only, cgo, build tag |

Each further dependency needs a recorded decision in `docs/adr/`.

## 7. Testing and measurement

- Every parser and decoder ships with a fuzz test: the escape parser, the snapshot decoder, the recording format.
- Differential fuzzing: the same input into pinax and libghostty-vt, then compare screens, cursor, modes and replies.
  Differences are either fixed or recorded as intended, with a reason.
- vttest and esctest as automated runs, with their scores in the README.
- A session corpus of recordings: Claude Code, vim, htop, less, a shell with OSC 133, tmux running inside pinax,
  wide and combining characters, and right-to-left text. Every recording has a golden screen and golden PNGs.
- Benchmarks with numbers in the README: parser throughput (plain text, SGR-heavy, cursor-heavy), apply cost per
  event, frame cost for full and damage-driven redraws at common sizes, natively (amd64, arm64) and in WebAssembly
  (V8, wazero).
- Budgets: tests that feed input designed to exhaust each budget (attribute table, side tables, OSC length,
  scrollback) and check that memory stays bounded.

## 8. Milestones

| | content | done when |
|---|---|---|
| M1 | parser, screen model without scrollback, SGR, modes, damage; differential fuzzing harness | Claude Code, vim, htop and less render correctly in a golden text comparison |
| M2 | scrollback ring, reflow on resize, wide characters and grapheme clusters, synchronized output | resize during output matches libghostty-vt on the corpus |
| M3 | renderer on stilus with the text layer from lux, PNG export, golden PNG tests | a TUI golden test runs in CI without a GPU |
| M4 | recording, replay, snapshots, digests | a recording replays bit-exactly on amd64, arm64 and WebAssembly |
| M5 | control-sequence policy, input encoding (kitty keyboard, mouse), reply sink | the default policy refuses every class of known escape-sequence attacks in the corpus |
| M6 | semantic blocks, per-viewer reflow, GIF and PDF export, WebAssembly viewer example | a read-only viewer at 50 columns follows a 200-column session |

## 9. Typical use

A program that holds terminal sessions and shows them elsewhere uses:

- on the host: `parse`, `screen`, `policy`, `record`, with no rendering (state for reattach, screen text, query
  replies under a fixed policy, digests);
- in clients: `render`, `input`, `blocks`, and per-viewer reflow for a phone.

## 10. Open questions

- The name and scope of an extracted text library (section 5, way B).
