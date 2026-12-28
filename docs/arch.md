# Architecture checks

`gdkit arch check` classifies every `.gd` file into a layer and a feature,
builds the dependency graph from the parsed AST, and reports:

- duplicate `class_name` declarations and GDScript parse errors;
- GDScript files that have no layer and feature classification;
- class references and static resource loads that cross a forbidden boundary;
- missing project resources referenced by `load()` or `preload()`;
- dependency cycles, including cycles formed by a mix of class and script loads;
- `Node`, `Control`, `Node2D`, `SceneTree`, and `get_tree()` in domain or
  application code;
- engine globals including `Input`, `ProjectSettings`, `Time`, `FileAccess`,
  and `ResourceLoader` in those pure layers;
- signals in domain or application code, unless the file is an explicitly
  designated runtime boundary; and
- scene loading and node inspection from domain or application tests.

Static `res://` paths, paths relative to the current script, and `uid://` paths
are resolved. An identifier is discovered wherever Godot records it: a `.uid`
sidecar beside a script, the header of a `.tscn` or `.tres` file, or the
`.import` file beside an imported asset. Dynamic resource paths and
`user://` resources do not create project dependency edges.

The analyzer uses [`gdparser`](https://github.com/cafecito-games/gdparser) and
does not search source text with regular expressions, so comments and string
contents cannot accidentally create class dependencies.

Run without a configuration file to use the built-in conventions:

```sh
gdkit arch check .
gdkit arch check --format json .
gdkit arch check --show-edges .
gdkit arch check --minimum-version 0.3.0 .
```

Text output is one line per diagnostic, naming the rule in brackets, then a
summary:

```text
features/combat/presentation/health_panel.gd:5:16: combat/presentation may not depend on combat/infrastructure (features/combat/infrastructure/godot_health_reader.gd) [dependency.direction]
architecture check failed (1 diagnostics, 2 files, 1 dependencies)
```

JSON output carries the classified `files`, the deduplicated dependency
`edges`, and the `diagnostics`, each sorted by path, line, column, and rule, so
the output is stable between runs.

The command exits `0` when clean, `1` for architecture violations, and `2` for
configuration, usage, or I/O failures.

`--minimum-version` refuses to run unless the binary is at least the named
release. See [Pinning the gdkit version](ci.md#pinning-the-gdkit-version).

Classification rules, the dependency policy, and the built-in project layout are
in [Architecture configuration](#architecture-configuration); the documented
escape hatch is in [ADR-backed exceptions](#adr-backed-exceptions).

## Architecture configuration

Create editable starter files in a Godot project:

```sh
gdkit arch init /path/to/godot-project
```

This writes `.gdkit/architecture.json` and `.gdkit/allowlist.json`. Existing
files are preserved unless `--force` is supplied.

Classification rules are evaluated in order. `**` crosses directories, `*`
matches within one path segment, and `{feature}` captures one path segment for
the feature name. The built-in configuration recognizes layouts such as:

```text
features/combat/domain/health.gd
features/combat/application/ports/health_reader.gd
features/combat/application/read_models/health_view.gd
features/combat/presentation/health_panel.gd
features/combat/infrastructure/godot_health_reader.gd
features/combat/bootstrap/combat_composition_root.gd
shared/domain/result.gd
```

Its dependency rules express this policy:

| Source | Allowed targets |
| --- | --- |
| domain | same-feature and shared domain |
| application | same-feature/shared domain; application ports; shared application |
| presentation | same-feature/shared application read models and intents; same-feature/shared presentation |
| infrastructure | same-feature/shared domain; application ports; generated protocol infrastructure |
| bootstrap | every classified layer and feature |

Each entry in `dependencies` is an alternative allow rule. A dependency is
accepted when one complete rule matches it.

```json
{
  "from_layers": ["presentation"],
  "to_layers": ["application"],
  "to_features": ["same", "shared"],
  "to_paths": ["**/read_models/**", "**/intents/**", "**/shared/application/**"]
}
```

`"same"` means the source file's feature and `"*"` means any value. Optional
`from_features`, `from_paths`, `to_paths`, and `except_to_paths` fields can
narrow a rule. `from_paths` scopes the rule's *source* the way `to_paths`
scopes its target, using the same glob syntax; omitting it means any file in
`from_layers`, so adding the key can only make a rule match fewer
dependencies. That is what lets a hexagonal port be granted a narrow
permission without widening its whole layer:

```json
{
  "from_layers": ["application"],
  "from_paths": ["**/ports/**"],
  "to_layers": ["application"],
  "to_features": ["same", "shared"],
  "to_paths": ["**/read_models/**", "**/intents/**"]
}
```

Set `unclassified` to `"ignore"` only when incremental adoption is intentional.

The configuration is read strictly, because a rule you believe you wrote but
that is not in effect is worse than no rule at all:

- An unknown key anywhere in the file — at the top level, inside a
  `dependencies` rule, or inside a `classifications` entry — is a
  configuration error naming the key's full JSON path, such as
  `unknown key "classifications[11].layre"`.
- A key written twice in one object, or anything after the top-level object, is
  a configuration error. Every gdkit configuration file is read this way.
- A `classifications` entry must declare `pattern`, `layer`, and `feature`.
  There is no default layer; a missing one is a configuration error rather
  than a silent reclassification of the directory tree it matches.
- An optional `minimum_gdkit_version` declares the oldest gdkit release whose
  behavior this configuration was written against, as a `major.minor.patch`
  triple. An older binary fails rather than enforcing the rules it happens to
  understand; see [Pinning the gdkit version](ci.md#pinning-the-gdkit-version).
  `gdkit arch init` does not write the key, because a generated configuration
  must not pin itself to whichever binary generated it.

These all fail with exit code `2` before any file is analyzed, and with
`--format json` each reports a `kind` a consumer can branch on; see
[Machine-readable failures](ci.md#machine-readable-failures). The version floor is
reported ahead of the others: a configuration written for a newer gdkit
normally carries both the floor and the syntax that needed it, and naming the
unknown key would describe a typo instead of a binary that is too old.

Runtime boundaries and test discovery are path patterns:

```json
{
  "runtime_boundaries": ["**/runtime_boundaries/**"],
  "test_patterns": ["**/test/**", "**/tests/**", "**/*_test.gd"]
}
```

Pass an alternate configuration with `--config`, relative to the project root.

## ADR-backed exceptions

The allowlist is an escape hatch, not an undocumented bypass. Every exception
must have a reason and a project-relative ADR path that exists. An invalid,
missing, or expired ADR makes the allowlist itself fail and leaves the original
violation active.

```json
{
  "version": 1,
  "exceptions": [
    {
      "rule": "dependency.direction",
      "from": "features/inventory/presentation/legacy_panel.gd",
      "to": "features/inventory/infrastructure/legacy_gateway.gd",
      "symbol": "LegacyGateway",
      "reason": "Temporary seam while the gateway port is extracted",
      "adr": "docs/adr/0042-inventory-gateway-migration.md",
      "expires_on": "2027-03-31"
    }
  ]
}
```

`from` and `to` accept the same glob syntax as configuration paths. `to`,
`symbol`, and `expires_on` are optional; keeping them as specific as possible
prevents an exception from hiding unrelated violations.
