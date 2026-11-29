# internal/semver

[Docs](../README.md) › [Architecture](../README.md#architecture) · Code: [`internal/semver`](../../internal/semver)

`internal/semver/` reads semantic versions and compares them by precedence (`Parse`,
`Compare`, `Version.Prerelease`), held to semver 2.0 (no leading zero in a number, a
prerelease's numeric identifiers included), for the integrations' tool versions and the
app's updates alike. It is a leaf.

A leading `v` is read past, so a Go module's version reads as any other: a pseudo-version
(`v0.31.1-0.20261105041738-9a61f25f00aa`) is a prerelease of the version past its base, and
orders between the two as the go command orders it, and `+incompatible` is build metadata,
which never changes precedence.

**Ranges.** `ParseRange` and `InRange` read a range of versions as GitHub's security
advisories write one (an advisory's vulnerable version range), for the Security tab's blast
radius ([internal/secalerts](secalerts/blast-radius.md)): comparisons joined by commas,
every one of which a version in the range meets (`< 0.31.0`, `<= 1.2.3`, `>= 1.0.0, < 1.2.3`,
`= 0.30.0`), and a bare version for that version alone. A comparison is `=`, `<`, `<=`, `>`, or
`>=`, then a version `Parse` reads, a space between them or not, a bare MAJOR or MAJOR.MINOR
filled in with zeros (`>= 0` is `>= 0.0.0`, and `< 1.2` is `< 1.2.0`, as advisories write them).
Anything else is refused, never guessed: an empty range or an empty comparison between commas,
another operator (`==`, `!=`, `~>`, `^`, `~`), an alternative (`||`), a wildcard (`1.2.x`, `*`),
a hyphen range (`1.0.0 - 2.0.0`), or a version `Parse` doesn't read even so (`01.2.3`, `< 01`,
`< 1.02`). `InRange` reports `ok` false for a
version or a range that can't be read, and then never in it, so neither ever matches; the zero
`Range` holds nothing. `TestInRange` and `TestInRangeRefusesWhatItCantRead` are the table, and
`FuzzInRange` holds any input to never matching unread, and a range written from any two
versions to what comparing them says.
