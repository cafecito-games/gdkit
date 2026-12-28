# Ignoring files with .gdkitignore

A file named `.gdkitignore` at the project root lists paths that `gdkit lint`,
`gdkit format`, `gdkit license`, `gdkit uid`, `gdkit gen`, `gdkit scene`, and `gdkit assets`
skip, so third-party and generated code is named once for every tool:

```gitignore
# Vendored plugins, wherever they sit in the tree
addons/
# Generated protocol code
*.pb.gd
```

`gdkit uid` is one step further: a path it hides is neither checked nor
written, but the identifier it declares is still indexed, because a reference
to a vendored addon is not dangling just because the addon is not linted.

`gdkit arch` does not read it. Hiding a file from the architecture analyzer
would remove its `class_name` from the index, and every reference to that class
would then be misreported. Use the architecture configuration's `exclude` to
change what `gdkit arch` analyzes.

A project without the file ignores nothing. Only the file at the project root is
read; a `.gdkitignore` in a subdirectory has no effect. A pattern that cannot be
parsed is a configuration error that names its line, and the command exits `2`.

The syntax is that of `.gitignore`:

- One pattern per line. Blank lines are skipped, and a line that starts with `#`
  is a comment. There are no trailing comments; write `\#` for a pattern that
  starts with a hash. Trailing spaces are dropped unless escaped with a
  backslash. CRLF line endings and a leading UTF-8 byte order mark are accepted.
- A leading `!` negates the pattern and re-includes what it matches. Write `\!`
  for a pattern that starts with an exclamation mark.
- A trailing `/` makes the pattern match directories only.
- A pattern with no other slash matches a name at any depth: `addons/` matches
  `addons` and `apps/editor/addons`, and `*.pb.gd` matches in every directory.
- A pattern with a leading or interior slash is anchored to the project root:
  `/client/protocol/`, `client/protocol/*.gd`.
- `*` and `?` do not cross `/`. `[abc]`, `[a-z]`, and `[!a]` are character
  classes, and a class never matches `/`. A leading `**/` matches in any
  directory, a trailing `/**` matches everything inside, and `/**/` matches
  zero or more directories. A backslash escapes the next character.
- Matching is case-sensitive, whatever the filesystem.
- Patterns are evaluated in order and the last one that matches decides.

The matcher differs from git in four ways:

- Matching is case-sensitive whatever the filesystem; git follows
  `core.ignoreCase`.
- `?` and a character class match one character. Git matches one byte, so the
  two disagree on names outside ASCII: `?.gd` matches `é.gd` here and not in
  git.
- A malformed pattern is an error with its line number, where git accepts it
  silently: an unterminated character class, a range that runs backwards
  (`[z-a]`), an unknown class name (`[[:word:]]`), a class that could only match
  `/` (`[/]`), a lone `!`, and a trailing lone backslash.
- A negated pattern can re-include something inside an ignored directory. A path
  is tested as itself and through each of its ancestor directories, and the last
  pattern that matches the path or any ancestor decides.

```gitignore
addons/
!addons/our_plugin/
```

This ignores every `addons` directory at any depth except the root-level
`addons/our_plugin/`, whose files are processed. The second pattern contains an
interior slash, so it is anchored to the project root and does not re-include
`apps/editor/addons/our_plugin/`.

`.gdkitignore` combines with each tool's `exclude` setting: a path is skipped
when `exclude` covers it or `.gdkitignore` ignores it. A negated pattern does
not override `exclude`, so re-including a directory under the root `addons/`
also requires removing `addons/**` from the default `exclude` of that tool.
