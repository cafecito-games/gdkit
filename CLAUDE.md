# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Commands

```sh
gofmt -w .
go test -race ./...
go vet ./...
go build ./...

# One test or one package
go test -race ./architecture -run TestAnalyzerRejectsDirectionCyclesAndEngineAccess
go test -race ./lint -run TestName
GDKIT_CORPUS=/path/to/project go test -race ./lint -run TestCorpus

# Refresh the verified official Godot 4.7 engine schema
go run ./internal/semantic/engineschema/cmd/generate \
  -input /path/to/extension_api.json \
  -output internal/semantic/engineschema/data/godot_4_7.json.gz \
  -source-commit ed1daf0bf \
  -raw-sha256 d0e4c08c03b165156dabe6bfb6a906baf0069189f62035341230a246c86d6986
# The command prints every pinned digest/size. When changing the input, follow
# internal/semantic/engineschema/data/README.md's complete refresh checklist.

# Run the CLI from the checkout
go run ./cmd/gdkit arch check /path/to/godot-project
go run ./cmd/gdkit arch check --format json --show-edges .
go run ./cmd/gdkit lint check /path/to/godot-project
go run ./cmd/gdkit lint rules
go run ./cmd/gdkit format check /path/to/godot-project
go run ./cmd/gdkit format check --diff /path/to/godot-project
go run ./cmd/gdkit format write /path/to/godot-project
go run ./cmd/gdkit uid check /path/to/godot-project
go run ./cmd/gdkit uid write --repair /path/to/godot-project
go run ./cmd/gdkit assets check /path/to/godot-project
go run ./cmd/gdkit assets check --format json .
go run ./cmd/gdkit project check /path/to/godot-project
go run ./cmd/gdkit project check --preset Linux --format json .
go run ./cmd/gdkit cfg query '.application.config.name' /path/to/project.godot

# Release packaging (same commands CI runs)
goreleaser check
goreleaser release --snapshot --clean
```

CI (`.github/workflows/ci.yml`) runs `go test -race`, `go vet`, `go build`, and a
GoReleaser snapshot on every pull request and every push to `main`. Releases are
cut by manually dispatching the **Release** workflow with `patch`/`minor`/`major`;
it computes the next version from the latest published GitHub Release and tags
the default branch.

## Architecture

`gdkit` is a static-analysis toolkit for Godot 4 GDScript. Its packages are:

- `architecture/` — the dependency analyzer: layer and feature boundaries, cycles,
  and engine purity (the substance of `gdkit arch`).
- `lint/` — the linter: a registry of single-file rules over a `project.Snapshot`.
  `Lint` acts on `Snapshot.Selected`, not `Snapshot.Paths`, while the run-local
  semantic analyzer is built from the whole snapshot. That split is why
  `Linter.NeedsSemanticAnalysis` is exported: `cmd/gdkit` has to choose the load
  shape before `Lint` runs, and in a semantic run it moves lint's
  `source_roots`, `exclude`, and `.gdkitignore` into `project.Config.Selection`
  so an excluded generated or vendored script stays a read-only dependency
  instead of disappearing from the semantic `SourceSet`. The method answers from
  the same `rulesNeedSemanticAnalysis(l.enabled)` decision `Lint` consults, so
  the load boundary cannot load one universe while `Lint` analyses another. A
  nonsemantic run keeps the filters on discovery and reads no excluded file.
  Broad loading also means an excluded script that fails to parse now makes
  project globals incomplete, which is the intended fail-closed direction: a
  dependent answer becomes a reasoned `Unknown` and the rule degrades to the
  generic wording rather than guessing, as
  does one that cannot be read at all, which is an exit-2 `project.load`
  failure. Nothing prunes the universe but the `.git`/`.godot` check, because
  this issue does not redefine it: gdkit honors neither `.gdignore` nor a
  nested `project.godot`, so a duplicate checkout of the project under the root
  declares every `class_name` twice and keeps those names ambiguous. A
  universe-level pruning boundary is a separate change, not a loosening of the
  selection split.
  Rule names are a public contract; they appear in JSON output, in config, and in
  inline ignore comments, so renaming one breaks user projects. `godot_version`
  decides whether a typing rule's fix can be written at all, and a finding whose
  annotation the configured engine cannot parse is **dropped silently**: there is
  no "engine too old" diagnostic, because telling a project to write a type it
  cannot parse is worse than saying nothing. In a syntactic typing run, a bare
  `Dictionary` is not reported below `4.4` and `require-typed-loop-variable`
  reports nothing below `4.2`, and a maintainer asking why a bare `Dictionary`
  is quiet is asking about this key. `Context` carries a `compiledConfig` —
  every name pattern, every exempt glob, every restricted-API pattern, and the
  parsed engine version, compiled once by `validate` — so no rule compiles or
  parses anything per file. An enabled rule that implements `EngineSchemaRule`
  receives the immutable selected engine through `Context`. An enabled
  `semanticRule` whose `NeedsSemanticAnalysis` is true also selects that engine
  and constructs one run-local analyzer (`require-typed-collection`,
  `unused-private-member`, and `restricted-api`).
  With no explicit `extension_api`, either enabled capability triggers lazy
  loading of a bundled table. The semantic consumer is supported only for 4.7.x
  or a numerically matching override: enabling it on an unsupported minor fails
  startup as `config.invalid`, rather than borrowing 4.7 facts or silently
  dropping the rule. Absent an explicit override, default lint, a disabled
  collection rule, and the other typing rules never load semantic data. An
  explicit override is
  project-root-relative, validated once at startup, and replaces the embedded
  table wholesale.
- `format/` — the formatter: drives gdparser's formatter over a `project.Snapshot`
  and verifies every rewrite before offering it. Verification covers the syntax
  tree (the reparsed output must keep it), the token stream (no token other than
  layout, parentheses, commas, and semicolons may appear, vanish, or change),
  and suppression placement (the code a lint suppression comment applies to
  must not change). It is pure except for `LoadConfig` and `Apply`; `Format`
  performs no I/O.
  `format.unsafe` and `source-parse` are its public diagnostic names and appear in
  JSON output.
- `licenseheader/` — the managed GDScript license-header producer behind
  `gdkit license`. Its config supplies exact comment lines; an empty default is
  inert because gdkit cannot invent a project's holder or license. `Check` is
  pure and `Apply` is the only writer. It owns only the block between
  `# gdkit:license:begin` and `# gdkit:license:end`, preserves BOMs, shebangs,
  and line endings, and reports `license.marker` rather than guessing when the
  markers are malformed or are not at the top of the script.
- `uid/` — the `uid://` identifier codec and generator behind `gdkit uid`. It
  reproduces Godot's `ResourceUID` exactly, including the base-34 alphabet that
  omits `z` and `9` because Godot's own encoder is off by one and cannot be
  fixed; see the comment on `alphabet`. Ids are random, not derived from the
  path, so `Generator` takes an `io.Reader` and tests seed it. `Check` is pure
  and `Apply` is the only writer. `uid.missing`, `uid.malformed`,
  `uid.duplicate`, `uid.dangling`, and `uid.crossed` are its public diagnostic
  names.
  It speaks for every identity Godot declares, not only a `.gd` sidecar, so
  `uid.malformed` covers a `.tscn`/`.tres` header and a `.import` line too —
  but `uid.missing` stays `.gd`-only, because gdkit does not know which other
  files Godot would have given a sidecar. `uid.duplicate` stays scoped to
  scripts as well: a scene and a script that collide are reported from the
  reference side, as `uid.crossed`, which names the line that loads the wrong
  file.
  `Check` plans the writes as well as reporting them, in an unexported
  `Report.work`, because the identity table it resolves against lives there and
  a report decoded from JSON must not be writable. `Apply` reads and verifies
  every line it will touch before it writes anything, so a reference that moved
  under the run abandons it rather than splitting it; a reference rewrite needs
  no `--repair`, because the `path=` beside it is the authority and is what
  Godot already falls back to, while reissuing a *declaration* does, because
  that changes what every reference resolves to including one gdkit cannot see.
  A reissue moves the references to the old value in the same run, and `path=`
  is the stronger attribution: an `[ext_resource]` follows the file it names
  however many others hold the same text, while a pathless reference is
  attributed by text alone and so is left alone when the text is shared —
  which a duplicated value always is, so a pathless reference to a reissued
  duplicate keeps resolving to the first claimant, which is what it already
  did.
- `assets/` — the unused-asset analysis behind `gdkit assets`: a whole-project
  reachability mark over every file, with `project.godot` and
  `export_presets.cfg` as the roots. `Check` is pure and there is no `Apply`,
  because the safety net the other writers have — verify the rewrite before
  offering it — has no equivalent for deleting a file: the property would have
  to be "the analysis was right", which cannot hold while a path can be
  assembled at runtime. `asset.unreferenced`, `asset.unreachable`,
  `asset.dynamic`, and `asset.missing` are its public diagnostic names, and
  only the first is an error by default.
  The two tiers are the design, not a convenience. `asset.unreferenced` means
  no edge points at the file; `asset.unreachable` means the only things
  pointing at it are dead too, which is a weaker claim and so a warning. The
  same instinct makes `asset.dynamic` a finding rather than silence:
  `architecture`'s `resolveResource` drops a non-literal path with no
  diagnostic, which is right there because no boundary is crossed and fatal
  here because silence is how a live file gets condemned.
  `classEdges` is load-bearing and its omission is not a small bug: without
  `class_name` references between scripts a typed project reports 2419 of its
  2553 files as dead, because a script is reached by its global class name and
  not by a path. It deliberately does **not** resolve shadowing, unlike
  `architecture` — a local named like a class keeps that class alive, which is
  a file this tool fails to mention, and the opposite error is telling someone
  to delete a file their code uses. Every asymmetry in this package points the
  same way, including reading every `res://` literal rather than only those in
  a load position, and reading every value in `project.godot` rather than an
  enumerated list of keys that cannot be complete and rots when the engine adds
  one.
  Three resolutions are not missing files and must stay that way: a reference
  to a directory keeps everything under it, a glob is a search that names no
  file, and a bare `res://` is recorded as a dynamic site rather than keeping
  the project — a test runner that scans the root would otherwise make every
  answer "still in use" and the analysis vacuous.
  `exclude` and `.gdkitignore` go into `project.Config.Selection`, never onto
  the `Config`, for the reason `lint` discovered: narrowing the walk deletes
  the outgoing references of everything it hid, and every asset those files
  were the only user of reports as unused. `asset_extensions` narrows only what
  may be *reported*; an unlisted file still carries its references, which is
  why a `.cfg` keeps a texture alive while never being named itself. The
  default list omits `.json` because a repository holds more tooling JSON than
  game data, and the default `exclude` is wider than every other tool's because
  this is the only one that inventories a repository rather than its scripts.
- `projectcheck/` — the export audit behind `gdkit project check`: for each
  export preset it models which files Godot packs and reports the ones worth a
  second look. `Check` is pure and there is no writer. `export.swift-abi-metadata`,
  `export.duplicate-resources`, `export.development-files`, and
  `export.size-budget` are its public rule names, held with their default
  severities and help in one `registry`.
  It asks a different question from `assets` — whether a preset packs a file,
  not whether the game references it — and so it reads a different universe.
  `project.LoadExportInventory` is a separate discovery path rather than a
  seventh `Config` option because it disagrees with `Load` on purpose: it honors
  `.gdignore`, hidden directories, and a nested `project.godot`, which `Load`
  does not, and it honors neither `.gdkitignore` nor any selection, which every
  other tool does. Godot has never heard of `.gdkitignore`, and `addons/` is
  where the files this check exists for live. It reuses `symlinkWalk` through
  the `skipsListing` hook, because Godot decides whether to scan a directory by
  the marker files inside it, which the visit callback cannot see. The
  inventory is metadata only; `ContentDigest` is the one content read, used
  only for files that share a size, and it revalidates identity, size, and
  modification time around the read.
  `match.go` reproduces Godot's `String::matchn` rather than using
  `internal/glob`, and the difference is the point: in a Godot filter `*`
  crosses a slash, `?` is one character that is not a dot, and case is ignored.
  A development glob uses the same matcher so that the glob which reports a
  file is also the exclusion that removes it. `selectFiles` follows the
  exporter's own order — scanned resources, the `*.ico`/`*.icns` patterns,
  `include_filter`, `exclude_filter`, then `*.import` — and
  `TestProjectCheckGodotExport` holds it against a real 4.7.2 export when
  `GODOT_BIN` is set. That test ignores the headless editor's exit status and
  trusts the pack, because the editor can fail during teardown after writing a
  complete one.
  It fails closed everywhere: only `all_resources` is modeled and any other
  selected preset is an exit-2 failure naming it, never a clean verdict; a
  repeated section or key is rejected before any map conversion could merge it;
  a policy preset no preset matches is an error so a rename cannot retire a
  budget. Every selected file is opened and its evidence re-checked by
  `VerifyFile` after the rules run, so an unreadable or changed candidate fails
  the run even when no rule reads content. `LoadConfig` decodes with
  `MatchCaseInsensitiveNames(false)`, so a key in any spelling but the schema's
  is unknown, and rejects a null, which would otherwise drop a limit silently. A swift exclusion is suggested only when `removesExactly` proves it
  removes the reported files and nothing else the preset selects.
  The standard resource extension list lives in `project` and is shared with
  `assets`; `.json` and `.gdextension` are spelled out as export-only additions
  because `assets` deliberately leaves `.json` out of what it reports.
- `project/` — discovery and parsing. The only package that reads a project from
  disk, so every tool agrees on scope and parses once. `Config.HonorIgnoreFile`
  is how lint, format, and uid share the root `.gdkitignore`; `architecture`
  leaves it off, because hiding a file would drop its `class_name` from the
  index. `Config.Selection` is the third option, for a tool that must index
  more than it writes: the universe is walked and parsed unfiltered while
  `Snapshot.Selected` names the subset the caller acts on. `generate` uses it,
  and so does `lint` in a semantic run; the other three pass `Selection: nil`,
  which selects everything. A nil selection makes `Selected` be `Paths` itself,
  which is what keeps a filtered load and a hand-built snapshot working — a
  fixture that populates only `Paths` lints nothing.
  `TestSelectionAdmitsExactlyWhatFilteredDiscoveryWalks` pins the equality lint
  depends on: `Selected` under a `Selection` equals `Paths` under the same three
  filters applied to discovery.
  `Config.FollowDirectorySymlinks` is the fifth option, and only a semantic
  `lint` run sets it. It replaces `filepath.WalkDir` with `symlinkWalk`, which
  exists because `WalkDir` reports a directory symlink below the walked root as
  a non-regular, non-directory entry and skips it — and also Lstats the walked
  root, so a source root that is *itself* a link silently discovers nothing
  even though `Load`'s `os.Stat` check passed. That second gap is why
  `walkRoot` resolves the root. The capability is what closes the asymmetry
  the semantic load created: a filtered walk resolves an intermediate mount
  through its own root path, while a universe walk from the project root meets
  the same mount as an ordinary entry below it.
  Three invariants hold the walk together. The logical path is threaded
  alongside the path being opened and is the only identity published or named
  in an error, so no resolved host path can reach a snapshot. Physical
  evidence — the resolved target, the stat proving it a directory, the handle
  its entries are read through — is validation that is discarded, and
  `readDirectory` compares the opened handle against that stat with
  `os.SameFile` so a target retargeted after acceptance fails rather than
  substituting its contents. And cycles terminate on the *current recursion
  ancestry*, pushed before descending and popped on return: a global visited
  set is forbidden because it would collapse one target intentionally mounted
  at two logical paths into one logical source, and both claimants have to stay
  visible to the existing duplicate handling. Each frame carries the stat of
  the object `readDirectory` read its entries from, and a back-edge is decided
  with `os.SameFile` rather than by comparing resolved path text —
  `filepath.EvalSymlinks` does not fold case, so on a case-insensitive
  filesystem a differently-cased link to an ancestor would slip past a string
  check and the walk would re-read the tree until the kernel refused the path.
  That is the same identity test `readDirectory` and `verifyMounts` use, so all
  three agree about when two paths are one directory; the frame's other half is
  a logical path, so a cycle error names the ancestor without naming a host
  directory.
  `prunesDirectory` is shared by the callback and the walk so a link the walk
  would never have entered is never resolved. What it prunes is the caller's
  `Config` filters, which for a semantic run are empty — that run moves them to
  `Selection` so an excluded script stays a dependency — so for the one caller
  that follows mounts it prunes only `.git` and `.godot`. A link anywhere else
  is resolved, and an unresolvable one fails the load even under a directory
  lint excludes from findings. That is the contract and not an oversight: the
  pinned corpus's one mount sits under its own `addons/**` exclusion, so an
  exclusion that stopped the walk entering a mount would defeat the capability
  for the project it exists for, and skipping an unresolvable link would be the
  guess the fail-closed table forbids. Narrowing the universe itself is #90's
  question, not this one's.
  Following mounts is also the one thing that can make the universe walk and a
  filtered walk disagree, so `filteredWalkReaches` resolves the disagreement
  inside `admitted` rather than letting it reach `Selected`. A mount strictly
  above a source root is transparent to both walks, because the kernel resolves
  it when `WalkDir` stats the root it was handed, so what it holds stays
  selectable — that is the layout the capability had to keep working. A mount
  at or below a source root is reached only by the universe walk, so what it
  holds is a dependency and never an action. A source root that is *itself* a
  link is a mount too, recorded by `walkRoot`: `WalkDir` lstats the root it is
  handed, so a filtered walk of one discovers nothing, while `Load`'s own
  `os.Stat` check passes by following it and so notices nothing. The project
  root can be that mount, which is why `pathWithinDirectory` and
  `strictlyBelowDirectory` spell `"."` out rather than relying on prefix
  arithmetic. Without that, enabling one
  semantic rule would make every *other* rule start reporting findings in an
  external checkout a run with the rule off never reads, which is precisely
  what the universe/selection split exists to prevent; `walk.mountPaths` is the
  only part of the walk's physical evidence that outlives it, and it carries
  logical paths only.
  Everything else fails closed: an unresolvable or unstattable link is an error
  naming its logical path and is never guessed to have been one of the file
  symlinks the capability leaves alone. `loaderHooks` is the unexported,
  instance-scoped seam `load` takes and `Load` always passes empty; it fires
  after a target is accepted as a directory and before a discovered file is
  opened, which is how the race tests substitute an object with no sleep.
  `Snapshot.Autoloads` holds the manifest's `[autoload]` table, because Godot
  resolves an autoload identifier as a project global while analysing a base
  class, so `extends SomeAutoload` is a real inheritance edge. `Snapshot.UIDs` resolves an identifier to one path and covers every
  place Godot declares one — a `.uid` sidecar, a `.tscn` or `.tres` header, or a
  `.import` file — so a sidecar is not the only way a `uid://` load resolves; it
  loses malformed and duplicated sidecars, while `Snapshot.Sidecars` keeps every
  `.uid` file as read, which is what `uid` reports on.
  `Config.Identities` is the fourth option, and only `uid` sets it:
  `Snapshot.Claims` is every declaration of a `uid://` identity, including the
  mechanism and the line it sits on, and `Snapshot.References` is every use of
  one. It is opt-in because collecting the references means reading every
  `.tscn` and `.tres` through rather than only its header, and because it
  prunes nothing: an ignored directory is walked so a hidden file's claim is
  still indexed, carrying `Claim.Ignored`, since dropping a claimant is what
  would make every reference to it look dangling. A reference inside an ignored
  path is not collected at all, because nothing reports or rewrites one.
  `Config.Inventory` is the sixth option, and only `assets` sets it:
  `Snapshot.Files` is every file the project holds with `.uid` and `.import`
  sidecars attributed to their owner, `Snapshot.Links` is every outgoing
  resource reference however it was written, `Snapshot.DynamicLinks` is every
  load whose path could not be read, and `Snapshot.SelectedFiles` is the subset
  of `Files` the `Selection` admits. `Links` stays separate from `References`
  rather than widening it: `References` is every use of a `uid://` *identity*,
  which is what `uid` reports on and repairs, and a path-only `[ext_resource]`
  added to it would read as a dangling one. Scenes, shaders, and config files
  are read with gdparser's own `textresource`, `shader`, and `configfile`
  parsers; the identity path keeps its line scanner because it reads one line
  of a file that can be megabytes and must keep yielding a complete header
  claim when the body cannot be read, which a document parse cannot do —
  `TestLoadKeepsHeaderClaimEvidenceCompleteAfterReferenceScanFailure` pins it.
- `generate/` — the code generator behind `gdkit gen`: writes `_to_string`,
  `equals`, and `deep_equals` into a class that opted in, inside a
  sentinel-delimited region it owns. Unlike `lint` it is a whole-project analysis, because `equals` composes
  with an ancestor's implementation and is refused when a descendant would
  inherit an unsound one, so both answers need the entire inheritance graph.
  `Check` is pure and `Apply` is the only writer. `generate.stale`,
  `generate.marker`, `generate.conflict`, `generate.unsupported`,
  `generate.orphaned`, and `generate.unsafe` are its public diagnostic names.
  `deep_equals` dispatches at runtime — `x is Object and x.has_method(...)` —
  rather than resolving each field's type statically. That is deliberate and
  deletes three mechanisms an earlier design needed: a catalogue of builtin
  Variant names, capability resolution over field edges, and a severity field
  for an untyped-field warning. It also uses a field type that has only a
  hand-written `equals`, which the static design refused. `is Object` precedes
  `has_method` because `has_method` is declared on `Object`, so calling it on an
  `int` is a runtime error rather than `false`.
  Recursion terminates on the realistic shapes through `if self == p_other`,
  which settles a self-reference and a shared sub-object without recursing. Two
  independently built cyclic graphs cannot terminate that way, so
  `Index.FieldTypeCycle` refuses the class rather than the generator threading a
  visited set through a helper method. `fieldTypeTarget` deliberately does not
  follow an element type inside `Array[T]`, because following it would refuse
  every self-referential tree, which is most of what `deep_equals` is for; the
  cost is that a cyclic graph reached through a container exhausts the stack
  rather than being refused.
  The emitted `deep_equals` returns once per field, so it would trip `lint`'s
  `max-returns` default in code the project does not own. Its final
  `return true` carries `# gdkit:ignore = max-returns`: `max-returns` reports at
  a function's last return, so a line-scoped ignore there covers exactly that
  function, and it names only that rule so it cannot mask another finding. A
  `disable`/`enable` pair was rejected because lint clips every disable of a rule
  at that rule's earliest enable, which would cut short or void a project's own
  disable of the rule elsewhere in the file. `generate` spells the rule name
  itself rather than importing `lint`; `TestGeneratedDeepEqualsIsCleanUnderDefaultLintFormatAndGen`
  pins the two together.
  The comparison itself lives in a companion Godot addon declaring
  `class_name GDKitEquality`, not in generated code. It is resolved by name out
  of the universe through `Index.HelpersClass`, which is what lets it sit under
  `addons/**`: indexed, so the name is visible, and unselected, so `gen` never
  writes to it. The refusal is a capability check against `helpersSignature`
  rather than a version check, because the generated call depends on one
  signature and not on a release number.
- `cfg/` — the Godot ConfigFile query engine behind `gdkit cfg query`. It parses
  Godot ConfigFile documents (`project.godot`, `export_presets.cfg`, etc.) with
  `gdparser/configfile`, maps them into a `gojq`-compatible value tree (nesting
  slash-separated keys by default while preserving colliding prefixes and keeping
  section names literal), evaluates full `jq` filters via `github.com/itchyny/gojq`,
  and formats results as JSON, raw text, or canonical Godot Variant syntax via
  `gdparser/configfile/format`.
- `internal/configjson/` — the strict JSON decoder behind every config file,
  built on `encoding/json/v2`. It rejects repeated keys, trailing content, and
  unknown keys, and names a rejected key by its full path. It keeps
  `encoding/json`'s case-insensitive matching, which existing configs may rely
  on; `projectcheck` opts out. The allowlist alone permits unknown keys.
- `internal/atomicwrite/` — the write-beside-and-rename replacement shared by
  `format`, `generate`, `licenseheader`, and `uid`, including the re-read before
  the rename that keeps a concurrent edit from being lost.
- `internal/glob/` — the shared glob engine. `Compile` quote-escapes every
  character it does not interpret, so it cannot fail; a test asserting that a
  malformed pattern is rejected is asserting nothing.
- `internal/respath/` — resolves a `uid://`, `res://`, or file-relative
  reference to a project path, shared by `architecture` and `assets` so the two
  cannot drift about what `res://` means. It reports a named `Kind` rather than
  a bool because the two callers disagree about an unresolvable identifier:
  `architecture` has no dependency, `assets` has a hole in a proof.
- `internal/versiongate/` — the `major.minor.patch` comparison behind
  `--minimum-version` and `minimum_gdkit_version`. Comparison is on the numeric
  triple only; prerelease and build metadata are ignored, so a GoReleaser snapshot
  of `0.2.1` satisfies a floor of `0.2.1`. `ParseRequirement` is deliberately
  stricter than `Parse`: a floor is hand-written, so a leading `v` or a prerelease
  suffix is an error, while a version a binary reports about itself is tolerated.
  `CheckFloor` is the shared `minimum_gdkit_version` check, used by
  `architecture` and `assets`. It takes the reported version as a parameter
  rather than reading it, so each config package keeps its own override point
  and a test substitutes its own package's variable.
  `ParseEngineVersion` is `ParseRequirement` with an optional patch, and it exists
  because `lint.json`'s `godot_version` is hand-written too and wants that same
  strictness — but nobody writes `4.7.0`, so `4.7` has to be accepted.
- `internal/ignore/` — the gitignore-style matcher behind `.gdkitignore`. It
  differs from git in four documented ways: a negated pattern can re-include a
  path inside an ignored directory; matching is case-sensitive whatever the
  filesystem; `?` and character classes match one character, not one byte; and
  a malformed pattern is an error naming its line where git accepts it silently.
- `internal/suppression/` — the lint suppression directive grammar, shared by
  `lint`, which obeys the comments, and `format`, which must not change what
  they cover.
- `internal/textdiff/` — the unified diff behind `gdkit format check --diff`.
- `cmd/gdkit/` — flag parsing, output formatting, and exit codes only. It holds no
  analysis logic; it loads a `Config`, builds an `Analyzer`, `Linter`, or `Formatter`,
  and prints a `Report`.
- `internal/failure/` — the machine-readable `kind` of a failure, carried from
  the package that detected it to the command that reports it. Only the
  detecting package knows whether a config failed to be read, to parse, to name
  known keys, to satisfy the floor, or to validate, and `--format json`
  consumers branch on the difference. `Kind` values are a public contract like
  rule names. `cmd/gdkit` passes a fallback kind at each call site, so a failure
  from a package that does not label one yet still reports something stable.
- `internal/buildinfo/` — version metadata, injected by GoReleaser `-ldflags` and
  falling back to the Go toolchain's embedded VCS settings for local builds.
- `internal/semantic/` — the immutable resolved type vocabulary and engine
  symbol index. It has no parsing or diagnostic policy; `AssignableTo` is
  three-valued, and `Indeterminate` means analysis was inconclusive so
  consumers stay silent.
- `internal/semantic/engineschema/` — the explicit Godot extension-API model,
  deterministic artifact generator, validator, and lazy exact-minor registry.
  Built-in support starts at `4.7`, using the official 4.7.2 artifact; there is
  no nearest/newest fallback and no embedded 4.0–4.6 history. Raw overrides are
  wholesale and numeric-version-matched. Reads are capped at 64 MiB, container
  spellings at 32 levels, and each inheritance chain at 256 in-schema classes;
  the inheritance limit does not cap the schema's total class count. Every
  retained row is validated before the immutable `semantic.Engine` is
  published, and generated records/digests contain semantic identity and
  provenance but no paths or timestamps.
- `internal/semanticsource/` — the adapter from `project.Snapshot` to the
  semantic analyzer's source boundary. It exposes the full `Snapshot.Paths`
  universe rather than the filtered `Selected` action subset, never reparses
  files, and resolves only static script targets present in the snapshot.

A rule may **ship inert**: if it implements `lint.PendingRule` it does not run
until a project names it in `enable` or sets `enable_new_rules`. This exists so
an upgrade cannot change what an existing project reports on unchanged
configuration, which is also what makes `docs/ci.md`'s "a release may become
stricter" promise safe. `disable` wins over `enable`, and `enable` deliberately
accepts any known rule name rather than only an inert one, so a config that
opted in keeps working after the rule graduates to running by default.
Pending-ness is an optional interface rather than a parallel registry map so a
test can inject one through `newLinter`. Ten rules ship inert —
`inconsistent-return-statements`, `no-engine-logging`, `restricted-api`,
`unused-private-member`, and the six `require-*`
typing rules — and `TestPendingRulesAreExactlyTheInertOnes` pins that set so a
rule cannot start or stop shipping inert unnoticed. `missing-docstring` predates the
mechanism and is inert through its own empty list, which only worked because
that rule is configured by a list.

`inconsistent-return-statements` widens `rules_if_return.go`'s `alwaysReturns`
into its own `terminates` rather than changing it, because `no-else-return` and
`no-elif-return` ask a narrower question — whether dropping an `else` is safe —
and must keep reporting what they report today. The widening is the endless-loop
case: a `while` whose condition is the literal `true` and whose body holds no
`break` of its own cannot fall through. `breaks` deliberately does not descend
into a nested loop, whose `break` leaves that loop instead, and `returnsAValue`
deliberately does not descend into a lambda, whose returns are the lambda's.

`tab-characters` is a configuration value used by `max-line-length`, not a rule.
`source-parse` and `unknown-ignore` are reported by the driver rather than by a
registered rule. Several rules encode deliberately unusual behavior — token-based
rather than scope-based name counting in `unused-argument`, token-stream
comparison in `comparison-with-itself`, annotation re-pairing in
`class-definitions-order`, a static function that `missing-docstring` checks
while `max-public-methods` does not count it, and callee-shape rather than name
matching in `no-engine-logging`, so a project logger with a method named
`push_error` is not mistaken for the engine's function. The comments in `lint/`
record why; do not "simplify" them without reading those.

`unused-private-member` resolves a private function's virtual exemption up the
script's `extends` chain through the engine schema (it is an `EngineSchemaRule`),
so `_toggled` is exempt on a `Button` subclass but reported on a `RefCounted`.
Object's core callbacks — `_init`, `_notification`, `_to_string`, and the
property accessors — are absent from Godot's extension API dump because the
engine dispatches them directly rather than through ClassDB's virtual-method
table, so the rule keeps a small fixed `objectVirtuals` set for them; do not fold
that set into the schema-driven path, which cannot see those names.
It is also a `semanticRule`, the one narrow cross-file question it answers: the
project class hierarchy. A private member on a class is used when any project
descendant references its name (a protected helper a base class declares for its
subclasses), and a private function is used when any project ancestor declares or
references its name (an override of a project-defined virtual). This follows the
`extends` graph only, never a general cross-file reference search, and it hides
nothing in a leaf class, where most dead code lives.

`restricted-api` is also an `EngineSchemaRule` and `semanticRule`. Its symbol
and `allow` globs are compiled once by `validate`, and it resolves identifiers,
member receivers, constructors (`.new` matches only the constructed class, never
an ancestor like `RefCounted`), inherited and overridden members, type
annotations, `extends` clauses, and static script `preload`/`load` targets
against the semantic analyzer. Unresolved or `Variant` receivers and file-local
inner classes inside unnamed scripts stay silent rather than guessing by name,
and Lua-style dictionary keys (`{key = value}`) are skipped because GDScript
treats them as string literals.

### Analysis pipeline

`Analyzer.Analyze()` (`architecture/analyzer.go`) runs a fixed sequence, and
everything downstream depends on the ordering:

1. **Load allowlist** — invalid exceptions become `allowlist.adr` diagnostics and are
   dropped, so a broken allowlist never suppresses the violation it was meant to cover.
2. **Discover** — walk `SourceRoots`, skipping `Exclude` matches, collecting `.gd`
   files and building a `uid://` → path map from `.uid` sidecars, `.tscn` and
   `.tres` headers, and `.import` files.
3. **Parse and index** — one `gdparser.ParseFile` per file; record `class_name`
   declarations into a global map and flag duplicates. Parse failures and unclassified
   files become diagnostics here.
4. **Inspect** — one `ast.Inspect` walk per file emits dependency `Edge`s (class
   references and static `load`/`preload`/`ResourceLoader.load` string literals) and
   per-file purity diagnostics (engine types, `get_tree()`, signals, test rules).
5. **Check** — `checkDependencies` and `checkCycles` (Tarjan SCC) in
   `architecture/checks.go` run over the deduplicated edge set.
6. **Suppress and sort** — allowlist filtering, then `Report.sort()`.

`Report` output must be deterministic: file, edge, and diagnostic lists are sorted by
path/line/column/rule so JSON output is diffable and usable for CI annotations.

### Key invariants

- **No regex over source text.** Dependencies come only from the parsed AST. The
  README and `docs/arch.md` promise comments and strings cannot create edges, and
  `TestAnalyzerIndexesReferencesAndIgnoresCommentsAndStrings` guards it.
- **Shadowing is resolved before edges are added.** `collectShadows` precomputes
  `(name, span)` ranges for locals, parameters, and member declarations;
  `isShadowed` suppresses both the edge and the engine-purity diagnostic for a
  shadowed identifier. A parameter named `InfraStore` is not a dependency on the
  class `InfraStore`.
- **Purity is derived from classification, not from paths at the check site.** A file
  is "pure" when its layer is `domain` or `application`; that single flag drives the
  `engine.reference`, `engine.tree`, `engine.signal`, `test.scene_load`, and
  `test.node_inspection` rules. `RuntimeBoundaries` is the only signal escape hatch.
- **Resource resolution distinguishes project dependencies from non-dependencies.**
  `resolveResource` returns `(target, isProjectResource)`. `user://`, other schemes,
  dynamic (non-literal) paths, and paths escaping the root are not project resources
  and create no edge and no diagnostic. Unresolvable `uid://` and missing `res://`
  targets are `resource.missing` errors.
- **Only `.gd` targets participate in cycle detection**; scene and resource edges are
  still reported but cannot form a cycle.

### Configuration model

`DefaultConfig()` in `architecture/config.go` is both the zero-config policy and the
content written by `gdkit arch init`. Config files are unmarshalled *onto* the
defaults, so omitted fields inherit the built-in policy — but every list field is
cleared before decoding and restored afterwards only when the file omits its key.
`encoding/json` decodes an array element onto whatever the slice already holds at
that index, so without that a declared rule would silently inherit fields from the
default rule sitting at the same position.

- **Classification** rules are evaluated in order; first match wins. `{feature}`
  captures exactly one path segment and must appear once in the pattern when the
  rule's `feature` is `{feature}`. `pattern`, `layer`, and `feature` are all
  required: there is no default layer, because defaulting one reclassifies a whole
  directory tree and the diagnostics then describe a layering nobody configured.
- **Dependencies** are alternative *allow* rules — a dependency is permitted when one
  complete rule matches it. Add capability by adding a rule, never by loosening an
  existing one. `"same"` means the source file's own feature; `"*"` means any.
  `from_paths` and `to_paths` scope a rule's source and target; an omitted list means
  any file the rule's layers and features already allow, so either key can only
  narrow the rule it appears on.
- **Unknown keys are rejected** at every level by `internal/configjson`, which
  names the offending key's full JSON path (`classifications[11].layre`), because
  the key alone does not locate a typo in a large config.
- **`minimum_gdkit_version` is checked before the strict decode and before
  `Validate()`, and the ordering is load-bearing.** `checkMinimumVersion` decodes
  the key with a non-strict `json.Unmarshal` of its own for exactly that reason: a
  config written for a newer gdkit carries both the floor and the syntax that needed
  it, so checking later would report `unknown key "..."` and point the reader at a
  typo instead of a binary that is too old. `TestLoadConfigReportsTheMinimumVersionBeforeAnUnknownKey`
  guards it. The development-build bypass (`GDKIT_ALLOW_DEV_VERSION`) is read from
  the environment inside `LoadConfig` because the check has to live there to order
  correctly; `detectedVersion` is a package variable so tests can load a config as
  an arbitrary release would.
- **A skipped floor check must be followed by a failing decode.**
  `checkMinimumVersion` skips itself when the file is not exactly one JSON value,
  so the decode after it has to reject trailing content; otherwise a declared
  version floor would silently not apply. `configjson.Decode` does, where
  `json.Decoder.Decode` reads only the first value and never looks at what
  follows. `TestLoadConfigRejectsContentAfterTheTopLevelObject` guards it.
- **Patterns** are a custom glob (`architecture/pattern.go`) compiled to regex and
  cached: `**/` crosses directories, `*` and `?` stay within a segment, `{feature}`
  captures a segment. It is not `path/filepath.Match`.
- `Config.Validate()` runs from both `LoadConfig` and `NewAnalyzer`, and compiles
  every pattern in the config so bad globs fail as configuration errors, not silently.

### Capability resolution in `generate`

Two things an earlier design got wrong, recorded so they are not reintroduced.

- **`provider` stops at the nearest declaration of a method *name*, not the
  nearest compatible one.** GDScript's runtime lookup does not walk past an
  incompatible override, so neither may the analysis: given `A` with a good
  `equals`, `B extends A` declaring `equals(a, b)`, and `C extends B` emitting
  `super.equals(p_other)`, the call reaches `B`'s and fails.
  Nearest-compatible-ancestor would have reported `A` and emitted it anyway.
- **Resolution must iterate.** It is a monotone demotion to stability, not a
  parents-first walk, because the descendant refusal rule points *up* the
  hierarchy: demoting `B` can move `provider(C)` from `B` to `A` and force `A`
  down after a single pass had already settled it. Seeding is optimistic so a
  first adoption across a hierarchy can start at all — a newly requested parent
  declares nothing yet and is a *virtual* provider.

`canonicalise` formats the region with its sentinels rather than wrapping them
around formatted bodies. Both sentinels are comment runs, and gdparser's
`blankLineGaps` attributes a `top_level` gap to a comment run, so the canonical
form carries blank lines before the *end* sentinel too. Predicting that and
wrapping afterwards produced a region the full-file format oracle rejected.

### Diagnostic rules and exit codes

Rule names (`dependency.direction`, `dependency.cycle`, `classification.missing`,
`class_name.duplicate`, `source.parse`, `resource.missing`, `engine.reference`,
`engine.tree`, `engine.signal`, `test.scene_load`, `test.node_inspection`,
`allowlist.adr`) are the public contract: they appear in JSON output and are what
allowlist exceptions match on. Renaming one breaks existing project allowlists.

`assets` has its own rule names (`asset.unreferenced`, `asset.unreachable`,
`asset.dynamic`, `asset.missing`) under the same contract, and its own severity
map in the shape `lint` uses. `projectcheck` has its own too
(`export.swift-abi-metadata`, `export.duplicate-resources`,
`export.development-files`, `export.size-budget`), with `off` as a third
severity.

Exit codes: `0` clean, `1` architecture violations, `2` configuration/usage/IO
failure. `cmd/gdkit` returns `2` from every error path before analysis completes.

Under `--format json` an exit-`2` failure is a JSON envelope on **stderr**, not
prose, and stdout stays empty so a consumer can tell "no report" from "an empty
report". `--format` is therefore validated before anything else in the command
can fail, because its value decides how every later failure is reported; an
unknown value is itself reported as text, since a caller who misspelled the
format cannot be assumed to parse an envelope. Unknown commands and flag parse
errors precede `--format` entirely and stay prose, as do the `init` commands,
which have no `--format`. `format write`, `license write`, and `uid write` still
print the list of files they changed on stdout when a write fails part-way,
because that list is what tells the caller the state the project is in.

## Conventions

- `README.md` is the overview; each tool's reference lives in `docs/<tool>.md`,
  shared CI and version-pinning guidance in `docs/ci.md`, and contributor and
  release notes in `docs/development.md`.
- Tests build throwaway Godot projects with `writeProject(t, t.TempDir(), …)` and run
  `analyzeDefault`, asserting on diagnostic rule names and edges rather than on
  formatted text. New checks belong in that style.
- Adding a check means: emit the `Diagnostic` with a stable `Rule`, `Symbol`, and
  `Target` (the allowlist matches on all three), and document it in `docs/arch.md`'s
  `arch check` list.
