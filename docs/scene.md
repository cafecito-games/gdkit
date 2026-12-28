# Scene export checks

`gdkit scene check` reports nodes and overrides that Godot can silently
drop when converting text scenes to binary on export. It checks every
selected `.tscn` regardless of export settings and never edits files.

```sh
gdkit scene check .
gdkit scene check --format json /path/to/project
```

Suppose a host instances `Menu`, which contains an instance named `Inner`
with a child named `Body`. A button added directly to `Menu` needs no
marker. Adding it under `Menu/Inner` requires marking `Menu` editable.
Adding it under `Menu/Inner/Body` requires both lines in the host scene:

```ini
[editable path="Menu"]
[editable path="Menu/Inner"]
```

An override on `Body` needs the same two markers. An inherited scene
shares its base's root, so inheriting from the menu scene and adding a
child under `Inner/Body` needs only `[editable path="Inner"]`.

- `scene.missing-editable` identifies each missing marker at the affected
  node declaration, from the outermost instance inward.
- `scene.incomplete` means the check could not establish the structure,
  for example because of a missing or cyclic dependency, an unreadable
  scene document, a binary instance or an instance placeholder.

The check follows directory symlinks by default. It counts and reports
mounted scenes at their project paths, such as `shared/host.tscn`. To
exclude that directory from reporting, add `shared/` to the project's
root `.gdkitignore`. Ignored scenes still supply dependencies.

The check follows Godot 4 text
`ExtResource` instances using their project or relative paths, or a
unique text scene header UID when the path is absent. It does not
validate every Godot property or simulate runtime changes.

JSON contains `checked` and `diagnostics`. Each finding has a project-relative
`path`, one-based `line`, `rule`, node `symbol`, `target` and `message`.
The command exits 0 when clean, 1 for either finding and 2 for usage,
project load or output errors.

## Repair missing editable markers

Repair needs gdkit 0.16.0 or newer. Preview and apply the same changes with these commands.

```sh
gdkit scene check --diff .
gdkit scene write .
gdkit scene check .
```

The writer appends each missing marker once per host. It preserves existing
text, including comments and line endings, and verifies the added paths by
reparsing the result. If a scene has any `scene.incomplete` findings, the
writer skips that entire scene. Other eligible scenes can still be fixed.

**Mounted scenes are read-only by default.** If you own the linked files,
you can opt in to modifying them, including files outside the project.
Run both commands from the project so `res://` paths resolve correctly.

```sh
gdkit scene check --diff --include-mounted .
gdkit scene write --include-mounted .
```

The root `.gdkitignore` applies in both modes. Run `scene write --format json`
for the checked count, `written` paths and remaining `diagnostics`.
Exit 0 means no findings remain, 1 means some remain, and 2 signals a
usage or I/O error. Replacement is atomic per file. If a later write
fails, the report lists the paths already updated.
