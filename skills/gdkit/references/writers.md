# Formatting and managed headers

Preview each writer separately. Run generation before formatting. Check
lint afterward because formatting can affect line lengths and suppression
placement. Inspect the diff and the paths already written on any failure.

## Formatting

```sh
gdkit format check --diff .
gdkit format write .
gdkit format check .
```

Use the writer only for authorized changes. It normalizes layout to LF
and drops a leading UTF-8 BOM. Line breaks inside string literals are
preserved. Replacement keeps the file mode but can replace a read-only file
in a writable directory. Other hard links retain the original contents.

A `source-parse` finding needs a syntax fix. For `format.unsafe`, work through these checks.

1. Inspect the reported construct and adjacent suppression comments.
   Verification checks the reparsed tree, token stream and which statements
   lint directives cover. A wrapped call or split statement can leave a
   trailing ignore attached to only part of the original code.
2. Expand ambiguous one-line class bodies and complex one-line lambdas
   into blocks, preserving the owner of each member. Give annotations
   their own line if necessary. Keep a suppression immediately above
   the intended statement and check the next line too.
3. Recheck formatting and lint. If refusal persists, retain the source
   and report a minimal reproducer with the tool version and style settings.

Check `.gdkit/format.json` when a project fights the formatter.
`line_width` is a budget. Unbreakable strings can exceed it.
Compare it with lint's `max-line-length`, and compare `tab_width`
with lint's `tab-characters`. The settings are independent.
`indent` accepts `tabs` or `spaces`. `quote_style`, `comment_spacing`,
`operators` and `numbers` support `preserve`. `trailing_commas` accepts
`when-broken` or `never`. Use `format init` in a scratch directory to see
the complete defaults for the installed version.

## License headers

Start with the project's approved notice. `gdkit license init .` creates
`.gdkit/license.json` with an empty, inactive header. Each `header` array
element is one logical line without a leading comment prefix. Empty strings
produce bare `#` lines. Embedded newlines and reserved markers are invalid.

Preview with `gdkit license check --diff .`. The managed block belongs at
the start after an optional BOM and shebang. Existing comments outside
the block remain, so review an unmanaged notice before inserting a second
one. The writer preserves the file's newline convention.

For `license.marker`, locate repeated, misplaced, partial or reversed
`# gdkit:license:begin` and `# gdkit:license:end` markers. Confirm ownership
of the text before restoring a single valid pair. `gdkit license write .`
can update valid files while skipping malformed ones and exiting 1.
Rerun `gdkit license check .` after repairs.
