#!/bin/sh
# Runs esctest2 in three parts at once and prints the failures and the sum.
# Usage: run.sh OUTPUT-DIRECTORY
set -e
mkdir -p "$1"
out=$(cd "$1" && pwd)
part() {
  docker run --rm -v "$out:/out" pinax-esctest timeout 120 /ptyhost -o /out/screen$1.txt \
    python3 esctest.py --expected-terminal=xterm --max-vt-level=4 --timeout=0.2 --no-print-logs \
    --xterm-margin-opts=5 --xterm-reverse-wrap=400 --logfile=/out/esctest$1.log --include="$2"
}
part 1 '\.test_(DEC[A-Q]|[A-C])' &
part 2 '\.test_DEC[R-Z]' &
part 3 '\.test_(D[^E]|[E-Z])' &
wait
python3 - "$out" <<'P'
import re, sys
passed, bugs, failed = 0, 0, []
for i in "123":
    text = open(f"{sys.argv[1]}/esctest{i}.log", errors="replace").read()
    head, _, tail = text.rpartition("*** ")
    m = re.match(r"(\d+) tests? passed, (\d+) known bugs?(?:, (\d+) TESTS? FAILED)?", tail)
    if not m:
        sys.exit(f"part {i} did not finish")
    passed += int(m[1])
    bugs += int(m[2])
    names = re.findall(r"^\w+Tests\.(test_\w+)", tail, re.M)
    if len(names) != int(m[3] or 0):
        sys.exit(f"part {i}: {len(names)} names for {m[3]} failures")
    failed += names
print("\n".join(sorted(failed)))
print(f"{passed} passed, {bugs} known bugs, {len(failed)} failed")
P
