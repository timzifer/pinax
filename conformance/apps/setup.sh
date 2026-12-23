# Files for the programs to show, the same each time.
set -e
export GIT_AUTHOR_DATE="2026-01-02T03:04:05Z" GIT_COMMITTER_DATE="2026-01-02T03:04:05Z"
git config --global user.name Tester
git config --global user.email tester@example.com
git config --global init.defaultBranch main
# No tips, which are chosen at random.
mkdir -p ~/.config/lazygit
printf 'disableStartupPopups: true\ngui:\n  showRandomTip: false\n' > ~/.config/lazygit/config.yml
mkdir -p ~/work/docs ~/work/src
cd ~/work
cat > README.md <<'END'
# Sample

Some **bold**, *italic*, ~~struck~~ and `code` text, with a [link](https://example.com/).

- one
- two: 世界 and 😀
  1. nested

> A quote that is long enough to wrap in a narrow terminal, since it goes on and on.

| Name | Value |
|------|------:|
| a    |     1 |
| 東京 |  37.4 |

```go
func main() {
	fmt.Println("hello")
}
```
END
cat > data.json <<'END'
{"name": "sample", "count": 3, "ok": true, "none": null, "cities": [{"name": "東京", "mio": 37.4}, {"name": "Delhi", "mio": 28.5}, {"name": "São Paulo", "mio": 21.7}], "text": "a \"quoted\" word and 😀", "nested": {"a": {"b": {"c": [1, 2, 3]}}}}
END
printf 'package main\n\nfunc main() {\n\tprintln("one")\n}\n' > src/main.go
seq 1 400 > docs/numbers.txt
head -c 200000 /dev/zero > docs/zero.bin
git init -q
git add .
git commit -qm "First commit"
printf 'package main\n\nfunc main() {\n\tprintln("one")\n\tprintln("世界", 2)\n}\n' > src/main.go
git commit -qam "Print more"
sed -i 's/one/1/' src/main.go
echo "untracked" > notes.txt
find . -exec touch -d 2026-01-02T03:04:05Z {} +
