# 0008: Accessibility as a tree and as news, without the interfaces of systems

- Status: accepted
- Date: 2026-12-24

## Context

A terminal draws pixels, so a screen reader finds nothing in it unless the host tells what is there. The concept wants
blocks of commands as elements for VoiceOver, UI Automation and AT-SPI. The bridges to these need a window, which pinax
does not have.

## Decision

- The package `access` offers what every host needs, whatever the system: `Tree` returns commands with prompt, input,
  output, links and images, and a `Reader` tells what is new.
- It holds places (`screen.Range`), states and texts of the session, but no sentences of its own. Those are up to the host
  and its language.
- The `Reader` has no clock, as the model has none. The host calls it when the terminal has been quiet for a moment, so a
  progress bar is read once and not a hundred times. Long output is cut to its newest rows, with the number of those
  left out.
- What is typed is reported apart from output, as screen readers echo keys themselves.
- In programs that use the whole screen, only the line of the cursor is news. What else changes there means nothing by
  itself.
- `Plain` leaves out lines, blocks and other characters that are only to be seen.

`examples/viewer` shows it with HTML: headings for commands, real links and a log.

## Consequences

- Bridges to the systems belong to the hosts, or to a library with windows.
- Without marks of the shell (OSC 133) the tree is one text.
- Everything in the tree comes from the program, and a host must treat it as such. Addresses of links have passed the
  policy.
- The page of the viewer was checked in its DOM, but not yet with a screen reader and somebody who uses one.
