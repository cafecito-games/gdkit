# Generate value-object methods

## Choose what to generate

- `to_string` emits `_to_string()` for debugging.
- `equals` checks the script and compares state using Godot equality.
  Arrays and dictionaries compare by value, but nested Objects usually
  compare by identity. An ancestor's implementation contributes its state.
- `deep_equals` delegates to the companion addon. Arrays recurse by index,
  dictionaries by matching keys and comparing values. For objects the
  helper tries `deep_equals`, then `equals`, when present. Verify
  `class_name GDKitEquality` with a static two-argument `deep_equals`.
  A vendored addon can supply it. For a missing helper, use the matching
  release tag from the diagnostic if installing dependencies is in scope.

Do not assume arbitrary cyclic objects are safe. Direct declared field-type
cycles can trigger refusal. Independently built cycles through collections
can evade that check and recurse at runtime.

## Opt in deliberately

`gdkit gen init .` starts with an empty `generate` list. For example,
use this `.gdkit/generate.json` for value objects in domain directories.

```json
{
  "version": 1,
  "generate": [
    {"paths": ["**/domain/value/*.gd"], "generators": ["to_string", "equals"]}
  ]
}
```

Matching entries contribute the union of their generators. An explicit class
directive overrides config. A class opt-out wins over both.

```gdscript
class_name Coordinate
extends RefCounted

# gdkit:generate = to_string, equals
var x: int
var y: int
# gdkit:generate:ignore-field
var cached_label: String
```

Use `# gdkit:generate:ignore` for the entire class. Put directives in the
outer class body. Field exclusions go on or immediately above the member.
Instance variables participate in declaration order. Constants, static
variables and `@onready` wiring are excluded.

## Resolve a refusal

| Diagnostic | Action |
| --- | --- |
| `source-parse`, `class_name.duplicate` | Restore an unambiguous graph before diagnosing providers. Even excluded parse failures can block equality generation. |
| `generate.marker` | Inspect directive names and the single `# gdkit:generated:begin` / `# gdkit:generated:end` pair. |
| `generate.conflict` | Check the existing method's signature. A compatible handwritten method outside the region can satisfy the request. GDScript has no overloads. |
| `generate.unsupported` | Follow the named blocker. A stateful base needs an equality provider. A descendant adding state needs its own implementation. Check inner classes, unresolved bases, cycles and the addon too. |
| `generate.unsafe` | Inspect the source and formatter config. Keep the original until the rewrite verifies. |
| `generate.orphaned` | Restore the opt-in if accidental. For intentional cleanup review all orphans before `gdkit gen write --prune .`. Detection sees excluded files, pruning only edits selected paths. |

Run `gdkit gen check --diff .` before `gdkit gen write .`. Generation uses
`.gdkit/format.json` for the region. Hand edits and lint suppressions
inside it can disappear on regeneration. Review the diff and rerun
`gen check`, `format check` and `lint check`. Test equality with instances
that differ only in inherited state and only in nested state.
