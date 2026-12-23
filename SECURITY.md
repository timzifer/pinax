# Security Policy

## Supported versions

There is no release yet; `main` receives fixes. After the first release, the latest one does too.

## Reporting a vulnerability

Please **do not** open a public issue. Report privately via
[GitHub Security Advisories](https://github.com/timzifer/pinax/security/advisories/new).

pinax treats what a program prints as hostile. In scope are, among others:

- panics, hangs, and memory or CPU use beyond the budgets, from output, recordings, snapshots or fonts;
- replies to the program that hold something the program has chosen;
- anything that passes the default [policy](policy/policy.go) although the README says it does not.

You can expect a first response within a week.
