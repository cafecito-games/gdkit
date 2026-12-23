# Audit what an export preset will pack

Run `gdkit project check --format json .` after installing addons and before
paying for a release build. It needs v0.17.0 or newer. It reads
`project.godot`, `export_presets.cfg` and file sizes, and writes nothing.

## Read the report

`checked_presets` gives each audited preset its `candidate_count` and
`source_bytes`. Those are the selected source files and their sizes on disk.
They estimate what is selected, never the size of a compressed pack or of
imported artifacts. `skipped_presets` lists presets left out by `--preset`.
Each entry in `diagnostics` names one `preset`, a `rule`, sorted `paths`,
`count`, `source_bytes` and usually a `suggestion`.

| Rule | Default | Meaning |
| --- | --- | --- |
| `export.swift-abi-metadata` | warning | Swift compiler metadata at `Modules/<name>.swiftmodule/<file>.abi.json` is selected, on any platform |
| `export.duplicate-resources` | off | Two or more selected files hold identical bytes. `redundant_bytes` is the saving if one copy stayed |
| `export.development-files` | warning | A selected file matches one of that preset's `development_globs`. No globs means no findings |
| `export.size-budget` | warning | A file exceeds `max_file_bytes`, or the preset total exceeds `max_total_bytes`. Equality passes |

A framework's `Versions/Current` and `Modules` directory links make one file
three logical paths. Godot packs all three, so all three are counted. A file
hidden by `.gdkitignore` or by another tool's `exclude` is still audited,
because neither hides anything from Godot.

## Act on a finding

Apply the fix in the preset's `exclude_filter`, either in the editor's
export dialog or in `export_presets.cfg`. Use the report's `suggestion`
when it has one. A suggestion appears only when the pattern removes exactly
the reported files. When it is absent, write a narrower pattern by hand and
rerun. Filters follow Godot's syntax, which differs from other gdkit globs.
`*` crosses slashes, `?` matches one character other than a dot, case is
ignored, and a leading `res://` is optional.

Never delete addon files or edit links to clear a finding. Stripping a
native framework during packaging leaves the copies inside the pack. For a
duplicate, confirm nothing loads the other paths before excluding them.
Rerun the check, then confirm with a real export before release.

## Set policy

Policy is optional and lives in `.gdkit/project.json`. There is no `init`.

```json
{
  "version": 1,
  "required_paths": ["addons/Example/Example.framework"],
  "severity": {"export.swift-abi-metadata": "error"},
  "presets": {
    "Linux": {
      "development_globs": ["tests/*", "local.cfg"],
      "max_file_bytes": 16777216,
      "max_total_bytes": 67108864
    }
  }
}
```

Preset keys are exact, case-sensitive preset names. A key naming no preset
fails the run, so rename both together. Severities are `off`, `warning` and
`error`. `--disable` applies last. List installed addons under
`required_paths` when CI installs them, since a tree missing its addons is
clean for the wrong reason.

## Handle a refused run

Exit 2 means there is no verdict. Read the `kind` and `message` on stderr.

- Only `export_filter="all_resources"` is modeled. Any other selected preset
  fails the run and is named with its mode. Audit the supported ones with
  `--preset NAME`, one run each, and say which presets were not assessed.
- A broken link, directory cycle, unreadable selected file, a file that
  changed while the check ran, missing required path,
  repeated section or key, or gap in preset numbering each fails closed.
  Fix the input. Never work around it by disabling rules.
- The resource model covers a fixed list of extensions plus `.json`,
  `.gdextension`, `.ico` and `.icns`. Custom resource types reach the report
  only through `include_filter`. File symlinks, per-file export
  customization and export plugins are outside the model.
