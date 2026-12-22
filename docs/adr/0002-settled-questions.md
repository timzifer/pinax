# 0002: Questions the concept left open

- Status: accepted
- Date: 2026-12-22

| question | decision |
|---|---|
| reference where terminals differ | xterm for classic VT sequences, Ghostty for modern ones (kitty keyboard, graphemes, reflow); see `docs/deviations.md` |
| a policy that asks | the model reports the request as an effect and goes on; the host's answer comes back as an event of its own and is recorded |
| recording | opt-in; the header holds the budgets, the policy and the version of Unicode, since all of them shape the state |
| replies without a viewer | fixed values, since programs wait for them |
| snapshot | a specified, versioned byte format; the digest is SHA-256 |
| policy and replies | part of M1, since programs query the terminal when they start |
| selection, copying, search | in scope, with the scrollback in M2 |
| shaping | go-opentype in place of go-text/typesetting, if it is at least as fast; it is not, see [0003](0003-fonts.md) |
| colour emoji | CBDT first, then COLRv1, then sbix |
| text layer | in this repository first; it imports nothing from pinax, so that it can move out |
| license | MIT, including what is taken from lux |
