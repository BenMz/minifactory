# Task: semver

Write `func Compare(a, b string) int` in package `semver`, file `semver.go`.

It compares two semantic versions by precedence and returns `-1` if `a < b`,
`0` if they have equal precedence, and `1` if `a > b`.

A version is `MAJOR.MINOR.PATCH`, optionally followed by `-PRERELEASE`,
optionally followed by `+BUILD`. Examples: `1.2.3`, `1.0.0-alpha.1`,
`1.0.0-rc.1+build.5`, `1.0.0+20130313`.

Rules:

- MAJOR, MINOR and PATCH are compared numerically, in that order: `1.10.0 > 1.9.0`.
- BUILD metadata is ignored: `1.0.0+a` and `1.0.0+b` are equal.
- A version with a PRERELEASE is lower than the same version without one:
  `1.0.0-alpha < 1.0.0`.
- To compare two PRERELEASEs, split each on `.` into identifiers and compare
  them left to right until one differs:
  - Two identifiers made only of digits are compared numerically:
    `alpha.2 < alpha.10`.
  - Two identifiers that are not only digits are compared by ASCII byte order:
    `alpha < beta`, and `Beta < alpha` (uppercase sorts first).
  - An identifier made only of digits is lower than one that is not:
    `alpha.1 < alpha.beta`.
  - If every shared identifier is equal, the PRERELEASE with more identifiers
    is higher: `alpha < alpha.1`.
- You may assume both inputs are valid. You do not need to validate them.
