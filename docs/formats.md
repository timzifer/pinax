# Formats

Three byte formats, each with a version in its first line. A reader refuses other versions. Before pinax 1.0 they may
change without a way to convert.

`num` is an unsigned LEB128 number (Go's uvarint), `int` a zigzag one (varint), `flag` a byte 0 or 1, `bytes` a `num`
and that many bytes. A colour is a number: 0 for the default, `1<<24 | index`, or `2<<24 | r<<16 | g<<8 | b`.

## Visible screen (`screen.AppendVisible`), hashed with SHA-256 for the digest

1. `pinax screen 1\n`
2. columns and rows (`num`); reverse video, mode 5 (`flag`)
3. cursor visible (`flag`), and only if so: column, row, shape (`num`: default, block, underline, bar), blinking (`flag`)
4. 259 colours set by the program, 4 bytes each, big endian: palette, foreground, background, cursor; 0 if not set
5. every cell, row by row:
   - a byte: 0 narrow, 1 first half of a wide character, 2 second half, 3 filler at the end of a row; plus 4 if the style
     differs from that of the cell before (at first, from the default style)
   - with 4 set: foreground, background and underline colour (4 bytes each, big endian), attributes (`num`, bits from 0:
     bold, faint, italic, blink, inverse, invisible, strikethrough, overline), underline (`num`, as in SGR 4:n), address of
     the link (`bytes`)
   - the text in UTF-8 (`bytes`); a blank has none

Not included, as they are not on the screen: scrollback, modes, title, colours of the host. The text of invisible cells
is included. The digest says what the terminal held, not what a person saw: fonts and the renderer are not part of it.

## Snapshot (`screen.AppendSnapshot`)

`pinax snapshot 1\n`, the version of Unicode, the size and the budgets, then all state in the order of
`screen/snapshot.go`: parser, links, clusters, styles, scrollback, both screens, modes, marks of the shell. A row is
`cells<<1 | wrapped`, runs of `count, style<<2 | width`, and a number for the text of each cell that can have one: a code
point, or 0x110000 plus the index of a cluster. Restoring checks every reference.

## Recording (`record`)

`pinax recording 1\n`, then events: a byte for the kind, microseconds since the event before (`num`), content (`bytes`).
A reader skips kinds it does not know, and an event that is cut off at the end.

| kind | content |
|---|---|
| `p` | first and once: version of Unicode (`bytes`); columns, rows, the budgets String, Styles, Clusters, ClusterBytes, Links, LinkBytes, Scrollback, width and height of a cell (`int`); 259 colours (r, g, b); the policy (`bytes`, a decision for each class, or empty if the policy is code) |
| `o` | output of the program |
| `r` | new size: columns and rows (`num`) |
| `i` | input sent to the program |
| `m` | name of a mark |
| `h` | digest of the screen |
| `k` | snapshot; as the first event it is the state to begin with |
| `d` | what a policy that is code decided during the next event, a byte each |

A recording holds everything that was shown. It is neither encrypted nor signed; the digests show accidents and
differences between versions, not forgery, since whoever changes a recording can change them too.
