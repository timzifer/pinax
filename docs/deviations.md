# Deviations from other terminals

For classic VT sequences xterm is the reference, for modern features Ghostty (libghostty-vt 1.4.0). What xterm does was
looked up in xterm 398 with the probes in `conformance/xterm`; the results are in `xterm.tsv` there, and `TestXterm`
compares pinax with them.

## From Ghostty

The random comparison in `conformance/` avoids or normalizes these cases.

| case | pinax, as xterm | Ghostty |
|---|---|---|
| parameter 0 for ICH, DCH, SU, HPR, CHT, CBT, REP | counts as 1 | does nothing |
| extra parameters, as in `CSI 2;3 C` | ignored | the sequence is dropped |
| empty last parameter, as in `CSI 1; m` | counts as 0 | ignored |
| more than the maximum number of parameters | the first 32 are used | the sequence is dropped |
| DEL in text | ignored | a cell with U+007F |
| REP | repeats only a character directly before it | repeats the last character printed |
| screen cleared by mode 1049 | takes the current background | takes the default background |
| mouse modes 9, 1000, 1002 and 1003, one after the other | only the last is on, also for DECRQM | all are reported as on; the last counts |
| DECALN | fills in the default colours and keeps the pen | fills in the colours of the pen and resets the rest |

These are pinax's own choice:

| case | pinax | Ghostty | why |
|---|---|---|---|
| marks of OSC 133 when rows move inside the screen (IL, DL, scrolling in a region) | the marks stay where they are | they move with the row | shells do not do this at a prompt |
| ED 2 with a prompt marked by OSC 133 | clears in place | may scroll into the scrollback | the simpler rule |
| DCS cancelled by CAN or SUB | dropped | still carried out | hostile input |
| background of the last cell of a row, where a wide character did not fit that is gone since | stays until the cell is erased | may change when other cells of the row are erased | erasing touches only its cells |
| character that becomes wide after CBT left the edge with a wrap pending | the wrap is off | the next character wraps in the middle of the row | looks like an oversight |
| protected character written over a wide one | protected | not protected | looks like an oversight |
| wide character to the right of the margins, with the character set for lines in use | wraps as without it, and as in xterm | wraps later | looks like an oversight |
| string over its budget | dropped | cut | half a title or address is worse than none |
| variation selector after an emoji that takes a skin tone, mode 2027 off | kept, as after other emoji; a skin tone then stands alone | dropped | looks like an oversight |
| wide cluster in a region of one column, mode 2027 on | stays narrow | moves on without end of the row | no half characters |
| mark of the empty cell where a wide character wrapped | cleared with the character | in some cases kept or lost | not visible |

Images, compared on 2026-12-27 with 205 commands in kitty 0.41.1 and Ghostty 1.4.0: replies and cursor in both, pictures in
kitty only. Where both agree, pinax does the same, except for the codes of some errors. Where they do not:

| case | pinax | kitty | Ghostty |
|---|---|---|---|
| image at the bottom of a scrolling region | scrolls the region | goes on below it | as pinax |
| reverse index at the top | the image moves with the text | as pinax | the image stays |
| ED 3 | keeps images on the screen | removes all | as pinax |
| up to 10 bytes too many in raw pixels | accepted | as pinax | an error |
| unknown key in a command | ignored | the command is dropped | as pinax |
| rows of a part without `r` | from its height | sometimes one more | as pinax |
| two images with the same z-index | the higher id is in front, as the protocol says | the order may differ | not looked at |

Input and links:

| case | pinax | Ghostty | why |
|---|---|---|---|
| Enter in newline mode (ANSI mode 20) | CR LF | CR | as xterm |
| turning off a mouse format that is not on | no effect | back to the first format | as xterm |
| kitty protocol: Menu, media and volume keys, Hyper and Meta | sent | not sent | in the protocol |
| mouse buttons 10 and 11 | sent | not sent | as xterm |
| mouse format 1005 beyond column 2015 | not sent | sent with three bytes | as xterm |
| U+0080 to U+009F and invalid bytes in pasted text | spaces | kept | hostile input |
| control characters and direction marks in titles and notifications | removed | kept in part | hostile input |
| addresses of links with spaces, control or non-ASCII characters | no link | link | OSC 8 wants them encoded |

After a change of the size:

| case | pinax | Ghostty |
|---|---|---|
| a line wraps into a row that was erased since | the line ends there | joined with the next, unrelated line |
| cursor on a wide character that moves to the next row | stays on the character | on the empty cell before it |
| saved cursor behind the text of its row | treated like the cursor | moved to some place in the text |
| empty cell with a background, left by a wide character | keeps the background | lost if at the end of a line |
| empty cell with a link or underline at the end of a line, left by a wide character in a single column | dropped | kept |
| rows that get wider without a reflow | no longer count as wrapped | depends on the memory page |
| scrollback that gets narrower without a reflow | the text comes back with the width | cut |
| tab stops | kept, as xterm; new columns get the default | reset |

`driver.c` and `dump.go` recognize these states, and the comparison leaves such inputs out.

Joined characters: with `render.Options.Ligatures`, punctuation such as `->` is drawn as the font joins it, but not across
a change of the style. Arabic letters stay in their isolated forms. Joining them would need the text from right to left,
and a terminal shows cells in the order the program sends them; programs that support Arabic, such as Vim, send the
joined forms themselves.

## From xterm

| case | pinax | xterm | why |
|---|---|---|---|
| wide character pushed half over the edge by ICH | removed | half of it stays | no half characters |
| U+0080 to U+009F in UTF-8 text | ignored | C1 controls | as Ghostty; text should not hold hidden controls |
| `CSI 38;5 m` and `CSI 48;2;1;2 m`, cut short | ignored | missing values are 0 | as Ghostty |
| bold in one of the first 8 colours | the model keeps both | becomes the bright colour | left to the renderer |
| DECCOLM with mode 40 | clears the screen, keeps the size | resizes | the host owns the size |
| checksums of DECRQCRA | negated sum of characters, as DEC | depends on version and options | |

DA1, DA2, DA3 and XTVERSION identify pinax and differ by design.

Alt puts an ESC before the text (mode 1036) from the start, as in Ghostty; xterm needs a setting for that. Keys with Ctrl
that have no control character are sent as `CSI u`, and Shift+Enter as `CSI 27;2;13~`, also as in Ghostty.

## esctest2

525 of 640 tests pass, 43 are known bugs of xterm itself, and 72 fail. They ask for:

- moving, resizing or iconifying the window, and 132 columns: the host's business
- colours in CIE, TekHVC and RGBi notation, and xterm's special colours (OSC 5)
- the level and version numbers of xterm in DA1 and DA2
- conformance levels (DECSCL), status lines, title modes and a few modes of VT hardware
