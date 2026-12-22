"""Runs a program behind a PTY of $COLUMNS x $LINES, or 60x12, and connects it to the standard streams.

It ends with the program, or when its input ends."""
import fcntl
import os
import pty
import select
import struct
import sys
import termios

cols, rows = int(os.environ.pop("COLUMNS", 60)), int(os.environ.pop("LINES", 12))
pid, tty = pty.fork()
if pid == 0:
    fcntl.ioctl(0, termios.TIOCSWINSZ, struct.pack("HHHH", rows, cols, 0, 0))
    os.execvp(sys.argv[1], sys.argv[1:])
while True:
    ready = select.select([0, tty], [], [])[0]
    try:
        if tty in ready:
            os.write(1, os.read(tty, 65536))
        if 0 in ready:
            data = os.read(0, 65536)
            if not data:
                break
            while data:
                data = data[os.write(tty, data):]
    except OSError:  # the program has ended
        break
