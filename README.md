<div align="center">

<img src="docs/images/miss-lintbull.svg" alt="Miss Lintbull, a stern cartoon headmistress with a riding crop, glaring at a frightened .gd file" width="300">

# gdkit

**Discipline for Godot 4 GDScript.**<br>
Architecture boundaries, linting, formatting, code generation, and project audits in one binary.

[![CI](https://img.shields.io/github/actions/workflow/status/cafecito-games/gdkit/ci.yml?branch=main&label=CI&logo=github)](https://github.com/cafecito-games/gdkit/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/cafecito-games/gdkit?label=release&logo=github)](https://github.com/cafecito-games/gdkit/releases/latest)
[![Go reference](https://img.shields.io/badge/go-reference-00ADD8?logo=go&logoColor=white)](https://pkg.go.dev/github.com/cafecito-games/gdkit)
[![Go version](https://img.shields.io/github/go-mod/go-version/cafecito-games/gdkit?logo=go&logoColor=white)](go.mod)
[![Godot 4](https://img.shields.io/badge/godot-4.x-478cbf?logo=godotengine&logoColor=white)](https://godotengine.org)
[![License](https://img.shields.io/github/license/cafecito-games/gdkit)](LICENSE)

</div>

Miss Lintbull has read your scripts, and she is not impressed. She works from
the parsed syntax tree, never from regular expressions, so a class name in a
comment or a string cannot fool her. Every tool shares one view of the project
and agrees on which files are in scope.

## Quick start

```sh
brew install cafecito-games/tap/gdkit

cd /path/to/godot-project
gdkit lint check .
gdkit format check --diff .
gdkit arch check .
```

Nothing needs configuring first, and no `check` command writes to your project.
When you want to change a policy, `gdkit <tool> init` writes the defaults to
`.gdkit/` for `arch`, `lint`, `format`, `license`, `gen`, and `assets`.

## Install

Homebrew is the supported way to get a prebuilt binary on macOS and Linux:

```sh
brew install cafecito-games/tap/gdkit
```

With Go 1.27 or newer, build from source:

```sh
go install github.com/cafecito-games/gdkit/cmd/gdkit@latest
```

[Releases](https://github.com/cafecito-games/gdkit/releases/latest) carry macOS,
Linux, and Windows archives for AMD64 and ARM64 with a SHA-256 manifest.

### Install the agent skill

The [gdkit skill](skills/gdkit/SKILL.md) teaches a coding agent to choose
checks, interpret findings, and preview repairs. Install the binary first, then
run the [Skills CLI](https://github.com/vercel-labs/skills) from your Godot
project:

```sh
npx skills add cafecito-games/gdkit --skill gdkit
```

## Tools

| Command | What it does | Writes with |
| --- | --- | --- |
| [`gdkit arch`](docs/arch.md) | Enforces layer, feature, and engine-purity boundaries, and finds dependency cycles | — |
| [`gdkit lint`](docs/lint.md) | Reports 30 naming, structural, design, and style problems, with 10 more to opt in to | — |
| [`gdkit format`](docs/format.md) | Rewrites GDScript into one canonical style, verifying every rewrite first | `format write` |
| [`gdkit license`](docs/license.md) | Adds and updates license headers | `license write` |
| [`gdkit uid`](docs/uid.md) | Finds missing `uid://` sidecars and broken references | `uid write` |
| [`gdkit gen`](docs/gen.md) | Generates `_to_string`, `equals`, and `deep_equals` for classes that opt in | `gen write` |
| [`gdkit scene`](docs/scene.md) | Finds missing editable markers that make Godot drop nodes on export | `scene write` |
| [`gdkit assets`](docs/assets.md) | Reports files nothing in the project still reaches | — |
| [`gdkit project`](docs/project.md) | Estimates what each export preset packs, and flags unwanted files and size overruns | — |
| [`gdkit cfg`](docs/cfg.md) | Queries `project.godot` and other ConfigFile documents with `jq` syntax | — |

### Architecture checks

`gdkit arch check` places every script in a layer and a feature, then rejects
dependencies that cross a forbidden boundary, form a cycle, or bring the engine
into domain code. The policy is yours to edit, and exceptions need a written
decision record. [Read more](docs/arch.md)

### Linting

`gdkit lint check` covers naming, structure, and design. New rules arrive
switched off, so an upgrade does not add a new rule's findings until you opt in.
Silence one line with a comment such as `# gdkit:ignore = max-line-length`.
[Read more](docs/lint.md)

### Formatting

`gdkit format write` follows the Godot style guide. It reparses each result and
refuses any rewrite that would change the code or move what a lint suppression
covers. [Read more](docs/format.md)

### License headers

`gdkit license write` maintains the header you configure and touches nothing
outside its own markers. [Read more](docs/license.md)

### UID identities

`gdkit uid check` finds scripts with no `.uid` sidecar, duplicated identifiers,
and references that resolve to nothing or to the wrong file.
[Read more](docs/uid.md)

### Code generation

Mark a class with `# gdkit:generate = to_string, equals` and `gdkit gen write`
keeps those methods in step with its fields. [Read more](docs/gen.md)

### Scene export checks

`gdkit scene check` catches nodes and overrides that Godot can silently drop when
it converts text scenes to binary. [Read more](docs/scene.md)

### Unused assets

`gdkit assets check` traces references from `project.godot` and your export
presets. It never deletes anything, and it reports each load whose path it
cannot read. [Read more](docs/assets.md)

### Export audit

`gdkit project check` shows development files, duplicates, and oversized
resources in an export before you pay for the build. [Read more](docs/project.md)

### Config file queries

```sh
gdkit cfg query '.application.config.name' project.godot
```

[Read more](docs/cfg.md)

## Continuous integration

Every check command works as a gate, and each accepts `--format json`:

| Exit | Meaning |
| --- | --- |
| `0` | Clean, or only warnings |
| `1` | Findings |
| `2` | A configuration, usage, or I/O failure; no report was produced |

The [CI guide](docs/ci.md) has a ready-made GitHub Actions job and covers
[pinning the gdkit version](docs/ci.md#pinning-the-gdkit-version) and
[machine-readable failures](docs/ci.md#machine-readable-failures).

To skip vendored or generated files, list them in a
[`.gdkitignore`](docs/gdkitignore.md).

## Development

gdkit needs Go 1.27 or newer.

```sh
go test -race ./...
go vet ./...
go run ./cmd/gdkit lint check /path/to/godot-project
```

The [development guide](docs/development.md) covers
[using gdkit as a Go library](docs/development.md#library-use), the embedded
Godot engine schema, and [releasing](docs/development.md#releasing).

## License

MIT — see [LICENSE](LICENSE). Copyright Cafecito Games LLC. The embedded engine
API facts are derived from Godot Engine; see the
[Godot MIT attribution](internal/semantic/engineschema/data/GODOT_LICENSE.txt).
