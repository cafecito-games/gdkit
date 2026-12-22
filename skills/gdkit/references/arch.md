# Trace an architecture violation

Run `gdkit arch check --show-edges .` for a human-readable graph or
`gdkit arch check --format json .` for `files`, `edges` and `diagnostics`.
Match a diagnostic's `location.path`, `target` and `symbol` against the edge's
`from`, `to`, `symbol` and `location`. Check the classifications of both files.

## Diagnose before changing policy

1. Resolve `source.parse` and `class_name.duplicate` first. Script dependencies
   include unshadowed global class names and literal paths in `load`, `preload`
   and `ResourceLoader.load`. Check missing `res://`, script-relative and
   `uid://` targets for `resource.missing`. Dynamic loads can escape this graph.
2. For `classification.missing`, find the first matching entry in
   `.gdkit/architecture.json`. Put specific patterns before broad fallbacks.
   For example, `**/features/{feature}/domain/**` with layer `domain` and feature
   `{feature}` classifies `features/combat/domain/health.gd` as combat/domain.
   Use exactly one capture for a dynamic feature.
3. For `dependency.direction`, check the entire matching rule. By default,
   domain depends on same-feature or shared domain. Application can depend
   on domain and application ports. Presentation consumes read models and
   intents. Infrastructure implements ports. Connect concrete dependencies
   in bootstrap. Inspect the actual config for shared-layer exceptions.
4. For `dependency.cycle`, trace the return path through scripts. Class
   references and script loads can form a single cycle. Scene and resource
   targets appear in edges but do not participate in script cycles.
5. In domain and application, investigate `engine.reference`, `engine.tree`
   and `engine.signal`. Move engine access to an adapter. A
   `runtime_boundaries` match exempts signals only. Check `test_patterns`
   for `test.scene_load` and `test.node_inspection`.

## Make an intentional policy change

`gdkit arch init .` creates the policy and allowlist. Supplying a list
replaces the whole default list. Retain unrelated rules and spell out each
entry. Unknown keys and incomplete classifications fail configuration.

Dependency rules are alternatives. A single complete match allows the edge.
For a new permission, add a narrow entry to `dependencies`. This example
allows application ports to name their own feature's read models.

```json
{
  "from_layers": ["application"],
  "from_paths": ["**/ports/**"],
  "to_layers": ["application"],
  "to_features": ["same"],
  "to_paths": ["**/read_models/**"]
}
```

Omitting `from_paths` extends the grant to every matching source in the layer.
`except_to_paths` narrows only its own rule. Run a positive case and check
that a neighboring non-port still fails.

For a project-approved exception, use `.gdkit/allowlist.json` version 1,
`exceptions` array. Each entry needs `rule`, `from`, `reason` and `adr` pointing
to an existing project-relative architecture decision record. Scope with
`to` and exact `symbol` where possible. Optional `expires_on` uses YYYY-MM-DD.
Invalid or expired entries produce `allowlist.adr` and do not suppress the
original finding. Fix the violation when feasible.
