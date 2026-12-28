# Developing and releasing gdkit

## Library use

The analyzer is also a reusable Go package:

```go
config, err := architecture.LoadConfig(projectRoot, "")
analyzer, err := architecture.NewAnalyzer(projectRoot, config)
report, err := analyzer.Analyze()
```

`Report` contains deterministic file, edge, and diagnostic lists suitable for
editor integrations, CI annotations, graph export, or later code-transformation
tools.

## Development

```sh
gofmt -w .
go test -race ./...
go vet ./...
go build ./...
```

Validate the release configuration and build local snapshot artifacts:

```sh
goreleaser check
goreleaser release --snapshot --clean
```

### Embedded engine schema provenance

The committed `4.7` artifact is generated from official Godot 4.7.2 stable
(`ed1daf0bf`). The unmodified `extension_api.json` is 6,965,057 bytes with
SHA-256
`d0e4c08c03b165156dabe6bfb6a906baf0069189f62035341230a246c86d6986`.
The canonical schema digest is
`7f78a5c8436cc33f38e1491c8e33c6885f49b71c7cde92cd528b95be70285fc6`;
the committed gzip is 205,674 bytes with SHA-256
`744499dec682532992ea4fc6511a3b463c479385bfbe638f645574a85fb1613e`.

Regenerate from a separately verified official dump with:

```sh
go run ./internal/semantic/engineschema/cmd/generate \
  -input /path/to/extension_api.json \
  -output internal/semantic/engineschema/data/godot_4_7.json.gz \
  -source-commit ed1daf0bf \
  -raw-sha256 d0e4c08c03b165156dabe6bfb6a906baf0069189f62035341230a246c86d6986
```

Generation stable-sorts retained records and clears gzip filename, comment,
extra, and time metadata, so identical input produces byte-identical output.
The command prints the raw, semantic-schema, and compressed-artifact digests
plus artifact size. When updating the official patch or adding a supported
forward minor, follow the complete identity/fixture/documentation checklist in
the artifact's [data README](../internal/semantic/engineschema/data/README.md).
The artifact is derived from Godot Engine under its bundled
[MIT attribution](../internal/semantic/engineschema/data/GODOT_LICENSE.txt).

## Releasing

Create a release entirely from GitHub:

1. Open the repository's **Actions** tab.
2. Select the **Release** workflow.
3. Choose **Run workflow**, select `patch`, `minor`, or `major`, and run it.

The workflow always releases the latest commit on the default branch. It runs
the tests, reads the latest published stable release, computes the next semantic
version, creates its annotated tag, and publishes the GitHub Release in the same
job. From `v0.4.2`, the choices produce `v0.4.3`, `v0.5.0`, or `v1.0.0`.
With no existing release, the calculation starts at `v0.0.0`.

Because the calculation uses the latest successfully published release, a
failed publishing attempt can be retried with the same increment as long as its
tag still points to the current default-branch commit.

The release contains macOS, Linux, and Windows archives for AMD64 and ARM64,
plus a SHA-256 checksum manifest. GoReleaser also updates the `gdkit` cask in
[cafecito-games/homebrew-tap](https://github.com/cafecito-games/homebrew-tap),
using the `HOMEBREW_TAP_TOKEN` secret to push to that repository. Release
versions omit the leading `v`, so tag `v0.1.0` is reported by the binary as
`0.1.0`. Directly pushed `v*` tags remain supported for automation and advanced
use.
