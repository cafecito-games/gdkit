# Diagnose lint behavior

Use `gdkit lint rules --format json` for the installed rule catalog.
`gdkit lint check --config tools/lint.json --format json .` loads a config
relative to the project root. Inspect `diagnostics[].rule`, `severity`, `path`,
`line`, `column` and optional end positions. Columns count runes from 1.

## Why did a rule stay quiet?

- `source-parse` prevents ordinary rules from running on that file. Fix it
  before interpreting missing findings. `unknown-ignore` flags a bad rule
  name in a directive. Both come from the driver.
- Check `source_roots`, `exclude`, the root ignore file and inline directives.
  `--enable` adds rules to the existing set. `--disable` takes a comma-separated
  list and wins over enable. `enable_new_rules` opts into future additions too.
  Use explicit names for a reproducible policy.
- `missing-docstring` has its own list of member kinds. Its empty default
  leaves it silent. `tab-characters` sets the width used by `max-line-length`.
  It cannot be enabled as a rule.
- Check severity before interpreting a successful exit. A project adopting
  a limit gradually can set `"severity": {"max-line-length": "warning"}`
  to keep the finding visible.
- Opt-in checks include `inconsistent-return-statements`, `no-engine-logging`,
  `unused-private-member`, `restricted-api` and the six typing rules below.
  A private helper referenced by a subclass or a callback overriding an
  engine virtual can legitimately count as used.

## Try a targeted policy

Example `.gdkit/lint.json` for a Godot 4.7 project. Merge only the intended
settings into an existing policy.

```json
{
  "version": 1,
  "godot_version": "4.7",
  "enable": ["no-engine-logging", "restricted-api", "require-return-type"],
  "no-engine-logging": {"functions": ["push_error", "OS.alert"], "logger": "Log"},
  "restricted-api": {
    "restrictions": [
      {"symbol": "HTTPRequest.new", "kind": "call", "allow": ["net/client.gd"]}
    ]
  }
}
```

The logging list replaces the default calls. A bare `push_error()` matches,
while `Log.push_error()` stays allowed. The logger name customizes the message.
For restricted APIs, `reference` is the broad default. Use `call` or
`assignment` for narrower matches. Unresolved receivers can stay silent.
A restriction with `suppressible: false` survives inline directives.

## Typing and schema failures

`require-return-type`, `require-argument-type`, `require-variable-type` and
`require-signal-argument-type` cover basic declarations. Each typing rule's
config list exempts matching function or signal names. `:=` provides inferred
typing, but an empty literal can still lack element types.
`require-typed-loop-variable` needs Godot 4.2. `require-typed-collection`
can suggest `Array[T]` and, from 4.4, `Dictionary[K, V]`. Unsupported syntax
is silently omitted. Review suggestions for heterogeneous containers.

A separate startup requirement applies to `require-typed-collection`,
`unused-private-member` and `restricted-api`. In gdkit 0.16.0 the bundled
schema covers 4.7.x. For another minor, use the target engine's unmodified
`godot --dump-extension-api` JSON. Set `extension_api` to its canonical
project-relative path. The dump replaces the table and is always validated.
An explicit patch in `godot_version` requires that exact numeric patch.
Resolve `config.invalid` without changing the declared engine just to pass.

## Suppression scope

```gdscript
# gdkit:ignore = function-name, unused-argument
func LegacyCallback(unused):
    pass
```

The rule list runs to the line end. A trailing explanation becomes part of a
rule name. The legacy `gdlint` spelling also works. For a region, pair
`# gdkit:disable = max-line-length` with `# gdkit:enable = max-line-length`.
The earliest enable ends every disable of that rule, even a later one.
Prefer line-local exceptions for separate sites and recheck after formatting.
