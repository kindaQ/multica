# Project memory interfaces

| Purpose | Interface |
| --- | --- |
| Search current project knowledge | `multica memory list <project-id> --search <terms>` |
| Read a complete entry | `multica memory get <project-id> <memory-id>` |
| Current turn context | The `project_memory` block in the task prompt |
| Local versioned copy | `.multica/project/memory/<task-id>/<workspace-id>-w<workspace-revision>-<project-id>-v<revision>.json` |
| Memory count and member maintenance | Project page → Project memories |
| Manager identity and inherited execution configuration | Agents page → Memory Manager |

Ordinary agents read memories. The dedicated manager receives review jobs from
the service and writes entries through project and workspace memory endpoints. It
records a completion receipt for every review, including a no-op. Reviews do
not publish issue comments or create further review jobs.

Default task snapshots contain reusable content and applicability conditions.
Historical issue and task references remain in the entry's sources for explicit
inspection. Applying existing knowledge without learning anything new leaves
the memory unchanged.

Workspace memory settings and clearing: Work → Memories. Automatic extraction defaults to enabled; disabling it preserves recall and manual updates. Clearing shared memories and all project memories requires two UI confirmations and removes entries and revision history.

Project list previews: `ListProjects` batches `GetProjectMemoryPreviews` and returns `memory_preview`. The shared `ProjectMemorySection` links from the list or project sidebar to `/{workspace}/projects/{id}/memories`; `ProjectMemoryPage` and `MemoryCard` render complete content and inline editing. Derived edit metadata is maintained by `memoryDraftWrite`.

Workspace shared memory: `/api/workspaces/{id}/shared-memories`; CLI `multica memory <operation> <workspace-id> --workspace`. Workspace jobs use the same sources/finish API under this path. The memory service combines both scopes into a bounded snapshot, including workspace and project revision numbers; project keys override matching shared keys. Shared entries use a NULL project_id and a workspace-scoped unique key. Work → Memories opens `/{workspace}/memories` for all scopes; `?scope=global` selects workspace memories and `/{workspace}/projects/{id}/memories` selects project memories. The page uses the scope list/count endpoints, full-content cards, inline editing, and the Add memory request form. Automatic extraction and two-confirmation clearing are managed here. Workspace clearing removes both scopes and advances their revisions.

Automatic chat reviews: `SettleTerminalTaskState` calls `RecordTaskMemoryJob` when a run completes, fails, or is cancelled after starting. Chats with a project use project scope; chats without a project use workspace scope (`project_id = NULL`), including Feishu sessions created through the channel engine. The automatic extraction setting applies to both scopes. `ProjectMemorySources` supplies the source chat messages and related task records through the existing workspace sources endpoint. Qualifying reusable knowledge from unassigned chats is saved as shared memory without an additional workspace-wide request; business applicability remains explicit.

Direct additions: `MemoryRequestForm` uses `newMemoryWrite` to derive a title and bounded index fields from the full user content, then calls the existing project/shared memory save mutation. The server marks member writes as curated and active entries participate in recall immediately. The separate manager submission action creates a review request. Both actions preserve input on failure and disable the form while pending.
