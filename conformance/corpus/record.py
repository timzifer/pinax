"""Runs each program in a pty of 80x24, types its keys and saves its output to /out/NAME.vt.

Queries are answered as a plain xterm would, since some programs wait for that.
"""
import fcntl, os, pty, re, select, struct, sys, termios, time

SESSIONS = {
    "vim": (["vim", "-u", "NONE", "-c", "syntax on", "-c", "set number", "sample.txt"],
            ["jjj", "A more\x1b", "Go new 世界 line\x1b", "gg", "\x06", "\x02", ":split\r", ":vsplit\r", "dd", "u", ":set nowrap\r"]),
    "less": (["less", "-N", "sample.txt"], [" ", "j", "k", "/fox\r", "n", "G", "g"]),
    "htop": (["htop", "-d", "2"], ["j", "j", "\x1bOQ", "\x1b", "t"]),
    "nano": (["nano", "sample.txt"], ["hello ", "\x16", "\x19", "\x0b"]),
    "mc": (["mc", "-u"], ["\t", "\x1b[B", "\x1b[B", "\x1b9", "\x1b[B", "\x1b\x1b"]),
    "vttest1": (["vttest", "24x80.80"], ["1\r"] + ["\r"] * 7),
    "vttest2": (["vttest", "24x80.80"], ["2\r"] + ["\r"] * 16),
    "vttest3": (["vttest", "24x80.80"], ["8\r"] + ["\r"] * 14),
    "vttest4": (["vttest", "24x80.80"], ["11\r", "4\r", "2\r"] + ["\r"] * 8),
    "vttest5": (["vttest", "24x80.80"], ["11\r", "2\r", "7\r"] + ["\r"] * 14),
    "tmux": (["tmux", "-f", "/dev/null", "new", "sh"],
             ["ls --color /\r", "\x02%", "cat sample.txt\r", "\x02\"", "seq 40\r", "\x02o"]),
}
REPLIES = [(rb"\x1b\[0?c", b"\x1b[?62;22c"), (rb"\x1b\[>0?c", b"\x1b[>41;354;0c"), (rb"\x1b\[6n", b"\x1b[1;1R")]


def record(argv, keys):
    pid, fd = pty.fork()
    if pid == 0:
        time.sleep(0.2)
        os.execvp(argv[0], argv)
    fcntl.ioctl(fd, termios.TIOCSWINSZ, struct.pack("HHHH", 24, 80, 0, 0))
    out = b""

    def drain(quiet):
        nonlocal out
        end = time.time() + 3
        while time.time() < end and select.select([fd], [], [], quiet)[0]:
            try:
                b = os.read(fd, 65536)
            except OSError:
                return
            out += b
            for pat, reply in REPLIES:
                for _ in re.findall(pat, b):
                    os.write(fd, reply)

    drain(0.8)
    for k in keys:
        os.write(fd, k.encode())
        drain(0.3)
    os.kill(pid, 9)
    return out


for name in sys.argv[1:] or SESSIONS:
    data = record(*SESSIONS[name])
    # Without mode 40, terminals ignore the switch to 132 columns. pinax leaves the size to the host in any case.
    data = data.replace(b"\x1b[?40h", b"")
    with open(f"/out/{name}.vt", "wb") as f:
        f.write(data)
    print(name, len(data))
