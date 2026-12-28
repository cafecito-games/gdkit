# Running gdkit in CI and across machines

## Continuous integration

Every check command is a gate as it stands: it writes nothing, exits non-zero on
findings, and sorts its output so two runs over the same source produce the same
bytes. A GitHub Actions job needs no wrapper:

```yaml
name: gdkit

on:
  push:
    branches: [main]
  pull_request:

jobs:
  gdkit:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v6
      - uses: actions/setup-go@v6
        with:
          go-version: "1.27.x"
      - run: go install github.com/cafecito-games/gdkit/cmd/gdkit@v0.17.0

      - run: gdkit arch check .
      - run: gdkit lint check .
        if: ${{ !cancelled() }}
      - run: gdkit format check --diff .
        if: ${{ !cancelled() }}
      - run: gdkit license check --diff .
        if: ${{ !cancelled() }}
      - run: gdkit uid check .
        if: ${{ !cancelled() }}
      - run: gdkit assets check .
        if: ${{ !cancelled() }}
      - run: gdkit project check .
        if: ${{ !cancelled() }}
```

Two details make this hold up over time:

- **Pin the binary.** Installing `@v0.17.0` rather than `@latest` keeps CI and
  every developer machine on one gdkit, so the two cannot reach different
  verdicts over the same source. Add
  [`--minimum-version`](#pinning-the-gdkit-version), or
  `minimum_gdkit_version` in the configuration, as defense in depth for the
  machines a pin does not reach.
- **`!cancelled()` reports everything once.** Without it the job stops at the
  first tool that fails, and a contributor fixes one class of finding per push.

Exit codes are the same for every check command:

| Exit | Meaning |
| --- | --- |
| `0` | clean — no findings, or `lint`, `assets`, or `project` findings that are all warnings |
| `1` | findings: a violation, a diagnostic, or a file that would be reformatted |
| `2` | a configuration, usage, or I/O failure; no report was produced |

For an annotating or reporting job, `--format json` carries the same
diagnostics with paths, 1-based rune columns, and rule names, and a failure
before the report is a single [error envelope on
stderr](#machine-readable-failures) while stdout stays empty — so a consumer can
tell "no report" from "an empty report".

`gdkit format write`, `gdkit license write`, `gdkit scene write`, and `gdkit uid write` are commands
meant to run outside CI, on a developer machine or in a job that opens a pull
request. In a gate, use their `check` form.

## Pinning the gdkit version

A project's configuration can depend on behavior a particular release
introduced. When CI runs one gdkit and a developer's machine has another, the
two can reach different verdicts over the same source — most awkwardly when the
older binary is the more permissive one.

**Pin the binary to prevent this.** A version pin is the mechanism that keeps
every machine on one gdkit; the gate described below only *detects* a mismatch
after the fact, and cannot help if nobody added it to the command. Pin with the
Go toolchain:

```sh
go run github.com/cafecito-games/gdkit/cmd/gdkit@v0.2.0 arch check .
```

A `Makefile` or `justfile` target that spells out the version keeps every
machine, and CI, on the same binary. A toolchain manager such as `mise` or
`asdf`, or a devcontainer image, pins it the same way for a team that installs
gdkit from Homebrew rather than through the Go toolchain.

**Gate on the version as defense in depth.** Where pinning is not in place — a
stale `brew install`, a contributor's older binary — a floor makes the run fail
closed rather than enforce weaker rules quietly. Every check and write command
accepts the flag:

```sh
gdkit arch check --minimum-version 0.2.0 .
```

The architecture configuration can carry the same requirement, which keeps it
beside the settings that needed it and applies to every invocation without each
caller remembering a flag:

```json
{
  "version": 1,
  "minimum_gdkit_version": "0.2.0"
}
```

Both forms are a **minimum**, not an exact match: a newer gdkit satisfies them,
so a patch release does not break every developer at once. Both are checked
before any configuration is read and before any source is parsed, so a binary
below the floor exits `2` with a message naming the required and detected
versions, and emits no report:

```text
gdkit: --minimum-version 0.3.0 requires gdkit 0.3.0 or newer, but this binary is 0.2.0
gdkit: .gdkit/architecture.json requires gdkit 0.3.0 or newer, but this binary is 0.2.0
```

The value is a `major.minor.patch` triple. A leading `v`, a missing component,
or a prerelease suffix is a configuration error rather than a silently accepted
approximation. On the detected side, a prerelease or build metadata suffix is
ignored, so a snapshot build of `0.2.1` satisfies a floor of `0.2.1`.

A development build — a local `go build` or `go run` with no release version —
satisfies no floor, because the point of the gate is to fail closed on a binary
nobody audited. Contributors who need to work inside a project that pins a
floor can set `GDKIT_ALLOW_DEV_VERSION=1`, which excuses development builds
only; it never excuses a release below the floor.

Both failure directions are covered. A gdkit older than `--minimum-version`
rejects the unknown flag, and a gdkit that predates `minimum_gdkit_version`
rejects it as an unknown configuration key, so neither can run with weaker
semantics than the configuration expects.

### What a release may change

A floor is only meaningful if gdkit says what a release is allowed to do:

- A release may **add** checks, but a new lint rule ships inert and does not
  change what a project reports until it opts in; see
  [Rules that ship inert](lint.md#rules-that-ship-inert). A fix that widens what an
  existing rule catches arrives the same way, as a new inert rule name.
- Enforcement may **not** become more permissive within a minor line. Removing
  a diagnostic, widening what a dependency rule allows, or changing what
  existing configuration syntax means requires a minor bump before 1.0.
- Rule names are a public contract and are not renamed; they appear in JSON
  output, in configuration, in allowlist exceptions, and in `# gdkit:ignore`
  comments.

So a floor guarantees the binary is no more permissive than the release the
project audited, which is the property a repository gate needs. The inert-by-
default rule above is what makes the stricter direction safe too: a project
that pins nothing still keeps its verdict across an upgrade.

Architecture checks do not yet have the inert-by-default mechanism, because no
release has needed to change one's semantics. Until they do, the floor is the
only guard there.

## Machine-readable failures

With `--format json`, a run that fails before it can produce a report writes a
single error object to **stderr** and exits `2`. stdout stays empty, so a
consumer can tell "no report" from "an empty report".

```json
{
  "error": {
    "kind": "config.unknown_key",
    "message": "parse config: unknown key \"classifications[0].layre\"",
    "path": ".gdkit/architecture.json",
    "key": "classifications[0].layre"
  }
}
```

`kind` is a public contract, like a rule name: it appears in output and a
consumer branches on it, so it is not renamed. `message` is the same text the
command writes in text mode, so the two modes never describe a failure
differently. `path` and `key` appear when the failure locates to a file or a
configuration key. For a lint `extension_api` failure, `path` is the configured
file joined to the analyzed project root, matching lint-config failures; the
literal configured value remains in `message`.

| Kind | Meaning |
| --- | --- |
| `config.read` | the configuration file could not be read |
| `config.parse` | the file is not well-formed JSON (or Godot ConfigFile), repeats a key, or holds more than one JSON value |
| `config.unknown_key` | a key the schema does not define; `key` names it |
| `config.invalid` | the values do not validate |
| `config.version_floor` | `minimum_gdkit_version` is newer than this binary |
| `usage.arguments` | wrong arguments, or a flag combination that cannot be honored |
| `usage.format` | an unknown `--format` value |
| `usage.version_floor` | `--minimum-version` is not satisfied |
| `project.load` | the project could not be walked or read |
| `analysis.failed` | analysis itself failed |
| `query.parse` | a `cfg query` filter could not be parsed or compiled |
| `query.eval` | a `cfg query` filter failed at runtime |
| `output.write` | the report could not be written |
| `file.write` | a file the command was asked to create could not be written |

Three cases are deliberately **not** enveloped, because the envelope cannot be
promised for every exit-`2` path:

- **An unknown `--format` value**, which is reported as text. A consumer that
  misspelled the format cannot be assumed to parse the envelope it asked for by
  mistake.
- **An unknown command or subcommand, and a flag parse error**, which happen
  before `--format` has been read at all.
- **The `init` commands**, which have no `--format`.

`format write`, `license write`, `scene write`, and `uid write` are one further exception in the other
direction: a write that fails part-way still reports on stdout which files it
changed before failing, alongside the envelope on stderr, because that list is
what tells you the state the project is now in.

## Version information

Release binaries report their semantic version, commit hash, commit timestamp,
tree state, and Go toolchain. Text and machine-readable forms are available:

```sh
gdkit --version
gdkit version
gdkit version --format json
```

A tagged binary prints output similar to:

```text
gdkit version 1.2.3 (commit 0123456789ab), built 2026-09-30T12:00:00Z
```

GoReleaser injects authoritative release metadata through linker flags. Normal
`go build` installations fall back to the VCS metadata embedded by the Go
toolchain, so development binaries remain identifiable too.
