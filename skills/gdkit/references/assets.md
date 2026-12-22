# Investigate an unused-asset report

Start with `gdkit assets check --format json .`. Compare `reportable` with
`inventoried`. A clean run with few eligible files can mean the extensions
or selection do not cover the assets under investigation.

## Trace reachability

Follow edges from `project.godot`, `export_presets.cfg`, `override.cfg`
and explicit `keep` roots. A disconnected cluster often has one missing
entry point. Inspect `asset.unreferenced` first, then `asset.unreachable`
for the files reachable only from dead callers. By default only the first
is an error. Verify `asset.missing` against actual paths, case and UID
claims. Some negative tests deliberately reference absent resources.

- Scripts contribute literal resource strings, autoloads and global class
  references. Even a local sharing a class name can keep that class alive.
  This is more conservative than architecture analysis.
- Scene and resource documents contribute external resources and embedded
  references. Config files, shader includes and JSON data can also link
  assets. Arbitrary paths in CSV, Markdown or text files can be invisible.
- A directory reference can keep the entire subtree. A glob describes a
  search. A bare `res://` signals dynamic discovery. None of these needs
  a placeholder file to quiet a missing-resource check.
- A dynamic load such as `load("res://items/" + id + ".tres")` can retain
  the known prefix. `load(path_variable)` gives no prefix. Investigate
  `asset.dynamic` sites before inferring anything about deletion.

## Account for runtime callers

Group findings by directory. Look for test runners scanning fixtures,
scripts launched via `godot --headless --script`, editor-run tools,
GDExtension or C# references, and paths assembled from data. For a confirmed
root add a narrow entry to the existing `keep` array in `.gdkit/assets.json`.

```json
{"pattern":"tests/fixtures/**","reason":"The test runner discovers scenes by directory scan"}
```

Retain existing entries, including script templates if used. Each pattern
needs a reason. A kept root also preserves its dependencies. `exclude`
suppresses reports without making a directory reachable. `asset_extensions`
limits which files can be reported. For example JSON can carry references
even when absent from that list.

Rerun after each justified group. Confirm both the root and its dependencies
now behave as expected. Keep cleanup proposals separate from deletions.
There is no `assets write`.
