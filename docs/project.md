# Export audit

`gdkit project check` answers a different question from `gdkit assets`: not
whether the game references a file, but whether an export preset will pack it.

A Godot preset in `all_resources` mode packs every file the editor recognizes as
a resource, and the editor recognizes every `.json` file. An installed Apple
framework carries Swift compiler metadata as JSON, so a Linux or Android pack
ships it too — and stripping the native framework while packaging leaves the
copies inside the pack untouched. This check finds that after `addons/` is
installed and before a release build is paid for.

```sh
gdkit project check .
gdkit project check --preset Linux --format json .
gdkit project check --config ci/project.json --disable export.duplicate-resources .
```

It reads `project.godot`, `export_presets.cfg`, and the project tree, and
**it never writes**: no cache, no preset edit, no change to an addon. With no
`--preset` it audits every preset; `--preset` takes one exact, case-sensitive
name and may be given once.

```text
Linux  warning  export.swift-abi-metadata
3 Swift ABI files could add 93 bytes to this pack.
Example  addons/Example/Example.framework/Modules/Example.swiftmodule/arm64-apple-macos.abi.json
Consider adding addons/**/Modules/*.swiftmodule/*.abi.json to exclude_filter.

Linux: 4 candidate files, 107 selected source bytes (an estimate, not the pack size)
project check: 1 findings across 1 checked presets
```

**Every size is an estimate of selected source bytes.** It is the size on disk
of the files the preset selects — not the size of a compressed pack, and not
the size of the imported artifacts Godot packs in place of a texture or a sound.
It is the right number for "which files, and roughly how much"; it is not a
download size.

## Export rules

| Rule | Default | Reports |
| --- | --- | --- |
| `export.swift-abi-metadata` | warning | Selected paths ending in `Modules/<name>.swiftmodule/<file>.abi.json`, whatever the preset's platform. It reads path components, never file contents, so a JSON file that mentions such a path is not a finding. One finding per preset. |
| `export.duplicate-resources` | off | Two or more non-empty selected paths holding identical bytes, whether they are regular copies or one file reached through directory links. `redundant_bytes` is `(count − 1) × file_bytes`. |
| `export.development-files` | warning | Selected paths matching one of the preset's `development_globs`. With no globs there are no findings: nothing is inferred from a preset's name or from a path that looks like a test. |
| `export.size-budget` | warning | A selected file strictly over `max_file_bytes`, or a preset total strictly over `max_total_bytes`. A size equal to its limit passes; an omitted limit is inactive. |

`export.duplicate-resources` is off until a project turns it on, because a
framework with a `Versions/Current` link always looks duplicated and whether
that is waste depends on which path the game loads. It is also the only rule
that reads file contents, and only of files that share a size with another.

A suggested exclusion is offered only when it would remove exactly the reported
files. In a Godot filter `*` crosses a slash, so a pattern that reads as narrow
can reach further than it looks; when the obvious pattern would also remove a
file that is not a finding, the report gives none and the exclusion is yours to
write.

## What is audited

The audit walks the project the way Godot's editor scan does, which is not the
way the other gdkit tools do:

- A directory whose name starts with a dot, one holding a `.gdignore` file, and
  one holding its own `project.godot` are not entered. Neither is the visible
  `godot/` data directory of a project that sets
  `application/config/use_hidden_project_data_directory=false`. A marker that
  is a link is resolved first, and one that does not resolve fails the run.
- **`.gdkitignore` hides nothing here**, and neither does any other tool's
  `exclude`. They narrow what gdkit reports elsewhere; Godot has never heard of
  them, and `addons/` is exactly where the files this check exists for live.
- Directory symlinks are followed, including to targets outside the project,
  and each logical path counts in full. A framework whose `Modules` and
  `Versions/Current` are links contributes the same file three times, because
  Godot packs it three times.

A preset's selection is then built in the exporter's own order:

1. every scanned file with a modeled resource extension;
2. plus `*.ico` and `*.icns`, which the exporter always adds;
3. plus everything `include_filter` matches, which is the only way a hidden
   file or an unmodeled extension is selected;
4. minus everything `exclude_filter` matches;
5. minus `*.import` sidecars.

Filters are matched as Godot matches them: comma-separated, trimmed of spaces
and control characters only, empty entries ignored, case-insensitive, with or without a leading `res://`, `*`
crossing slashes, and `?` matching exactly one character that is not a dot.
`development_globs` use the same matcher, so a glob that reports a file is also
the exclusion that removes it. A development glob only classifies a file the
preset already selects; it cannot add one.

The modeled extensions are the ones `gdkit assets` reports by default —

```text
.escn .gd .gdshader .gdshaderinc .res .scn .tres .tscn
.bmp .dds .exr .hdr .jpeg .jpg .ktx .png .svg .tga .webp
.aac .flac .mp3 .ogg .wav
.fnt .otf .ttf .woff .woff2
.dae .fbx .glb .gltf .obj
.csv .po .translation .ogv .theme
```

— plus `.json` and `.gdextension`, and `.ico` and `.icns` through the
exporter's own patterns.

## Unsupported cases

The model is deliberately bounded, and it refuses rather than guesses:

- **Only `export_filter="all_resources"` is assessed.** The other modes pack
  what a chosen set of scenes or resources depends on, which is a dependency
  resolution this check does not perform. A selected preset in another mode
  fails the run with exit `2`, naming every such preset and its mode; it is
  never reported as clean. Audit the supported presets one at a time with
  `--preset`, and the others are listed under `skipped_presets`.
- A custom resource type with its own extension is not in the model and is
  missed unless `include_filter` names it.
- A symlink to a *file* is skipped without being opened, although Godot packs
  it.
- Per-file export customization, export plugins, and feature-tag remaps are not
  simulated, and no dependency is installed: the audit sees the tree as it is.

**A real export remains the authority.** To confirm a result, export the pack
and list what it holds from a project that has none of the files loose:

```sh
godot --headless --path . --export-pack Linux /tmp/audit.pck
```

```gdscript
# list.gd, in an otherwise empty project: godot --headless --path . --script list.gd
extends SceneTree

func _init() -> void:
	ProjectSettings.load_resource_pack("/tmp/audit.pck")
	_walk("res://")
	quit()

func _walk(path: String) -> void:
	var directory := DirAccess.open(path)
	for name in directory.get_files():
		print(path.path_join(name))
	for name in directory.get_directories():
		_walk(path.path_join(name))
```

Run from an empty project, a path that prints came out of the pack. Compare the
listing before and after adding an exclusion.

## Project policy

Policy is optional and lives in `.gdkit/project.json`; there is no `init`,
because every useful value in it is a decision about one project's presets.
`--config` names another file, resolved against the project root unless
absolute. Without a file, the defaults in the table above apply.
A policy kept outside a hidden directory is itself a `.json` file an
`all_resources` preset packs, and the audit will count it; `.gdkit/` is hidden
from Godot's scan, which is one more reason to keep it there.

```json
{
  "version": 1,
  "minimum_gdkit_version": "0.17.0",
  "required_paths": ["addons/Example/Example.framework"],
  "severity": {
    "export.swift-abi-metadata": "error",
    "export.duplicate-resources": "warning"
  },
  "presets": {
    "Linux": {
      "development_globs": ["tests/*", "addons/gdtest/*", "local.cfg"],
      "max_file_bytes": 16777216,
      "max_total_bytes": 67108864
    }
  }
}
```

| Key | Meaning |
| --- | --- |
| `version` | Required, and `1`. |
| `minimum_gdkit_version` | The floor this policy needs; see [pinning](ci.md#pinning-the-gdkit-version). |
| `required_paths` | Literal project-relative files or directories that must be present in the tree Godot scans. A lockfile does not prove an addon is installed, and an audit of a tree missing its addons is clean for the wrong reason. |
| `severity` | `off`, `warning`, or `error` per rule. Built-in defaults apply first, then this, then `--disable`. |
| `presets` | Per-preset policy, keyed by the exact preset name. A name no preset has fails the run, so renaming a preset cannot silently retire its budget. |

The file is strict: an unknown key, a repeated key, a `null`, an unknown rule
or severity, and a limit that is not a positive integer are each an exit-`2`
failure.

## Export report and exit codes

`--format json` writes one report to stdout:

```json
{
  "checked_presets": [
    {"name": "Linux", "platform": "Linux", "candidate_count": 4, "source_bytes": 107}
  ],
  "skipped_presets": [],
  "diagnostics": [
    {
      "preset": "Linux",
      "rule": "export.swift-abi-metadata",
      "severity": "warning",
      "message": "3 Swift ABI files could add 93 bytes to this pack.",
      "paths": [
        "addons/Example/Example.framework/Modules/Example.swiftmodule/arm64-apple-macos.abi.json",
        "addons/Example/Example.framework/Versions/A/Modules/Example.swiftmodule/arm64-apple-macos.abi.json",
        "addons/Example/Example.framework/Versions/Current/Modules/Example.swiftmodule/arm64-apple-macos.abi.json"
      ],
      "count": 3,
      "source_bytes": 93,
      "suggestion": "Consider adding addons/**/Modules/*.swiftmodule/*.abi.json to exclude_filter."
    }
  ]
}
```

`candidate_count` and `source_bytes` describe the preset's selection and do not
change with the rules that are enabled. A diagnostic also carries
`redundant_bytes` for a duplicate group, and `limit_bytes` and `excess_bytes`
for a budget finding. Diagnostics are sorted by preset, rule, and first path; a
budget finding about a preset's total names no path and sorts ahead of the
per-file ones. Empty collections are arrays. Neither format prints file
contents or project settings.

| Exit | Meaning |
| --- | --- |
| `0` | a complete check with no findings, or only warnings |
| `1` | a complete check with at least one `error` finding |
| `2` | no verdict: a usage or policy error, a manifest or preset file that is missing, unreadable, or says something twice, a gap in preset numbering, an unsupported or unknown preset, a missing required path, a broken link, a directory cycle, an unreadable file, a file that changed during the scan, or a byte total that overflows |

Every file a checked preset selects must be readable and must still be the
size it was when the run began, whether or not a rule reads it: the report
says the preset would pack those bytes.

A failed assessment outranks findings, and a partial report is never
published: on exit `2` stdout is empty. Disabling a rule turns off that rule
only; it cannot make an invalid input pass.

An example CI policy promotes the findings a release must not ship with and
budgets the preset it ships:

```yaml
      - run: gdkit project check --minimum-version 0.17.0 --preset Linux .
```

Run it after the step that installs addons, and list those addons under
`required_paths`.
