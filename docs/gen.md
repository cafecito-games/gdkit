# Code generation

`gdkit gen` writes boilerplate value-object methods into a class that asks for
them, inside a region it owns:

```gdscript
class_name Coordinate
extends RefCounted

# gdkit:generate = to_string, equals
var q: int
var r: int
var _cache: Dictionary  # gdkit:generate:ignore-field


# gdkit:generated:begin
func _to_string() -> String:
	return "Coordinate(q=%s, r=%s)" % [self.q, self.r]


func equals(p_other: Variant) -> bool:
	if not p_other is Object:
		return false
	if p_other.get_script() != get_script():
		return false
	return self.q == p_other.q and self.r == p_other.r


# gdkit:generated:end
```

```sh
gdkit gen check /path/to/godot-project          # report, write nothing
gdkit gen check --diff /path/to/godot-project   # show what would change
gdkit gen write /path/to/godot-project          # write the regions
gdkit gen init /path/to/godot-project           # write the default config
```

GDScript requires a class's methods to live in that class's one script file, so
there is no sibling-file equivalent of `go generate` here: the methods land in
your own script, between sentinels, and `gen` owns everything between them. Run
`gen write` on a clean tree and review the diff, as with `format write`.

`deep_equals` also needs a companion addon; see
[The companion addon](#the-companion-addon).

## Opting in

| Form | Where | Meaning |
| --- | --- | --- |
| a `generate` entry in `.gdkit/generate.json` | configuration | opts matching files in |
| `# gdkit:generate = to_string, equals` | a class body, on its own line | opts this class in |
| `# gdkit:generate:ignore` | a class body, on its own line | opts this class out |
| `# gdkit:generate:ignore-field` | on, or above, a `var` | excludes that field |

Precedence is `ignore` > directive > configuration: an opt-out configuration can
override is not an opt-out. The class-level and field-level opt-outs are spelled
differently on purpose — one spelling for both would be ambiguous above a
class's first field.

A directive counts only when it is a comment in the class body itself. One
inside a function, or inside an inner class, does not opt anything in; a marker
on an inner class is reported, because an inner class cannot be generated for.

Fields are every member `var` the class declares, in declaration order. A
`const`, a `static var`, and an `@onready var` are never included — the last is
node wiring rather than state, and is null before `_ready`.

## What `equals` compares

The guard is script identity rather than `is <ClassName>`, for two reasons: it
works for a class that declares no `class_name`, and it is symmetric, so
`a.equals(b)` and `b.equals(a)` always agree. `is` answers true one way and
false the other across a subclass.

A subclass **composes** with its parent: the generated method calls
`super.equals(p_other)` before comparing its own fields, so every field in the
ancestry is compared by the class that declares it. Where that is not possible —
a base class with fields that has no `equals` of its own — the subclass is
refused rather than generating a comparison that silently ignores inherited
state. The diagnostic names the class that needs to opt in.

For the same reason a class is refused when a subclass elsewhere would inherit
its `equals` while adding fields of its own. Opting that subclass in clears it.

`equals` compares an object-valued field **by reference**, because that is what
`==` does to an `Object` in Godot 4. `Array` and `Dictionary` fields compare by
value, because that is what `==` does to those. For a class that holds another
value object, that is usually not the answer you want — use `deep_equals`.

## What `deep_equals` compares

`deep_equals` sends every field through one shared static helper rather than
comparing it with `==`:

```gdscript
func deep_equals(p_other: Variant) -> bool:
	if self == p_other:
		return true
	if not p_other is Object:
		return false
	if p_other.get_script() != get_script():
		return false
	if not GDKitEquality.deep_equals(self.children, p_other.children):
		return false
	if not GDKitEquality.deep_equals(self.label, p_other.label):
		return false
	return true  # gdkit:ignore = max-returns
```

The trailing comment keeps `gdkit lint check` quiet about the one thing the
method cannot avoid: it returns once per field, so a class with a few fields
exceeds `max-returns`. It names that rule alone and sits on the last return,
where the rule reports, so a hand-written function in the same file is still
checked and no other finding in the method is hidden.

The helper is the static method of the companion addon's `GDKitEquality` class:

```gdscript
static func deep_equals(p_lhs: Variant, p_rhs: Variant) -> bool:
	if p_lhs == p_rhs:
		return true
	if p_lhs is Array and p_rhs is Array:
		if p_lhs.size() != p_rhs.size():
			return false
		for index in p_lhs.size():
			if not deep_equals(p_lhs[index], p_rhs[index]):
				return false
		return true
	if p_lhs is Dictionary and p_rhs is Dictionary:
		if p_lhs.size() != p_rhs.size():
			return false
		for key in p_lhs:
			if not p_rhs.has(key):
				return false
			if not deep_equals(p_lhs[key], p_rhs[key]):
				return false
		return true
	if p_lhs == null or p_rhs == null:
		return false
	if p_lhs is Object and p_lhs.has_method("deep_equals"):
		return p_lhs.deep_equals(p_rhs)
	if p_lhs is Object and p_lhs.has_method("equals"):
		return p_lhs.equals(p_rhs)
	return false
```

So two distinct instances carrying equal values compare equal, which is the
whole point and what `equals` gets wrong. A field whose type has only a
hand-written `equals` is used rather than refused. A container is compared
element by element, so `Array[Position]`, `Dictionary[String, Position]`, and an
untyped `var items = []` all compare by value, and a tree of value objects
compares equal when its leaves do. Handing a container to `==` would have
compared its object elements by reference, and the tree would have compared
unequal.

A dictionary's **keys** are matched with `has()`, which hashes, and for an
object is reference identity. Two equal but distinct value objects used as keys
will not pair up. Matching keys deeply needs quadratic pairing, and there is no
sound answer when several keys are mutually equal, so the helper does not try.

The method opens with `if self == p_other: return true` — the same instance is
strictly equal. That is also what makes the realistic recursive shapes
terminate: a self-reference, and a sub-object both sides share, are settled
without recursing.

What it will not do is compare two **independently built cyclic** graphs, where
no pair of instances is ever identical and the recursion never bottoms out. A
cyclic value object is pathological, so `gen` refuses the class instead:

```
node.gd:1: Error: deep_equals cannot be shown to terminate: this class's field
types form a cycle through node.gd (generate.unsupported)
```

That check reads declared field types, so a field with no type, an explicit
`Variant`, or a `:=`-inferred type is invisible to it. A field typed
`Array[Branch]` inside `Branch` is **not** a cycle and still generates, even
though the code now recurses into containers: tree-shaped data terminates
through the identity check, and refusing that shape would refuse most of what
`deep_equals` is for. The cost is that a genuinely cyclic graph reached through
a container, or through an untyped, `Variant`, or `:=`-inferred field, exhausts
the stack rather than being refused at check time.

### The companion addon

The helper is hand-written GDScript that never varies per project, so it ships
as a Godot addon rather than as code `gen` writes. The addon is
`addons/gdkit/equality_helpers.gd`, declaring `class_name GDKitEquality`, and
it is installed with
[gpm](https://github.com/cafecito-games/godot-package-manager) from the same
GitHub release as the `gdkit` binary:

```sh
gpm add --name gdkit --source github-release --repo cafecito-games/gdkit --version v0.6.0
```

Install the release you run: the addon is versioned with the tool because the
generated call and the helper must agree on one signature. `--version` is the
git tag, so it carries the leading `v` that `gdkit version` prints without — a
tag that does not exist is reported as an HTTP 404 and a suggestion to set
`GITHUB_TOKEN`, which is not the problem. The refusal below prints the command
with this binary's own version filled in, so it can be copied as it stands.

The release carries a `gpm-index.toml` beside a `core` archive, which is how
gpm recognises it, so no `--asset` is needed. The addon is pure GDScript, so it
publishes no platform slices and needs no `platforms` entry.

To track the repository instead of a release, install from a source tree; the
subdirectory is required because the repository holds more than the addon:

```sh
gpm add --name gdkit --source git --url https://github.com/cafecito-games/gdkit.git --version <tag-or-sha> --source-path addons/gdkit
```

The addon ships its `.uid` sidecar, so `gdkit uid check` passes on a project
that has never been opened in the editor. It has no `plugin.cfg`: a
`class_name` global needs no editor plugin, so there is nothing to enable.

A class that opts into `deep_equals` while the project declares no
`GDKitEquality` is refused as `generate.unsupported`, naming the release form:

```
deep_equals calls GDKitEquality, which this project does not declare; install the gdkit addon (gpm add --name gdkit --source github-release --repo cafecito-games/gdkit --version v0.6.0)
```

The class is found by its `class_name`, wherever the addon is installed, so a
project that vendors the file by hand works too. It must declare the static
`deep_equals(p_lhs, p_rhs)` the generated code calls; an installed addon that
does not is refused with its own message saying the addon is too old. The check
is on that declaration rather than on a version number, because the generated
call depends on one signature.

`gdkit arch` needs no configuration for the addon: `addons/**` is already in its
default `exclude`, so the class is not classified and a call to it is not a
dependency edge. `gen` likewise never writes to it, because `addons/**` is
excluded from the files it acts on.

### Packaging the addon

Each gdkit release also publishes the addon's gpm archives and
`gpm-index.toml` as release assets. Nothing but shippable GDScript and its
`.uid` sidecar may live under `addons/gdkit/`: gpm has no exclusion mechanism,
so every file there lands in the `core` archive every consumer downloads.
`packaging/gpm-package.toml` is kept out of the repository root so a bare
`gpm package` fails instead of publishing the wrong tree. Its `version` is a
placeholder; the addon takes the version of the gdkit tag that published it.

```sh
scripts/package-addon 0.4.0 /tmp/gdkit-addon   # archives and gpm-index.toml, side by side
scripts/test-package-addon                    # core only, no binaries, reproducible bytes
```

`scripts/package-addon` stages the tree with `scripts/stage-addon-tree` and
needs `gpm` 0.5.1 or newer on `PATH`. The release workflow runs it after
GoReleaser, whose `--clean` empties `dist/`, and uploads the whole output
directory because a consumer resolves each archive beside its index.

## Generation diagnostics

| Rule | Reports |
| --- | --- |
| `source-parse` | a file that could not be parsed |
| `class_name.duplicate` | two scripts claiming one `class_name` |
| `generate.stale` | a region that is missing or out of date |
| `generate.marker` | a malformed directive, an unknown generator name, or a second region in one class |
| `generate.conflict` | a method of the same name already declared with a different signature |
| `generate.unsupported` | a class `gen` refuses, with the reason: an unopened ancestor, a field-adding subclass, a cyclic field-type graph, or a `deep_equals` whose companion addon is missing or too old |
| `generate.orphaned` | a region whose class no longer opts in |
| `generate.unsafe` | a rewrite that verification refused |

`equals` needs the whole inheritance graph to be visible, so a parse failure
*anywhere* in the project blocks it — an unreadable file could be a subclass
that adds fields, and nothing in the base names it. `to_string` does not depend
on the graph and is unaffected.

An orphaned region is **kept** and reported, not deleted: removing it is
`gen write --prune`, so editing a glob never destroys code as a side effect.

## Generation configuration

`.gdkit/generate.json`, written by `gdkit gen init`:

```json
{
  "version": 1,
  "source_roots": ["."],
  "exclude": [".git/**", ".godot/**", ".gdkit/**", "addons/**"],
  "generate": [
    { "paths": ["**/domain/value/*.gd"], "generators": ["to_string", "equals"] }
  ]
}
```

A file matching several entries gets the **union** of their generators, so
capability is added by adding a rule and reordering the list changes nothing.

`gen` reads `.gdkit/format.json` as well, and the region it writes is canonical
in your project's style — `gen write` introduces no new `format check` finding.
It does not reformat the rest of the file: every byte outside the region is left
exactly as it was.
