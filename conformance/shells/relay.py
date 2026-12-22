"""Runs a program behind a PTY of 60x12 and connects it to the standard streams.

It ends with the program, or when its input ends."""
import fcntl
import os
import pty
import select
import struct
import sys
import termios

pid, tty = pty.fork()
if pid == 0:
    fcntl.ioctl(0, termios.TIOCSWINSZ, struct.pack("HHHH", 12, 60, 0, 0))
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
