"""Sends each case to the terminal it runs in, reads the state back with CPR, DECRQCRA and XTREPORTSGR, and writes it to
the file given. TestXterm in conformance does the same with pinax."""
import json, os, re, select, sys, termios, tty

CASES = json.load(open("/cases.json"))


def ask(q, end):
    os.write(1, q.encode())
    b = b""
    while not b.endswith(end):
        if not select.select([0], [], [], 1)[0]:
            return "none"
        b += os.read(0, 1000)
    return b.decode(errors="replace")


old = termios.tcgetattr(0)
tty.setraw(0)
out = open(sys.argv[1], "w")
for name, seq in CASES.items():
    ask("\x1bc\x1b[!p\x1b[?69l\x1b[?40l\x1b[H\x1b[2J" + seq + "\x1b[5n", b"n")
    pos = ask("\x1b[6n", b"R")
    ask("\x1b[?6l\x1b[5n", b"n")
    cells = []
    for y in range(1, 7):
        for x in range(1, 13):
            at = f"{y};{x};{y};{x}"
            r = ask(f"\x1b[1;1;{at}*y", b"\\")
            m = re.search(r"!~([0-9A-F]+)", r)
            v = int(m[1], 16) if m else 0
            sgr = re.sub(r"[^0-9;:]", "", ask(f"\x1b[{at}#|", b"m"))
            ch = " " if v in (0, 32) else chr(v)
            if ch != " " or sgr not in ("", "0"):
                cells.append(f"{y},{x}:{ch}[{sgr}]")
    out.write(f"{name}\t{pos[1:]}\t{' '.join(cells)}\n")
    out.flush()
termios.tcsetattr(0, termios.TCSADRAIN, old)
