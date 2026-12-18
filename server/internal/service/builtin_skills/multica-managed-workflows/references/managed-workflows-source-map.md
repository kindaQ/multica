# Managing workspace workflows

Workspace administrators publish with a human credential:

```bash
multica workflow validate ./bundle
multica workflow describe ./bundle
multica workflow publish ./bundle --enable
```

Enabling a release synchronizes role instructions, skill bindings, skill bodies and supporting files into the workspace configuration. Publishing a draft preserves the enabled configuration. Maintain changes in the bundle and publish again; existing instances retain their pinned release. Runtime, model and tool configuration are independent.

The workspace workflow page displays published stage graphs, conditions and node resources. It defaults to the enabled release; variable filters preview paths. Node files come from the selected immutable release, while Agent/Skill links open current workspace configuration. Agent candidates are grouped by squad; execution resolves the task's squad.

Use `workflow start --input delivery.json` only for explicit new deliveries or maintenance; repeated `request_key` values must preserve the original request. Other maintenance and external-action reconciliation commands are documented by `multica workflow --help`.

Stage workers return result JSON or a `human_response` envelope as their final answer. A normal chat handling a decision for an existing workflow still invokes `workflow human-response` explicitly: ordinary chat results do not pass through stage-result transport.
