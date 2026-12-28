# Linting

`gdkit lint` reports 30 naming, structural, design, documentation, and
formatting problems in GDScript, with 10 further rules a project opts in to —
see [Rules that ship inert](#rules-that-ship-inert). Like the architecture
analyzer, it works from the parsed AST and shares its project discovery, so
both tools agree on which files are in scope.

```sh
gdkit lint check .
gdkit lint check --format json .
gdkit lint check --disable max-line-length,max-file-lines .
gdkit lint check --minimum-version 0.3.0 .
gdkit lint rules
gdkit lint init .
```

`gdkit lint rules` lists every rule, its one-line description, and which ones
ship inert, in text or `--format json`. It needs no project root.

Text output is one line per diagnostic, naming the rule in parentheses:

```text
player.gd:12: Error: Function name "DoThing" is not valid (function-name)
```

JSON output carries the same diagnostics with a 1-based rune `column` and, for
some rules, `end_line` and `end_column`. Diagnostics are sorted by path, line,
column, and rule, so the output is stable between runs.

The command exits `0` when clean, `1` when at least one `error` diagnostic was
reported, and `2` for configuration, usage, or I/O failures.

## Rules

Name rules check an identifier against a pattern from the configuration:

- `function-name`, `class-name`, `sub-class-name`, `signal-name`;
- `class-variable-name`, `class-load-variable-name`, `function-variable-name`,
  `function-preload-variable-name`, `function-argument-name`,
  `loop-variable-name`;
- `enum-name`, `enum-element-name`, `constant-name`, and `load-constant-name`.

Basic correctness rules:

- `duplicated-load`, `expression-not-assigned`, `unnecessary-pass`,
  `unused-argument`, and `comparison-with-itself`.
- `unused-private-member` reports a private function or constant — a name
  beginning with an underscore — that is never referenced in its file. It
  [ships inert](#rules-that-ship-inert), and covers the two dead-member kinds
  Godot's own analyzer leaves unreported: an unused private *function* has no
  Godot warning at all, and `unused_local_constant` covers a constant only
  inside a function body, never one at class scope. Godot already warns on an
  unused private class *variable* and an unused *signal*, so the rule does not
  duplicate those. A member counts as used when its name appears anywhere else
  in the file — as a reference or spelled inside any string literal, which is
  how `call()`, `connect()`, `get()`, and `set()` reach a member by name. A
  function whose name is an engine virtual — resolved up the script's `extends`
  chain in the engine schema, so `_toggled` is exempt on a `Button` subclass but
  reported on a `RefCounted` — and an `_on_...` editor signal handler are never
  reported, because the engine or a scene reaches them from outside the file.
  The rule also consults the project's class hierarchy, the one cross-file
  question it can answer statically: a private member declared on a class counts
  as used when any project descendant references its name (a protected helper a
  base class declares for its subclasses), and a private function counts as used
  when any project ancestor declares or references its name (an override of a
  project-defined virtual). A reference from an unrelated script stays invisible.

Structure rules:

- `class-definitions-order` checks the order of members against the configured
  slot order; and
- `no-else-return` and `no-elif-return` flag an `else` or `elif` that follows
  branches which return; and
- `inconsistent-return-statements` reports a function that returns a value on
  one path and falls off its end on another, where Godot answers with an
  implicit `null`. A function whose returns are all bare, or which never
  returns, is not reported: there is no value for the missing path to be
  inconsistent with. An endless `while true` with no `break` counts as
  terminating, since the statements after it are unreachable. The rule
  [ships inert](#rules-that-ship-inert), and pairs with `require-return-type`,
  which asks for the `-> int` that makes the missing `return 0` obvious.

Static typing rules report a declaration that carries no static type
annotation. All six [ship inert](#rules-that-ship-inert), and
[Static typing rules](#static-typing-rules) describes each one:

- `require-return-type`, `require-argument-type`, `require-variable-type`,
  `require-typed-collection`, `require-signal-argument-type`, and
  `require-typed-loop-variable`.

Design limits:

- `max-returns`, `max-public-methods`, and `function-arguments-number`.

Documentation:

- `missing-docstring` requires a `##` documentation comment on public members.
  It reports nothing until `missing-docstring` in the configuration lists the
  member kinds to check.

Logging and API boundaries:

- `no-engine-logging` reports a call that writes a diagnostic message straight
  to Godot's output — `push_warning`, `push_error`, the `print` family,
  `print_stack`, `OS.alert` — so a project can require its own logger instead.
  It [ships inert](#rules-that-ship-inert).
- `restricted-api` reports a reference to a configured symbol — a constructor,
  method, property, global utility, or class — outside the files allowed to
  reach it. Receiver and scope resolution run through the semantic analyzer, so
  comments, strings, shadowed bindings, and unrelated classes declaring a
  same-named member are never reported. It [ships inert](#rules-that-ship-inert).

Format rules:

- `max-file-lines`, `max-line-length`, `trailing-whitespace`, and
  `mixed-tabs-and-spaces`.

Two further rules are reported by the driver rather than by a rule:

- `source-parse` reports a file that does not parse. Rules cannot run on it.
- `unknown-ignore` reports a suppression comment that names a rule that does not
  exist, so a misspelled name cannot silently suppress nothing.

## Static typing rules

An untyped GDScript declaration is a `Variant`: the engine cannot check it,
cannot specialize it, and reports nothing when the wrong value is assigned to
it. Six rules report one. Each has a configuration key of the same name holding
a list of function-name globs it skips, and a Godot version its fix needs —
`godot_version` in the configuration decides whether that fix can be written at
all.

| Rule | Reports | Exempt list matches | Needs Godot |
| --- | --- | --- | --- |
| `require-return-type` | `func f():` with no `->` | the function being declared | 4.0 |
| `require-argument-type` | a parameter with no `: Type` and no `:=` default | the function being declared; for a lambda's parameter, the enclosing function | 4.0 |
| `require-variable-type` | `var x` or `var x = v`, at class or function scope, `@export` included | the enclosing function | 4.0 |
| `require-typed-collection` | an annotation of bare `Array` or `Dictionary`, an empty `[]` or `{}` initializer, and (when semantic facts are available) a direct populated collection literal on a declaration with no written type | the enclosing function | `Array[T]` 4.0, `Dictionary[K, V]` 4.4 |
| `require-signal-argument-type` | `signal s(arg)` with an untyped parameter | the signal's own name | 4.0 |
| `require-typed-loop-variable` | `for item in …` with no `: Type` | the enclosing function | 4.2 |

Three things satisfy every one of them, and all three are deliberate: an
explicit annotation; `:=` inference, which *is* static typing; and an explicit
`: Variant`, which is how a declaration opts out on purpose.

Four declarations are never reported as missing a *type*. A `const` carries no
annotation because GDScript types it from its value — its *element* type is
still reported, because typing a const from its value supplies no element type,
so `const ITEMS := []` is a bare `Array` like any other. A variadic `...args`
parameter collects whatever is passed into an `Array`, so "untyped" is not a
missing type. A lambda's return type is consumed where the lambda is written,
where an annotation is noise — a lambda's *parameters* are still checked,
because they are a contract its caller satisfies. And a property setter's
parameter cannot be checked at all: the parser exposes its name but no type,
and `set(value: int):` is itself a parse error, so there is nothing to report
and nothing a project asked to fix one could write.

Matching on the enclosing function is what makes `["_process"]` quiet a hot
loop's locals without quieting the file. A bare collection written in a signal's
payload is named for the signal, like the rest of the payload, because a signal
is not inside a function.

Three limits are worth knowing before a project reads a clean run as proof:

- **A collection is inferred only from a direct literal.** `var x := []` and
  `var x := {}` retain the syntactic finding: their element type can only come
  from the author. When the inert `require-typed-collection` rule is enabled
  with a supported semantic engine, a populated direct literal is checked too:
  `var x := [1, 2, 3]` suggests `Array[int]`, and
  `var labels := {"a": 1}` suggests `Dictionary[String, int]`. This is a
  suggestion, not an autofix. The exact spelling is an enrichment of a finding
  that stands on its own: when the element type is unknown, heterogeneous,
  untyped, unsafe-to-spell, or a nested collection, the rule keeps the generic
  `Array[T]` or `Dictionary[K, V]` wording rather than suggesting syntax Godot
  cannot parse — or falling silent. Calls, references, and every other
  non-literal initializer remain out of scope. A declaration that carries a
  written annotation is reported from the annotation alone, so
  `var x: Array = []` is one finding and not two.
- **A finding whose fix the configured engine cannot parse is dropped, with no
  output at all.** There is no "your engine is too old" diagnostic, because
  telling a project to write a type it cannot parse is worse than saying
  nothing. So on `"godot_version": "4.3"` a bare `Dictionary` is not reported
  while a bare `Array` still is, and on anything below `4.2`
  `require-typed-loop-variable` reports nothing at all. The value-sensitive
  `require-typed-collection` consumer is additionally semantic-aware: when it
  is enabled on an unsupported minor (currently 4.0–4.6), startup instead
  fails as `config.invalid` unless a numerically matching `extension_api`
  override supplies the engine facts; gdkit never borrows 4.7 facts.
- **A class-scope declaration cannot be exempted by a list.** It has no
  enclosing function, so no glob can name it, not even `["*"]`; it is
  suppressed with a `# gdkit:ignore` comment like anything else. That includes a
  `for` loop inside a class-scope variable's initializer lambda. Code inside a
  property accessor is named for the property, which is the only name a pattern
  could use.

## Lint configuration

`gdkit lint init` writes `.gdkit/lint.json` with the default policy, and
existing files are preserved unless `--force` is supplied. Pass an alternate
file with `--config`, relative to the project root. `gdkit lint check` runs with
the defaults when no configuration file exists. Unknown or repeated keys,
unknown rule names, and patterns that do not compile are configuration errors.

Values are applied on top of the defaults, so an omitted field keeps its
default:

| Field | Default |
| --- | --- |
| `source_roots` | `["."]` |
| `exclude` | `[".git/**", ".godot/**", ".gdkit/**", "addons/**"]` |
| `godot_version` | `"4.7"` |
| `extension_api` | omitted; use gdkit's exact embedded table when engine facts are needed |
| `disable` | none |
| `enable` | none |
| `enable_new_rules` | `false` |
| `severity` | none; every rule is an `error` |
| `max-returns` | `6` |
| `max-public-methods` | `20` |
| `function-arguments-number` | `10` |
| `max-file-lines` | `1000` |
| `max-line-length` | `100` |
| `tab-characters` | `1` |
| each [static typing rule](#static-typing-rules)'s key | `[]`; no function is exempt |
| `missing-docstring` | `[]`; the rule is off |
| `no-engine-logging` | every engine output call; no logger named |
| `restricted-api` | `{"restrictions": []}`; no restricted symbols |

`disable` lists rules to turn off, and `--disable` takes the same names as a
comma-separated list in addition to the file. `exclude` uses the same glob
syntax as the architecture configuration. `gdkit lint check` also skips the
paths listed in [`.gdkitignore`](gdkitignore.md).

`source_roots`, `exclude`, and `.gdkitignore` always decide which files lint
reports on. When an enabled rule needs whole-project semantic analysis — today
`require-typed-collection`, `unused-private-member`, and `restricted-api` —
they stop deciding what lint *reads*: the
whole project is walked and parsed as the dependency universe, and the three
filters narrow only the set of files that may produce a diagnostic. A selected
script can then resolve a `class_name`, an enum member, a method signature, or
a return type declared in a generated or vendored script the project excluded,
the way the running game resolves it, while no rule, suppression, `unknown-ignore`,
or `source-parse` finding is ever emitted for an excluded path. Three
consequences follow, all deliberate: an excluded script that does not parse
makes project global resolution incomplete, so dependent answers become a
reasoned `Unknown` and the rule degrades to the generic wording rather than
guessing an exact spelling; a
`class_name` declared in both a selected and an excluded script stays
ambiguous, because neither selection nor walk order may pick a winner; and an
excluded script that cannot be *read* at all fails the run with exit `2` and a
`project.load` failure, because a dependency gdkit cannot read is not a
dependency it may guess about. (`.git` and `.godot` are never walked, in either
mode.) The universe is the whole project: `exclude` and `.gdkitignore` narrow
only what lint reports on, and nothing narrows what a semantic run reads.
gdkit honors neither Godot's `.gdignore` nor a nested `project.godot`, so a
duplicate checkout of the project under the root — a worktree, a backup copy —
declares every `class_name` twice, which keeps those names ambiguous, so
dependent answers degrade to the generic wording rather than an exact spelling.
Keep such copies outside the project root.

A semantic run also follows a **directory symlink** found under a source root
and indexes what it names under the link's own project path, which is what lets
a project mount a shared addon the way Godot loads it:

```text
addons/worldmap_runtime -> ../../common/godot-addons/worldmap_runtime
```

The mounted scripts enter the universe as `addons/worldmap_runtime/...`, which
is the only path they are ever reported or resolved by; the directory they
physically live in never appears.

A mount is a **dependency, not something lint reports on**. Enabling a semantic
rule never changes what any other rule reports on, so no finding is emitted
inside a mount that a run with the rule off could not have reached: a mount
below a `source_roots` entry is read and resolved but never reported. The one
exception is a mount *above* a `source_roots` entry — a project whose whole
source tree is mounted, including one whose root path you name through a link —
which a run with the rule off already reaches too, because the filesystem
resolves the link when lint walks that root.

Semantic lint reads mounted dependencies. The format, license, gen and uid
writers skip directory mounts. Only [scene repair](scene.md#repair-missing-editable-markers)
can edit mounted scenes, and it requires `--include-mounted`.

A link that semantic lint cannot resolve or stat fails the run with exit
`2` and a `project.load` failure naming the link's project path — a mount Godot
would load but gdkit cannot read is not one it may guess about — and so does a
link that closes a directory cycle. A link proven to name a regular file is
left alone and unread. One directory mounted at two project paths stays two
sources, so whatever it declares is declared twice and stays ambiguous, exactly
as a duplicate checkout does.

With every semantic rule disabled
or still inert, nothing changes: the filters stay on discovery, an excluded
file is neither read nor parsed, and a directory symlink is skipped.

`enable` and `enable_new_rules` turn on rules that ship inert; see
[Rules that ship inert](#rules-that-ship-inert).

`godot_version` is the engine version the project targets, written as
`major.minor` or `major.minor.patch`. A rule whose fix needs newer syntax than
this reports nothing, so a project is never told to write an annotation its
engine cannot parse; the [static typing rules](#static-typing-rules) are the
rules this gates today. It defaults to the newest Godot gdkit knows, which is
safe only because every gated rule ships inert: a project that has not opted in
cannot be affected by the default, and a project on an older engine lowers this
one key instead of hunting for the right rule names.

```json
{
  "godot_version": "4.3",
  "enable": ["require-return-type", "require-argument-type", "require-variable-type"],
  "require-variable-type": ["_process", "_physics_process"]
}
```

`extension_api` optionally points to the unmodified JSON written by
`godot --dump-extension-api`. The path is slash-separated and relative to the
project root:

```json
{
  "godot_version": "4.7",
  "extension_api": "tools/godot/extension_api.json"
}
```

The dump is the complete authority for that run: it replaces the bundled
engine facts rather than merging with them. A two-component target such as
`4.7` accepts any `4.7.x` dump; a three-component target such as `4.7.2`
requires that exact numeric patch. Fork status, build, branding, and suffixes
are retained as provenance but do not affect matching.

The path must not be absolute, empty, escape the project lexically, or resolve
through a symlink outside it. It must be written canonically, without `.` or
`..` segments, doubled slashes, or a trailing slash, so validation and the
confined open always address the same file. An unreadable dump is
`config.read`, malformed JSON is `config.parse`, and an invalid schema or
numeric mismatch is `config.invalid`. The dump must be a regular file no larger
than 64 MiB. A retained type may nest at most 32 typed Array/Dictionary
containers, and one inheritance chain may contain at most 256 in-schema
classes (the total class count is not limited to 256). Those limits also fail
as `config.invalid`. With `--format json`, failures are written only to stderr
and stdout remains empty.

An integrity or provenance failure in gdkit's own embedded artifact is instead
`analysis.failed`; it is not mislabeled as a project configuration error.

Built-in semantic engine support starts at Godot 4.7. The initial registry has
one exact key, `4.7`, backed by the latest supported patch, official Godot
4.7.2. A later semantic-aware rule never borrows that table for 4.6, 4.8, or
another unregistered minor: it requires a numerically matching
`extension_api` or a gdkit release that supports the minor. Existing lint rules
that only use `godot_version` for syntax gating do not load an engine table and
continue to work for older versions. An explicit dump is always validated once
at startup; otherwise the bundled table is decompressed once, lazily, only if
an enabled semantic-aware rule requests engine facts. Today that is the enabled
`require-typed-collection` populated-literal path, the enabled
`unused-private-member` rule, which resolves a private function's virtual
exemption up its `extends` chain and walks the project class hierarchy, and the
enabled `restricted-api` rule, which resolves receivers, scopes, and inheritance
against the project and engine graphs; default
lint, a disabled collection rule, and
the other typing rules do not select an engine or perform whole-project semantic
analysis.

The selected schema also supplies builtin value-constructor eligibility. A
direct call such as `Vector2(1, 2)` reduces to that selected Engine's canonical
`Vector2` type only when its validated `constructors` table is nonempty. The
bare `Vector2` global remains an unknown ordinary value—not a class meta object
or a public Callable—and a missing, null, malformed, or explicitly empty
constructor table never becomes callable by fallback or by name.

When a schema is loaded, JSON reports include `engine_schema` with its source,
numeric version, status, build, full name, and raw/schema digests. The raw dump
itself and its filesystem path are never copied into the report.

`tab-characters` is a setting and not a rule. `max-line-length` expands each
tab to that many spaces before measuring a line.

`max-line-length` reports a long line only when a shorter form of it exists. A
wrap can go anywhere between two tokens but never inside one, so the narrowest a
line can be rewritten to is its indentation plus its widest token, and a line
already over the limit by that measure is left alone. A comment is measured by
its longest word, because prose wraps.

So a name from generated code or an addon that is longer than the limit on its
own, a `res://` path that deep, and a URL in a documentation comment are not
reported and need no suppression comment. Nothing shorter than that is exempt:
Godot's [style guide][styleguide] favors wrapping a long statement in
parentheses, and allows a backslash where parentheses do not fit, as in a match
pattern list — so a line holding several ordinary tokens does have a shorter
form, however unwieldy it looks. Binding a long name to a shorter local and
extracting a function are not counted, because every line is reducible under
those and the rule would never report anything.

[styleguide]: https://docs.godotengine.org/en/stable/tutorials/scripting/gdscript/gdscript_styleguide.html

Each name rule has a key of the same name holding a regular expression that must
match the whole identifier, for example:

```json
{
  "class-name": "([A-Z][a-z0-9]*)+",
  "signal-name": "[a-z][a-z0-9]*(_[a-z0-9]+)*",
  "enum-element-name": "[A-Z][A-Z0-9]*(_[A-Z0-9]+)*"
}
```

`missing-docstring` is a list of the member kinds that must carry a `##`
documentation comment, drawn from `class`, `func`, `signal`, `var`, `const`, and
`enum`. The list is empty by default, so the rule is opt-in and can be widened
one kind at a time:

```json
{ "missing-docstring": ["class", "signal", "func"] }
```

A member is public unless its name begins with an underscore, so Godot's
lifecycle callbacks and anything named `_like_this` are exempt, as is everything
inside a private inner class. `class` covers each inner `class`, and the script
itself when it declares a `class_name`; Godot reads the script's class comment
from the top of the file, ahead of every member. A static function is checked,
even though `max-public-methods` does not count one. A `#` comment does not
satisfy the rule, because Godot's generated class reference shows only `##`, and
neither does a `##` block separated from the member by a blank line.

`no-engine-logging` holds the calls to reject and, optionally, the name of the
logger the diagnostic should point at:

```json
{
  "enable": ["no-engine-logging"],
  "no-engine-logging": {
    "functions": ["push_warning", "push_error", "print", "OS.alert"],
    "logger": "Log"
  }
}
```

`functions` defaults to every call Godot offers for writing a diagnostic
message: `push_warning`, `push_error`, `print`, `prints`, `printt`, `printraw`,
`printerr`, `print_rich`, `print_debug`, `print_stack`, and `OS.alert`. Setting
it replaces that list, so a project can trim it to the calls it cares about or
add one of its own; an empty list silences the rule. A name may carry one
qualifier, as `OS.alert` does, and then only a call on that object is reported.
An unqualified name matches a bare call only, so a logger with a method of its
own named `push_error` or `print` is never reported — the rule matches the
function a call reaches, not the word. `logger` only changes the wording of the
diagnostic; with it unset the message says "use a logger abstraction instead".

`restricted-api` holds a list of symbol policies, each pairing a symbol (or
`.`-segmented wildcard pattern using `*` and `?`) with an optional use `kind`,
an optional `allow` list of project-relative file globs, an optional guidance
`message`, and an optional `suppressible` policy:

```json
{
  "enable": ["restricted-api"],
  "restricted-api": {
    "restrictions": [
      {
        "symbol": "HTTPRequest.new",
        "allow": ["core/client_http.gd"],
        "message": "Use ClientHttp.begin(host[, timeout_seconds])."
      },
      {
        "symbol": "HTTPRequest.use_threads",
        "kind": "assignment",
        "suppressible": false,
        "message": "Cancelling a threaded request joins its worker and can never return."
      },
      {
        "symbol": "Uzir*Proto",
        "allow": ["features/game/net/codec/**"],
        "message": "Protocol classes may only be referenced inside the codec layer."
      }
    ]
  }
}
```

`kind` defaults to `"reference"`, which matches any resolved reference to the
symbol — calls, reads, assignments, type annotations, `is`/`as` checks,
`extends` clauses, and static `preload`/`load` calls targeting a restricted
script class. Setting `"kind": "call"` narrows reporting to call sites, and
`"kind": "assignment"` narrows it to assignment targets (so reading
`request.use_threads` in an assertion stays allowed while setting it is
reported). Omitting `allow` (or leaving it empty) forbids the symbol across
every selected file. `message`, when provided, must be a single line so text
output preserves its one-diagnostic-per-line format. Receiver types and
inherited members are resolved through
the semantic analyzer, so an unrelated class declaring a same-named member and
an untyped `Variant` receiver stay silent. A single line inside an unallowed
file can still be exempted with `# gdkit:ignore = restricted-api` without
opening the rest of the file. `suppressible` defaults to `true`; setting it to
`false` makes findings from that restriction survive both `ignore` and
`disable` comments, while other restrictions under the same rule remain
suppressible.

`class-definitions-order` is a list of slot names that defaults to `tools`,
`classnames`, `extends`, `docstrings`, `signals`, `enums`, `consts`,
`staticvars`, `exports`, `pubvars`, `prvvars`, `onreadypubvars`,
`onreadyprvvars`, and `others`.

A rule's severity can be lowered to `warning`. Warnings are printed but do not
make the run fail:

```json
{
  "severity": {
    "max-line-length": "warning",
    "unused-argument": "warning"
  },
  "disable": ["max-file-lines"]
}
```

## Rules that ship inert

A gdkit upgrade must not change what an existing project's `lint check` reports
on unchanged configuration. So a new rule arrives **inert**: it is registered,
documented, and listed by `gdkit lint check --format json`, but it does not run
until the project asks for it.

```jsonc
{
  "version": 1,
  "enable": ["some-new-rule"],   // opt in to one
  "enable_new_rules": true       // or to every inert rule, now and later
}
```

`--enable` takes the same names as a comma-separated list, mirroring
`--disable`.

Three properties are worth knowing:

- **`disable` wins over `enable`.** An explicit "off" is the stronger
  statement, and a project listing a rule in both is most likely turning off
  something it opted in to earlier.
- **`enable` accepts any known rule name**, not only an inert one. Naming a
  rule that already runs does nothing. This is deliberate: when an inert rule
  graduates to running by default, every configuration that opted in keeps
  working instead of becoming a configuration error on upgrade.
- **`enable_new_rules` opts in to rules that do not exist yet.** It trades
  reproducibility across upgrades for always running the strictest policy gdkit
  knows, which is the right trade for some projects and the wrong one for a
  repository auditing a release.

Widening what an existing rule reports is the same event as adding a rule, from
a project's point of view, so it arrives the same way: as a new inert rule name
rather than as a quiet change to the rule already running.

Ten rules ship inert today: `inconsistent-return-statements`,
`no-engine-logging`, `restricted-api`, `unused-private-member`, and the six
[static typing rules](#static-typing-rules) — `require-return-type`,
`require-argument-type`, `require-variable-type`, `require-typed-collection`,
`require-signal-argument-type`, and `require-typed-loop-variable`.

`missing-docstring` predates this mechanism and is inert through its own empty
`missing-docstring` list instead. That worked because the rule happens to be
configured by a list; most rules have no value to leave empty, which is why the
general mechanism exists.

## Suppressing diagnostics

Comments name one or more rules in a comma-separated list. `gdlint` is accepted
in place of `gdkit` in each directive, so existing suppression comments keep
working.

```gdscript
# gdkit:ignore = function-name, unused-argument
func DoThing(unused):
	pass

# gdkit:disable = max-line-length
# ... a region where long lines are fine ...
# gdkit:enable = max-line-length
```

- `# gdkit:ignore = rule-a, rule-b` applies to its own line and the line below.
- `# gdkit:disable = rule` applies from that line to the end of the file.
- `# gdkit:enable = rule` ends a disable.

Two behaviors are easy to trip on:

- The earliest `enable` for a rule ends every `disable` of that rule, including
  a `disable` that appears later in the file.
- The rule list runs to the end of the line, so a trailing comment becomes part
  of the last rule name. `# gdkit:ignore = function-name # note` suppresses
  nothing, and `unknown-ignore` reports `function-name # note` as an unknown
  rule.

## Severity and exit codes

Every rule is an error by default. Setting a rule's severity to `warning` in
`.gdkit/lint.json` reports it without failing the run, which is useful for a rule
a project is working toward rather than enforcing.

`gdkit lint check` exits `0` when clean or when the only diagnostics are
warnings, `1` when any error-severity diagnostic is reported, and `2` for
configuration, usage, or I/O failures.
