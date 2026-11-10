# Memory evidence and operations

| Evidence or operation | Authoritative interface |
| --- | --- |
| Current job request and source cutoff | `multica memory sources <project-id> <job-id>` |
| User corrections and final outcome | The returned interaction comments, chat messages, task context and task result |
| Tool inputs and outputs | Source messages; use `--task <related-task-id>` and `--after <sequence>` |
| Existing knowledge and deletion records | `multica memory list <project-id> --include-deleted --offset <offset>` |
| Full entry and current revision | `multica memory get <project-id> <memory-id>` |
| Accepted write | `multica memory save <project-id> --file <json-file> [--id <memory-id>]` |
| Deletion record | `multica memory delete <project-id> <memory-id> --revision <revision>` |
| Successful review receipt | `multica memory finish <project-id> <job-id>` |

Messages may be incomplete or truncated; never describe missing evidence as
verified. Source IDs must identify material actually read. Use project-specific
scope and prerequisites so future tasks can decide whether a lesson applies.

Before a write, compare the proposed knowledge with the current entry returned
by `multica memory get`. Reusing an existing memory without a semantic change
requires only the completion receipt. Keep historical task and issue references
in structured sources; the recalled content contains the reusable rule or method.
For new knowledge about a covered topic, update the existing entry by ID and
revision. Only an independent new topic gets a new entry.

Workspace memory settings and clearing: Work → Memories. Automatic extraction defaults to enabled; disabling it preserves recall and manual updates. Clearing shared memories and all project memories requires two UI confirmations and removes entries and revision history.

Project list previews: `ListProjects` batches `GetProjectMemoryPreviews` and returns `memory_preview`. The shared `ProjectMemorySection` links from the list or project sidebar to `/{workspace}/projects/{id}/memories`; `ProjectMemoryPage` and `MemoryCard` render complete content and inline editing. Derived edit metadata is maintained by `memoryDraftWrite`.

Workspace shared memory: `/api/workspaces/{id}/shared-memories`; CLI `multica memory <operation> <workspace-id> --workspace`. Workspace jobs use the same sources/finish API under this path. The memory service combines both scopes into a bounded snapshot, including workspace and project revision numbers; project keys override matching shared keys. Shared entries use a NULL project_id and a workspace-scoped unique key. Work → Memories opens `/{workspace}/memories` for all scopes; `?scope=global` selects workspace memories and `/{workspace}/projects/{id}/memories` selects project memories. The page uses the scope list/count endpoints, full-content cards, inline editing, and the Add memory request form. Automatic extraction and two-confirmation clearing are managed here. Workspace clearing removes both scopes and advances their revisions.
