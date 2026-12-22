# Deviations from other terminals

For classic VT sequences xterm is the reference, for modern features Ghostty (libghostty-vt 1.4.0). The random
comparison in `conformance/` avoids or normalizes the cases listed here.

| case | pinax | Ghostty | why |
|---|---|---|---|
| parameter 0 for ICH, DCH, SU, SD, HPR, CHT, CBT, REP | counts as 1 | does nothing | xterm |
| extra parameters, as in `CSI 1;2 A` | ignored | the sequence is dropped | xterm |
| empty last parameter, as in `CSI 1; m` | counts as 0 | ignored | xterm |
| more than the maximum number of parameters | the first 32 are used | the sequence is dropped | xterm |
| DEL in text | ignored | a cell with U+007F | xterm |
| ED 2 with a prompt marked by OSC 133 | clears in place | may scroll into the scrollback | xterm |
| DECCOLM | clears the screen, keeps the size | resizes | the host owns the size |
| OSC, DCS cancelled by CAN or SUB | dropped | a DCS is still carried out | hostile input |
| string over its budget | dropped | cut | half a title or address is worse than none |
| mark of the empty cell where a wide character wrapped | cleared with the character | in some cases kept or lost | not visible |

DA1, DA2, DA3 and XTVERSION identify pinax and differ by design.
