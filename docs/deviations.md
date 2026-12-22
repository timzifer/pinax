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
| DECALN | fills in the default colours and keeps the pen | fills in the colours of the pen and resets the rest |

These are pinax's own choice:

| case | pinax | Ghostty | why |
|---|---|---|---|
| ED 2 with a prompt marked by OSC 133 | clears in place | may scroll into the scrollback | the simpler rule |
| DCS cancelled by CAN or SUB | dropped | still carried out | hostile input |
| string over its budget | dropped | cut | half a title or address is worse than none |
| mark of the empty cell where a wide character wrapped | cleared with the character | in some cases kept or lost | not visible |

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

## esctest2

525 of 640 tests pass, 43 are known bugs of xterm itself, and 72 fail. They ask for:

- moving, resizing or iconifying the window, and 132 columns: the host's business
- colours in CIE, TekHVC and RGBi notation, and xterm's special colours (OSC 5)
- the level and version numbers of xterm in DA1 and DA2
- conformance levels (DECSCL), status lines, title modes and a few modes of VT hardware
