# 0004: Tests of terminal programs, with Bubble Tea in a module of its own

- Status: accepted
- Date: 2026-12-23

## Context

Golden tests of terminal programs are one of the reasons for pinax. Most such programs in Go use Bubble Tea. Its tests
should not need a PTY, and users of pinax who do not use Bubble Tea should not get it as a dependency.

## Decision

- `tuitest` works with anything that reads and writes bytes, and needs no more dependencies than `render`.
- `tuitest/bubble` is a module of its own. It depends on Bubble Tea v2 and colorprofile; Bubbles, Lip Gloss and
  creack/pty are for its tests.
- A golden file is a text with all visible styles, and a picture beside it. The text says what is wrong, the picture
  what it looks like. Pictures may differ by 2 of 255 in a channel, as processors round floats differently.
- `Golden` waits until the screen is right, so tests need no pauses. The price: a failing test takes the whole timeout.
- Golden files are written with the environment variable `PINAX_UPDATE`. A flag `-update` would collide with those that
  other packages define.

## Consequences

- Without a PTY, Bubble Tea expects that the terminal turns LF into CR LF, and finds no colours. `bubble` does the one
  and sets the other. `TestPTY` runs the same program in a real PTY against the same golden files.
- The program in these tests also tests pinax: its output is part of the corpus that is compared with libghostty-vt.
- `TestApps` in `conformance/` uses real programs in a container (`conformance/apps`), made with Bubble Tea 1 and 2, gocui,
  tview and tcell. They are fixed in version and show nothing random. creack/pty is a dependency of that module only.
