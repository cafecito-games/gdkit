# Project scope, configuration and CI

## Find the active configuration

Use the project's existing files first. `gdkit <tool> init .` writes starter
files for these six tools. `--force` overwrites them. To inspect defaults
without touching the project, run init in a disposable directory.

| Tool | Files under `.gdkit/` |
| --- | --- |
| arch | `architecture.json`, `allowlist.json` |
| lint | `lint.json` |
| format | `format.json` |
| license | `license.json` |
| gen | `generate.json`, also reads `format.json` |
| assets | `assets.json` |
| project | `project.json`, hand-written, no `init` |

Pass `--config` before the root to select another policy relative to that
root. UID and scene checks have no config file. ConfigFile queries read
the named files or stdin directly.

## Diagnose unexpected coverage

Only the project's root `.gdkitignore` applies. The last matching pattern
on a path or its ancestors wins. For example,

```gitignore
addons/
!addons/our_plugin/
*.pb.gd
```

This ignores directories called addons at any depth, restores the root's
own plugin and ignores generated scripts even there. An interior or leading
slash anchors a pattern to the root. A final slash targets directories.
Use separate lines for comments. Escape a literal leading `!` or `#`.

Unlike typical Git behavior, negation can restore descendants of ignored
directories. Matching is case-sensitive everywhere. `?` and character classes
consume one character each. Malformed patterns fail with the offending line.

A negation cannot override a separate config `exclude` such as `addons/**`.
Check both and verify that `source_roots` includes the path. Config globs
use a different grammar. `**/` covers zero or more directories, `**` crosses
slashes, `*` and `?` stay within a segment. Other punctuation such as square
brackets can be literal. Test representative matches.

| Tool | What can still affect the result when a file is hidden? |
| --- | --- |
| arch | Ignores `.gdkitignore`. Config exclusions remove files from the dependency index. |
| lint | Semantic runs retain hidden dependencies and follow directory links. A broken dependency can degrade type information. Ordinary runs filter discovery. |
| gen | Indexes the inheritance graph beyond selected targets. Review orphan diagnostics before pruning. |
| assets | Hidden files still carry outgoing references. |
| project | Ignores `.gdkitignore` and every other tool's exclusions. Only Godot's own `.gdignore`, hidden directories and nested projects narrow the audit. |
| scene | Ignored hosts can resolve other scenes. Mounted hosts are checked by default. |
| uid | An ignored identity claim can still resolve a reference. |
| format and license | Filters limit which scripts are read and rewritten. |

A nested checkout can introduce duplicate class names. When counts look
wrong, check the actual root and resolved mounts. For a symlinked project
root use the real directory for tools that skip links. For a linked addon
inside the project keep the containing Godot project as the root.

## Read CI output

Use the binary's exit status. In a shell pipeline a successful JSON parser
can mask a failed check. Save stdout separately from stderr. For example,
this POSIX shell gate preserves both reports and returns the lint status.

```sh
status=0
gdkit lint check --format json . >lint-report.json 2>lint-errors.log || status=$?
if [ "$status" -eq 2 ]; then
  cat lint-errors.log >&2
else
  cat lint-report.json
fi
exit "$status"
```

For a multi-tool gate collect each status, prioritizing 2 over 1.
Use `--minimum-version X.Y.Z` on check, write and cfg query to enforce a
floor. Pin the actual CLI release when results must be reproducible.

- Architecture diagnostics nest positions under `location`. Most others
  have top-level `path` and optional line or column. Branch on stable rule
  names. Do not assume every diagnostic carries a severity.
- Format, license and generation checks can have `results[].changed` even
  without a blocking diagnostic. A stale generated region appears as
  `generate.stale` in JSON. Text output summarizes proposed generation.
- With JSON selected, pre-analysis errors generally have `error.kind`,
  `error.message` and optional `error.path` on stderr. Unknown commands,
  malformed flags and unknown formats can still be prose. Separate
  `config.read`, `config.parse`, `config.invalid` and `project.load` from
  findings. On `file.write`, inspect stdout for paths already written.
