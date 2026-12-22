#!/bin/sh
# Makes NotoColorEmoji-subset.ttf, which the tests draw emoji with, from the
# NotoColorEmoji.ttf given as the first argument. Needs Docker.
# Noto Color Emoji is under the SIL Open Font License, see ../../fonts/OFL.txt.
set -e
dir=$(cd "$(dirname "$0")" && pwd)
src=$(cd "$(dirname "$1")" && pwd)/$(basename "$1")
docker run --rm -v "$src:/in.ttf:ro" -v "$dir:/out" python:3.13-slim sh -c '
pip -q install --root-user-action=ignore fonttools==4.60.1
pyftsubset /in.ttf --text="😀👩👧👨❤👍🏽🇩🇪⌚" --unicodes=200D,FE0F --output-file=/out/NotoColorEmoji-subset.ttf'
