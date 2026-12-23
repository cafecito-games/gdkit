# Changing gdkit itself

Use this only in a gdkit source checkout. Read local instructions and
the relevant package tests. Reproduce behavior with a small temporary
Godot project. Assert rule names, targets, paths and exit codes. For
writers verify both the intended change and what remains byte-identical.

## Where behavior belongs

- `cmd/gdkit` handles flags, project loading, output and exit status.
  Preserve JSON fields, rule names and `internal/failure` kinds. Keep
  detection policy in the tool package and disk discovery in `project`.
  Tests that construct snapshots must supply the selected paths as well
  as the files available for analysis.
- For architecture library use, call `architecture.LoadConfig(root, "")`,
  `architecture.NewAnalyzer(root, config)` and `analyzer.Analyze()`,
  handling each error before checking `report.HasErrors()`. Preserve
  class shadowing, deduplicated edges and script-only cycle detection.
- New lint rules can implement `PendingRule` for opt-in rollout. Update
  the pinned inert set and test default, enabled and explicitly disabled
  behavior. Keep the CLI load decision aligned with
  `Linter.NeedsSemanticAnalysis`. Preserve token-based name counting in
  `unused-argument` and suppression semantics unless explicitly changing
  those contracts.
- Keep rewrite planning separate from disk writes. Checkers verify proposed
  changes first. Writers use `internal/atomicwrite` and report partial
  progress on failure. Scene selection includes mounted hosts. Permission
  to edit them is a separate decision.
- For generation, a nearer method name can mask a compatible ancestor.
  Capability resolution must account for a rejected provider invalidating
  dependent classes. Test both ancestor and descendant cases.
- Assets deliberately retain possible uses. Preserve class-name edges
  even through shadowing and do not prune dependencies with reporting
  filters. Use `internal/respath` for shared path resolution.
- The export audit models Godot's exporter. Keep its filter matcher
  identical to Godot's and its walk limited to what the editor scans.
  Never let `.gdkitignore` or a selection hide a candidate. An unsupported
  preset or unreadable input must fail the run. With `GODOT_BIN` set to a
  4.7.2 editor, `TestProjectCheckGodotExport` compares against a real pack.
- ConfigFile conversion must produce gojq-compatible values. Preserve
  prefix collisions, tagged dictionaries and Object identity. Test both
  query results and Godot rendering for new Variant shapes.

Run focused tests, format changed Go files with `gofmt`, then run
`go test -race ./...`, `go vet ./...` and `go build ./...`. For release
packaging use the checkout's CI commands. Never run project-wide writers
against a developer's game as a test fixture.
