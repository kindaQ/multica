# Project memory interfaces

| Purpose | Interface |
| --- | --- |
| Search current project knowledge | `multica memory list <project-id> --search <terms>` |
| Read a complete entry | `multica memory get <project-id> <memory-id>` |
| Current turn context | The `project_memory` block in the task prompt |
| Local versioned copy | `.multica/project/memory/<task-id>/<project-id>-v<revision>.json` |
| Memory count and member maintenance | Project page → Project memories |
| Manager identity and inherited execution configuration | Agents page → Memory Manager |

Ordinary agents read memories. The dedicated manager receives review jobs from
the service and writes entries through project-scoped memory endpoints. It
records a completion receipt for every review, including a no-op. Reviews do
not publish issue comments or create further review jobs.

Default task snapshots contain reusable content and applicability conditions.
Historical issue and task references remain in the entry's sources for explicit
inspection. Applying existing knowledge without learning anything new leaves
the memory unchanged.

Workspace memory settings and clearing: Settings → General → Project memory. Automatic extraction defaults to enabled; disabling it preserves recall and manual updates. Clearing all project memories requires two UI confirmations and removes entries and revision history.

Project list previews: `ListProjects` batches `GetProjectMemoryPreviews` and returns `memory_preview`. The shared `ProjectMemorySection` links from the list or project sidebar to `/{workspace}/projects/{id}/memories`; `ProjectMemoryPage` and `MemoryCard` render complete content and inline editing on web and desktop. Derived edit metadata is maintained by `memoryDraftWrite`.
