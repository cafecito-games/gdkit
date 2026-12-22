# Query Godot ConfigFiles

Use `gdkit cfg query [flags] <filter> [file...]` for `project.godot`,
`export_presets.cfg`, `override.cfg`, `plugin.cfg` and `.import` metadata.
This command reads ConfigFile syntax directly. For scene documents use
`gdkit scene`. Place flags before the jq filter and use `--` before a
filter that starts with a minus sign.

## Recipes

```sh
gdkit cfg query -r '.application.run.main_scene' project.godot
gdkit cfg query -r '.application.config.features[]' project.godot
gdkit cfg query '.autoload | keys' project.godot
gdkit cfg query -r '.autoload | to_entries[] | select(.value | contains("addons/")) | .key' project.godot
gdkit cfg query -r '.["preset.0.options"].application.bundle_identifier' export_presets.cfg
gdkit cfg query --flat '.display["window/size/viewport_width"]' project.godot
gdkit cfg query '.input.move_left.events[] | select(.class == "InputEventKey") | .properties.physical_keycode' project.godot
gdkit cfg query --format godot '.application.boot_splash.bg_color' project.godot
gdkit cfg query -s 'map(.application.config.version)' project.godot override.cfg
gdkit cfg query -e '.application.run.main_scene != null' project.godot
```

Omit files or use `-` to read stdin. Multiple files form an input stream.
Use `inputs` to consume remaining documents or `-s` for one array.
Slurping does not apply Godot's override precedence.

## Why a filter returns null

- Inspect `keys` and the section's keys. Section names remain literal,
  including dots. Repeated sections merge and the last assignment wins.
  Preamble keys normally live at the root. Check `.[""]` for collisions
  with section names.
- Slash-separated keys become nested objects. Empty segments and collisions
  with existing prefixes can leave literal keys. Use `--flat` to inspect the
  actual key spelling.
- Packed and typed arrays are arrays. StringName, NodePath and identifier
  values generally become strings. Constructors like Color use `$type` and
  `args`. Objects expose `class` and `properties`. A dictionary with distinct
  keys that stringify alike uses `{"$type":"Dictionary","entries":[...]}`.
  Inspect the key and value pairs to retain type distinctions.

JSON is the default. Use `-c` for compact JSON, `-r` for unquoted strings,
or `--format godot` to render a Variant. The latter interprets reserved
tagged shapes as constructors. Avoid mixing `-r` with another format or
`-c` with Godot output.

For assertions, `-e` tests the last value. False, null or no output yields
1. Use a single boolean reduction for multiple records. Exit 2 indicates
a failure. Distinguish input errors (`config.read`, `config.parse`) from
filter errors (`query.parse`, `query.eval`) on stderr.
