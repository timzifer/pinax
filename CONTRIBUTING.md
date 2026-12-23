# Contributing to pinax

Bug reports, recordings of programs that look wrong, and pull requests are welcome.

## Before you start

For anything beyond a small fix, please open an issue first so we can agree on the approach, especially for changes of
the API.

## Ground rules

- No cgo, and every GOOS/GOARCH including `js/wasm`. The core packages (`parse`, `screen`, `policy`, `input`, `record`,
  `blocks`, `uni`) depend on the standard library only. A new dependency needs a decision in `docs/adr/`.
- No allocations in steady state, and a budget for all memory and work that input can cause.
- For classic sequences xterm is the reference, for modern ones Ghostty. A difference is a bug or is listed in
  [docs/deviations.md](docs/deviations.md) with a reason.
- Every fix comes with a test. Changes for speed come with numbers from before and after.

## Workflow

1. Fork and create a branch from `main`.
2. Make your change with tests.
3. Run `make test wasm`, which needs only Go. With Docker, `make check` also compares pinax with libghostty-vt.
4. Open a pull request. `main` is protected; changes land through pull requests with passing CI.

By contributing you agree that your contributions are licensed under the [MIT License](LICENSE).
