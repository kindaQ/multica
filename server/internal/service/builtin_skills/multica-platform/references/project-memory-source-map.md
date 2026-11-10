# Project memory interfaces

| Purpose | Interface |
| --- | --- |
| Search current project knowledge | `multica memory list <project-id> --search <terms>` |
| Read a complete entry | `multica memory get <project-id> <memory-id>` |
| Current turn context | The `project_memory` block in the task prompt |
| Local versioned copy | `.multica/project/memory/<task-id>/<project-id>-v<revision>.json` |
| Member maintenance | Project page → Project memories |
| Manager identity and inherited execution configuration | Agents page → Memory Manager |

Ordinary agents read memories. The dedicated manager receives review jobs from
the service and writes entries through project-scoped memory endpoints. It
records a completion receipt for every review, including a no-op. Reviews do
not publish issue comments or create further review jobs.
