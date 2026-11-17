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

Automatic extraction: `IdleMemoryScanJob` calls `ScanIdleMemories` every 10 minutes. Each Issue or chat becomes eligible after 3 hours of inactivity by default; the Memories page allows changing the idle duration. Pending or running source tasks postpone extraction. The workspace runs one memory manager task at a time, with manual requests prioritized. `memory_interaction.sql` derives activity from persisted user messages, Issue content and terminal tasks, including Feishu chats. Project-associated interactions use project scope; unassigned interactions use shared scope. `prepareIdleMemoryJob` reads the next chronological batch after successful extraction progress, adds the previous summary and applies `SelectEvidence`: user input and final answers first, approximately 16,000 tokens total and 2,000 per tool output. Images/audio become placeholders and credentials are redacted. `sources --message <message-id>` retrieves bounded details. `finish --summary <text>` advances progress, including no-op reviews. Failed attempts reuse the prepared batch; three failed attempts expose manual retry. Deleted sources cancel reviews. Disabling automatic extraction or clearing memories establishes the starting point for future automatic work.

Direct additions: `MemoryRequestForm` uses `newMemoryWrite` to derive a title and bounded index fields from the full user content, then calls the existing project/shared memory save mutation. The server marks member writes as curated and active entries participate in recall immediately. The separate manager submission action creates a review request. Both actions preserve input on failure and disable the form while pending.

Entry refinement: `MemoryCard` sends a manual memory-manager request containing the existing entry ID and scope, then opens Review history. The manager updates or deletes that same entry. `ListProjectMemoryJobs` includes the previous and resulting content for updated entries, which `ProjectMemoryPage` displays in Review history.

Automatic extraction starts with activity after activation. New workspaces use their creation time; existing workspaces use the time idle extraction is installed. Re-enabling extraction and clearing memories establish a new starting point.

Review display: `project_memory.sql` lists source titles (including source-task-backed historical jobs), run timestamps, final responses, and memory changes derived from task-attributed revisions. `project_memory.go` attributes successful mutations to the authenticated task; dispatch marks new runs as supporting structured results. `project-memory-page.tsx` combines scope reviews by execution time in one initially collapsed history panel, displays ten at a time with Show more, and keeps retry actions scoped to the original project. Review details open the transcript. `memory-queries.ts` refreshes on mount/focus, and `use-realtime-sync.ts` invalidates project/memory queries on task lifecycle events.

`automaticMemorySources` attaches original message/task references from authenticated review material and preserves existing references on edits. Clients omit sources on writes. `ProjectMemorySources` resolves retained references within the current scope for refinement; ordinary task list/get and recall exclude sources.
