---
name: gdkit
description: Use the gdkit CLI to check and repair Godot 4 projects. Use when linting or formatting GDScript, investigating dependency cycles, missing nodes on export, broken uid:// references, unused assets or unwanted files and size overruns in an export, maintaining generated methods and license headers, querying Godot config files, configuring .gdkitignore or CI checks, or changing gdkit itself.
---

# gdkit for Godot 4

Run `gdkit version` and locate the project's `project.godot`. Use that directory
as the root, even when the affected scene lives in a linked addon. Running
inside the addon changes what `res://` means. In a monorepo, check each
relevant Godot project separately.

The skill supplies instructions. The CLI is installed separately. Prefer
the project's pinned binary or wrapper. If installation is needed, see
[gdkit installation](https://github.com/cafecito-games/gdkit#install).
The examples below use v0.16.0 or newer and assume the Godot root is `.`.
Put flags before positional arguments.

For configuration, ignore patterns, symlink behavior, JSON report fields and
CI exit handling, see [scope and automation](references/scope.md). For changes
to the toolkit itself, see [gdkit development](references/development.md).

## Choose checks by what changed

| Task and guide | Start with | What to inspect |
| --- | --- | --- |
| [Edit a script](references/lint.md) | `gdkit lint check --format json .` and `gdkit format check --diff .` | Rule, location, severity and proposed formatting |
| [Move a class or introduce a dependency](references/arch.md) | `gdkit arch check --show-edges .` | Forbidden dependency direction, cycles, missing loads and engine use in pure layers |
| [Add, rename or move resources](references/uid.md) | `gdkit uid check .` | Missing sidecars, duplicate declarations and references pointing at the wrong file |
| [Investigate missing nodes on export](#repair-scenes-and-identities) | `gdkit scene check --diff .` | Missing editable markers and unresolved scene structure |
| [Change value-object fields](references/gen.md) | `gdkit gen check --diff .` | Stale generated methods and inheritance conflicts |
| [Maintain project headers](references/writers.md) | `gdkit license check --diff .` | Missing, stale or malformed managed blocks |
| [Investigate unused files or missing dependencies](references/assets.md) | `gdkit assets check --format json .` | Unreferenced files, unreachable groups and dynamic loads |
| [Check what an export will pack](references/project.md) | `gdkit project check --format json .` | Compiler metadata, duplicates, development files and size overruns per preset |
| [Inspect project or export settings](references/cfg.md) | `gdkit cfg query -r '.application.config.name' project.godot` | The actual parsed setting, including nested slash-separated keys |

Start with read-only checks. Compare findings with the baseline when a project
already has violations. Fix the cause within the requested scope. A writer can
change every eligible file in the project, so inspect proposed changes and
existing edits before running it. If the preview includes unrelated changes,
keep the repair scoped. Review the resulting diff and new files, then rerun
the checks. Use the project's Godot tests for runtime behavior.

## Fix script and architecture findings

- Fix parse errors first. Run `gdkit lint rules` to look up rule names.
  Try an opt-in rule with `gdkit lint check --enable inconsistent-return-statements .`.
  This adds to the enabled rules. An explicit `disable` wins. For semantic
  rules, check `godot_version` and the engine schema if startup fails.
- Lint changes require source edits. Use `gdkit format write .` for layout.
  See [formatting and header safety](references/writers.md) for refusal cases.
  A `format.unsafe` diagnostic means verification refused the rewrite.
  Inspect the syntax and suppression placement before editing manually.
- For a dependency violation, follow the reported edge to the class reference
  or load site. Check the path classifications in `.gdkit/architecture.json`.
  Move the dependency to the appropriate layer or inject it at a boundary.
  Preserve existing policy unless changing it is the task.
- For an intentional lint exception, a narrow `# gdkit:ignore = function-name`
  covers its own line and the next. Put any explanation on a separate line.

## Repair scenes and identities

**Scenes.** A direct child of an instance root is safe. Adding a child under
`Menu/Inner/Body` when `Menu` and `Inner` are instances can require both
`[editable path="Menu"]` and `[editable path="Menu/Inner"]` in the host.
Overrides can also be lost. Follow each `scene.missing-editable` target.

```sh
gdkit scene check --diff .
gdkit scene write .
gdkit scene check .
```

The preview exits 1 when it finds work. The writer appends each missing marker
once and preserves existing text, including `;` comments. It skips an entire
host with `scene.incomplete`. Investigate missing, binary, placeholder or cyclic
dependencies before claiming the scene is safe.

Checks include directory symlinks. Writes skip them by default. Only when
edits to linked files are authorized, preview with
`gdkit scene check --diff --include-mounted .` and apply with
`gdkit scene write --include-mounted .`. This can change files outside the
project. Review the linked checkout too.

**UIDs.** For `uid.crossed`, verify the intended resource at `path=` first.
Godot can silently load the file identified by the conflicting UID.
`gdkit uid write .` creates missing script sidecars and repairs broken
references using their paths. Review new `.gd.uid` files as well as tracked
changes. There is no UID diff flag. Run `gdkit uid check .` again.

Reserve `gdkit uid write --repair .` for intentional reissue of malformed
or duplicate identities. Check consumers first. A pathless reference to a
shared UID is ambiguous and stays unchanged. Never invent an identifier.
After resource moves, recheck scenes and static loads.

## Manage generated code, headers and assets

- Run `gdkit gen write .` for opted-in classes before formatting and linting.
  Change the class fields, generation directive or `.gdkit/generate.json`
  instead of editing generated regions. `deep_equals` needs the GDKitEquality
  addon. Use `--prune` only for intentional removal of orphaned regions.
- Use `gdkit license write .` with the project's approved `header` in
  `.gdkit/license.json`. An empty header does nothing. Inspect
  `license.marker` before correcting malformed delimiters.
- Treat asset reports as leads. `asset.unreferenced` has no incoming edge.
  `asset.unreachable` has callers outside the reachable graph. Investigate
  `asset.dynamic`, runtime paths, directory scans and C# callers before
  proposing removal. Never delete files solely from this report. For a
  confirmed runtime entry point, add a `keep` pattern with a `reason` in
  `.gdkit/assets.json` so its dependencies stay reachable too.
- Run `gdkit project check .` after installing addons and before a release
  build. It estimates what each `all_resources` preset packs. Fix findings
  in the preset's `exclude_filter`, never by deleting addon files. It
  refuses presets it cannot assess with exit 2. See the
  [export audit guide](references/project.md) and confirm with a real export.

## Configuration and automation

Read existing `.gdkit/` files and the root `.gdkitignore` first. Ignored
scenes still resolve as dependencies. Architecture checks use their own
exclusions. To adopt a tool, `init` is available for arch, lint, format,
license, gen and assets. Avoid overwriting existing policies. The export
audit reads an optional hand-written `.gdkit/project.json`.

For Godot ConfigFile queries use jq syntax. Quote literal section names
with dots, e.g. `gdkit cfg query -r '.["preset.0"].name' export_presets.cfg`.
Use `--flat` for literal slash keys and `-e` for assertions. With `-e`, no
output or a final false or null yields exit 1.

In CI, use checks and preserve each command's exit code. Add
`--minimum-version 0.16.0` when relying on the scene repair preview, or
`0.17.0` for the export audit.
Use `--format json` for automation and run text `--diff` separately.
Inspect the full report, including proposed changes in `results` when present.

- **0** means success. Lint, assets and project can still report warnings.
- **1** means blocking findings or pending changes on a check. After a write,
  inspect remaining findings and files already changed.
- **2** means usage, configuration or I/O failure. Inspect stderr for the
  error kind and message. A failed write can have updated earlier files.

For detailed rules and configuration examples consult the
[gdkit manual](https://github.com/cafecito-games/gdkit#contents).
