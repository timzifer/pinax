xterm -version >&2
Xvfb :9 -screen 0 1024x768x24 >/dev/null 2>&1 &
sleep 1
DISPLAY=:9 timeout 100 xterm -geometry 12x6 -u8 -fa Monospace -fs 8 -ti vt420 -xrm 'XTerm*allowWindowOps: true' \
  -xrm 'XTerm*disallowedWindowOps:' -xrm 'XTerm*disallowedColorOps:' -xrm 'XTerm*checksumExtension: 31' \
  -e python3 /probe.py "$1"
