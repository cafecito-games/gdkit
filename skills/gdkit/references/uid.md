# Diagnose and repair resource identities

Move a script and its `.gd.uid` together. Prefer recovering an accidentally
deleted sidecar from version control over minting a replacement. Identifiers
are random, so recreating a sidecar at the same path cannot restore its ID.

Run `gdkit uid check --format json .` before editing. Record affected
`path` and `uid` values. A reference can also have a one-based `line` and a
`target` naming the path beside it. `scripts` counts scripts examined, even
though declarations also live in scene/resource headers and import metadata.

| Finding | Decision |
| --- | --- |
| `uid.missing` | A script lacks its sidecar. Restore it for an existing script or let `uid write` create one for a new script. |
| `uid.malformed` | Inspect a sidecar, `.tscn` or `.tres` header, or `.import` declaration. Repeated bad IDs can indicate a faulty generator. Godot's base-34 encoder omits `z` and `9`. |
| `uid.duplicate` | Script sidecars share an ID. Check history to identify an accidental copy before reissuing. |
| `uid.dangling` | No indexed declaration owns the reference. Verify the path or recover the missing resource. A pathless reference needs investigation. |
| `uid.crossed` | The ID resolves to a different owner than the path. Confirm the intended owner before changing either. |

## Choose the smallest repair

1. Check for an incomplete move, merge or missing dependency. Ignored files
   can still claim identities, although references inside them are skipped.
2. `gdkit uid write .` creates missing script sidecars and repoints
   repairable references to the identity at `path=`. It can change existing
   resources even without `--repair`. There is no `--diff`. Review the
   preflight diagnostics and use a disposable copy if an exact preview is needed.
3. Only for an intentional identity change, use `gdkit uid write --repair .`.
   It reissues malformed or duplicate declarations and updates attributable
   references. With duplicates the first script in path order keeps the ID.
   Path-bearing references follow the named file. A pathless reference can
   move with a uniquely attributable value, but shared values stay ambiguous.
4. Compare the old IDs against remaining references, including external
   consumers. Review untracked sidecars, tracked resource changes and
   `written` paths. Recheck UID diagnostics and load the affected scenes.
   Do not assume a successful check proves what a pathless caller intended.
