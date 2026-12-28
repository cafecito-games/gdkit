# License headers

`gdkit license` adds and updates one explicitly managed comment block at the
top of every selected GDScript file. The markers make updates exact: gdkit never
guesses that an ordinary leading comment or `##` documentation block is an old
license header.

```sh
gdkit license init .
# Edit .gdkit/license.json and fill in header.
gdkit license check --diff .
gdkit license write .
```

The generated form is:

```gdscript
# gdkit:license:begin
# Copyright (c) 2026 Example Studio
#
# SPDX-License-Identifier: MIT
# gdkit:license:end

extends Node
```

`license init` writes an inert configuration whose `header` is empty, because
gdkit cannot safely invent a copyright holder or license. Each configured line
is written after `# `; an empty string writes a bare `#` line:

```json
{
  "version": 1,
  "source_roots": ["."],
  "exclude": [".git/**", ".godot/**", ".gdkit/**", "addons/**"],
  "header": [
    "Copyright (c) 2026 Example Studio",
    "",
    "SPDX-License-Identifier: MIT"
  ]
}
```

- `gdkit license check [--config path] [--format text|json] [--diff] [project-root]`
  reports missing or stale blocks without writing. `--diff` cannot be combined
  with JSON output.
- `gdkit license write [--config path] [--format text|json] [project-root]`
  inserts or replaces the block atomically, preserving the file mode and
  refusing to overwrite a concurrent edit.
- `gdkit license init [--force] [project-root]` writes
  `.gdkit/license.json`. Running `gdkit license` with no subcommand runs
  `check`.

Line endings are preserved, as are a leading UTF-8 byte order mark and a
shebang. A missing, repeated, misplaced, or unmatched marker is reported as
`license.marker` and left untouched. The command honors `source_roots`,
`exclude`, and [`.gdkitignore`](gdkitignore.md); its default
exclusions match the formatter's.
