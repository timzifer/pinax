# 0007: Images with the kitty graphics protocol, and files only through the host

- Status: accepted
- Date: 2026-12-24

## Context

The concept left images out of the first version. The
[kitty graphics protocol](https://sw.kovidgoyal.net/kitty/graphics-protocol/) comes first, as sixel can use the same
model of images later. The parser already reads the APC strings that carry it.

A program sends the pixels themselves (`t=d`), or names a file (`t=f`), a temporary file (`t=t`) or shared memory
(`t=s`). The last three save the encoding of large images on the same machine, but the output of a program can come from
anyone, such as a log or a server behind SSH, and the terminal would open the file with the rights of its user:

- Raw pixels have no format to check, so almost any file can be shown as an image. Its content then is in the
  recording, the GIF and the PDF, which people pass on.
- Different errors, or the time to an answer, tell the sender which files exist. The protocol therefore asks for the same
  error for every failure to read.
- Opening a FIFO or a device can block, and a UNC path on Windows can log in to a foreign server.
- The terminal deletes the file of `t=t` after reading it.

Besides, the model does no I/O. If it read files, a replay would change when a file does, and in WebAssembly or in a
remote session the file is often not there.

## Decision

**Policy.** Two new classes, both dropped by default: `Image` for all commands of the protocol, and `ImageFile` in addition
for `t=f` and `t=t`. Ask counts as Drop for both, for the reason below. If `Image` is dropped, pinax does not answer, not
even a query (`a=q`), so programs see a terminal without images. If only `ImageFile` is dropped, a file gets the error for
a failure to read, and programs can fall back to `t=d`.

**Files.** The model never opens one. It calls a function in `screen.Options` that the host provides, with the path, offset,
size and whether the file is temporary. The host returns the bytes or refuses. Without the function, files are refused.

- The call is synchronous. The size of a PNG decides where the cursor goes, so an answer that comes later, as for the
  clipboard, would leave the output after it in the wrong place. A host that wants to ask a person has to do so before,
  for example once for each session.
- The bytes, or the refusal, are recorded before the event that asked for them, as the decisions of a policy that is code
  are (`d`). Replay uses them and calls no function.
- All failures give the program the same error. The host can log the real one.
- `imagefile`, a helper for hosts, reads only regular files in directories the host names, up to a limit. It
  opens them through `os.Root`, so that a link out of the directory does not help, not even one swapped in between. It deletes a temporary file
  only under the protocol's conditions: in a known temporary directory, with `tty-graphics-protocol` in the path.
- Shared memory is refused. It needs system calls for each platform, and programs can use the other ways.

**Model.** Images and placements belong to each of the two screens. Placements are anchored to a cell of a logical line, so
that they move with the text on scrolling and reflow, and go with their row when the scrollback drops it. Unicode
placeholders are ordinary cells, which `render` replaces with their part of the image. They come early, as they work
in programs that know nothing of images, such as tmux.

**Budgets.** New ones for the bytes of decoded images (64 MiB), the number of images and the number of placements (1024 each). The size in the header
of a PNG, or in the command, is checked before anything is decoded, and decompression stops at the size announced. Over
the budget, the oldest images go first, those without a placement before all others.

**Replies** hold only numbers that were parsed and written anew, and fixed texts.

**Size of a cell.** Without `CellWidth` and `CellHeight`, images are off, as their size in cells is not known.

**Formats.** All three get version 2. The visible screen, and so the digest, holds each visible placement with the SHA-256 of the
decoded pixels. The snapshot holds the images, with their pixels. A recorder makes the
next snapshot only after eight times its size in output, so that images that stay do not fill a recording. The recording gets a kind for the content of files; its version has to change as
well, since old readers skip kinds they do not know and would replay something else.

**Dependencies.** None; `image/png` and `compress/zlib` are in the standard library.

## Steps

1. Policy, budgets, direct transmission of PNG, RGB and RGBA, queries, placement, deletion, snapshot and digest, fuzzing.
2. `render` with z-index, PNG and GIF; then PDF.
3. Unicode placeholders.
4. Files, with the helper.
5. Later: relative placements, animation, sixel.

## Consequences

- Recordings made before do not open in the new version. Before 1.0 the formats may change, so this should come early.
- Programs that send images only through shared memory show none.
- Recordings with files hold their content. Hosts that turn on `ImageFile` should say so to their users.

- Images keep their size in cells when the width of the screen changes, and move with the cell they were placed at. An
  image goes on a change of the width if the scrollback has dropped its first row. A `Viewer` makes images smaller that are
  wider than its view.
- The parts of the protocol that are missing get an error, so that programs notice.

## Comparison

The model was written from the text of the protocol, and compared with kitty and Ghostty after v0.2.0. This showed that clearing
the screen also forgets images that nothing shows, that images stay when lines are inserted or deleted, and that some
errors are none. What is left is in [deviations.md](../deviations.md).
